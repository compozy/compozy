package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

// The pool retries unfinished admission and settlement independently of provider starts.
type childRestart struct {
	id               string
	admissionPending bool
	settling         store.StopReason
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
		return nil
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
		if err := s.recoverChildAdmission(ctx, &row); err != nil {
			return errors.Join(errRestartDeferred, err)
		}
		return nil
	}
	recovery.admissionPending = false
	return s.resumeStoppedChild(ctx, &row, snap, recovery, attempt)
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
