package automation

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
)

const (
	// RunFailureStreakMetadataKey holds the number of failed scheduled runs in sequence. Only the run that
	// reached the limit of its job has it.
	RunFailureStreakMetadataKey = "failure_streak"
	// RunPausedJobMetadataKey marks the run that paused its job.
	RunPausedJobMetadataKey = "paused_job"

	runOrphanedAfterRestart = "orphaned_after_restart"
	failureStreakRunLimit   = 100
)

// reviewFailedRun pauses the job of a failed scheduled run when the run reaches the failure limit of the
// job. The scheduler calls it from the loop of the job, and the pause cancels the context of that loop.
func (m *Manager) reviewFailedRun(ctx context.Context, runID string) {
	reviewCtx, cancelReview := persistenceContext(ctx)
	defer cancelReview()
	if err := m.applyFailureLimit(reviewCtx, runID); err != nil {
		m.logger.Error("automation.job.failure_limit_failed", "run_id", runID, "error", err)
	}
}

// applyFailureLimit marks the run that reaches the failure limit, so the bell shows the series. A job
// without a limit keeps its schedule and gets the mark at the default limit, not on each later failure.
func (m *Manager) applyFailureLimit(ctx context.Context, runID string) error {
	run, err := m.store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	job, err := m.effectiveJob(ctx, run.JobID)
	if errors.Is(err, ErrJobNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !job.Enabled || run.Status != RunFailed {
		return nil
	}

	pause, limit := job.FailureLimit > 0, job.FailureLimit
	if !pause {
		limit = DefaultFailureLimit()
	}
	streak, marked, err := m.failureStreak(ctx, run, limit)
	if err != nil {
		return err
	}
	if streak < limit || (!pause && marked) {
		return nil
	}
	if run.Metadata == nil {
		run.Metadata = make(map[string]any, 2)
	}
	run.Metadata[RunFailureStreakMetadataKey] = streak
	if pause {
		if _, err := m.SetJobEnabled(ctx, job.ID, false); err != nil {
			return fmt.Errorf("automation: pause job %q after %d failed runs: %w", job.ID, streak, err)
		}
		run.Metadata[RunPausedJobMetadataKey] = true
	}
	m.logger.Warn("automation.job.failure_limit_reached",
		"job_id", job.ID, "run_id", run.ID, "failed_runs", streak, "paused", pause)
	if _, err := m.store.UpdateRun(ctx, run); err != nil {
		return fmt.Errorf("automation: mark run %q with its failure streak: %w", run.ID, err)
	}
	return nil
}

// failureStreak counts the failed scheduled runs of a job since its last success or its last pause, and
// reports if one of them has the mark. A manual run and a run that a daemon restart interrupted do not count.
func (m *Manager) failureStreak(ctx context.Context, run Run, limit int) (streak int, marked bool, err error) {
	query := RunQuery{AllWorkspaces: true, ReadScope: store.ReadScope{AllProfiles: true}, JobID: run.JobID}
	since, err := m.lastSuccessfulRunAt(ctx, query)
	if err != nil {
		return 0, false, err
	}
	query.Status, query.Since, query.Limit = RunFailed, since, max(failureStreakRunLimit, 2*limit)
	failed, err := m.store.ListRuns(ctx, query)
	if err != nil {
		return 0, false, err
	}
	for i := range failed {
		if failed[i].Metadata[RunPausedJobMetadataKey] == true {
			break
		}
		if _, found := failed[i].Metadata[RunFailureStreakMetadataKey]; found {
			marked = true
		}
		if failed[i].FireID != "" && failed[i].Error != runOrphanedAfterRestart {
			streak++
		}
	}
	return streak, marked, nil
}

func (m *Manager) lastSuccessfulRunAt(ctx context.Context, query RunQuery) (time.Time, error) {
	var latest time.Time
	for _, status := range []RunStatus{RunCompleted, RunDelegated} {
		query.Status, query.Limit = status, 1
		runs, err := m.store.ListRuns(ctx, query)
		if err != nil {
			return time.Time{}, err
		}
		if len(runs) > 0 && runs[0].StartedAt != nil && runs[0].StartedAt.After(latest) {
			latest = *runs[0].StartedAt
		}
	}
	return latest, nil
}
