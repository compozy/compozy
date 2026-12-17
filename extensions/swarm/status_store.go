package swarm

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func readStatus(ctx context.Context, db *swarmStore, id string) (r statusResult, err error) {
	r.SwarmID = id
	r.ReadOnly = db.readOnly
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return r, err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	err = tx.QueryRowContext(ctx, `SELECT title, state, lead_session_id, objective, objective_line,
		limit_live_members, limit_spend_tokens, helpers_enabled, state = 'open' AND stalled_since IS NOT NULL,
		COALESCE(pause_cause, ''), created_at, COALESCE(final_summary, ''), COALESCE(stalled_since, ''),
		COALESCE((SELECT time FROM messages WHERE swarm_id = swarms.id ORDER BY seq DESC LIMIT 1), ''),
		COALESCE((SELECT time FROM messages WHERE swarm_id = swarms.id AND kind = 'system'
			AND text = ?
			ORDER BY seq DESC LIMIT 1), '')
		FROM swarms WHERE id = ? AND state <> 'starting'`, spendLimitMessage, id).
		Scan(&r.Title, &r.State, &r.LeadSessionID, &r.Objective, &r.ObjectiveLine,
			&r.Limits.LiveMembers, &r.Limits.SpendTokens, &r.Limits.Helpers, &r.Stalled, &r.PauseCause,
			&r.createdAt, &r.finalSummary, &r.stalledSince, &r.lastMessageAt, &r.spendSince)
	if errors.Is(err, sql.ErrNoRows) {
		return r, swarmNotFound()
	}
	if err != nil {
		return r, err
	}
	r.Groups, err = loadGroups(ctx, tx, id)
	if err != nil {
		return r, err
	}
	if err := loadMemberSummaries(ctx, tx, &r); err != nil {
		return r, err
	}
	if err := loadStoredUsage(ctx, tx, &r, db.readOnly); err != nil {
		return r, err
	}
	loadBlockedOn(r.Members)
	err = tx.QueryRowContext(ctx, `SELECT
		COUNT(*) FILTER (WHERE state IN ('pending', 'held', 'sending', 'admitted')),
		COUNT(*) FILTER (WHERE state = 'held'), COUNT(*) FILTER (WHERE state = 'refused'),
		COUNT(*) FILTER (WHERE state = 'lost'),
		COUNT(*) FILTER (WHERE state = 'consumed' AND last_error = 'failed'),
		COALESCE((SELECT last_error FROM outbox WHERE swarm_id = ? AND state = 'refused'
			ORDER BY settled_at DESC, id DESC LIMIT 1), '')
		FROM outbox WHERE swarm_id = ? AND reason <> ?`, id, id, firstPrompt).
		Scan(&r.Wakes.Outstanding, &r.Wakes.Held, &r.Wakes.Refused, &r.Wakes.Lost,
			&r.Wakes.Failed, &r.Wakes.LastRefusal)
	return r, err
}

