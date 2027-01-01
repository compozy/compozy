package automation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/account"
)

func (s *Scheduler) reconcileSchedulerState(
	ctx context.Context,
	job Job,
	plan schedulePlan,
) (SchedulerState, error) {
	now := s.now()
	if isJobExpired(job, now) {
		return SchedulerState{JobID: job.ID}, expireJob(ctx, s.store, job, now)
	}
	defaultPolicy, err := s.defaultCatchUpPolicy(ctx, job)
	if err != nil {
		return SchedulerState{}, err
	}
	state := s.initialSchedulerState(job, plan, now, defaultPolicy)
	signedOut := s.localExecution != nil && errors.Is(s.localExecution(), account.ErrSignInRequired)
	if s.store == nil {
		return s.reconcileInMemoryCursor(state, plan, signedOut, now), nil
	}

	existing, loadErr := s.store.GetSchedulerState(ctx, job.ID)
	if loadErr != nil && !errors.Is(loadErr, ErrSchedulerStateNotFound) {
		return SchedulerState{}, fmt.Errorf(
			"automation: load scheduler state for job %q: %w",
			job.ID,
			loadErr,
		)
	}
	if loadErr == nil {
		state = s.mergeSchedulerState(existing, job, plan, now, defaultPolicy)
		state, err = s.saveRefreshedPolicy(ctx, existing, state)
		if err != nil {
			return SchedulerState{}, err
		}
	}

	if state.DeferredUntil != nil {
		return state, nil
	}
	if !plan.register {
		held := heldOneTimeFire(state, signedOut)
		if held || loadErr != nil || !keepsOneTimeFire(existing, state) {
			return s.store.SaveSchedulerState(ctx, unregisteredSchedulerState(state, held, now))
		}
	}
	if state.NextRunAt == nil || state.NextRunAt.IsZero() {
		state.NextRunAt = new(plan.nextRun)
		state.UpdatedAt = now
		return s.store.SaveSchedulerState(ctx, state)
	}
	if !signedOut && !state.NextRunAt.After(now) {
		return s.reconcileDueCursor(ctx, job, state, now)
	}
	return s.store.SaveSchedulerState(ctx, state)
}

func (s *Scheduler) reconcileInMemoryCursor(
	state SchedulerState,
	plan schedulePlan,
	signedOut bool,
	now time.Time,
) SchedulerState {
	current := s.registrations[state.JobID]
	if !current.bootAt.IsZero() && current.state.ScheduleHash == state.ScheduleHash {
		current.state.CatchUpPolicy = state.CatchUpPolicy
		current.state.MisfireGraceSeconds = state.MisfireGraceSeconds
		return current.state
	}
	state.HeldForSignIn = !plan.register && signedOut
	return schedulerStateWithoutStore(state, plan.register || state.HeldForSignIn, now)
}

func (s *Scheduler) reconcileDueCursor(
	ctx context.Context,
	job Job,
	state SchedulerState,
	now time.Time,
) (SchedulerState, error) {
	current := s.registrations[job.ID]
	if s.reloadFires != nil {
		current = s.reloadFires[job.ID]
	}
	if current.sameStartupFire(state) {
		return state, nil
	}
	return s.reconcileMissedSchedulerState(
		ctx,
		job,
		state,
		now,
		schedulerMisfireGrace(state, !s.started && s.reloadFires == nil),
	)
}

// saveRefreshedPolicy saves a changed schedule or policy, because a deferred job has no later save.
func (s *Scheduler) saveRefreshedPolicy(
	ctx context.Context,
	existing SchedulerState,
	state SchedulerState,
) (SchedulerState, error) {
	if state.ScheduleHash == existing.ScheduleHash && state.CatchUpPolicy == existing.CatchUpPolicy {
		return state, nil
	}
	return s.store.SaveSchedulerState(ctx, state)
}

func heldOneTimeFire(state SchedulerState, signedOut bool) bool {
	return cloneTimePointer(state.NextRunAt) != nil && (state.HeldForSignIn || signedOut)
}

// keepsOneTimeFire reports whether the past time of a one-time job is a fire that the scheduler
// accepted earlier. A completed fire has no saved cursor.
func keepsOneTimeFire(saved SchedulerState, current SchedulerState) bool {
	savedAt, currentAt := cloneTimePointer(saved.NextRunAt), cloneTimePointer(current.NextRunAt)
	return savedAt != nil && currentAt != nil && savedAt.Equal(*currentAt)
}

