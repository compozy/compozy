package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

var errRestartChildDeferred = errors.New("session: child restart deferred")

func (s *subagentService) scheduleChildRestart(ctx context.Context, row *store.SessionSubagent, info *Info) error {
	child := *row.ChildSessionID
	worktree := row.WorktreeState().ID
	if info != nil && info.WorktreeID != "" {
		worktree = info.WorktreeID
	}
	// The durable delegation identifies the parent even if the first snapshot failed.
	info = &Info{ID: child, WorktreeID: worktree,
		Lineage: &store.SessionLineage{ParentSessionID: row.ParentSessionID}}
	job := &restartJob{info: info, run: func(ctx context.Context, attempt int) error {
		err := s.restartChild(ctx, child, attempt)
		if err != nil && !errors.Is(err, errRestartChildDeferred) {
			s.recoveryResult(ctx, row.ID, "child_resume", err)
		}
		return err
	}}
	if jobs := restartFilter(ctx).delegated; jobs != nil {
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

func (s *subagentService) restartChild(ctx context.Context, child string, attempt int) error {
	row, err := s.store.GetSubagentByChild(ctx, child)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return nil
	}
	if err != nil {
		return errors.Join(errRestartChildDeferred, err)
	}
	if store.IsSubagentStatusTerminal(row.Status) {
		return nil
	}
	snap, err := s.runtime.Snapshot(ctx, child)
	if errors.Is(err, ErrSessionNotFound) {
		return err
	}
	if err != nil || snap.quotaWaitErr != nil {
		return errors.Join(errRestartChildDeferred, err, snap.quotaWaitErr)
	}
	if snap.WaitingForQuota {
		return nil
	}
	if snap.Delivering {
		return errRestartChildDeferred
	}
	if row.PendingTask != nil || snap.Info.State != StateStopped || snap.Info.StopReason != store.StopShutdown {
		// The first snapshot can become readable only after the job entered the pool.
		if attempt == 1 {
			return s.recoverChildAdmission(ctx, &row)
		}
		return nil
	}
	return s.resumeStoppedChild(ctx, &row, snap, attempt)
}

func (s *subagentService) resumeStoppedChild(
	ctx context.Context, row *store.SessionSubagent, snap subagentSnapshot, attempt int,
) error {
	if attempt == 1 {
		result, err := s.runtime.Result(ctx, *row.ChildSessionID)
		if err != nil {
			return errors.Join(errRestartChildDeferred, err)
		}
		if result.Completed || result.AttemptLimit {
			info := *snap.Info
			info.StopReason = store.StopCompleted
			snap.Info = &info
		}
	}
	if snap.Info.StopReason == store.StopShutdown {
		err := s.runtime.ResumeChild(ctx, row, attempt)
		if err == nil || ctx.Err() != nil || errors.Is(err, ErrDaemonShuttingDown) || restartCanRetry(err, attempt) {
			return err
		}
	}
	observed := s.observeSettledWorktree(ctx, row)
	unlock := s.lock(row.ParentSessionID)
	defer unlock()
	return s.finalizeAvailable(ctx, observed, snap, BadgeIdle)
}
