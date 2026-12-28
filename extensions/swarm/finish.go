package swarm

import (
	"context"
	"errors"
)

type finishResult struct {
	State         string         `json:"state"`
	Outcome       runOutcome     `json:"outcome,omitempty"`
	Retired       []string       `json:"retired"`
	KeptWorktrees []keptWorktree `json:"kept_worktrees"`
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
