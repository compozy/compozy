package swarm

import (
	"context"
	"database/sql"
	"errors"
)

func readStatus(ctx context.Context, db *swarmStore, id string) (r statusResult, err error) {
	r.SwarmID = id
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
		limit_live_members, limit_spend_tokens, helpers_enabled, state = 'open' AND stalled_since IS NOT NULL
		FROM swarms WHERE id = ? AND state <> 'starting'`, id).
		Scan(&r.Title, &r.State, &r.LeadSessionID, &r.Objective, &r.ObjectiveLine,
			&r.Limits.LiveMembers, &r.Limits.SpendTokens, &r.Limits.Helpers, &r.Stalled)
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
	err = tx.QueryRowContext(ctx, `SELECT
		COUNT(*) FILTER (WHERE state IN ('pending', 'held', 'sending', 'admitted')),
		COUNT(*) FILTER (WHERE state = 'held'), COUNT(*) FILTER (WHERE state = 'refused'),
		COUNT(*) FILTER (WHERE state = 'lost')
		FROM outbox WHERE swarm_id = ? AND reason <> ?`, id, firstPrompt).
		Scan(&r.Wakes.Outstanding, &r.Wakes.Held, &r.Wakes.Refused, &r.Wakes.Lost)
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
	rows, err := tx.QueryContext(ctx, `SELECT name, kind, state, group_name, COALESCE(session_id, ''),
		assignment_title, assignment_state, COALESCE(worktree_path, ''), COALESCE(worktree_kept_reason, '')
		FROM members WHERE swarm_id = ? ORDER BY kind <> 'lead', rowid`, r.SwarmID)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	r.Members, r.KeptWorktrees = make([]memberSummary, 0), make([]keptWorktree, 0)
	for rows.Next() {
		var member memberSummary
		var worktree keptWorktree
		var work assignment
		if err := rows.Scan(&member.Name, &member.Kind, &member.State, &member.Group, &member.SessionID,
			&work.Title, &work.State, &worktree.Path, &worktree.Reason); err != nil {
			return err
		}
		if member.Kind != roleLead {
			r.countMember(&member, &work)
		}
		r.Members = append(r.Members, member)
		if worktree.Path != "" && worktree.Reason != "" {
			worktree.Name = member.Name
			r.KeptWorktrees = append(r.KeptWorktrees, worktree)
		}
	}
	return rows.Err()
}

func (r *statusResult) countMember(m *memberSummary, work *assignment) {
	m.Assignment = work
	switch m.State {
	case stateLive:
		r.Counts.Live++
	case stateRetired:
		r.Counts.Retired++
	}
	if m.State != stateAdding && m.State != stateAddFailed {
		r.Assignments.Total++
		if work.State == stateFinished {
			r.Assignments.Finished++
		}
	}
}

func listSwarms(
	ctx context.Context, db *swarmStore, input listInput,
) (swarms []swarmSummary, owners map[string]int, err error) {
	rows, err := db.QueryContext(ctx, `SELECT s.id, s.title, s.state, s.lead_session_id,
		COALESCE(m.state, ''), COALESCE(m.session_id, '') FROM swarms s
		LEFT JOIN members m ON m.swarm_id = s.id AND m.kind <> 'lead' AND m.state IN ('live', 'retired')
		WHERE s.state <> 'starting' AND (? = '' OR s.state = ?) AND (? = '' OR s.id = ?)
		ORDER BY s.created_at DESC, s.rowid DESC, m.rowid`, input.State, input.State, input.SwarmID, input.SwarmID)
	if err != nil {
		return nil, nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	swarms, owners = make([]swarmSummary, 0), make(map[string]int)
	for rows.Next() {
		var s swarmSummary
		var memberState, memberSession string
		if err := rows.Scan(
			&s.SwarmID,
			&s.Title,
			&s.State,
			&s.LeadSessionID,
			&memberState,
			&memberSession,
		); err != nil {
			return nil, nil, err
		}
		if len(swarms) == 0 || swarms[len(swarms)-1].SwarmID != s.SwarmID {
			swarms = append(swarms, s)
		}
		i := len(swarms) - 1
		switch memberState {
		case stateLive:
			swarms[i].Counts.Live++
			if s.State != stateFinished && memberSession != "" {
				owners[memberSession] = i
			}
		case stateRetired:
			swarms[i].Counts.Retired++
		}
	}
	return swarms, owners, rows.Err()
}
