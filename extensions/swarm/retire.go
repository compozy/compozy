package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	retireStopped = iota + 1
	retireArchived
	retireRemoving
	retireRemoved
)

type retireInput struct {
	memberInput
	Reason string `json:"reason,omitempty"`
	// RequestID has no effect. Retirement is idempotent by member name.
	RequestID string `json:"request_id,omitempty"`
}

type retireResult struct {
	Name     string             `json:"name"`
	State    string             `json:"state"`
	Worktree retirementWorktree `json:"worktree"`
	Next     string             `json:"next,omitempty"`
	Warnings []string           `json:"warnings,omitempty"`
}

type retirementWorktree struct {
	Removed    bool   `json:"removed"`
	KeptReason string `json:"kept_reason,omitempty"`
	Path       string `json:"path,omitempty"`
}

type lifecycleMember struct {
	name, kind, state, sessionID, addedBy  string
	worktreeID, path, keptReason, landedIn string
	runtimeJSON, workspaceMode, activity   string
	step                                   int
	unsettled                              bool
}

const lifecycleSelect = `SELECT m.name, m.kind, m.state, COALESCE(m.session_id, ''), COALESCE(m.added_by, ''),
	COALESCE(m.worktree_id, ''), COALESCE(m.worktree_path, ''), COALESCE(m.worktree_kept_reason, ''),
	COALESCE(CASE WHEN m.kind = 'helper' THEN p.session_id ELSE s.lead_session_id END, ''),
	COALESCE(m.runtime_json, 'null'), COALESCE(m.workspace_mode, ''),
	COALESCE(m.activity, ''), m.retire_step
	FROM members m JOIN swarms s ON s.id = m.swarm_id
	LEFT JOIN members p ON p.swarm_id = m.swarm_id AND p.name = m.added_by AND m.kind = 'helper'`

func (m *lifecycleMember) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&m.name, &m.kind, &m.state, &m.sessionID, &m.addedBy, &m.worktreeID, &m.path, &m.keptReason,
		&m.landedIn, &m.runtimeJSON, &m.workspaceMode, &m.activity, &m.step)
}

func readLifecycleMember(ctx context.Context, db *swarmStore, id, name string) (lifecycleMember, error) {
	var m lifecycleMember
	err := m.scan(db.QueryRowContext(ctx, lifecycleSelect+" WHERE m.swarm_id = ? AND m.name = ?", id, name))
	return m, err
}

func controlTarget(ctx context.Context, db *swarmStore, a actor, name string) (lifecycleMember, error) {
	if err := requireMutableSwarm(ctx, db, a.swarmID); err != nil {
		return lifecycleMember{}, err
	}
	if name == roleLead {
		return lifecycleMember{}, forbidden("a member target (use ext__swarm__finish to close the swarm)")
	}
	m, err := readLifecycleMember(ctx, db, a.swarmID, name)
	if errors.Is(err, sql.ErrNoRows) {
		return m, invalid(fieldName, "use a member name from the swarm roster")
	}
	if err != nil {
		return m, err
	}
	if a.role == roleMember {
		var state string
		err := db.QueryRowContext(ctx, "SELECT state FROM members WHERE swarm_id = ? AND name = ?", a.swarmID, a.name).
			Scan(&state)
		if err != nil {
			return m, err
		}
		if state != stateLive || m.kind != roleHelper || m.addedBy != a.name {
			return m, forbidden("the swarm lead, operator, or the member that added this helper")
		}
	}
	return m, nil
}

func liveControlTarget(ctx context.Context, db *swarmStore, a actor, name string) (lifecycleMember, error) {
	m, err := controlTarget(ctx, db, a, name)
	if err == nil && m.state != stateLive {
		err = invalidState(m.state)
	}
	return m, err
}

func lifecycleMembers(
	ctx context.Context, db *swarmStore, id, parent, secondState, thirdState string,
) (members []lifecycleMember, err error) {
	rows, err := db.QueryContext(ctx, lifecycleSelect+` WHERE m.swarm_id = ? AND m.kind <> 'lead'
		AND m.state IN ('live', ?, ?) AND (? = '' OR (m.kind = 'helper' AND m.added_by = ?))
		ORDER BY m.kind <> 'helper', m.rowid`, id, secondState, thirdState, parent, parent)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var m lifecycleMember
		if err := m.scan(rows); err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	return members, rows.Err()
}

