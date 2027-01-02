package automation

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/account"
)

type scheduledJobClaimResult struct {
	claim       SchedulerClaim
	state       SchedulerState
	reservedRun *Run
	skipped     bool
	skipReason  SchedulerSkipReason
}

func (s *Scheduler) claimScheduledJob(
	ctx context.Context,
	registration *scheduledRegistration,
	claimedAt, firstAttemptAt time.Time,
) (scheduledJobClaimResult, error) {
	job := registration.definition
	state := registration.state
	scheduledAt := *schedulerDueAt(state)
	misfire := false
	var skipReason SchedulerSkipReason
	var nextRun *time.Time
	if s.localExecution != nil {
		if err := s.localExecution(); err != nil {
			if !errors.Is(err, account.ErrSignInRequired) {
				return scheduledJobClaimResult{}, err
			}
			if job.Schedule.Mode == ScheduleModeAt {
				if holdErr := s.holdOneShotForSignIn(ctx, job.ID, state); holdErr != nil {
					return scheduledJobClaimResult{}, holdErr
				}
				return scheduledJobClaimResult{}, err
			}
			skipReason = SchedulerSkipReasonSignInRequired
			// Advance from the present, even when the configured policy replays missed fires.
			nextRun = nextRunAfter(job, claimedAt, s.location)
		}
	}
	if state.DeferredUntil != nil {
		scheduledAt = *state.LastScheduledAt
	} else if skipReason == "" && job.Schedule.Mode != ScheduleModeAt &&
		firstAttemptAt.Sub(scheduledAt) > schedulerCatchUpJitterGrace &&
		(state.LastMisfireAt == nil || scheduledAt.After(*state.LastMisfireAt)) {
		// A reconciled backlog keeps its original recovery boundary while replay drains it.
		state, skipReason = reconcileMissedSchedulerCursor(job, state, firstAttemptAt, s.location)
		misfire = true
		if skipReason == "" {
			scheduledAt = *state.NextRunAt
		} else {
			nextRun = state.NextRunAt
		}
	}
	if skipReason == "" {
		nextRun = nextRunAfter(job, scheduledAt, s.location)
	}
	claim := SchedulerClaim{
		ActRevision:         actRevision(job),
		WorkspaceID:         job.WorkspaceID,
		ProfileID:           job.ProfileID,
		JobID:               job.ID,
		RunID:               scheduledRunID(job.ID, scheduledAt),
		FireID:              scheduledFireID(job.ID, scheduledAt),
		ScheduledAt:         scheduledAt,
		NextRunAt:           cloneTimePointer(nextRun),
		ClaimedAt:           claimedAt,
		ScheduleHash:        registration.state.ScheduleHash,
		CatchUpPolicy:       registration.state.CatchUpPolicy,
		MisfireGraceSeconds: registration.state.MisfireGraceSeconds,
		CatchUp:             !state.HeldForSignIn && scheduledFireIsCatchUp(scheduledAt, firstAttemptAt, state),
		Misfire:             misfire,
		SkipReason:          skipReason,
	}
	if err := s.setClaimAction(ctx, &job, &claim); err != nil {
		return scheduledJobClaimResult{}, err
	}
	if s.store != nil {
		// Claims yield to scheduler backoff; finalization retains its independent persistence budget.
		claimCtx, cancelClaim := context.WithTimeout(ctx, s.claimTimeout)
		defer cancelClaim()
		result, err := s.store.ClaimScheduledRun(claimCtx, claim)
		if err != nil {
			return scheduledJobClaimResult{}, fmt.Errorf("automation: claim scheduled job %q: %w", job.ID, err)
		}
		return scheduledJobClaimResult{
			claim:       claim,
			state:       result.State,
			reservedRun: &result.Run,
			skipped:     result.Skipped,
			skipReason:  result.SkipReason,
		}, nil
	}
	state = schedulerStateAfterInMemoryClaim(registration.state, claim, nextRun)
	// Keep one-shot registrations until dispatch has a durable disposition.
	return scheduledJobClaimResult{claim: claim, state: state, skipped: skipReason != "", skipReason: skipReason}, nil
}

func (s *Scheduler) setClaimAction(ctx context.Context, job *Job, claim *SchedulerClaim) error {
	if job.ActionID == "" || claim.SkipReason != "" {
		return nil
	}
	d, ok := s.dispatcher.(*Dispatcher)
	if !ok {
		return ErrActionNotFound
	}
	revision, err := d.actionRevision(ctx, job)
	if err != nil {
		return err
	}
	claim.ActionID, claim.ActionRevision = job.ActionID, revision
	return nil
}

