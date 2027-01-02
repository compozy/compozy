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
	reason       string
	cause        error
	pendingStart *store.SessionRestartCheckpoint
}

func (e *restartFault) Error() string { return "session: restart failed: " + e.reason }
func (e *restartFault) Unwrap() error { return e.cause }

// Deferred bookkeeping must finish before another provider attempt can start.
var errRestartDeferred = errors.New("session: restart deferred")

type restartAttempt struct {
	number       int
	failure      *restartFailure
	releaseInput func()
}

type restartFailure struct {
	cause   error
	idle    bool
	counted bool
	refusal string
}

// A failed refusal write is already a final decision. Retry only its persistence.
type restartRefusalWriteError struct {
	reason string
	cause  error
}

func (e *restartRefusalWriteError) Error() string { return e.cause.Error() }
func (e *restartRefusalWriteError) Unwrap() error { return e.cause }

func newRestartFailure(err error, idle bool) *restartFailure {
	failure := &restartFailure{cause: err, idle: idle}
	if write, ok := errors.AsType[*restartRefusalWriteError](err); ok {
		failure.refusal = write.reason
	}
	return failure
}

type restartJob struct {
	info            *Info
	run             func(context.Context, *restartAttempt) error
	attempt         restartAttempt
	pending         bool
	checkChildInput bool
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
		job.attempt.number = max(1, job.attempt.number)
		err := job.run(ctx, &job.attempt)
		job.pending = restartCanRetry(err, job.attempt.number)
		if job.pending && !errors.Is(err, errRestartDeferred) {
			job.attempt.number++
		}
		if err != nil {
			filter.markUnrecovered(id)
		} else if filter.unrecovered != nil {
			filter.unrecovered.Delete(id)
		}
	})
	*jobs = slices.DeleteFunc(*jobs, func(job *restartJob) bool {
		if job.pending && err == nil {
			return false
		}
		job.attempt.release()
		return true
	})
	return err
}

func (a *restartAttempt) release() {
	if a.releaseInput != nil {
		a.releaseInput()
		a.releaseInput = nil
	}
}

func (jobs restartJobs) retry(ctx context.Context, delay time.Duration) {
	defer func() {
		for _, job := range jobs {
			job.attempt.release()
		}
	}()
	for len(jobs) > 0 && waitForQueuedInputRetry(ctx, delay) {
		if jobs.run(ctx) != nil {
			return
		}
		delay = min(2*delay, subagentWakeMaxRetryDelay)
	}
}