func retire(ctx context.Context, c call, in retireInput) (retireResult, error) {
	a, err := controlActor(ctx, c, in.controlInput, true)
	if err != nil {
		return retireResult{}, err
	}
	unlock, err := lockMemberControl(ctx, c, a)
	if err != nil {
		return retireResult{}, err
	}
	defer unlock()
	m, err := controlTarget(ctx, c.db, a, in.Name)
	if err != nil {
		return retireResult{}, err
	}
	switch m.state {
	case stateRetired:
		return m.retiredResult(), nil
	case stateLive, stateRetiring, stateAddFailed:
		if len(in.Reason) > maxMessageBytes {
			return retireResult{}, tooLarge(fieldReason, "bytes", maxMessageBytes, len(in.Reason))
		}
		if _, err := settleRestart(ctx, c, a.swarmID, m.name, true); err != nil {
			return retireResult{}, err
		}
		return retireMember(ctx, c, a.swarmID, m, in.Reason)
	default:
		return retireResult{}, invalidState(m.state)
	}
}

func (m lifecycleMember) retiredResult() retireResult {
	result := retireResult{Name: m.name, State: stateRetired, Warnings: cleanupWarnings(m.keptReason)}
	if m.workspaceMode == checkoutOwn {
		result.Worktree = retirementWorktree{Removed: m.step == retireRemoved, Path: m.path, KeptReason: m.keptReason}
		result.Next = retireNextHint(result.Worktree, m.worktreeID)
	}
	return result
}

func retireNextHint(wt retirementWorktree, worktreeID string) string {
	if wt.KeptReason == "" {
		return ""
	}
	location := "the working copy"
	if wt.Path != "" {
		location = "the working copy at " + wt.Path
	}
	removeCmd := "compozy__worktree_remove (with the worktree ID as ref) or compozy worktree remove <ref>"
	if worktreeID != "" {
		removeCmd = fmt.Sprintf(
			"compozy__worktree_remove (ref: %q) or compozy worktree remove %s",
			worktreeID, worktreeID,
		)
	}
	const noRetry = "Retrying ext__swarm__retire does not remove it."
	switch wt.KeptReason {
	case worktreeDirty:
		return fmt.Sprintf(
			"Swarm kept %s because it has uncommitted changes. "+
				"Commit and merge the needed changes, or discard them. %s Then remove it with %s.",
			location, noRetry, removeCmd,
		)
	case worktreeUnmerged:
		return fmt.Sprintf(
			"Swarm kept %s because the landing checkout history does not contain its HEAD. "+
				"Merge its branch, or check that its changes landed by cherry-pick or squash. "+
				"%s Then remove it with %s.",
			location, noRetry, removeCmd,
		)
	case worktreeUnpushed:
		return fmt.Sprintf(
			"Swarm kept %s because it has commits that no other branch keeps. "+
				"Land or preserve those commits first. %s Then remove it with %s.",
			location, noRetry, removeCmd,
		)
	case worktreeActive, worktreeBound:
		return fmt.Sprintf(
			"Swarm kept %s (%s) because another session still uses it. "+
				"Keep the working copy until that session finishes and unbinds or archives. "+
				"%s After that, remove it with %s.",
			location, wt.KeptReason, noRetry, removeCmd,
		)
	default:
		return fmt.Sprintf(
			"Swarm kept %s (%s). Keep the working copy and resolve %s first. "+
				"%s After you resolve it, remove it with %s.",
			location, wt.KeptReason, wt.KeptReason, noRetry, removeCmd,
		)
	}
}

func retireMembers(ctx context.Context, c call, id, parent string) error {
	members, err := lifecycleMembers(ctx, c.db, id, parent, stateRetiring, stateRetiring)
	if err != nil {
		return err
	}
	return retireRoster(ctx, c, id, members)
}

func retireRoster(ctx context.Context, c call, id string, members []lifecycleMember) error {
	var result error
	for _, m := range members {
		if _, err := retireMember(ctx, c, id, m, ""); err != nil {
			result = errors.Join(result, fmt.Errorf("retire %s: %w", m.name, err))
		}
	}
	return result
}