func loadGroups(ctx context.Context, tx *sql.Tx, id string) (groups []group, err error) {
	rows, err := tx.QueryContext(ctx, "SELECT name, title FROM groups WHERE swarm_id = ? ORDER BY position", id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	groups = make([]group, 0)
	for rows.Next() {
		var g group
		if err := rows.Scan(&g.Name, &g.Title); err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

func loadMemberSummaries(ctx context.Context, tx *sql.Tx, r *statusResult) (err error) {
	rows, err := tx.QueryContext(ctx, `SELECT m.name, m.kind, m.state, m.group_name, COALESCE(m.session_id, ''),
		m.assignment_title, m.assignment_state, COALESCE(m.worktree_path, ''), COALESCE(m.worktree_kept_reason, ''),
		json_extract(report.post_receipt, '$.worktree.uncommitted'), COALESCE(m.added_by, ''),
		COALESCE(m.runtime_json, 'null'), COALESCE(m.worktree_id, ''), m.activity, m.operator_stopped,
		COALESCE(blocked.text, ''), COALESCE(blocked.seq, 0), COALESCE(blocked.time, ''),
		m.pending_questions + m.pending_approvals, COALESCE(m.last_provider_error, ''), m.add_started_ms,
		COALESCE((SELECT MAX(MAX(COALESCE(t.started_at, ''), COALESCE(t.ended_at, '')))
			FROM turn_spans t WHERE t.swarm_id = m.swarm_id AND t.member_name = m.name), ''),
		COALESCE(m.brief_seq, 0), COALESCE(m.branch, ''), json_extract(report.post_receipt, '$.worktree.ahead'),
		COALESCE(latest.seq, 0), COALESCE(substr(latest.text, 1, 120), ''), m.retired_at,
		COALESCE(m.workspace_mode, '') = 'own',
		CASE WHEN m.group_name <> '' AND json_valid(m.request_json)
			THEN json_extract(m.request_json, '$.runtime') END,
		COALESCE(rate.message, '')
		FROM members m LEFT JOIN messages report ON report.swarm_id = m.swarm_id
			AND report.seq = m.done_summary_seq AND m.assignment_state = 'finished'
		LEFT JOIN provider_notice_events rate ON rate.swarm_id = m.swarm_id
			AND rate.event_key = 'rate-limit:' || m.name || ':' || m.latest_turn_id AND m.state = 'live'
		LEFT JOIN messages blocked ON blocked.swarm_id = m.swarm_id AND blocked.seq = (
			SELECT f.seq FROM messages f WHERE f.swarm_id = m.swarm_id AND f.author_name = m.name
				AND f.kind = 'blocked' AND f.seq > COALESCE(m.done_summary_seq, 0) ORDER BY f.seq DESC LIMIT 1)
		LEFT JOIN messages latest ON latest.swarm_id = m.swarm_id AND latest.seq = (
			SELECT f.seq FROM messages f WHERE f.swarm_id = m.swarm_id AND f.author_name = m.name
			ORDER BY f.seq DESC LIMIT 1)
		WHERE m.swarm_id = ? ORDER BY m.kind <> 'lead', m.rowid`, r.SwarmID)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	r.Members, r.KeptWorktrees = make([]memberSummary, 0), make([]keptWorktree, 0)
	for rows.Next() {
		var member memberSummary
		var worktree keptWorktree
		var work assignment
		var runtime string
		var requested []byte
		var ownsWorktree bool
		if err := rows.Scan(&member.Name, &member.Kind, &member.State, &member.Group, &member.SessionID,
			&work.Title, &work.State, &worktree.Path, &worktree.Reason, &member.Uncommitted, &member.AddedBy,
			&runtime, &worktree.worktreeID, &member.Activity, &member.OperatorStopped, &member.blockedText,
			&member.blockedSeq, &member.blockedAt, &member.pending, &member.providerError,
			&member.addStartedMS, &member.lastTurnAt,
			&member.briefSeq, &member.branch, &member.reportedAhead, &member.lastMessageSeq, &member.lastMessage,
			&member.retiredAt, &ownsWorktree, &requested, &member.RateLimit); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(runtime), &member.Runtime); err != nil {
			return err
		}
		if len(requested) != 0 && member.Runtime != nil && member.State == stateLive {
			r.projectGroupTitle(member.Group, requested, member.Runtime)
		}
		if member.Kind != roleLead {
			r.countMember(&member, &work)
		}
		member.worktreeID = worktree.worktreeID
		r.Members = append(r.Members, member)
		if ownsWorktree && worktree.Path != "" && worktree.Reason != "" {
			worktree.Name = member.Name
			worktree.sessionID = member.SessionID
			r.KeptWorktrees = append(r.KeptWorktrees, worktree)
		}
	}
	return rows.Err()
}

// Keep authored titles intact in storage. Omit a parenthesized runtime label
// only when it identifies the original selection and no longer describes this member.
func (r *statusResult) projectGroupTitle(
	name string,
	requested []byte,
	current *contracts.PromptRuntimeSelectionPayload,
) {
	var original contracts.PromptRuntimeSelectionPayload
	if json.Unmarshal(requested, &original) != nil || original.Model == "" {
		return
	}
	for i, g := range r.Groups {
		if g.Name != name || !strings.HasSuffix(g.Title, ")") {
			continue
		}
		start := strings.LastIndex(g.Title, " (")
		if start <= 0 {
			return
		}
		label := compactRuntimeLabel(g.Title[start+2 : len(g.Title)-1])
		if matchesRuntimeLabel(label, &original) && !matchesRuntimeLabel(label, current) {
			r.Groups[i].Title = g.Title[:start]
		}
		return
	}
}

func matchesRuntimeLabel(label string, runtime *contracts.PromptRuntimeSelectionPayload) bool {
	model := strings.TrimPrefix(runtime.Model, runtime.Provider+"-")
	return label == compactRuntimeLabel(model) || label == compactRuntimeLabel(model+string(runtime.ReasoningEffort))
}

func compactRuntimeLabel(label string) string {
	return strings.NewReplacer(" ", "", "-", "", ".", "").Replace(strings.ToLower(label))
}

func (r *statusResult) countMember(m *memberSummary, work *assignment) {
	m.Assignment = work
	switch m.State {
	case stateLive:
		r.Counts.Live++
	case stateRetired:
		m.Activity = ""
		m.pending = 0
		r.Counts.Retired++
	}
	if m.State != stateAdding && m.State != stateAddFailed {
		r.Assignments.Total++
		if work.State == stateFinished {
			r.Assignments.Finished++
		}
	}
}

const (
	defaultSwarmListLimit = 50
	maxSwarmListLimit     = 100
)

type swarmListCursor struct {
	State   string `json:"state"`
	Scope   string `json:"scope"`
	Created string `json:"created"`
	RowID   int64  `json:"row"`
}

func decodeSwarmListQuery(workspace string, in listInput) (int, swarmListCursor, error) {
	digest := sha256.Sum256([]byte(workspace + "\x00" + in.State + "\x00" + in.SwarmID))
	scope := base64.RawURLEncoding.EncodeToString(digest[:16])
	cursor := swarmListCursor{Scope: scope}
	limit := in.Limit
	if limit == 0 {
		limit = defaultSwarmListLimit
	}
	if limit < 1 || limit > maxSwarmListLimit {
		return 0, cursor, invalid(fieldLimit, "use a limit from 1 to 100")
	}
	if in.Cursor != "" {
		if len(in.Cursor) > 256 {
			return 0, cursor, invalid("cursor", "use the next cursor from the previous swarm page")
		}
		decoded, err := base64.RawURLEncoding.DecodeString(in.Cursor)
		if err != nil || json.Unmarshal(decoded, &cursor) != nil || cursor.Created == "" || cursor.RowID < 1 ||
			cursor.Scope != scope || (cursor.State != "" && cursor.State != stateOpen &&
			cursor.State != statePaused && cursor.State != stateFinished) {
			return 0, cursor, invalid("cursor", "use the next cursor from the previous swarm page")
		}
	}
	return limit, cursor, nil
}

func listSwarms(ctx context.Context, db *swarmStore, input listInput, limit int, cursor swarmListCursor) (
	swarms []swarmSummary, next string, err error,
) {
	// Older cursors contain only the creation tuple. Resolve the state in this workspace.
	if cursor.Created != "" && cursor.State == "" {
		err := db.QueryRowContext(ctx, "SELECT state FROM swarms WHERE rowid = ? AND created_at = ?",
			cursor.RowID, cursor.Created).Scan(&cursor.State)
		if err != nil {
			return nil, "", err
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT s.id, s.title, s.state, s.lead_session_id, s.created_at, s.rowid,
		COUNT(*) FILTER (WHERE m.state = 'live'), COUNT(*) FILTER (WHERE m.state = 'retired')
		FROM swarms s LEFT JOIN members m ON m.swarm_id = s.id AND m.kind <> 'lead'
		WHERE s.state <> 'starting' AND (? = '' OR s.state = ?) AND (? = '' OR s.id = ?)
			AND (? = '' OR (s.state = 'open', s.state = 'paused', s.created_at, s.rowid) < (?, ?, ?, ?))
		GROUP BY s.id ORDER BY s.state = 'open' DESC, s.state = 'paused' DESC, s.created_at DESC, s.rowid DESC LIMIT ?`,
		input.State, input.State, input.SwarmID, input.SwarmID, cursor.Created,
		cursor.State == stateOpen, cursor.State == statePaused, cursor.Created, cursor.RowID, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	swarms = make([]swarmSummary, 0)
	last := swarmListCursor{Scope: cursor.Scope}
	for rows.Next() {
		if len(swarms) == limit {
			wire, err := json.Marshal(last)
			return swarms, base64.RawURLEncoding.EncodeToString(wire), err
		}
		var s swarmSummary
		s.ReadOnly = db.readOnly
		if err := rows.Scan(
			&s.SwarmID,
			&s.Title,
			&s.State,
			&s.LeadSessionID,
			&last.Created,
			&last.RowID,
			&s.Counts.Live,
			&s.Counts.Retired,
		); err != nil {
			return nil, "", err
		}
		last.State = s.State
		swarms = append(swarms, s)
	}
	return swarms, "", rows.Err()
}
