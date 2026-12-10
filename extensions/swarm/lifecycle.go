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
	leadArchivedCause    = "lead_archived"
	leadUnavailableCause = "lead_unavailable"
)

type controlInput struct {
	SwarmID string `json:"swarm_id,omitempty"`
}

type memberInput struct {
	controlInput
	Name string `json:"name"`
}

func controlActor(ctx context.Context, c call, in controlInput, allowMember bool) (actor, error) {
	a, err := c.actor(ctx)
	if err != nil {
		return a, err
	}
	if a.role != roleLead && a.role != roleOperator && (!allowMember || a.role != roleMember) {
		return a, forbidden("the swarm lead or operator")
	}
	a.swarmID, err = resolveSwarm(a, in.SwarmID)
	return a, err
}

func requireMutableSwarm(ctx context.Context, q rowQuery, id string) error {
	state, err := messageSwarmState(ctx, q, id)
	if err == nil && state == stateFinished {
		err = invalidState(state)
	}
	return err
}

type pauseResult struct {
	State     string `json:"state"`
	HeldWakes int    `json:"held_wakes"`
}

func pause(ctx context.Context, c call, in controlInput) (pauseResult, error) {
	a, err := controlActor(ctx, c, in, false)
	if err != nil {
		return pauseResult{}, err
	}
	unlock, err := c.db.lockLifecycle(ctx, a.swarmID)
	if err != nil {
		return pauseResult{}, err
	}
	defer unlock()
	if err := pauseSwarm(ctx, c, a.swarmID, "manual", nil); err != nil {
		return pauseResult{}, err
	}
	return wakeCount(ctx, c.db, a.swarmID, statePaused)
}