func restartCanRetry(err error, attempt int) bool {
	if errors.Is(err, errRestartDeferred) {
		return true
	}
	if _, ok := errors.AsType[*restartRefusalWriteError](err); ok {
		return true
	}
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

func (m *Manager) bootResumeAttempt(
	ctx context.Context,
	id string,
	waiting bool,
	attempt *restartAttempt,
) (bool, error) {
	if m.daemonShuttingDown() {
		return false, ErrDaemonShuttingDown
	}
	if attempt.failure != nil && attempt.failure.idle {
		return false, m.reconcileRestartFailure(ctx, id, attempt)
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
		attempt.failure = newRestartFailure(err, true)
		err = m.reconcileRestartFailure(ctx, id, attempt)
	}
	return resumed, err
}

// Reconcile the same failure until its attempt and any final refusal are durable.
// A retry here must not start the provider again or count the same failure twice.
func (m *Manager) reconcileRestartFailure(ctx context.Context, id string, attempt *restartAttempt) error {
	failure := attempt.failure
	meta, err := m.readMetaWithContext(ctx, id)
	if errors.Is(err, ErrSessionNotFound) {
		return err
	}
	if err != nil {
		return errors.Join(errRestartDeferred, err)
	}
	if State(meta.State) != StateStopped || sessionMetaStopReason(&meta) != store.StopShutdown {
		return ErrMonitorOwnerStopped
	}
	var boundary *store.SessionRestartCheckpoint
	if failure.idle {
		boundary, err = m.restartWaitingBoundary(ctx, &meta)
	} else {
		var pending bool
		var checkpoint store.SessionRestartCheckpoint
		checkpoint, pending, err = m.pendingRestartCheckpoint(ctx, &meta)
		if err == nil && !pending {
			return ErrRestartContinuationSkipped
		}
		boundary = &checkpoint
	}
	if err != nil {
		return errors.Join(errRestartDeferred, err)
	}
	err = m.retryRestartFailure(ctx, &meta, boundary, attempt)
	if !errors.Is(err, errRestartDeferred) {
		attempt.failure = nil
	}
	return err
}

func (m *Manager) retryRestartFailure(ctx context.Context, meta *store.SessionMeta,
	boundary *store.SessionRestartCheckpoint, attempt *restartAttempt,
) error {
	failure := attempt.failure
	if failure.refusal == "" {
		reason := "recovery_failed"
		if fault, ok := errors.AsType[*restartFault](failure.cause); ok {
			reason = fault.reason
			if fault.pendingStart != nil {
				if err := m.appendRestartStartFailure(ctx, meta, fault.pendingStart); err != nil {
					return errors.Join(errRestartDeferred, err)
				}
				fault.pendingStart = nil
			}
		}
		if !failure.counted && reason != restartResumeFailedReason && boundary != nil {
			checkpoint := *boundary
			checkpoint.Reason = reason
			if err := m.appendRestartEvent(ctx, meta, restartAttemptEvent, checkpoint, ""); err != nil {
				return errors.Join(errRestartDeferred, err)
			}
			failure.counted = true
		}
		cfg := m.restartRetryConfig(ctx, meta, boundary)
		if attempt.number < cfg.MaxAttempts {
			limit, err := m.restartLimitReason(ctx, meta, cfg)
			if err != nil {
				return errors.Join(errRestartDeferred, err)
			}
			if limit == "" {
				return &restartRetry{limit: cfg.MaxAttempts, cause: failure.cause}
			}
		}
		failure.refusal = restartAttemptLimitReason + "_" + reason
	}
	if err := m.recordRestartRefusal(ctx, meta, boundary, failure.refusal); err != nil {
		return errors.Join(errRestartDeferred, err)
	}
	return fmt.Errorf("%w: %s", ErrRestartContinuationSkipped, failure.refusal)
}

// Use the last accepted budget during a workspace outage. Older checkpoints omit it.
func (m *Manager) restartRetryConfig(ctx context.Context, meta *store.SessionMeta,
	boundary *store.SessionRestartCheckpoint,
) compozyconfig.SessionRestartConfig {
	if workspace, err := m.resolveStoredSessionConfig(ctx, meta); err == nil {
		return workspace.Config.Session.Restart
	}
	if boundary != nil {
		cfg := compozyconfig.SessionRestartConfig{
			MaxAttempts: boundary.MaxAttempts,
			Window:      time.Duration(boundary.WindowNanos),
		}
		if cfg.Validate() == nil {
			return cfg
		}
	}
	return compozyconfig.DefaultSessionRestartConfig()
}

func (m *Manager) recordRestartStartFailure(ctx context.Context, meta *store.SessionMeta,
	checkpoint store.SessionRestartCheckpoint, cause error,
) error {
	writeCtx, cancel := detachedPromptStopContext(ctx, m)
	defer cancel()
	checkpoint.Reason = restartResumeFailedReason
	fault := &restartFault{reason: checkpoint.Reason, cause: cause}
	if err := m.appendRestartStartFailure(writeCtx, meta, &checkpoint); err != nil {
		fault.pendingStart = &checkpoint
		fault.cause = errors.Join(cause, err)
	}
	return fault
}

func (m *Manager) appendRestartStartFailure(ctx context.Context, meta *store.SessionMeta,
	checkpoint *store.SessionRestartCheckpoint,
) error {
	if checkpoint.TurnID == "" {
		turnID, err := m.idleRestartTurnID(ctx, meta)
		if err != nil {
			return err
		}
		checkpoint.TurnID = turnID
	}
	return m.appendRestartEvent(ctx, meta, restartAttemptFailedEvent, *checkpoint, "")
}
