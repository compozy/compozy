package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func loadSwarmChecks(ctx context.Context, db *swarmStore, id string) (checks []swarmCheck, err error) {
	rows, err := db.QueryContext(ctx, `SELECT id, lead_session_id, state, expected_annotation_key, created_at, epoch
		FROM swarms WHERE (? = '' OR id = ?) AND (state <> 'finished' OR EXISTS (
			SELECT 1 FROM members WHERE swarm_id = swarms.id AND worktree_kept_reason IS NOT NULL)
			OR `+swarmNeedsRepair+`) ORDER BY rowid`, id, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s swarmCheck
		var created string
		if err := rows.Scan(&s.id, &s.lead, &s.state, &s.expectedKey, &created, &s.epoch); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		s.createdAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		checks = append(checks, s)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i := range checks {
		if checks[i].state == stateFinished {
			continue
		}
		checks[i].members, err = loadMemberChecks(ctx, db, checks[i].id)
		if err != nil {
			return nil, err
		}
	}
	return checks, nil
}

func loadMemberChecks(ctx context.Context, db *swarmStore, id string) (members []memberCheck, err error) {
	rows, err := db.QueryContext(ctx, `SELECT m.name, m.kind, m.state, COALESCE(m.session_id, ''),
		COALESCE(m.added_by, ''), COALESCE(p.session_id, ''), COALESCE(m.request_id, ''),
		m.last_stop_seq, m.add_started_ms
		FROM members m LEFT JOIN members p ON p.swarm_id = m.swarm_id AND p.name = m.added_by
		WHERE m.swarm_id = ? ORDER BY m.rowid`, id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var m memberCheck
		if err := rows.Scan(&m.name, &m.kind, &m.state, &m.sessionID, &m.addedBy, &m.parentSession,
			&m.requestID, &m.stopSeq, &m.addStarted); err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	return members, rows.Err()
}

func (p *provider) recoverStart(
	ctx context.Context, c call, s swarmCheck, row contracts.AnnotatedSessionSummary, now time.Time,
) error {
	unlock, locked := p.intents.tryLock("start\x00" + c.workspace + "\x00" + s.lead)
	if !locked {
		return nil
	}
	defer unlock()
	var current, landing string
	err := c.db.QueryRowContext(ctx, "SELECT state, landing_worktree_id FROM swarms WHERE id = ?", s.id).
		Scan(&current, &landing)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && current != stateStarting) {
		return nil
	}
	if err != nil {
		return err
	}
	annotated := row.ID != "" && isSwarmLead(s.id, row.Annotation)
	if !annotated && now.Sub(s.createdAt) >= addTimeout {
		_, err := c.db.ExecContext(ctx, "DELETE FROM swarms WHERE id = ? AND state = 'starting'", s.id)
		return err
	}
	// Only a lead invocation can validate a managed landing. Resume it through start.
	if landing != "" {
		return nil
	}
	if !annotated {
		if row.Archived {
			return nil
		}
		tools, err := memberTools()
		if err != nil {
			return err
		}
		_, err = c.host.AnnotateSession(ctx, contracts.SessionsAnnotateParams{
			WorkspaceID: c.workspace, SessionID: s.lead, ExpectKey: s.expectedKey,
			RequireChildEligible: true, RequiredChildTools: tools,
			Annotation: &contracts.SessionAnnotationPayload{Namespace: Name, Key: s.id, Kind: roleLead, Name: roleLead},
		})
		if isMissingWakeSession(err) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	baseline, err := readUsageBaseline(ctx, c, s.lead)
	if err != nil {
		return err
	}
	return c.db.write(ctx, func(tx *sql.Tx) error {
		return openSwarm(ctx, tx, s.id, s.lead, baseline)
	})
}

func (p *provider) recoverAdd(
	ctx context.Context,
	c call,
	s swarmCheck,
	m memberCheck,
	row, parent contracts.AnnotatedSessionSummary,
	now time.Time,
) error {
	unlock, locked := p.intents.tryLock(addLockKey(c, m.parentSession, m.requestID))
	if !locked {
		return nil
	}
	defer unlock()
	intent, err := findAdd(ctx, c.db, actor{swarmID: s.id, name: m.addedBy}, m.requestID)
	if err != nil || intent.state != stateAdding {
		return err
	}
	if row.ID == "" || (intent.SessionID != "" && row.ID != intent.SessionID) ||
		row.ParentSessionID != m.parentSession || !recoveryCheckoutMatches(intent, row, parent) {
		if now.UnixMilli()-m.addStarted < addTimeout.Milliseconds() {
			return nil
		}
		checkout, err := removeExpiredAddCheckout(ctx, c, intent, m.parentSession)
		if err != nil {
			return err
		}
		return failRecoveredAdd(ctx, c.db, &intent, checkout)
	}
	return recoverCreatedChild(ctx, c, &intent, row)
}

func recoveryCheckoutMatches(intent addIntent, row, parent contracts.AnnotatedSessionSummary) bool {
	if intent.input.Workspace == checkoutShared && intent.worktreeID == "" {
		// The catalog attests the child's parent even if the parent has since been deleted.
		return parent.ID == "" || row.WorktreeID == parent.WorktreeID
	}
	return row.WorktreeID == intent.worktreeID
}

func recoverCreatedChild(ctx context.Context, c call, m *addIntent, row contracts.AnnotatedSessionSummary) error {
	if m.SessionID == "" {
		m.SessionID = row.ID
		if err := adoptChildCheckout(ctx, c, m, row); err != nil {
			return err
		}
		if err := recordChild(ctx, c, m); err != nil {
			return err
		}
	}
	// Only replay the durable admission receipt. An invocation-origin prompt
	// cannot be resent from background repair.
	if m.BriefSeq != 0 && !row.Archived {
		admitted, err := recoverFirstPrompt(ctx, c, m)
		if err != nil {
			return err
		}
		if admitted {
			return activateRecoveredChild(ctx, c, m)
		}
	}
	return abandonRecoveredChild(ctx, c, m)
}

func activateRecoveredChild(ctx context.Context, c call, m *addIntent) error {
	err := c.db.write(ctx, func(tx *sql.Tx) error {
		if err := checkAddFence(ctx, tx, m); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE members SET state = 'live', add_step = ?
			WHERE swarm_id = ? AND name = ?`, addStepLive, m.actor.swarmID, m.Name)
		return err
	})
	if domainError(err) == codeSwarmState {
		return abandonRecoveredChild(ctx, c, m)
	}
	return err
}

func adoptChildCheckout(ctx context.Context, c call, m *addIntent, row contracts.AnnotatedSessionSummary) error {
	if m.input.Workspace == checkoutShared && row.WorktreeID != "" {
		m.Worktree = &contracts.SessionChildWorktreeInfo{ID: row.WorktreeID, Path: row.Workspace}
		return nil
	}
	if m.worktreeID == "" {
		return nil
	}
	var checkout contracts.WorktreesGetResult
	if err := c.host.Request(ctx, sdk.HostAPIMethodWorktreesGet, contracts.WorktreesGetParams{
		WorkspaceID: c.workspace, WorktreeID: m.worktreeID,
	}, &checkout); err != nil {
		return err
	}
	m.Worktree = &contracts.SessionChildWorktreeInfo{
		ID: checkout.ID, Path: checkout.Path, Branch: checkout.Branch, BaseCommit: checkout.BaseCommit,
	}
	return nil
}

func abandonRecoveredChild(ctx context.Context, c call, m *addIntent) error {
	member, err := readLifecycleMember(ctx, c.db, m.actor.swarmID, m.Name)
	if err != nil {
		return err
	}
	if _, err := retireMember(ctx, c, m.actor.swarmID, member, ""); err != nil {
		return err
	}
	return failRecoveredAdd(ctx, c.db, m, nil)
}

func removeExpiredAddCheckout(ctx context.Context, c call, m addIntent, parent string) (*retirementWorktree, error) {
	if m.input.Workspace != checkoutOwn || m.worktreeID == "" || m.step < addStepCreating || m.SessionID != "" {
		return nil, nil
	}
	target, err := landingTarget(ctx, c, m.actor.swarmID, parent)
	if err != nil {
		return nil, err
	}
	var result contracts.WorktreesRemoveResult
	err = c.host.Request(ctx, sdk.HostAPIMethodWorktreesRemove, contracts.WorktreesRemoveParams{
		WorkspaceID: c.workspace, WorktreeID: m.worktreeID,
		LandedIn: target,
	}, &result)
	code, _ := hostError(err)
	if (err == nil && result.Removed) || code == codeWorktreeNotFound {
		return &retirementWorktree{Removed: true}, nil
	}
	if err == nil {
		return nil, errors.New("host did not confirm removal of the abandoned swarm worktree")
	}
	switch code {
	case worktreeDirty, worktreeUnpushed, worktreeUnmerged,
		worktreeSafetyFailed:
		return recoveredKeptCheckout(ctx, c, m.worktreeID, code)
	default:
		return nil, err
	}
}

func recoveredKeptCheckout(ctx context.Context, c call, id, reason string) (*retirementWorktree, error) {
	var facts contracts.WorktreesGetResult
	err := c.host.Request(ctx, sdk.HostAPIMethodWorktreesGet, contracts.WorktreesGetParams{
		WorkspaceID: c.workspace, WorktreeID: id,
	}, &facts)
	if code, _ := hostError(err); code == codeWorktreeNotFound {
		return &retirementWorktree{Removed: true}, nil
	}
	return &retirementWorktree{Path: facts.Path, KeptReason: reason}, err
}

func failRecoveredAdd(ctx context.Context, db *swarmStore, m *addIntent, checkout *retirementWorktree) error {
	return db.write(ctx, func(tx *sql.Tx) error {
		id := m.actor.swarmID
		if err := cancelMemberWakes(ctx, tx, id, m.Name); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE members SET state = 'add_failed', last_provider_error = 'add_interrupted'
			WHERE swarm_id = ? AND name = ?`, id, m.Name)
		if err != nil {
			return err
		}
		if checkout != nil {
			if checkout.Removed {
				m.worktreeID = ""
			}
			_, err := tx.ExecContext(ctx, `UPDATE members SET worktree_id = NULLIF(?, ''),
				worktree_path = NULLIF(?, ''), worktree_kept_reason = NULLIF(?, '')
				WHERE swarm_id = ? AND name = ?`, m.worktreeID, checkout.Path, checkout.KeptReason, id, m.Name)
			if err != nil {
				return err
			}
		}
		return reportProviderError(ctx, tx, id, fmt.Sprintf("Could not finish adding %s after recovery.", m.Name))
	})
}