func unregisteredSchedulerState(state SchedulerState, held bool, now time.Time) SchedulerState {
	if held {
		state.HeldForSignIn = true
		return state
	}
	if cloneTimePointer(state.NextRunAt) == nil {
		// The only fire of this job already ran or was recorded as missed.
		return state
	}
	state.NextRunAt = nil
	state.LastMisfireAt = new(now)
	state.MisfireCount++
	state.UpdatedAt = now
	return state
}

func (s *Scheduler) initialSchedulerState(
	job Job,
	plan schedulePlan,
	now time.Time,
	defaultPolicy SchedulerCatchUpPolicy,
) SchedulerState {
	return SchedulerState{
		JobID:               job.ID,
		NextRunAt:           new(plan.nextRun),
		ScheduleHash:        s.scheduleHash(job.Schedule),
		CatchUpPolicy:       scheduleCatchUpPolicy(job.Schedule, defaultPolicy),
		MisfireGraceSeconds: scheduleMisfireGraceSeconds(job.Schedule),
		UpdatedAt:           now,
	}
}

func schedulerStateWithoutStore(state SchedulerState, register bool, now time.Time) SchedulerState {
	if register {
		return state
	}
	state.NextRunAt = nil
	state.LastMisfireAt = new(now)
	state.MisfireCount = 1
	return state
}

func (s *Scheduler) mergeSchedulerState(
	state SchedulerState,
	job Job,
	plan schedulePlan,
	now time.Time,
	defaultPolicy SchedulerCatchUpPolicy,
) SchedulerState {
	desiredScheduleHash := s.scheduleHash(job.Schedule)
	currentHash := strings.TrimSpace(state.ScheduleHash)
	definitionHash := scheduleHash(job.Schedule)
	// Legacy hashes lack a zone. Adopt the current zone without losing a queued fire or catch-up.
	legacy := currentHash == definitionHash
	scheduleChanged := !legacy && currentHash != desiredScheduleHash
	zoneChanged := scheduleChanged && strings.HasPrefix(currentHash, definitionHash+":")
	policyFallback := schedulerCatchUpPolicyOrDefault(state.CatchUpPolicy, defaultPolicy)
	if job.IsLoopTarget() {
		policyFallback = defaultPolicy
	}
	if scheduleChanged && !zoneChanged {
		policyFallback = defaultPolicy
		state.MisfireGraceSeconds = scheduleMisfireGraceSeconds(job.Schedule)
	}
	state.CatchUpPolicy = scheduleCatchUpPolicy(job.Schedule, policyFallback)
	if job.Schedule.CatchUpPolicy != "" || job.Schedule.MisfireGraceSeconds > 0 {
		state.MisfireGraceSeconds = scheduleMisfireGraceSeconds(job.Schedule)
	}
	state.UpdatedAt = now
	if scheduleChanged {
		state.NextRunAt = new(plan.nextRun)
		if !zoneChanged {
			state.HeldForSignIn = false
			state.DeferredUntil = nil
			state.ConsecutiveResumeFailures = 0
		}
	}
	state.ScheduleHash = desiredScheduleHash
	return state
}

func (s *Scheduler) reconcileMissedSchedulerState(
	ctx context.Context,
	job Job,
	state SchedulerState,
	now time.Time,
	grace time.Duration,
) (SchedulerState, error) {
	missedAt := *state.NextRunAt
	state, skipReason := reconcileMissedSchedulerCursor(job, state, now, s.location, grace)
	if skipReason == "" {
		return s.store.SaveSchedulerState(ctx, state)
	}

	persistCtx1, cancelPersist1 := persistenceContext(ctx)
	defer cancelPersist1()
	result, err := s.store.ClaimScheduledRun(persistCtx1, SchedulerClaim{
		ProfileID:           job.ProfileID,
		JobID:               job.ID,
		RunID:               scheduledRunID(job.ID, missedAt),
		FireID:              scheduledFireID(job.ID, missedAt),
		ScheduledAt:         missedAt,
		NextRunAt:           cloneTimePointer(state.NextRunAt),
		ClaimedAt:           now,
		ScheduleHash:        state.ScheduleHash,
		CatchUpPolicy:       state.CatchUpPolicy,
		MisfireGraceSeconds: state.MisfireGraceSeconds,
		Misfire:             true,
		SkipReason:          skipReason,
	})
	if errors.Is(err, ErrScheduledFireAlreadyClaimed) {
		return s.store.GetSchedulerState(ctx, job.ID)
	}
	if err != nil {
		return SchedulerState{}, fmt.Errorf(
			"automation: record skipped fire for job %q: %w",
			job.ID,
			err,
		)
	}
	return result.State, nil
}
