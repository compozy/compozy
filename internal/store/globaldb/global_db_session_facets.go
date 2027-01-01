package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

const sessionCatalogFacetsOperation = "session catalog facets"

// SessionCatalogFacets returns only attention counts and working profiles when WorkingSignals is set.
func (g *SessionRepo) SessionCatalogFacets(
	ctx context.Context,
	query store.SessionCatalogPageQuery,
) (result store.SessionCatalogFacetResult, err error) {
	if err := g.checkReady(ctx, sessionCatalogFacetsOperation); err != nil {
		return result, err
	}
	if err := query.Validate(); err != nil {
		return result, err
	}
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, fmt.Errorf("store: begin session catalog facets transaction: %w", err)
	}
	defer func() {
		joinCleanupError(&err, rollbackTx(tx, sessionCatalogFacetsOperation))
	}()

	query.Overlay = catalogOverlay(query.Overlay)
	approvalExclusions := query.ExcludeIDs
	query.ExcludeIDs = append(slices.Clone(query.ExcludeIDs), query.Overlay.FacetIDs...)
	result.OverlayMains, err = filterLiveLabelKinds(ctx, tx, &query)
	if err != nil {
		return result, err
	}
	now := store.FormatTimestamp(g.now())
	var filter *labelFilter
	if query.Labels.Enabled() {
		f, e := buildLabelFilter(ctx, tx, &query)
		if e != nil {
			return result, e
		}
		result.Labels.Revision = query.Labels.Revision
		// Facets count distinct owners without sorting sessions.
		f.query.SortGroup = ""
		filter = f
	} else if query.Folder != "" && len(query.Overlay.FacetIDs) > 0 {
		members, e := readSessionCatalogFolderOverlay(ctx, tx, query)
		if e != nil {
			return result, e
		}
		result.Labels.Eligible = make(map[string]bool, len(query.Overlay.FacetIDs))
		for _, id := range query.Overlay.FacetIDs {
			_, filed := members[id]
			result.Labels.Eligible[id] = filed != (query.Folder == store.SessionCatalogRootFolder)
		}
	}
	if err := readSessionFacetCounts(ctx, tx, query, now, approvalExclusions, filter, &result); err != nil {
		return store.SessionCatalogFacetResult{}, err
	}
	if err := tx.Commit(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			// database/sql already rolled back the read, and its error hides the cancellation.
			err = ctxErr
		}
		return result, fmt.Errorf("store: commit session catalog facets transaction: %w", err)
	}
	return result, nil
}

