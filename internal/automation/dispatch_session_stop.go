package automation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func (d *Dispatcher) transitionRun(
	ctx context.Context,
	current *Run,
	mutate func(run *Run, now time.Time),
) (*Run, error) {
	if current == nil {
		return nil, errors.New("automation: run is required")
	}

	next := *current
	mutate(&next, d.now())

	persistCtx, cancelPersist := persistenceContext(ctx)
	defer cancelPersist()
	updated, err := d.runs.UpdateRun(persistCtx, next)
	if err != nil {
		return cloneRun(current), fmt.Errorf("automation: update run %q: %w", current.ID, err)
	}
	return &updated, nil
}

func (d *Dispatcher) finishRun(ctx context.Context, current *Run, status RunStatus, runErr error) (*Run, error) {
	updatedRun, updateErr := d.transitionRun(ctx, current, func(run *Run, now time.Time) {
		run.Status = status
		run.EndedAt = new(now)
		if runErr != nil {
			run.Error = runErr.Error()
			if refusal, ok := errors.AsType[*store.ProfileAdmissionError](runErr); ok {
				run.Error = refusal.Error()
			}
			return
		}
		run.Error = ""
	})
	if updateErr != nil {
		if runErr == nil {
			return updatedRun, updateErr
		}
		return updatedRun, errors.Join(runErr, updateErr)
	}

	if runErr == nil && status == RunCompleted {
		d.logger.Info(
			"automation.dispatch.completed",
			"run_id", updatedRun.ID,
			"job_id", strings.TrimSpace(updatedRun.JobID),
			"trigger_id", strings.TrimSpace(updatedRun.TriggerID),
			"session_id", strings.TrimSpace(updatedRun.SessionID),
			"attempt", updatedRun.Attempt,
		)
		return updatedRun, nil
	}
	if runErr == nil {
		d.logger.Info(
			"automation.dispatch.finished",
			"run_id", updatedRun.ID,
			"job_id", strings.TrimSpace(updatedRun.JobID),
			"trigger_id", strings.TrimSpace(updatedRun.TriggerID),
			"session_id", strings.TrimSpace(updatedRun.SessionID),
			"attempt", updatedRun.Attempt,
			"status", updatedRun.Status,
		)
		return updatedRun, nil
	}

	level := d.logger.Warn
	if status == RunCancelled {
		level = d.logger.Info
	}
	level(
		"automation.dispatch.failed",
		"run_id", updatedRun.ID,
		"job_id", strings.TrimSpace(updatedRun.JobID),
		"trigger_id", strings.TrimSpace(updatedRun.TriggerID),
		"session_id", strings.TrimSpace(updatedRun.SessionID),
		"attempt", updatedRun.Attempt,
		"status", updatedRun.Status,
		"error", runErr,
	)
	return updatedRun, runErr
}

func (d *Dispatcher) finishRunAfterSessionStop(
	ctx context.Context,
	current *Run,
	sessionID string,
	status RunStatus,
	runErr error,
) (*Run, error) {
	stopErr := d.stopAutomationSession(ctx, sessionID, status, runErr)
	if stopErr != nil {
		wrappedStopErr := fmt.Errorf("automation: stop session %q: %w", strings.TrimSpace(sessionID), stopErr)
		if runErr == nil {
			status = RunFailed
			runErr = wrappedStopErr
		} else {
			runErr = errors.Join(runErr, wrappedStopErr)
		}
	}

	return d.finishRun(ctx, current, status, runErr)
}

func (d *Dispatcher) stopAutomationSession(
	ctx context.Context,
	sessionID string,
	status RunStatus,
	runErr error,
) error {
	trimmedSessionID := strings.TrimSpace(sessionID)
	if d == nil || trimmedSessionID == "" {
		return nil
	}

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), d.sessionStopTimeout)
	defer cancel()

	cause, detail := dispatchStopCause(status, runErr)
	return d.sessions.StopWithCause(session.WithAutomationStopActor(stopCtx), trimmedSessionID, cause, detail)
}
