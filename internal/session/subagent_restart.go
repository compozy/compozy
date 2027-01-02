package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

// The pool retries unfinished admission and settlement independently of provider starts.
type childRestart struct {
	id                string
	admissionPending  bool
	failedAdmissionID string
	settling          store.StopReason
}

func (s *subagentService) scheduleChildRestart(
	ctx context.Context,
	row *store.SessionSubagent,
	snap subagentSnapshot,
) error {
	child := *row.ChildSessionID
	worktree := row.WorktreeState().ID
	if snap.Info != nil && snap.Info.WorktreeID != "" {
		worktree = snap.Info.WorktreeID
	}
	// The durable delegation identifies the parent even if the first snapshot failed.
	info := &Info{ID: child, WorktreeID: worktree,
		Lineage: &store.SessionLineage{ParentSessionID: row.ParentSessionID}}
	recovery := childRestart{
		id:               child,
		admissionPending: snap.Info == nil || snap.Delivering || snap.quotaWaitErr != nil,
	}
	job := &restartJob{info: info, run: func(ctx context.Context, attempt *restartAttempt) error {
		err := s.restartChild(ctx, &recovery, attempt)
		if err != nil && !errors.Is(err, errRestartDeferred) {
			s.recoveryResult(ctx, row.ID, "child_resume", err)
		}
		return err
	}}
	if jobs := restartFilter(ctx).delegated; jobs != nil {
		job.checkChildInput = row.PendingTask == nil && (snap.Info == nil || snap.Info.StopReason == store.StopShutdown)
		*jobs = append(*jobs, job)
		return nil
	}
	// Recovery outside daemon boot has no shared collector.
	jobs := restartJobs{job}
	if err := jobs.run(ctx); err != nil {
		return err
	}
	if len(jobs) != 0 {
		s.launch(func() { jobs.retry(s.ctx, s.recoveryRetryDelay) })
	}
	return nil
}

func (s *subagentService) restartChild(ctx context.Context, recovery *childRestart, attempt *restartAttempt) error {
	child := recovery.id
	row, err := s.store.GetSubagentByChild(ctx, child)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return nil
	}
	if err != nil {
		return errors.Join(errRestartDeferred, err)
	}
	if store.IsSubagentStatusTerminal(row.Status) {
		return s.retryRestartDelivery(ctx, &row, recovery)
	}
	snap, err := s.runtime.Snapshot(ctx, child)
	if errors.Is(err, ErrSessionNotFound) {
		return err
	}
	if err != nil || snap.quotaWaitErr != nil {
		return errors.Join(errRestartDeferred, err, snap.quotaWaitErr)
	}
	if snap.WaitingForQuota {
		return nil
	}
	if snap.Delivering {
		return errRestartDeferred
	}
	if row.PendingTask != nil || snap.Info.State != StateStopped || snap.Info.StopReason != store.StopShutdown {
		if !recovery.admissionPending || (snap.Active && row.PendingTask == nil) {
			return nil
		}
		if err := s.recoverChildAdmission(ctx, &row, recovery); err != nil {
			return errors.Join(errRestartDeferred, err)
		}
		return nil
	}
	recovery.admissionPending = false
	return s.resumeStoppedChild(ctx, &row, snap, recovery, attempt)
}

// A terminal wait result may already have reached its caller. Only the job
// that committed a failed admission owns the unconditional parent wake.
func (s *subagentService) retryRestartDelivery(
	ctx context.Context, row *store.SessionSubagent, recovery *childRestart,
) error {
	failedAdmission := recovery.failedAdmissionID == row.ID
	if !failedAdmission && recovery.settling == "" {
		return nil
	}
	if err := s.finishRestartDelivery(ctx, row, failedAdmission); err != nil {
		return errors.Join(errRestartDeferred, err)
	}
	return nil
}

// A terminal write can succeed before both routing and parking the result fail.
// Recheck ownership under the parent lock before repairing an incomplete claim.
func (s *subagentService) finishRestartDelivery(
	ctx context.Context, row *store.SessionSubagent, failedAdmission bool,
) error {
	unlock := s.lock(row.ParentSessionID)
	defer unlock()
	current, err := s.store.GetSubagent(ctx, row.WorkspaceID, row.ID)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !store.IsSubagentStatusTerminal(current.Status) || current.ChildSessionID == nil ||
		*current.ChildSessionID != *row.ChildSessionID || s.deletingDelivery(current.ID) {
		return nil
	}
	if failedAdmission && !store.IsSubagentDeliveryFinal(current.Delivery) {
		if err := s.ensureRecoveryWake(ctx, &current); err != nil {
			return err
		}
	}
	switch current.Delivery {
	case store.SubagentDeliveryNone:
		err = s.planDelivery(ctx, &current)
	case store.SubagentDeliveryClaimed:
		if current.WakeMessageID != nil {
			err = s.finishRestartWake(ctx, *current.WakeMessageID)
		}
	}
	if err != nil {
		return err
	}
	return s.settleParent(ctx, current.ParentSessionID)
}

// The queue may have accepted the wake before its input ID was saved.
// Reuse the message ID so the queue can return the same receipt.
func (s *subagentService) finishRestartWake(ctx context.Context, id string) error {
	wake, rows, err := s.store.GetWake(ctx, id)
	if err != nil {
		return err
	}
	if wake.State != store.SubagentWakeStateOpen || wake.InputEntryID != "" ||
		wake.Route == store.SubagentWakeRouteSteer {
		return nil
	}
	return s.deliver(ctx, wake, rows, true)
}

func (s *subagentService) resumeStoppedChild(
	ctx context.Context,
	row *store.SessionSubagent,
	snap subagentSnapshot,
	recovery *childRestart,
	attempt *restartAttempt,
) error {
	if recovery.settling == "" {
		result, err := s.runtime.Result(ctx, recovery.id)
		if err != nil {
			return errors.Join(errRestartDeferred, err)
		}
		if result.Completed || result.AttemptLimit {
			recovery.settling = store.StopCompleted
		} else {
			err = s.runtime.ResumeChild(ctx, row, attempt)
			if err == nil || ctx.Err() != nil || errors.Is(err, ErrDaemonShuttingDown) ||
				restartCanRetry(err, attempt.number) {
				return err
			}
			recovery.settling = store.StopShutdown
		}
	}
	info := *snap.Info
	info.StopReason = recovery.settling
	snap.Info = &info
	observed := s.observeSettledWorktree(ctx, row)
	unlock := s.lock(row.ParentSessionID)
	defer unlock()
	if err := s.finalizeAvailable(ctx, observed, snap, BadgeIdle); err != nil {
		return errors.Join(errRestartDeferred, err)
	}
	return nil
}

func (r managerSubagentRuntime) ResumeChild(
	ctx context.Context,
	row *store.SessionSubagent,
	attempt *restartAttempt,
) error {
	resumed, err := r.m.bootResumeAttempt(ctx, *row.ChildSessionID, false, attempt)
	if resumed {
		return nil
	}
	if err == nil {
		return ErrRestartContinuationSkipped
	}
	return err
}