func retireMember(ctx context.Context, c call, id string, m lifecycleMember, reason string) (retireResult, error) {
	if m.kind == roleLead {
		return retireResult{}, forbidden("a member target")
	}
	if c.db.readOnly {
		return retireResult{}, invalidState("read_only")
	}
	unlock, err := c.db.retirements.lock(ctx, id+"\x00"+m.name)
	if err != nil {
		return retireResult{}, err
	}
	defer unlock()
	m, err = readLifecycleMember(ctx, c.db, id, m.name)
	if err != nil {
		return retireResult{}, err
	}
	if m.state == stateRetired {
		return m.retiredResult(), nil
	}
	if m.state != stateRetiring {
		_, err := c.db.ExecContext(ctx, `UPDATE members SET state = 'retiring', retire_reason = NULLIF(?, '')
			WHERE swarm_id = ? AND name = ?`, reason, id, m.name)
		if err != nil {
			return retireResult{}, err
		}
	}
	if err := advanceMemberRetirement(ctx, c, id, &m, retireArchived); err != nil {
		return retireResult{}, err
	}
	if m.kind == roleMember {
		if err := retireMembers(ctx, c, id, m.name); err != nil {
			return retireResult{}, err
		}
	}
	worktree, err := retireWorktree(ctx, c, id, &m)
	if err != nil {
		return retireResult{}, err
	}
	return retireResult{
			Name: m.name, State: stateRetired, Worktree: worktree,
			Next: retireNextHint(worktree, m.worktreeID), Warnings: cleanupWarnings(worktree.KeptReason),
		},
		recordRetirement(ctx, c.db, id, m, worktree)
}

func stopMemberForFinish(ctx context.Context, c call, id string, m lifecycleMember) (lifecycleMember, error) {
	unlock, err := c.db.retirements.lock(ctx, id+"\x00"+m.name)
	if err != nil {
		return m, err
	}
	defer unlock()
	m, err = readLifecycleMember(ctx, c.db, id, m.name)
	if err != nil || m.state == stateRetired {
		return m, err
	}
	err = advanceMemberRetirement(ctx, c, id, &m, retireStopped)
	return m, err
}

func advanceMemberRetirement(ctx context.Context, c call, id string, m *lifecycleMember, through int) error {
	if m.sessionID == "" {
		return nil
	}
	steps := []struct {
		completed int
		method    sdk.HostAPIMethod
	}{
		{retireStopped, sdk.HostAPIMethodSessionsStop},
		{retireArchived, sdk.HostAPIMethodSessionsArchive},
	}
	for _, step := range steps {
		if m.step >= step.completed || step.completed > through {
			continue
		}
		var err error
		if step.method == sdk.HostAPIMethodSessionsArchive {
			var warning string
			warning, err = archiveMemberSession(ctx, c, m.sessionID)
			if warning != "" {
				m.keptReason = warning
			}
		} else {
			var reply struct{}
			err = c.host.Request(ctx, step.method, target(c, m.sessionID), &reply)
		}
		switch {
		case isMissingWakeSession(err):
			m.step = retireArchived
		case err != nil:
			return err
		default:
			m.step = step.completed
		}
		if _, err := c.db.ExecContext(ctx, `UPDATE members SET retire_step = ?, worktree_kept_reason = NULLIF(?, '')
			WHERE swarm_id = ? AND name = ?`, m.step, m.keptReason, id, m.name); err != nil {
			return err
		}
	}
	return nil
}

func retireWorktree(ctx context.Context, c call, id string, m *lifecycleMember) (retirementWorktree, error) {
	if kept, err := retainAfterCleanup(ctx, c.db, id, m); err != nil || kept.KeptReason != "" {
		return kept, err
	}
	if m.workspaceMode != checkoutOwn || m.worktreeID == "" || m.path == "" {
		return retirementWorktree{}, nil
	}
	if m.keptReason == externalRetirementReason {
		return retirementWorktree{Path: m.path, KeptReason: m.keptReason}, nil
	}
	if m.landedIn == "" {
		return retirementWorktree{Path: m.path, KeptReason: worktreeSafetyFailed}, nil
	}
	var facts contracts.WorktreesGetResult
	err := c.host.Request(ctx, sdk.HostAPIMethodWorktreesGet, contracts.WorktreesGetParams{
		WorkspaceID: c.workspace, WorktreeID: m.worktreeID,
	}, &facts)
	if code, _ := hostError(err); code == codeWorktreeNotFound {
		return retirementWorktree{Removed: true}, nil
	}
	if err == nil {
		m.path = firstNonempty(facts.Path, m.path)
		_, err = c.db.ExecContext(ctx, "UPDATE members SET retire_step = ? WHERE swarm_id = ? AND name = ?",
			retireRemoving, id, m.name)
		if err != nil {
			return retirementWorktree{}, err
		}
		m.step = retireRemoving
	}
	removed, err := removeRetiredCheckout(ctx, c, m.worktreeID, m.landedIn)
	if ctx.Err() != nil {
		return retirementWorktree{}, ctx.Err()
	}
	if removed {
		return retirementWorktree{Removed: true}, nil
	}
	code, _ := hostError(err)
	return retirementWorktree{Path: m.path, KeptReason: firstNonempty(code, "worktree_removal_failed")}, nil
}

