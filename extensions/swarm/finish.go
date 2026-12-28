package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/sdk/go/contracts"
)

type finishResult struct {
	State         string         `json:"state"`
	Outcome       runOutcome     `json:"outcome,omitempty"`
	Retired       []string       `json:"retired"`
	KeptWorktrees []keptWorktree `json:"kept_worktrees"`
}

// An interrupted start has no roster yet. Only its original lead can cancel the reservation.
func (p *provider) finishOrCancelStart(ctx context.Context, c call, in finishInput) (finishResult, error) {
	if c.db.readOnly || in.Outcome != outcomeCancelled || c.caller.Kind != callerSession || c.caller.SessionID == "" {
		return finish(ctx, c, in)
	}
	if err := in.validate(false); err != nil {
		return finishResult{}, err
	}
	lead := c.caller.SessionID
	unlock, err := p.intents.lock(ctx, "start\x00"+c.workspace+"\x00"+lead)
	if err != nil {
		return finishResult{}, err
	}
	defer unlock()
	var id string
	var previous contracts.SessionAnnotationPayload
	err = c.db.QueryRowContext(ctx, `SELECT s.id, COALESCE(s.expected_annotation_key, ''),
		COALESCE(f.outcome, ''), COALESCE(f.open_left, 0) FROM swarms s
		LEFT JOIN lead_facts f ON f.swarm_id = s.expected_annotation_key AND f.lead_session_id = s.lead_session_id
		WHERE s.lead_session_id = ? AND s.state = 'starting' AND s.landing_worktree_id <> ''`, lead).
		Scan(&id, &previous.Key, &previous.Outcome, &previous.Left)
	if errors.Is(err, sql.ErrNoRows) {
		return finish(ctx, c, in)
	}
	if err != nil {
		return finishResult{}, fmt.Errorf("read pending start for %s: %w", lead, err)
	}
	if in.SwarmID != "" && in.SwarmID != id {
		return finishResult{}, invalid("swarm_id", "select your pending swarm "+id)
	}
	change := contracts.SessionsAnnotateParams{InvocationID: c.invocation, ExpectKey: &id, Clear: previous.Key == ""}
	if previous.Key != "" {
		previous.Namespace, previous.Kind, previous.Name = Name, roleLead, roleLead
		change.Annotation = &previous
	}
	// A conflict means the reservation never acquired the annotation or a prior attempt released it.
	if _, err := c.host.AnnotateSession(ctx, change); err != nil {
		if code, _ := hostError(err); code != "annotation_conflict" {
			return finishResult{}, fmt.Errorf("release pending swarm %s: %w", id, err)
		}
	}
	if _, err := c.db.ExecContext(ctx, "DELETE FROM swarms WHERE id = ? AND state = 'starting'", id); err != nil {
		return finishResult{}, fmt.Errorf("cancel pending swarm %s: %w", id, err)
	}
	return finishResult{
		State: stateFinished, Outcome: outcomeCancelled, Retired: []string{}, KeptWorktrees: []keptWorktree{},
	}, nil
}

func finish(ctx context.Context, c call, in finishInput) (finishResult, error) {
	a, err := controlActor(ctx, c, in.controlInput, false)
	if err != nil {
		return finishResult{}, err
	}
	if err := in.validate(a.role == roleOperator); err != nil {
		return finishResult{}, err
	}
	return finishSwarm(ctx, c, a.swarmID, in)
}

func finishSwarm(ctx context.Context, c call, id string, in finishInput) (finishResult, error) {
	release, err := c.db.controls.lock(ctx, id)
	if err != nil {
		return finishResult{}, err
	}
	defer release()
	unlock, err := c.db.lockLifecycle(ctx, id)
	if err != nil {
		return finishResult{}, err
	}
	if err := recordSwarmPause(ctx, c.db, id, "finish", &in); err != nil {
		unlock()
		return finishResult{}, err
	}
	settleErr := settleSwarmRestarts(ctx, c, id, true)
	unlock()
	fenceErr := withdrawBeforeStop(ctx, c, id, true)
	members, err := lifecycleMembers(ctx, c.db, id, "", stateRetiring, stateRetiring)
	if err == nil && settleErr != nil {
		members, err = includeRestartSessions(ctx, c.db, id, members)
	}
	if err != nil {
		return finishResult{}, errors.Join(settleErr, fenceErr, err)
	}
	var stopErr error
	ready := members[:0]
	stopMember := func(ctx context.Context, m lifecycleMember) (lifecycleMember, error) {
		if m.unsettled {
			// A checkpoint for the old session would skip the replacement on the next pass.
			_, err := requestMemberStop(ctx, c, m, stopMemberResult{Name: m.name})
			return m, err
		}
		return stopMemberForFinish(ctx, c, id, m)
	}
	for _, outcome := range stopMemberBatch(ctx, c.db.limits(), members, stopMember) {
		if outcome.err != nil {
			stopErr = errors.Join(stopErr, outcome.err)
			continue
		}
		ready = append(ready, outcome.value)
	}
	if settleErr != nil {
		return finishResult{}, errors.Join(settleErr, fenceErr, stopErr)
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
