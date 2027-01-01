package automation

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"strings"

	"time"

	"github.com/compozy/compozy/internal/account"
)

func (s *Scheduler) buildSchedulePlan(job Job) (schedulePlan, error) {
	now := s.now()
	if job.Schedule == nil {
		return schedulePlan{}, errors.New("automation: job schedule is required")
	}

	switch job.Schedule.Mode {
	case ScheduleModeCron:
		fires, err := newCronFires(job.Schedule.Expr, resolveJobLocation(job.Schedule.Timezone, s.location), now)
		if err != nil {
			return schedulePlan{}, fmt.Errorf("automation: validate cron schedule for job %q: %w", job.ID, err)
		}
		return schedulePlan{
			register: true,
			nextRun:  fires.next(now),
		}, nil
	case ScheduleModeEvery:
		interval, err := time.ParseDuration(strings.TrimSpace(job.Schedule.Interval))
		if err != nil {
			return schedulePlan{}, fmt.Errorf("automation: parse interval schedule for job %q: %w", job.ID, err)
		}
		return schedulePlan{
			register: true,
			nextRun:  now.Add(interval),
		}, nil
	case ScheduleModeAt:
		atTime, err := time.Parse(time.RFC3339, strings.TrimSpace(job.Schedule.Time))
		if err != nil {
			return schedulePlan{}, fmt.Errorf("automation: parse one-time schedule for job %q: %w", job.ID, err)
		}
		return schedulePlan{register: atTime.After(now), nextRun: atTime}, nil
	default:
		return schedulePlan{}, fmt.Errorf("automation: unsupported schedule mode %q", job.Schedule.Mode)
	}
}

func (s *Scheduler) startJobLoopLocked(jobID string) {
	registration, exists := s.registrations[jobID]
	if !exists || s.runtime == nil {
		return
	}
	if registration.cancel != nil {
		registration.cancel()
	}

	runtime := s.runtime
	jobCtx, cancel := context.WithCancel(runtime.ctx)
	registration.cancel = cancel
	s.registrations[jobID] = registration
	runtime.workers.Go(func() {
		s.runJobLoop(jobCtx, cancel, jobID)
	})
}

func (s *Scheduler) runJobLoop(ctx context.Context, cancel context.CancelFunc, jobID string) {
	defer cancel()
	retryDelay := time.Duration(0)
	var attempt scheduleAttempt

	for {
		registration, ok := s.registrationSnapshot(jobID)
		if !ok {
			return
		}
		next := schedulerDueAt(registration.state)
		if next == nil {
			return
		}

		due := registration.dispatchDeadline(*next)
		now := s.now()
		delay := max(due.Sub(now), 0)
		capacityAvailable := s.scheduleCapacity(&registration, now)
		// A monotonic timer can stop during sleep. Recompute the wall deadline after each interval.
		timer := s.clock.NewTimer(min(delay, schedulerCatchUpJitterGrace))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-capacityAvailable:
			timer.Stop()
		case <-timer.Chan():
			if s.now().Before(due) {
				continue
			}
		}

		if err := s.executeScheduleAttempt(ctx, jobID, &attempt); err != nil {
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, ErrSchedulerStateNotFound) {
				s.forgetMissingSchedule(ctx, jobID)
				return
			}
			if errors.Is(err, account.ErrSignInRequired) && s.waitForSignIn != nil {
				if s.waitForSignIn(ctx) != nil {
					return
				}
				continue
			}
			retryDelay = min(max(2*retryDelay, time.Second), 30*time.Second)
			s.logger.Warn(
				"automation.scheduler.dispatch_failed",
				"job_id",
				jobID,
				"error",
				err,
				"retry_after",
				retryDelay,
			)
			backoff := s.clock.NewTimer(retryDelay)
			select {
			case <-ctx.Done():
				backoff.Stop()
				return
			case <-backoff.Chan():
			}
		} else {
			retryDelay = 0
		}
	}
}

func (r *scheduledRegistration) dispatchDeadline(due time.Time) time.Time {
	if r.startAt.After(due) {
		due = r.startAt
	}
	if deadline := r.definition.ExpiresAt; deadline != nil && deadline.Before(due) {
		return *deadline
	}
	return due
}

func (s *Scheduler) scheduleCapacity(registration *scheduledRegistration, now time.Time) <-chan struct{} {
	if now.Before(registration.startAt) {
		return nil
	}
	if registration.state.DeferredUntil == nil || !registration.capacityWaiting {
		return nil
	}
	if notifier, ok := s.dispatcher.(interface{ CapacityAvailable() <-chan struct{} }); ok {
		return notifier.CapacityAvailable()
	}
	return nil
}