func removeRetiredCheckout(ctx context.Context, c call, worktreeID, landedIn string) (bool, error) {
	var result contracts.WorktreesRemoveResult
	err := c.host.Request(ctx, sdk.HostAPIMethodWorktreesRemove, contracts.WorktreesRemoveParams{
		WorkspaceID: c.workspace, WorktreeID: worktreeID,
		LandedIn: &contracts.WorktreeLandedIn{SessionID: landedIn},
	}, &result)
	if code, _ := hostError(err); code == codeWorktreeNotFound {
		return true, nil
	}
	return result.Removed && err == nil, err
}

func recordRetirement(
	ctx context.Context, db *swarmStore, id string, m lifecycleMember, worktree retirementWorktree,
) error {
	if worktree.Removed {
		m.worktreeID, m.step = "", retireRemoved
	}
	return db.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`UPDATE members SET state = 'retired', retire_step = ?, worktree_id = NULLIF(?, ''),
			worktree_path = NULLIF(?, ''), worktree_kept_reason = NULLIF(?, ''),
			retired_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'),
			add_step = CASE WHEN add_step < ? THEN ? ELSE add_step END WHERE swarm_id = ? AND name = ?`,
			m.step,
			m.worktreeID,
			worktree.Path,
			worktree.KeptReason,
			addStepLive,
			addStepRetired,
			id,
			m.name,
		)
		if err != nil {
			return err
		}
		var reason string
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(retire_reason, '') FROM members WHERE swarm_id = ? AND name = ?",
			id, m.name).
			Scan(&reason); err != nil {
			return err
		}
		if incompleteProcessCleanup(worktree.KeptReason) {
			if err := appendSystemMessage(
				ctx,
				tx,
				id,
				"Retired "+m.name+". "+cleanupWarnings(worktree.KeptReason)[0],
			); err != nil {
				return err
			}
		}
		if reason != "" {
			if err := appendSystemMessage(ctx, tx, id, "Retired "+m.name+": "+reason); err != nil {
				return err
			}
		}
		return cancelMemberWakes(ctx, tx, id, m.name)
	})
}

func completeFinish(ctx context.Context, db *swarmStore, id string) (finishResult, error) {
	result := finishResult{State: stateFinished, Retired: []string{}, KeptWorktrees: []keptWorktree{}}
	err := db.write(ctx, func(tx *sql.Tx) error {
		var summary string
		if err := tx.QueryRowContext(ctx, "SELECT final_summary, COALESCE(outcome, '') FROM swarms WHERE id = ?", id).
			Scan(&summary, &result.Outcome); err != nil {
			return err
		}
		if err := finishRoster(ctx, tx, id, &result); err != nil {
			return err
		}
		var body strings.Builder
		fmt.Fprintf(&body, "Swarm finished.\n\n%s", summary)
		for _, wt := range result.KeptWorktrees {
			fmt.Fprintf(&body, "\n\nKept working copy for %s at %s (%s).", wt.Name, wt.Path, wt.Reason)
		}
		if err := appendSystemMessage(ctx, tx, id, body.String()); err != nil {
			return err
		}
		if err := cancelMemberWakes(ctx, tx, id, ""); err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE members SET state = 'add_failed', last_provider_error = 'swarm_finished'
			WHERE swarm_id = ? AND state = 'adding'`,
			id,
		); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE swarms SET state = 'finished', pause_cause = NULL,
			finished_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, id)
		if err != nil {
			return err
		}
		return recordLeadFacts(ctx, tx, id)
	})
	return result, err
}

func finishRoster(ctx context.Context, tx *sql.Tx, id string, result *finishResult) (err error) {
	rows, err := tx.QueryContext(ctx, `SELECT name, state = 'retired' AND finish_member = 1,
		CASE WHEN workspace_mode = 'own' THEN COALESCE(worktree_path, '') ELSE '' END,
		COALESCE(worktree_kept_reason, '') FROM members WHERE swarm_id = ? ORDER BY rowid`, id)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var wt keptWorktree
		var retiredByFinish bool
		if err := rows.Scan(&wt.Name, &retiredByFinish, &wt.Path, &wt.Reason); err != nil {
			return err
		}
		if retiredByFinish {
			result.Retired = append(result.Retired, wt.Name)
		}
		if wt.Path != "" && wt.Reason != "" {
			result.KeptWorktrees = append(result.KeptWorktrees, wt)
		}
	}
	return rows.Err()
}
