package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/store/sessionrows"
)

var _ sessionrows.Loader = (*SessionRepo)(nil)

func (g *SessionRepo) SessionRowsTracker() *sessionrows.Tracker { return g.rowTracker }

func (g *SessionRepo) LoadSessionRows(
	ctx context.Context, pinned func() (sessionrows.Change, bool),
) (result sessionrows.Rows, err error) {
	const operation = "load session rows"
	if err := g.checkReady(ctx, operation); err != nil {
		return result, err
	}
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, fmt.Errorf("store: begin session row read: %w", err)
	}
	defer func() { joinCleanupError(&err, rollbackTx(tx, operation)) }()
	// BEGIN alone does not establish the WAL read snapshot.
	queries := sqlcgen.New(tx)
	count, err := queries.PinSessionRowSnapshot(ctx)
	if err != nil {
		return result, fmt.Errorf("store: pin session rows: %w", err)
	}
	change, ok := pinned()
	if !ok {
		return result, nil
	}
	// Count the catalog before projecting rows. The read transaction fixes this bound for full and incremental loads.
	if count > sessionrows.MaxSessions {
		return sessionrows.Rows{OverLimit: true}, nil
	}
	query, args, err := sessionRowsQuery(change)
	if err != nil {
		return result, err
	}
	capacity := count
	if !change.All {
		capacity = min(count, int64(len(change.SessionIDs)))
	}
	result.Sessions, err = loadSavedSessions(ctx, tx, query, args, capacity)
	if err != nil {
		return result, err
	}
	if err := loadSessionRelations(ctx, queries, &result); err != nil {
		return result, err
	}
	if err := tx.Commit(); err != nil {
		return result, fmt.Errorf("store: commit session row read: %w", err)
	}
	return result, nil
}

const sessionRowBranch = `CASE WHEN COALESCE(sessions.worktree_id,'') = '' THEN sessions.branch
 ELSE COALESCE((SELECT CASE WHEN COALESCE(ws.detached,0) = 0 THEN COALESCE(ws.branch,w.branch) END
 FROM worktrees w LEFT JOIN worktree_status ws ON ws.worktree_id=w.id
 WHERE w.id=sessions.worktree_id AND w.workspace_id=sessions.workspace_id AND w.state IN ('pending','ready')), '') END`

const sessionRowRun = `SELECT 1 FROM automation_runs r WHERE r.session_id=` + sessionAutomationFamilyRootExpression + ` AND r.loop_run_id IS NULL
 AND COALESCE(r.task_id,'')='' AND COALESCE(r.task_run_id,'')=''`

var sessionRowsSelect = strings.TrimSuffix(sessionInfoSelectQuery, "FROM sessions") + `,
 ` + sessionCatalogBadgeExpression + `, ` + sessionAttentionCandidate + `, NOT ` + sessionCatalogVisibleMove + `,
 ` + sessionCatalogManualFolderRankExpression + `, ` + sessionCatalogManualPositionExpression + `,
 COALESCE((SELECT p.folder_id FROM session_placements p WHERE p.session_id=sessions.id),''),
 COALESCE((SELECT p.profile_id FROM session_placements p WHERE p.session_id=sessions.id),''),
 COALESCE(pin_position,0), ` + sessionAutomationFamilyRootExpression + `,
 EXISTS(SELECT 1 FROM automation_jobs j WHERE j.id=sessions.initiator_id)
 OR EXISTS(SELECT 1 FROM automation_triggers t WHERE t.id=sessions.initiator_id),
 EXISTS(` + sessionRowRun + `), EXISTS(` + sessionRowRun + ` AND r.status IN ('running','completed','canceled')),
 EXISTS(SELECT 1 FROM session_prompt_admissions a WHERE a.workspace_id=sessions.workspace_id
 AND a.session_id=sessions.id AND a.human_ingress=1),
 (SELECT COUNT(1) FROM session_pending_interactions i WHERE i.session_id=sessions.id AND i.kind='permission'
 AND i.status='pending' AND instr(COALESCE(json_extract(i.payload_json,'$.tool_id'),''),'compozy__terminal_')=1),
 EXISTS(SELECT 1 FROM session_input_queue q WHERE q.session_id=sessions.id
 AND (q.status='dispatching' OR (q.status='queued' AND q.dispatchable=1))),
 resolved_branch,
 (SELECT json_group_array(f.repo_key ORDER BY f.repo_key) FROM forge_pull_requests f
 WHERE f.workspace_id=sessions.workspace_id AND f.branch=sessions.resolved_branch AND f.pr_state='open'),
 (SELECT json_group_array(l.repo_key ORDER BY l.repo_key) FROM session_work_links l
 JOIN forge_pull_requests f ON f.workspace_id=l.workspace_id AND f.repo_key=l.repo_key AND f.branch=l.branch
 WHERE l.session_id=sessions.id AND l.workspace_id=sessions.workspace_id AND l.unlinked=0
 AND f.pr_state='open' AND (l.pr_number IS NULL OR l.pr_number=f.pr_number))
 FROM (SELECT sessions.*, ` + sessionRowBranch + ` AS resolved_branch FROM sessions`

