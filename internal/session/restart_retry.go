package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

// Only the stage code may reach the event log. Dependency errors can contain credentials.
type restartFault struct {
	reason string
	cause  error
}

func (e *restartFault) Error() string { return "session: restart failed: " + e.reason }
func (e *restartFault) Unwrap() error { return e.cause }

type restartJob struct {
	info     *Info
	run      func(context.Context, int) error
	attempts int
	pending  bool
}

type restartJobs []*restartJob

// The pool joins each parent before its children read the parent's result.
// Follow only earlier dependencies, even for a damaged lineage with a cycle.
func (jobs *restartJobs) run(ctx context.Context) error {
	candidates := make([]*Info, 0, len(*jobs))
	byID := make(map[string]*restartJob, len(*jobs))
	for _, job := range *jobs {
		candidates = append(candidates, job.info)
		byID[job.info.ID] = job
	}
	plan := orderRestartResumes(candidates)
	parents := make(map[string]*restartJob, len(plan))
	for _, item := range plan {
		for _, index := range item.after {
			if plan[index].id == restartResumeParent(byID[item.id].info) {
				parents[item.id] = byID[plan[index].id]
			}
		}
	}
	filter := restartFilter(ctx)
	err := runRestartResumes(ctx, plan, restartResumeConcurrency, func(ctx context.Context, id string) {
		job := byID[id]
		if parent := parents[id]; parent != nil && parent.pending {
			job.pending = true
			filter.markUnrecovered(id)
			return
		}
		err := job.run(ctx, job.attempts+1)
		// The pool retains the child until its state is readable. A failed read never starts a provider.
		if errors.Is(err, errRestartChildUnreadable) {
			job.pending = true
		} else {
			job.attempts++
			job.pending = restartCanRetry(err, job.attempts)
		}
		if err != nil {
			filter.markUnrecovered(id)
		} else if filter.unrecovered != nil {
			filter.unrecovered.Delete(id)
		}
	})
	*jobs = slices.DeleteFunc(*jobs, func(job *restartJob) bool { return !job.pending })
	return err
}

func (jobs restartJobs) retry(ctx context.Context, delay time.Duration) {
	for len(jobs) > 0 && waitForQueuedInputRetry(ctx, delay) {
		if jobs.run(ctx) != nil {
			return
		}
		delay = min(2*delay, subagentWakeMaxRetryDelay)
	}
}

func restartCanRetry(err error, attempt int) bool {
	if retry, ok := errors.AsType[*restartRetry](err); ok {
		return attempt < retry.limit
	}
	if err == nil || errors.Is(err, ErrRestartContinuationSkipped) || errors.Is(err, ErrMonitorOwnerStopped) ||
		errors.Is(err, ErrSessionNotFound) || errors.Is(err, ErrDaemonShuttingDown) {
		return false
	}
	if _, final := errors.AsType[*MonitorOwnerIneligibleError](err); final {
		return false
	}
	return attempt < compozyconfig.DefaultSessionRestartConfig().MaxAttempts
}

type restartRetry struct {
	limit int
	cause error
}

func (e *restartRetry) Error() string { return e.cause.Error() }
func (e *restartRetry) Unwrap() error { return e.cause }

func (m *Manager) bootResumeAttempt(ctx context.Context, id string, waiting bool, attempt int) (bool, error) {
	if m.daemonShuttingDown() {
		return false, ErrDaemonShuttingDown
	}
	resumed, err := m.resumeInterruptedAttempt(ctx, id, "", attempt)
	idle := err == nil && !resumed && waiting
	if idle {
		err = m.resumeRestartWaitingSession(ctx, id)
		resumed = err == nil
	}
	if resumed && err != nil {
		// Admission succeeded. A missing receipt must never repeat delivery or settle an active child.
		m.logger.ErrorContext(ctx, "session: cannot record restart admission", "session_id", id, "error", err)
		return true, &restartRetry{cause: err}
	}
	if idle && restartCanRetry(err, 0) && ctx.Err() == nil && !m.daemonShuttingDown() {
		err = m.reconcileRestartFailure(ctx, id, true, attempt, err)
	}
	return resumed, err
}

func (m *Manager) reconcileRestartFailure(ctx context.Context, id string, idle bool, attempt int, err error) error {
	meta, readErr := m.readMetaWithContext(ctx, id)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	if State(meta.State) != StateStopped || sessionMetaStopReason(&meta) != store.StopShutdown {
		return ErrMonitorOwnerStopped
	}
	var boundary *store.SessionRestartCheckpoint
	if idle {
		boundary, readErr = m.restartWaitingBoundary(ctx, &meta)
	} else {
		checkpoint, pending, pendingErr := m.pendingRestartCheckpoint(ctx, &meta)
		if pendingErr != nil {
			return errors.Join(err, pendingErr)
		}
		if !pending {
			return ErrRestartContinuationSkipped
		}
		boundary = &checkpoint
	}
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	return m.retryRestartFailure(ctx, &meta, boundary, attempt, err)
}

func (m *Manager) retryRestartFailure(ctx context.Context, meta *store.SessionMeta,
	boundary *store.SessionRestartCheckpoint, attempt int, cause error,
) error {
	cfg := compozyconfig.DefaultSessionRestartConfig()
	if workspace, err := m.resolveStoredSessionConfig(ctx, meta); err == nil {
		cfg = workspace.Config.Session.Restart
	}
	reason := "recovery_failed"
	if fault, ok := errors.AsType[*restartFault](cause); ok {
		reason = fault.reason
	}
	if reason != restartResumeFailedReason && boundary != nil {
		checkpoint := *boundary
		checkpoint.Reason = reason
		if err := m.appendRestartEvent(ctx, meta, restartAttemptEvent, checkpoint, ""); err != nil {
			return errors.Join(cause, err)
		}
	}
	limit, err := m.restartLimitReason(ctx, meta, cfg)
	if attempt < cfg.MaxAttempts && limit == "" {
		return &restartRetry{limit: cfg.MaxAttempts, cause: errors.Join(cause, err)}
	}
	reason = restartAttemptLimitReason + "_" + reason
	if err := m.recordRestartRefusal(ctx, meta, boundary, reason); err != nil {
		return errors.Join(cause, err)
	}
	return fmt.Errorf("%w: %s", ErrRestartContinuationSkipped, reason)
}

func (m *Manager) recordRestartStartFailure(ctx context.Context, meta *store.SessionMeta,
	checkpoint store.SessionRestartCheckpoint, cause error,
) error {
	writeCtx, cancel := detachedPromptStopContext(ctx, m)
	defer cancel()
	checkpoint.Reason = restartResumeFailedReason
	if checkpoint.TurnID == "" {
		turnID, err := m.idleRestartTurnID(writeCtx, meta)
		if err != nil {
			return errors.Join(cause, err)
		}
		checkpoint.TurnID = turnID
	}
	writeErr := m.appendRestartEvent(writeCtx, meta, restartAttemptFailedEvent, checkpoint, "")
	return &restartFault{reason: checkpoint.Reason, cause: errors.Join(cause, writeErr)}
}