func (s *Scheduler) registrationSnapshot(jobID string) (scheduledRegistration, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	registration, ok := s.registrations[jobID]
	return registration, ok
}

type scheduleAttempt struct {
	due     time.Time
	firstAt time.Time
}

func (s *Scheduler) executeScheduleAttempt(ctx context.Context, jobID string, attempt *scheduleAttempt) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	registration, ok := s.registrationSnapshot(jobID)
	if !ok {
		return fmt.Errorf("%w: %s", ErrScheduledJobNotFound, jobID)
	}
	due := schedulerDueAt(registration.state)
	if due == nil {
		return nil
	}

	job := registration.definition
	claimedAt := s.now()
	if isJobExpired(job, claimedAt) {
		return s.expireRegistration(ctx, job, claimedAt)
	}
	if !attempt.due.Equal(*due) {
		// Startup spacing delays dispatch without changing the eligibility time.
		*attempt = scheduleAttempt{due: *due, firstAt: cmp.Or(registration.bootAt, claimedAt)}
	}
	claimed, err := s.claimScheduledJob(ctx, &registration, claimedAt, attempt.firstAt)
	if err != nil {
		if errors.Is(err, ErrScheduledFireAlreadyClaimed) {
			return s.refreshClaimedSchedule(ctx, registration.state)
		}
		return err
	}
	*attempt = scheduleAttempt{}
	if claimed.skipped {
		s.updateRegistrationState(job.ID, claimed.state)
		s.logScheduledSkip(job, claimed.claim, claimed.skipReason)
		return nil
	}

	s.logScheduledFire(job, claimed.claim.FireID, claimed.claim.ScheduledAt)

	run, err := s.dispatcher.Dispatch(ctx, DispatchRequest{
		Kind:          DispatchKindSchedule,
		Job:           &job,
		ReservedRun:   claimed.reservedRun,
		ScheduledAt:   new(claimed.claim.ScheduledAt),
		CatchUp:       claimed.claim.CatchUp,
		CatchUpPolicy: claimed.state.CatchUpPolicy,
	})
	if shouldDeferScheduleAdmission(run, err) {
		s.setCapacityWaiting(job.ID, claimed.state.ScheduleHash, errors.Is(err, ErrConcurrencyLimitReached))
		return s.setScheduledDeferral(ctx, claimed, new(s.now().Add(time.Second)))
	}
	if fireLimitErr, ok := errors.AsType[*FireLimitError](err); ok {
		if adjustErr := s.deferAfterFireLimit(ctx, job.ID, claimed.state, fireLimitErr); adjustErr != nil {
			return errors.Join(err, adjustErr)
		}
		return nil
	}
	if claimed.state.DeferredUntil != nil {
		if clearErr := s.setScheduledDeferral(ctx, claimed, nil); clearErr != nil {
			return errors.Join(err, clearErr)
		}
	}
	if claimed.state.DeferredUntil == nil {
		s.updateRegistrationState(job.ID, claimed.state)
	}
	if err != nil && s.store != nil {
		return s.recordDispatchFailure(ctx, claimed.claim.RunID, run, err)
	}
	return err
}

// A refused retry can return the previous failed attempt. Its fire already ran.
func shouldDeferScheduleAdmission(run *Run, err error) bool {
	return (run == nil || run.Status == RunScheduled || (run.Status == RunRunning && run.SessionID == "")) &&
		(errors.Is(err, ErrConcurrencyLimitReached) || errors.Is(err, errScheduledAdmissionDeferred))
}

func (s *Scheduler) recordDispatchFailure(ctx context.Context, claimedRunID string, run *Run, err error) error {
	runID := strings.TrimSpace(claimedRunID)
	if run != nil && strings.TrimSpace(run.ID) != "" {
		runID = run.ID
	}
	persistCtx, cancelPersist := persistenceContext(ctx)
	defer cancelPersist()
	if _, recordErr := s.store.RecordRunDeliveryError(persistCtx, runID, err); recordErr != nil {
		return errors.Join(err, recordErr)
	}
	if run != nil && run.Status == RunFailed && s.afterFailedRun != nil {
		s.afterFailedRun(ctx, runID)
	}
	return err
}

func (s *Scheduler) expireRegistration(ctx context.Context, job Job, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.registrations[job.ID]
	if !ok || !current.definition.SameExpiry(job) {
		return nil
	}
	if err := expireJob(ctx, s.store, job, now); err != nil {
		return err
	}
	s.unregisterLocked(job.ID, &current)
	return nil
}