func sessionRowsQuery(change sessionrows.Change) (string, []any, error) {
	if change.All {
		return sessionRowsSelect + ") AS sessions", nil, nil
	}
	ids, err := json.Marshal(change.SessionIDs)
	if err != nil {
		return "", nil, fmt.Errorf("store: encode changed sessions: %w", err)
	}
	worktrees, err := json.Marshal(change.WorktreeIDs)
	if err != nil {
		return "", nil, fmt.Errorf("store: encode changed worktrees: %w", err)
	}
	const dirty = ` WHERE id IN (SELECT value FROM json_each(?)
 UNION SELECT id FROM sessions WHERE root_session_id IN (SELECT value FROM json_each(?))
 UNION SELECT id FROM sessions WHERE worktree_id IN (SELECT value FROM json_each(?)))) AS sessions`
	return sessionRowsSelect + dirty, []any{string(ids), string(ids), string(worktrees)}, nil
}

func loadSavedSessions(
	ctx context.Context,
	tx *sql.Tx,
	query string,
	args []any,
	capacity int64,
) (result []store.SessionCatalogRow, err error) {
	// dynamic-sql: the full and incremental queries share the catalog projection and its positional scanner.
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: read saved sessions: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "load saved sessions") }()
	result = make([]store.SessionCatalogRow, 0, capacity)
	var reader sessionInfoScanner
	var r store.SessionCatalogRow
	var prs, links string
	reader.dest = append(reader.row.destinations(), &r.Badge, &r.AttentionCandidate, &r.HiddenMove,
		&r.FolderRank, &r.Position, &r.FolderID, &r.PlacementProfileID, &r.PinPosition, &r.FamilyRootID,
		&r.AutomationInitiator, &r.AutomationRun, &r.AutomationFinishedRun, &r.HumanPrompt, &r.TerminalApprovals,
		&r.PendingInput, &r.Branch, &prs, &links)
	for rows.Next() {
		r = store.SessionCatalogRow{}
		r.SessionInfo, err = reader.scan(rows)
		if err != nil {
			return nil, err
		}
		r.ParentID, r.RootID = reader.row.parentSessionID.String, reader.row.rootSessionID.String
		r.Kind = store.LineageKind(reader.row.lineageKind)
		if prs != "[]" {
			if err := json.Unmarshal([]byte(prs), &r.OpenPRRepos); err != nil {
				return nil, fmt.Errorf("store: decode session repositories: %w", err)
			}
		}
		if links != "[]" {
			if err := json.Unmarshal([]byte(links), &r.OpenLinkRepos); err != nil {
				return nil, fmt.Errorf("store: decode linked repositories: %w", err)
			}
		}
		result = append(result, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate saved sessions: %w", err)
	}
	return result, nil
}

func loadSessionRelations(ctx context.Context, queries *sqlcgen.Queries, result *sessionrows.Rows) error {
	edges, err := queries.ListSessionRowRelations(ctx)
	if err != nil {
		return fmt.Errorf("store: read session relations: %w", err)
	}
	for _, edge := range edges {
		switch edge.Kind {
		case "main":
			result.InstanceMains = append(result.InstanceMains, store.SessionInstanceMain{
				ID: edge.SourceID, WorkspaceID: edge.WorkspaceID, ProfileID: edge.ProfileID,
			})
		case "replacement":
			result.Replacements = append(result.Replacements, store.SessionReplacementEdge{
				SourceID: edge.SourceID, ChildID: edge.ChildID,
			})
		default:
			result.Receipts = append(result.Receipts, store.SessionDeletedDerivation{
				SourceID: edge.SourceID, ChildID: edge.ChildID, WorkspaceID: edge.WorkspaceID,
				ProfileID: edge.ProfileID, Kind: store.LineageKind(edge.Kind),
			})
		}
	}
	return nil
}