// pauseSwarm runs under the lifecycle gate shared with wake delivery.
func pauseSwarm(ctx context.Context, c call, id, cause string, summary *string) error {
	err := c.db.write(ctx, func(tx *sql.Tx) error {
		if err := requireMutableSwarm(ctx, tx, id); err != nil {
			return err
		}
		update, err := tx.ExecContext(ctx, `UPDATE swarms SET state = 'paused', epoch = epoch + 1, pause_cause = ?,
			quiet_since_ms = NULL, last_stall_notice_at = NULL, stalled_since = NULL,
			final_summary = COALESCE(final_summary, ?) WHERE id = ? AND
			(state = 'open' OR (? = 'stop' AND final_summary IS NULL) OR (? IS NOT NULL AND final_summary IS NULL)
				OR (? = 'lead_archived' AND COALESCE(pause_cause, '') <> 'lead_archived' AND final_summary IS NULL))`,
			cause, summary, id, cause, summary, cause)
		if err != nil {
			return err
		}
		if err := recordPause(ctx, tx, id, cause, update); err != nil {
			return err
		}
		if summary != nil {
			_, err := tx.ExecContext(ctx, `UPDATE members SET finish_member = 1, state = 'retiring'
				WHERE swarm_id = ? AND kind <> 'lead' AND
					(state IN ('live', 'retiring') OR (state = 'adding' AND session_id IS NOT NULL))`, id)
			if err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE outbox SET state = 'held' WHERE swarm_id = ? AND state = 'pending'
			AND reason IN ('mention', 'report')`, id)
		return err
	})
	if err != nil {
		return err
	}
	return takeBackQueuedWakes(ctx, c, id)
}

func recordPause(ctx context.Context, tx *sql.Tx, id, cause string, update sql.Result) error {
	changed, err := update.RowsAffected()
	if err != nil || changed == 0 {
		return err
	}
	var message string
	switch cause {
	case spendLimitCause:
		message = spendLimitMessage
	case "manual":
		message = "Swarm paused."
	case "operator_stopped":
		message = "Swarm paused because the lead session stopped."
	case leadUnavailableCause:
		message = "Swarm paused because the lead session is unavailable in this workspace."
	case leadArchivedCause:
		message = "Swarm paused because the lead session was archived. Unarchive it before resuming."
	case "stop":
		message = "Swarm paused and is stopping its running member turns."
	default:
		return nil
	}
	return appendSystemMessage(ctx, tx, id, message)
}

func wakeCount(ctx context.Context, db *swarmStore, id, state string) (pauseResult, error) {
	result := pauseResult{State: state}
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM outbox WHERE swarm_id = ? AND state = 'held'", id).
		Scan(&result.HeldWakes)
	return result, err
}

func resume(ctx context.Context, c call, in controlInput) (pauseResult, error) {
	a, err := controlActor(ctx, c, in, false)
	if err != nil {
		return pauseResult{}, err
	}
	unlock, err := c.db.lockLifecycle(ctx, a.swarmID)
	if err != nil {
		return pauseResult{}, err
	}
	defer unlock()
	if err := reopenSwarm(ctx, c, a.swarmID); err != nil {
		return pauseResult{}, err
	}
	if err := deliverHeldWakes(ctx, c, a.swarmID); err != nil {
		return pauseResult{}, err
	}
	return wakeCount(ctx, c.db, a.swarmID, stateOpen)
}

func reopenSwarm(ctx context.Context, c call, id string) error {
	var state, cause, leadSession string
	var summary *string
	var limit *int64
	err := c.db.QueryRowContext(ctx, `SELECT state, final_summary, limit_spend_tokens,
		COALESCE(pause_cause, ''), lead_session_id FROM swarms WHERE id = ?`, id).
		Scan(&state, &summary, &limit, &cause, &leadSession)
	if errors.Is(err, sql.ErrNoRows) || state == stateStarting {
		return swarmNotFound()
	}
	if err != nil {
		return err
	}
	if (state != statePaused && state != stateOpen) || summary != nil {
		return invalidState(state)
	}
	if cause == leadArchivedCause || cause == leadUnavailableCause {
		catalog, err := annotatedSessions(ctx, c, id)
		if err != nil {
			return err
		}
		lead := catalog[leadSession]
		if lead.Archived || !isSwarmLead(id, lead.Annotation) {
			return invalidState(cause)
		}
	}
	if err := allowSpendResume(ctx, c, id, state, limit); err != nil || state == stateOpen {
		return err
	}
	if err := takeBackQueuedWakes(ctx, c, id); err != nil {
		return err
	}
	return c.db.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE swarms SET state = 'open', pause_cause = NULL WHERE id = ?", id)
		if err != nil {
			return err
		}
		return appendSystemMessage(ctx, tx, id, "Swarm resumed.")
	})
}

type stopResult struct {
	State    string   `json:"state"`
	Stopped  []string `json:"stopped"`
	Warnings []string `json:"warnings,omitempty"`
}

func stop(ctx context.Context, c call, in controlInput) (stopResult, error) {
	a, err := controlActor(ctx, c, in, false)
	if err != nil {
		return stopResult{}, err
	}
	unlock, err := c.db.lockLifecycle(ctx, a.swarmID)
	if err != nil {
		return stopResult{}, err
	}
	defer unlock()
	if err := pauseSwarm(ctx, c, a.swarmID, "stop", nil); err != nil {
		return stopResult{}, err
	}
	members, err := lifecycleMembers(ctx, c.db, a.swarmID, "", stateAdding)
	if err != nil || len(members) == 0 {
		return stopResult{State: statePaused, Stopped: []string{}}, err
	}
	return stopWorkingMembers(ctx, c, a.swarmID, members)
}

func stopWorkingMembers(ctx context.Context, c call, id string, members []lifecycleMember) (stopResult, error) {
	result := stopResult{State: statePaused, Stopped: []string{}}
	catalog, err := annotatedSessions(ctx, c, id)
	if err != nil {
		return result, err
	}
	var stopErr error
	for _, m := range members {
		if m.sessionID == "" {
			continue
		}
		row, found := catalog[m.sessionID]
		if !found {
			result.Warnings = append(result.Warnings, fmt.Sprintf("Could not find %s in the swarm session catalog.", m.name))
			continue
		}
		stopped, err := stopWorkingMember(ctx, c, m, row)
		stopErr = errors.Join(stopErr, err)
		if stopped.Stopped {
			result.Stopped = append(result.Stopped, m.name)
		}
	}
	return result, stopErr
}

type stopMemberResult struct {
	Name     string `json:"name"`
	Stopped  bool   `json:"stopped"`
	Activity string `json:"activity"`
}

func stopMember(ctx context.Context, c call, in memberInput) (stopMemberResult, error) {
	a, err := controlActor(ctx, c, in.controlInput, true)
	if err != nil {
		return stopMemberResult{}, err
	}
	unlock, err := c.db.lockLifecycle(ctx, a.swarmID)
	if err != nil {
		return stopMemberResult{}, err
	}
	defer unlock()
	m, err := liveControlTarget(ctx, c.db, a, in.Name)
	if err != nil {
		return stopMemberResult{}, err
	}
	catalog, err := annotatedSessions(ctx, c, a.swarmID)
	if err != nil {
		return stopMemberResult{}, err
	}
	return stopWorkingMember(ctx, c, m, catalog[m.sessionID])
}

func stopWorkingMember(
	ctx context.Context, c call, m lifecycleMember, row contracts.AnnotatedSessionSummary,
) (stopMemberResult, error) {
	r := stopMemberResult{Name: m.name, Activity: firstNonempty(activity(row), activityStopped)}
	if row.Archived || (row.Activity != activityWorking && (row.Turn == nil || row.Turn.State != turnStateRunning)) {
		return r, nil
	}
	var reply struct{}
	err := c.host.Request(ctx, sdk.HostAPIMethodSessionsStop, target(c, m.sessionID), &reply)
	if isMissingWakeSession(err) {
		r.Activity = activityStopped
		return r, nil
	}
	if err == nil {
		r.Stopped, r.Activity = true, activityStopped
	}
	return r, err
}

type finishInput struct {
	controlInput
	Summary string `json:"summary"`
}

type finishResult struct {
	State         string         `json:"state"`
	Retired       []string       `json:"retired"`
	KeptWorktrees []keptWorktree `json:"kept_worktrees"`
}

func finish(ctx context.Context, c call, in finishInput) (finishResult, error) {
	a, err := controlActor(ctx, c, in.controlInput, false)
	if err != nil {
		return finishResult{}, err
	}
	if strings.TrimSpace(in.Summary) == "" {
		return finishResult{}, invalid(fieldSummary, "provide a summary")
	}
	if len(in.Summary) > maxMessageBytes {
		return finishResult{}, tooLarge(fieldSummary, "bytes", maxMessageBytes, len(in.Summary))
	}
	unlock, err := c.db.lockLifecycle(ctx, a.swarmID)
	if err != nil {
		return finishResult{}, err
	}
	defer unlock()
	return finishSwarm(ctx, c, a.swarmID, in.Summary)
}

func finishSwarm(ctx context.Context, c call, id, summary string) (finishResult, error) {
	if err := pauseSwarm(ctx, c, id, "finish", &summary); err != nil {
		return finishResult{}, err
	}
	members, err := lifecycleMembers(ctx, c.db, id, "", stateRetiring)
	if err != nil {
		return finishResult{}, err
	}
	var stopErr error
	ready := members[:0]
	for _, m := range members {
		if err := advanceMemberRetirement(ctx, c, id, &m, retireStopped); err != nil {
			stopErr = errors.Join(stopErr, fmt.Errorf("stop %s: %w", m.name, err))
			continue
		}
		ready = append(ready, m)
	}
	if err := errors.Join(stopErr, retireRoster(ctx, c, id, ready)); err != nil {
		return finishResult{}, err
	}
	return completeFinish(ctx, c.db, id)
}
