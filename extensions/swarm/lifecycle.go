package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	leadArchivedCause    = "lead_archived"
	leadUnavailableCause = "lead_unavailable"
	pauseOperatorStopped = "operator_stopped"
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
	Next      string `json:"next,omitempty"`
}

func pause(ctx context.Context, c call, in controlInput) (pauseResult, error) {
	a, err := controlActor(ctx, c, in, false)
	if err != nil {
		return pauseResult{}, err
	}
	release, err := c.db.controls.lock(ctx, a.swarmID)
	if err != nil {
		return pauseResult{}, err
	}
	defer release()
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
	if err := recordSwarmPause(ctx, c.db, id, cause, summary); err != nil {
		return err
	}
	return takeBackQueuedWakes(ctx, c, id)
}

func recordSwarmPause(ctx context.Context, db *swarmStore, id, cause string, summary *string) error {
	return db.write(ctx, func(tx *sql.Tx) error {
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
	case pauseOperatorStopped:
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
	release, err := c.db.controls.lock(ctx, a.swarmID)
	if err != nil {
		return pauseResult{}, err
	}
	defer release()
	unlock, err := c.db.lockLifecycle(ctx, a.swarmID)
	if err != nil {
		return pauseResult{}, err
	}
	defer unlock()
	if err := reopenSwarm(ctx, c, a.swarmID); err != nil {
		return pauseResult{}, err
	}
	var next string
	if a.role == roleLead {
		next, err = resumeLeadNotice(ctx, c.db, a.swarmID)
		if err != nil {
			return pauseResult{}, err
		}
	}
	if err := deliverHeldWakes(ctx, c, a.swarmID); err != nil {
		return pauseResult{}, err
	}
	result, err := wakeCount(ctx, c.db, a.swarmID, stateOpen)
	result.Next = next
	return result, err
}

func reopenSwarm(ctx context.Context, c call, id string) error {
	var state, leadSession string
	var summary *string
	var limit *int64
	err := c.db.QueryRowContext(ctx, `SELECT state, final_summary, limit_spend_tokens,
		lead_session_id FROM swarms WHERE id = ?`, id).
		Scan(&state, &summary, &limit, &leadSession)
	if errors.Is(err, sql.ErrNoRows) || state == stateStarting {
		return swarmNotFound()
	}
	if err != nil {
		return err
	}
	if (state != statePaused && state != stateOpen) || summary != nil {
		return invalidState(state)
	}
	var leadStopSeq int64
	if state == statePaused {
		catalog, err := annotatedSessions(ctx, c, id)
		if err != nil {
			return err
		}
		lead := catalog[leadSession]
		leadStopSeq = lead.StopSeq
		if lead.Archived {
			return invalidState(leadArchivedCause)
		}
		if !isSwarmLead(id, lead.Annotation) {
			return invalidState(leadUnavailableCause)
		}
	}
	if err := allowSpendResume(ctx, c, id, state, limit); err != nil || state == stateOpen {
		return err
	}
	if err := takeBackQueuedWakes(ctx, c, id); err != nil {
		return err
	}
	return c.db.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			"UPDATE swarms SET state = 'open', pause_cause = NULL, epoch = epoch + 1 WHERE id = ?",
			id,
		)
		if err != nil {
			return err
		}
		// Recovery can run after this commit and before the first delivery claim.
		if _, err := tx.ExecContext(ctx, `UPDATE outbox SET origin = ?
			WHERE swarm_id = ? AND state = 'held' AND reason IN ('mention', 'report')
			AND (attempt = 0 OR origin = 'extension')`, resumeWakeOrigin(c), id); err != nil {
			return fmt.Errorf("swarm %s: record sender policy on resume: %w", id, err)
		}
		// Resume acknowledges this lead stop. The host still guards a stopped or stopping session.
		if _, err := tx.ExecContext(ctx, `UPDATE members SET operator_stopped = 0, last_stop_seq = ?
			WHERE swarm_id = ? AND kind = 'lead' AND last_stop_seq <= ?`, leadStopSeq, id, leadStopSeq); err != nil {
			return fmt.Errorf("swarm %s: acknowledge lead stop %d on resume: %w", id, leadStopSeq, err)
		}
		return appendSystemMessage(ctx, tx, id, "Swarm resumed.")
	})
}

type stopResult struct {
	State    string   `json:"state"`
	Stopped  []string `json:"stopped"`
	Warnings []string `json:"warnings,omitempty"`
	ReadOnly bool     `json:"read_only,omitempty"`
}

func stop(ctx context.Context, c call, in controlInput) (stopResult, error) {
	if c.db.readOnly {
		return stopReadOnlySwarm(ctx, c, in)
	}
	a, err := controlActor(ctx, c, in, false)
	if err != nil {
		return stopResult{}, err
	}
	release, err := c.db.controls.lock(ctx, a.swarmID)
	if err != nil {
		return stopResult{}, err
	}
	defer release()
	members, err := prepareSwarmStop(ctx, c.db, a.swarmID)
	if err != nil {
		return stopResult{}, err
	}
	fenceErr := takeBackQueuedWakes(ctx, c, a.swarmID)
	stopped, err := stopWorkingMembers(ctx, c, a.swarmID, members)
	return stopped, errors.Join(fenceErr, err, recordStopCaller(ctx, c.db, a, stopped.Stopped...))
}

