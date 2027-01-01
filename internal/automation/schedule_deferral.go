package automation

import (
	"context"
	"errors"
	"time"
)

func schedulerDueAt(state SchedulerState) *time.Time {
	if state.DeferredUntil != nil {
		return state.DeferredUntil
	}
	if state.NextRunAt == nil || state.NextRunAt.IsZero() {
		return nil
	}
	return state.NextRunAt
}

func (s *Scheduler) setScheduledDeferral(
	ctx context.Context,
	claimed scheduledJobClaimResult,
	retryAt *time.Time,
) error {
	state := claimed.state
	state.DeferredUntil = cloneTimePointer(retryAt)
	if s.store != nil {
		persistCtx, cancel := persistenceContext(ctx)
		defer cancel()
		saved, err := s.store.SetScheduledDeferral(persistCtx, claimed.claim, retryAt)
		if errors.Is(err, ErrScheduledFireAlreadyClaimed) || errors.Is(err, ErrSchedulerStateNotFound) {
			return s.refreshClaimedSchedule(persistCtx, claimed.state)
		}
		if err != nil {
			return err
		}
		state = saved
	}
	if retryAt == nil && state.NextRunAt != nil && !state.NextRunAt.After(s.now()) && s.store != nil {
		registration, ok := s.registrationSnapshot(claimed.claim.JobID)
		if ok && registration.state.ScheduleHash == state.ScheduleHash {
			reconciled, err := s.reconcileMissedSchedulerState(
				ctx, registration.definition, state, s.now(), schedulerCatchUpGrace(state),
			)
			if err != nil {
				return err
			}
			state = reconciled
		}
	}
	s.updateRegistrationState(claimed.claim.JobID, state)
	return nil
}

func (s *Scheduler) setCapacityWaiting(jobID, hash string, waiting bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	registration, exists := s.registrations[jobID]
	if !exists || registration.state.ScheduleHash != hash {
		return
	}
	registration.capacityWaiting = waiting
	s.registrations[jobID] = registration
}

// A duplicate claim must advance the in-memory cursor or enter the scheduler's error backoff.
func (s *Scheduler) refreshClaimedSchedule(ctx context.Context, previous SchedulerState) error {
	current, err := s.store.GetSchedulerState(ctx, previous.JobID)
	if err != nil {
		return err
	}
	if current.ScheduleHash != previous.ScheduleHash {
		return ErrScheduledFireAlreadyClaimed
	}
	s.updateRegistrationState(previous.JobID, current)
	if next, prior := schedulerDueAt(
		current,
	), schedulerDueAt(
		previous,
	); next != nil && prior != nil &&
		next.Equal(*prior) {
		return ErrScheduledFireAlreadyClaimed
	}
	return nil
}

// The durable cursor was removed while this loop was dispatching. Updates
// cancel the old loop under the same lock, so it cannot erase a replacement.
func (s *Scheduler) forgetMissingSchedule(ctx context.Context, jobID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if registration, ok := s.registrations[jobID]; ok && ctx.Err() == nil {
		s.unregisterLocked(jobID, &registration)
	}
}
