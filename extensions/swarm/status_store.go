package swarm

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func readStatus(ctx context.Context, db *swarmStore, id string) (r statusResult, err error) {
	r.SwarmID = id
	r.ReadOnly = db.readOnly
	r.Objective = new("")
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return r, err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	err = tx.QueryRowContext(ctx, `SELECT instance_led,landing_worktree_id, epoch, title, state, lead_session_id,
		objective, objective_line,
		limit_live_members, limit_spend_tokens, helpers_enabled, state = 'open' AND stalled_since IS NOT NULL,
		COALESCE(pause_cause, ''), created_at, COALESCE(final_summary, ''), COALESCE(finished_at, ''),
		COALESCE(stalled_since, ''),
		COALESCE((SELECT time FROM messages WHERE swarm_id = swarms.id ORDER BY seq DESC LIMIT 1), ''),
		COALESCE((SELECT time FROM messages WHERE swarm_id = swarms.id AND kind = 'system'
			AND text = ?
			ORDER BY seq DESC LIMIT 1), '')
		FROM swarms WHERE id = ? AND state <> 'starting'`, spendLimitMessage, id).
		Scan(&r.instanceLed, &r.LandingWorktreeID, &r.epoch, &r.Title, &r.State, &r.LeadSessionID,
			r.Objective, &r.ObjectiveLine,
			&r.Limits.LiveMembers, &r.Limits.SpendTokens, &r.Limits.Helpers, &r.Stalled, &r.PauseCause,
			&r.createdAt, &r.finalSummary, &r.finishedAt, &r.stalledSince, &r.lastMessageAt, &r.spendSince)
	if errors.Is(err, sql.ErrNoRows) {
		return r, swarmNotFound()
	}
	if err != nil {
		return r, err
	}
	if r.State != stateFinished {
		if err := loadDismissals(ctx, tx, &r); err != nil {
			return r, err
		}
	}
	r.Groups, err = loadGroups(ctx, tx, id)
	if err != nil {
		return r, err
	}
	if err := loadMemberSummaries(ctx, tx, &r); err != nil {
		return r, err
	}
	if r.State == stateFinished {
		if r.Result, err = loadRunResult(ctx, tx, id); err != nil {
			return r, err
		}
	}
	if err := loadStoredUsage(ctx, tx, &r, db.readOnly); err != nil {
		return r, err
	}
	if err := loadMessageFacts(ctx, tx, &r); err != nil {
		return r, err
	}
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
	rows, err := tx.QueryContext(ctx, `SELECT name, title, COALESCE(kind, '') FROM groups
		WHERE swarm_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	groups = make([]group, 0)
	for rows.Next() {
		var g group
		if err := rows.Scan(&g.Name, &g.Title, &g.Kind); err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

const memberSummariesSQL = `SELECT m.name, m.kind, m.state, m.group_name, COALESCE(m.session_id, ''),
	m.assignment_title, m.assignment_state, COALESCE(m.done_summary_seq, 0),
	COALESCE(m.worktree_path, ''), COALESCE(m.worktree_kept_reason, ''),
	json_extract(report.post_receipt, '$.worktree.uncommitted'), COALESCE(m.added_by, ''),
	COALESCE(m.runtime_json, 'null'), COALESCE(m.worktree_id, ''), m.activity, m.operator_stopped,
	m.pending_questions + m.pending_approvals + m.pending_credentials,
  COALESCE(m.last_provider_error, ''), m.attention_seen, m.attention_acknowledged,
 m.last_stop_seq, COALESCE(m.latest_turn_id, ''), m.add_started_ms,
	COALESCE((SELECT MAX(MAX(COALESCE(t.started_at, ''), COALESCE(t.ended_at, '')))
		FROM turn_spans t WHERE t.swarm_id = m.swarm_id AND t.member_name = m.name), ''),
	COALESCE(m.brief_seq, 0), COALESCE(m.branch, ''), json_extract(report.post_receipt, '$.worktree.ahead'),
	COALESCE(json_extract(report.post_receipt, '$.reported_by'), ''),
	COALESCE(latest.seq, 0), COALESCE(substr(latest.text, 1, 120), ''), m.retired_at,
	COALESCE(m.workspace_mode, '') = 'own',
	CASE WHEN m.group_name <> '' AND json_valid(m.request_json)
		THEN json_extract(m.request_json, '$.runtime') END,
	COALESCE(rate.message, ''),
	m.restarts, EXISTS(SELECT 1 FROM member_restarts r
		WHERE r.swarm_id = m.swarm_id AND r.member_name = m.name AND r.state = 'running'),
	(SELECT json_group_array(h.previous_session_id ORDER BY h.id)
		FROM member_restarts h WHERE h.swarm_id = m.swarm_id AND h.member_name = m.name AND h.step >= 4),
	CASE WHEN m.state = 'live' THEN (SELECT COUNT(*) FROM messages f WHERE f.swarm_id = m.swarm_id
		AND f.seq > m.read_seq AND f.author_name <> m.name) ELSE 0 END,
	CASE WHEN m.state = 'live' THEN ` + unreadMentionsSQL + ` ELSE '[]' END,
	COALESCE((SELECT CASE WHEN o.state = 'admitted' AND COALESCE(o.queue_entry_id, '') <> ''
			AND COALESCE(o.turn_id, '') = ''
		THEN 'queued' ELSE o.state END FROM outbox o WHERE o.id = m.outstanding_wake_id), '')
	FROM members m LEFT JOIN messages report ON report.swarm_id = m.swarm_id
		AND report.seq = m.done_summary_seq
	LEFT JOIN provider_notice_events rate ON rate.swarm_id = m.swarm_id
		AND rate.event_key = 'rate-limit:' || m.name || ':' || m.latest_turn_id AND m.state = 'live'
	LEFT JOIN messages latest ON latest.swarm_id = m.swarm_id AND latest.seq = (
		SELECT f.seq FROM messages f WHERE f.swarm_id = m.swarm_id AND f.author_name = m.name
		ORDER BY f.seq DESC LIMIT 1)
	WHERE m.swarm_id = ? ORDER BY m.kind <> 'lead', m.rowid`

func loadMemberSummaries(ctx context.Context, tx *sql.Tx, r *statusResult) (err error) {
	rows, err := tx.QueryContext(ctx, memberSummariesSQL, r.SwarmID)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	r.Members, r.KeptWorktrees = make([]memberSummary, 0), make([]keptWorktree, 0)
	for rows.Next() {
		var member memberSummary
		var worktree keptWorktree
		var work assignment
		var record memberRecord
		var runtime string
		var requested []byte
		var mentions, previous string
		var ownsWorktree bool
		if err := rows.Scan(&member.Name, &member.Kind, &member.State, &member.Group, &member.SessionID,
			&work.Title, &record.assignmentState, &record.doneSummarySeq, &worktree.Path, &worktree.Reason,
			&member.Uncommitted, &member.AddedBy,
			&runtime, &worktree.worktreeID, &member.Activity, &member.OperatorStopped,
			&member.pending, &member.ProviderError,
			&member.attentionSeen, &member.attentionAcknowledged,
			&member.stopSeq, &member.turnID, &member.addStartedMS, &member.LastTurnAt,
			&member.briefSeq, &member.branch, &member.reportedAhead, &work.ReportedBy, &member.LastMessageSeq,
			&member.lastMessage,
			&member.retiredAt, &ownsWorktree, &requested, &member.RateLimit,
			&member.Restarts, &member.Restarting, &previous,
			&member.Unread, &mentions, &member.Wake); err != nil {
			return err
		}
		if err := errors.Join(json.Unmarshal([]byte(mentions), &member.UnreadMentions),
			json.Unmarshal([]byte(runtime), &member.Runtime)); err != nil {
			return err
		}
		if previous != "[]" {
			if err := json.Unmarshal([]byte(previous), &member.previousSessionIDs); err != nil {
				return err
			}
		}
		if len(requested) != 0 && member.Runtime != nil && member.State == stateLive {
			r.projectGroupTitle(member.Group, requested, member.Runtime)
		}
		record.name, record.kind, record.state = member.Name, member.Kind, member.State
		work.State = taskState(record, r.State == stateFinished)
		if work.State == taskOpen {
			// The last report does not describe the work that a later mention asked for.
			work.ReportedBy, member.Uncommitted, member.reportedAhead = "", nil, nil
		}
		if work.State == taskFinished {
			member.reportSeq = record.doneSummarySeq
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

// unreadMentionsSQL lists the oldest unread messages that address the member in row m.
const unreadMentionsSQL = `(SELECT json_group_array(seq) FROM (SELECT f.seq FROM messages f
	WHERE f.swarm_id = m.swarm_id AND f.seq > m.read_seq AND f.author_name <> m.name
		AND (f.kind <> 'brief' OR (
			NOT EXISTS (SELECT 1 FROM member_restarts r WHERE r.swarm_id = m.swarm_id
				AND r.member_name = m.name AND r.brief_seq = f.seq AND r.delivery = 'sent')
			AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.idempotency_key = 'swarm:' || m.swarm_id || ':first:' || m.name
				AND o.first_unread_seq = f.seq AND (o.state IN ('admitted','consumed') OR o.disposition <> ''))))
		AND f.mentions_json <> '[]' AND EXISTS (SELECT 1 FROM json_each(f.mentions_json) WHERE value = m.name)
	ORDER BY f.seq LIMIT 16))`

func unreadMentions(ctx context.Context, q rowQuery, a actor) ([]int, error) {
	if !a.hasRoster() {
		return nil, nil
	}
	var encoded string
	err := q.QueryRowContext(ctx, "SELECT "+unreadMentionsSQL+" FROM members m WHERE m.swarm_id = ? AND m.name = ?",
		a.swarmID, a.name).Scan(&encoded)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: list unread mentions of %s: %w", a.swarmID, a.name, err)
	}
	var mentions []int
	err = json.Unmarshal([]byte(encoded), &mentions)
	return mentions, err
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
		switch work.State {
		case taskFinished:
			r.Assignments.Finished++
		case taskClosed:
			r.Assignments.Closed++
		}
	}
}

const (
	fieldCursor           = "cursor"
	swarmCursorPrefix     = "v2."
	defaultSwarmListLimit = 50
	maxSwarmListLimit     = 100
)

type swarmListCursor struct {
	RankSet string `json:"ranks"`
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
		raw, current := strings.CutPrefix(in.Cursor, swarmCursorPrefix)
		if !current || len(in.Cursor) > 256 {
			return 0, cursor, invalid(fieldCursor, "restart the swarm list without a cursor")
		}
		var saved swarmListCursor
		decoded, err := base64.RawURLEncoding.DecodeString(raw)
		if err != nil || json.Unmarshal(decoded, &saved) != nil || saved.Created == "" || saved.RowID < 1 ||
			saved.Scope != scope || saved.RankSet == "" || (saved.State != stateOpen &&
			saved.State != statePaused && saved.State != stateFinished) {
			return 0, cursor, invalid(fieldCursor, "restart the swarm list without a cursor")
		}
		cursor = saved
	}
	return limit, cursor, nil
}

func listSwarms(ctx context.Context, db *swarmStore, input listInput, limit int, cursor swarmListCursor) (
	swarms []swarmSummary, next string, err error,
) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	ranks, err := swarmListRanks(ctx, tx, input)
	if err != nil {
		return nil, "", err
	}
	if cursor.Created != "" && ranks != cursor.RankSet {
		return nil, "", invalid(fieldCursor, "swarm states changed. Restart the list without a cursor")
	}
	rows, err := tx.QueryContext(ctx, `SELECT s.id, s.title, s.state, s.lead_session_id, s.created_at, s.rowid,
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
	last := swarmListCursor{Scope: cursor.Scope, RankSet: ranks}
	for rows.Next() {
		if len(swarms) == limit {
			wire, err := json.Marshal(last)
			return swarms, swarmCursorPrefix + base64.RawURLEncoding.EncodeToString(wire), err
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

// Finished swarms cannot change rank. Hash only the mutable ranks in the page's read snapshot.
func swarmListRanks(ctx context.Context, tx *sql.Tx, input listInput) (ranks string, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, state FROM swarms
		WHERE state IN ('open','paused') AND (? = '' OR state = ?) AND (? = '' OR id = ?) ORDER BY id`,
		input.State, input.State, input.SwarmID, input.SwarmID)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	digest := sha256.New()
	for rows.Next() {
		var id, state string
		if err := rows.Scan(&id, &state); err != nil {
			return "", err
		}
		_, _ = digest.Write([]byte(id + "\x00" + state + "\x00"))
	}
	return base64.RawURLEncoding.EncodeToString(digest.Sum(nil)[:16]), rows.Err()
}