func prepareSwarmStop(ctx context.Context, db *swarmStore, id string) ([]lifecycleMember, error) {
	unlock, err := db.lockLifecycle(ctx, id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := recordSwarmPause(ctx, db, id, "stop", nil); err != nil {
		return nil, err
	}
	return lifecycleMembers(ctx, db, id, "", stateAdding, stateRetiring)
}

func stopWorkingMembers(ctx context.Context, c call, id string, members []lifecycleMember) (stopResult, error) {
	result := stopResult{State: statePaused, Stopped: []string{}}
	if len(members) == 0 {
		return result, nil
	}
	catalog, err := annotatedSessions(ctx, c, id)
	if err != nil {
		return result, err
	}
	return stopCatalogMembers(ctx, c, result, members, catalog)
}

func stopCatalogMembers(ctx context.Context, c call, result stopResult, members []lifecycleMember,
	catalog map[string]contracts.AnnotatedSessionSummary,
) (stopResult, error) {
	var available []lifecycleMember
	for _, m := range members {
		if m.sessionID == "" {
			continue
		}
		if _, found := catalog[m.sessionID]; !found {
			result.Warnings = append(
				result.Warnings,
				fmt.Sprintf("Could not find %s in the swarm session catalog.", m.name),
			)
			continue
		}
		available = append(available, m)
	}
	var stopErr error
	stopMember := func(ctx context.Context, m lifecycleMember) (stopMemberResult, error) {
		return stopWorkingMember(ctx, c, m, catalog[m.sessionID])
	}
	for _, outcome := range stopMemberBatch(ctx, c.db.limits(), available, stopMember) {
		stopErr = errors.Join(stopErr, outcome.err)
		if outcome.value.Stopped {
			result.Stopped = append(result.Stopped, outcome.value.Name)
		}
	}
	return result, stopErr
}

type stopOutcome[T any] struct {
	value T
	err   error
}

func stopMemberBatch[T any](
	ctx context.Context,
	options runtimeOptions,
	members []lifecycleMember,
	stop func(context.Context, lifecycleMember) (T, error),
) []stopOutcome[T] {
	results := make([]stopOutcome[T], len(members))
	var workers sync.WaitGroup
	slots := make(chan struct{}, options.stopWorkers)
	for i, member := range members {
		slots <- struct{}{}
		workers.Go(func() {
			defer func() { <-slots }()
			stopCtx, cancel := context.WithTimeout(ctx, options.stopTimeout)
			defer cancel()
			value, err := stop(stopCtx, member)
			if err != nil {
				err = fmt.Errorf("stop %s: %w", member.name, err)
			}
			results[i] = stopOutcome[T]{value: value, err: err}
		})
	}
	workers.Wait()
	return results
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
	result, err := stopWorkingMember(ctx, c, m, catalog[m.sessionID])
	if err == nil && result.Stopped {
		err = recordStopCaller(ctx, c.db, a, result.Name)
	}
	return result, err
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
	return finishSwarm(ctx, c, a.swarmID, in.Summary)
}

func finishSwarm(ctx context.Context, c call, id, summary string) (finishResult, error) {
	release, err := c.db.controls.lock(ctx, id)
	if err != nil {
		return finishResult{}, err
	}
	defer release()
	unlock, err := c.db.lockLifecycle(ctx, id)
	if err != nil {
		return finishResult{}, err
	}
	err = recordSwarmPause(ctx, c.db, id, "finish", &summary)
	unlock()
	if err != nil {
		return finishResult{}, err
	}
	fenceErr := errors.Join(takeBackQueuedWakes(ctx, c, id), cancelFinishedNotices(ctx, c, id))
	members, err := lifecycleMembers(ctx, c.db, id, "", stateRetiring, stateRetiring)
	if err != nil {
		return finishResult{}, err
	}
	var stopErr error
	ready := members[:0]
	stopMember := func(ctx context.Context, m lifecycleMember) (lifecycleMember, error) {
		return stopMemberForFinish(ctx, c, id, m)
	}
	for _, outcome := range stopMemberBatch(ctx, c.db.limits(), members, stopMember) {
		if outcome.err != nil {
			stopErr = errors.Join(stopErr, outcome.err)
			continue
		}
		ready = append(ready, outcome.value)
	}
	if err := errors.Join(fenceErr, stopErr, retireRoster(ctx, c, id, ready)); err != nil {
		return finishResult{}, err
	}
	usage, sampleErr := readSwarmUsage(ctx, c, id)
	// Keep the latest provisional amount visible. Only the bounded history
	// check can finalize it after completeFinish records the end time.
	usage.costEstimate = usage.complete && usage.costCurrency != ""
	usage.complete = false
	if err := storeUsageSample(ctx, c.db, id, usage, sampleErr, false); err != nil {
		return finishResult{}, err
	}
	return completeFinish(ctx, c.db, id)
}
