package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

var errRestartChildUnreadable = errors.New("session: cannot read child restart state")

func (s *subagentService) scheduleChildRestart(ctx context.Context, row *store.SessionSubagent, info *Info) error {
	child := *row.ChildSessionID
	job := &restartJob{info: info, run: func(ctx context.Context, attempt int) error {
		err := s.restartChild(ctx, child, attempt)
		if err != nil {
			s.recoveryResult(ctx, row.ID, "child_resume", err)
		}
		return err
	}}
	if jobs := restartFilter(ctx).delegated; jobs != nil {
		*jobs = append(*jobs, job)
		return nil
	}
	// Quota reconciliation can discover an interrupted child after boot.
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
		return errors.Join(errRestartChildUnreadable, err)
	}
	if store.IsSubagentStatusTerminal(row.Status) || row.PendingTask != nil {
		return nil
	}
	snap, err := s.runtime.Snapshot(ctx, child)
	if errors.Is(err, ErrSessionNotFound) {
		return err
	}
	if err != nil || snap.quotaWaitErr != nil {
		return errors.Join(errRestartChildUnreadable, err, snap.quotaWaitErr)
	}
	if snap.Delivering || snap.WaitingForQuota || snap.Info.State != StateStopped ||
		snap.Info.StopReason != store.StopShutdown {
		return nil
	}
	err = s.runtime.ResumeChild(ctx, &row, attempt)
	if err == nil || ctx.Err() != nil || errors.Is(err, ErrDaemonShuttingDown) || restartCanRetry(err, attempt) {
		return err
	}
	observed := s.observeSettledWorktree(ctx, &row)
	unlock := s.lock(row.ParentSessionID)
	defer unlock()
	return s.finalizeAvailable(ctx, observed, snap, BadgeIdle)
}