// Remember a job whose admission was held so startup does not discard it as a misfire.
func (s *Scheduler) holdOneShotForSignIn(ctx context.Context, jobID string, observed SchedulerState) error {
	if s.store == nil || observed.HeldForSignIn || observed.DeferredUntil != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.registrations[jobID]
	if !ok || current.state.ScheduleHash != observed.ScheduleHash || current.state.NextRunAt == nil ||
		!current.state.NextRunAt.Equal(*observed.NextRunAt) {
		return nil
	}
	state := current.state
	state.HeldForSignIn = true
	state.UpdatedAt = s.now()
	saved, err := s.store.SaveSchedulerState(ctx, state)
	if err != nil {
		return fmt.Errorf("automation: hold scheduled job %q for sign-in: %w", jobID, err)
	}
	current.state = saved
	s.registrations[jobID] = current
	return nil
}

func schedulerStateAfterInMemoryClaim(
	current SchedulerState,
	claim SchedulerClaim,
	nextRun *time.Time,
) SchedulerState {
	state := current
	state.HeldForSignIn = false
	state.NextRunAt = cloneTimePointer(nextRun)
	if claim.SkipReason == "" {
		state.LastRunAt = new(claim.ClaimedAt)
	}
	state.LastScheduledAt = new(claim.ScheduledAt)
	state.LastFireID = claim.FireID
	state.ScheduleHash = claim.ScheduleHash
	state.CatchUpPolicy = schedulerCatchUpPolicyOrDefault(claim.CatchUpPolicy, current.CatchUpPolicy)
	state.MisfireGraceSeconds = claim.MisfireGraceSeconds
	if claim.Misfire {
		state.LastMisfireAt = new(claim.ClaimedAt)
		state.MisfireCount++
	} else if !claim.CatchUp {
		state.LastMisfireAt = nil
		state.MisfireCount = 0
	}
	state.UpdatedAt = claim.ClaimedAt
	return state
}

func (s *Scheduler) logScheduledFire(job Job, fireID string, scheduledAt time.Time) {
	s.logger.Info(
		"automation.scheduler.job_fired",
		"job_id", job.ID,
		"job_name", job.Name,
		"agent", job.AgentName,
		"schedule_mode", job.Schedule.Mode,
		"fire_id", fireID,
		"scheduled_at", scheduledAt.Format(time.RFC3339Nano),
	)
}

func (s *Scheduler) deferAfterFireLimit(
	ctx context.Context,
	jobID string,
	state SchedulerState,
	fireLimitErr *FireLimitError,
) error {
	if fireLimitErr == nil || fireLimitErr.RetryAt.IsZero() {
		return nil
	}

	state.DeferredUntil = nil
	target := fireLimitErr.RetryAt.In(s.location)
	if state.NextRunAt != nil && state.NextRunAt.After(target) {
		target = *state.NextRunAt
	}
	state.NextRunAt = new(target)
	state.UpdatedAt = s.now()

	if s.store != nil {
		persistCtx2, cancelPersist2 := persistenceContext(ctx)
		defer cancelPersist2()
		saved, err := s.store.SaveSchedulerState(persistCtx2, state)
		if err != nil {
			return fmt.Errorf("automation: defer scheduler after fire limit for job %q: %w", jobID, err)
		}
		state = saved
	}
	s.updateRegistrationState(jobID, state)
	s.logger.Info(
		"automation.scheduler.fire_limit_deferred",
		"job_id", jobID,
		"retry_at", target.Format(time.RFC3339Nano),
		"fires", fireLimitErr.Count,
		"limit", fireLimitErr.Limit,
		"window", fireLimitErr.Window.String(),
	)
	return nil
}

func (s *Scheduler) updateRegistrationState(jobID string, state SchedulerState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	registration, exists := s.registrations[jobID]
	if !exists {
		return
	}
	if registration.state.ScheduleHash != state.ScheduleHash {
		return
	}
	registration.state = state
	s.registrations[jobID] = registration
	if state.DeferredUntil == nil && (state.NextRunAt == nil || state.NextRunAt.IsZero()) {
		delete(s.registrations, jobID)
	}
}

func (s *Scheduler) defaultCatchUpPolicy(ctx context.Context, job Job) (SchedulerCatchUpPolicy, error) {
	if s.policyForJob == nil {
		return SchedulerCatchUpPolicySkipMissed, nil
	}
	policy, err := s.policyForJob(ctx, job)
	if err != nil {
		return "", fmt.Errorf("automation: resolve scheduler catch-up policy for job %q: %w", job.ID, err)
	}
	return schedulerCatchUpPolicyOrDefault(policy, SchedulerCatchUpPolicySkipMissed), nil
}

func (s *Scheduler) deleteSchedulerState(ctx context.Context, jobID string) error {
	if s.store == nil {
		return nil
	}
	return s.store.DeleteSchedulerState(ctx, jobID)
}

func (s *Scheduler) now() time.Time {
	return s.clock.Now().In(s.location)
}