// All counts use the same transaction and visibility filters.
func readSessionFacetCounts(
	ctx context.Context, tx *sql.Tx, q store.SessionCatalogPageQuery, now string,
	approvalExclusions []string, filter *labelFilter, result *store.SessionCatalogFacetResult,
) (err error) {
	var statement strings.Builder
	args, err := appendFacetMembership(&statement, &q, now, filter)
	if err != nil {
		return err
	}
	q.Badges, q.Columns = nil, nil
	q.AttentionOnly, q.Search = false, ""
	filters := func(query store.SessionCatalogPageQuery) ([]string, []any, error) {
		where, params, err := sessionCatalogPageFilters(query, now)
		if filter != nil {
			where = append(where, "id IN (SELECT member FROM eligible_members)")
		}
		return where, params, err
	}
	where, params, err := filters(q)
	if err != nil {
		return err
	}
	selection, sourceArgs, err := sessionBadgeFacetSelection(q, where)
	if err != nil {
		return err
	}
	statement.WriteString(selection + " GROUP BY workspace_id,profile_id,4,5")
	args = append(args, sourceArgs...)
	args = append(args, params...)

	// Pending approvals remain durable authority even for active sessions.
	approval := q
	approval.ExcludeIDs = approvalExclusions
	where, params, err = filters(approval)
	if err != nil {
		return err
	}
	statement.WriteString(" UNION ALL SELECT 'approval',workspace_id,profile_id,'','',approval_count FROM (" +
		sessionTerminalApprovalFacetStatement(where) + ")")
	args = append(args, params...)

	if q.Overlay.WorkingSignals == nil {
		// The explicit Later shelf includes pinned sessions and automation.
		q.Later, q.Pinned = store.SessionLaterOnly, ""
		q.ExcludeFinishedAutomation, q.ExcludeAutomation = false, false
		where, params, err = filters(q)
		if err != nil {
			return err
		}
		const countLater = "SELECT 'later','','','','',COUNT(1) FROM sessions"
		statement.WriteString(" UNION ALL " + store.AppendWhere(countLater, where))
		args = append(args, params...)
	}

	if filter != nil {
		statement.WriteString(" UNION ALL SELECT 'cycle','','','',''," + labelCycleSQL)
		if q.Labels.GroupBy != "" {
			statement.WriteString(" UNION ALL SELECT 'buckets','',''," + labelBucketSummary + ",'',0")
		}
		result.Labels.Eligible = make(map[string]bool, len(q.Overlay.FacetIDs))
		if len(q.Overlay.FacetIDs) > 0 {
			ids, err := json.Marshal(q.Overlay.FacetIDs)
			if err != nil {
				return err
			}
			statement.WriteString(` UNION ALL SELECT 'live','','',member,'',1 FROM eligible_members
 WHERE member IN (SELECT value FROM json_each(?))`)
			args = append(args, string(ids))
		}
	}
	// dynamic-sql: the catalog filters and optional owner partition apply to each count.
	rows, err := tx.QueryContext(ctx, statement.String()+" ORDER BY 2,3", args...)
	if err != nil {
		return fmt.Errorf("store: query session catalog facets: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, sessionCatalogFacetsOperation) }()
	return scanSessionFacetCounts(rows, filter, result)
}

// Stopped sessions can still need attention or carry a running instance.
const sessionAttentionCandidate = `(state <> 'stopped' OR COALESCE(stop_reason, '') IN ('shutdown','user_canceled')
 OR instance_id IS NOT NULL OR later_returned_at IS NOT NULL
 OR pending_credential_count > 0 OR pending_permission_count > 0 OR pending_clarify_count > 0
 OR COALESCE(failure_kind, '') <> '')`

func sessionBadgeFacetSelection(q store.SessionCatalogPageQuery, where []string) (string, []any, error) {
	if signals := q.Overlay.WorkingSignals; signals != nil {
		// Instance signals affect only the working flag. Attention counts retain the durable badge.
		q.InstanceSignals = signals
		source, args, err := catalogInstanceSource(q, "sessions", nil)
		if err != nil {
			return "", nil, err
		}
		kind := "CASE WHEN MAX(spawn_role IS NOT '" + store.SubagentSpawnRole + "' AND " +
			catalogInstanceBadgeSQL(q, sessionCatalogBadgeExpression) + " = 'running') THEN 'working' ELSE 'badge' END"
		selection := "SELECT " + kind + " AS kind,workspace_id,profile_id," +
			sessionCatalogBadgeExpression + ",'',COUNT(1) FROM " + source
		return store.AppendWhere(selection, append([]string{sessionAttentionCandidate}, where...)), args, nil
	}
	source, args, err := catalogBoardPageSource(q)
	if err != nil {
		return "", nil, err
	}
	selection := "SELECT 'badge' AS kind,workspace_id,profile_id," +
		catalogInstanceBadgeSQL(q, "board_badge") + "," + catalogPageColumn(q) + ",COUNT(1) FROM " + source
	return store.AppendWhere(selection, where), args, nil
}

// Unlike the badge chips, buckets use actual row filters including search.
// Active rows replace their durable versions on both sides of the join.
func labelFacetBuckets(q store.SessionCatalogPageQuery, now string) (string, []any, error) {
	source, args, err := sessionCatalogPageSource(q)
	if err != nil {
		return "", nil, err
	}
	where, params, err := sessionCatalogPageFilters(q, now)
	if err != nil {
		return "", nil, err
	}
	live := make([]string, 0, len(q.Overlay.LabelLive))
	for _, row := range q.Overlay.LabelLive {
		if row.Match {
			live = append(live, row.ID)
		}
	}
	raw, err := json.Marshal(live)
	if err != nil {
		return "", nil, err
	}
	hits := store.AppendWhere("SELECT id FROM "+source, where)
	return `, buckets AS (
 SELECT owner_buckets.bucket,COUNT(DISTINCT owner) AS size FROM eligible_members JOIN owner_buckets USING(owner)
 WHERE member IN (` + hits + ` UNION ALL SELECT value FROM json_each(?)) GROUP BY owner_buckets.bucket) `, append(append(args, params...), string(raw)), nil
}

func scanSessionFacetCounts(rows *sql.Rows, filter *labelFilter, result *store.SessionCatalogFacetResult) error {
	result.ByWorkspace = make([]store.WorkspaceSessionCatalogFacets, 0)
	profiles := map[string]store.SessionCatalogFacets{}
	for rows.Next() {
		var kind, workspaceID, profileID, badge, column string
		var count int
		if err := rows.Scan(&kind, &workspaceID, &profileID, &badge, &column, &count); err != nil {
			return fmt.Errorf("store: scan session catalog facets: %w", err)
		}
		switch kind {
		case "working":
			result.MarkWorkingProfile(profileID)
		case "cycle":
			if count != 0 {
				return errLabelCycle
			}
			continue
		case "buckets":
			buckets, err := filter.decodeBuckets(badge)
			if err != nil {
				return err
			}
			result.Labels.Buckets = buckets
			continue
		case "later":
			result.Later = count
			continue
		case "live":
			result.Labels.Eligible[badge] = true
			continue
		}
		if len(result.ByWorkspace) == 0 || result.ByWorkspace[len(result.ByWorkspace)-1].WorkspaceID != workspaceID {
			result.ByWorkspace = append(
				result.ByWorkspace,
				store.WorkspaceSessionCatalogFacets{WorkspaceID: workspaceID},
			)
		}
		workspace := &result.ByWorkspace[len(result.ByWorkspace)-1]
		profile := profiles[profileID]
		if kind == "approval" {
			result.TerminalApprovals = append(result.TerminalApprovals, store.TerminalApprovalCount{
				WorkspaceID: workspaceID, ProfileID: profileID, Count: count,
			})
		}
		for _, facets := range []*store.SessionCatalogFacets{&workspace.Facets, &profile, &result.Facets} {
			if kind == "approval" {
				facets.TerminalApprovals += count
			} else {
				addCatalogBadgeCount(facets, badge, count)
				facets.Board.Add(column, count)
			}
		}
		profiles[profileID] = profile
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate session catalog facets: %w", err)
	}
	result.ByProfile = sortedProfileCatalogFacets(profiles)
	return nil
}

// sessionCatalogNeedsYouBadges lists, as SQL literals, the catalog badges addCatalogBadgeCount
// counts as needs-you.
const sessionCatalogNeedsYouBadges = "'waiting-for-auth', 'waiting-for-input', '" + loopNodeOutputFailed +
	"', 'needs-attention'"

func addCatalogBadgeCount(facets *store.SessionCatalogFacets, badge string, count int) {
	facets.All += count
	switch badge {
	case "waiting-for-auth", "waiting-for-input", loopNodeOutputFailed, "needs-attention":
		facets.NeedsYou += count
	case runtimeStatusRunning:
		facets.Working += count
	case "done":
		facets.Finished += count
	case "idle":
		facets.Idle += count
	}
}

var _ store.SessionCatalogFacetReader = (*SessionRepo)(nil)

func sortedProfileCatalogFacets(profiles map[string]store.SessionCatalogFacets) []store.ProfileSessionCatalogFacets {
	result := make([]store.ProfileSessionCatalogFacets, 0, len(profiles))
	for id, facets := range profiles {
		result = append(result, store.ProfileSessionCatalogFacets{ProfileID: id, Facets: facets})
	}
	slices.SortFunc(
		result,
		func(a, b store.ProfileSessionCatalogFacets) int { return strings.Compare(a.ProfileID, b.ProfileID) },
	)
	return result
}

func appendFacetMembership(
	statement *strings.Builder, q *store.SessionCatalogPageQuery, now string, filter *labelFilter,
) ([]any, error) {
	var args []any
	if filter != nil {
		relation, bindings, err := filter.ownerRelation(*q)
		if err != nil {
			return nil, err
		}
		partition, folderArgs := labelFolderPartition(*q)
		q.Folder = ""
		statement.WriteString("WITH RECURSIVE " + relation + `, eligible_members AS MATERIALIZED (
 SELECT member,owner FROM (SELECT mid AS member,owner FROM membership)` + partition + ") ")
		args = slices.Concat(bindings, folderArgs)
		if q.Labels.GroupBy != "" {
			buckets, params, err := labelFacetBuckets(*q, now)
			if err != nil {
				return nil, err
			}
			statement.WriteString(buckets)
			args = append(args, params...)
		}
	}
	return args, nil
}
