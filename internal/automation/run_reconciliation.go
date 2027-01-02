package automation

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

// ErrRunActive refuses settlement while an execution may still be live.
var ErrRunActive = errors.New(
	"automation: run may still be executing; stop its session or delegated execution before canceling",
)

func (m *Manager) reconcileRuns(ctx context.Context) error {
	m.pendingLinked = nil
	for _, status := range []RunStatus{RunScheduled, RunRunning} {
		runs, err := m.store.ListRuns(ctx, RunQuery{
			Status: status, AllWorkspaces: true, ReadScope: store.ReadScope{AllProfiles: true},
		})
		if err != nil {
			return err
		}
		for _, run := range runs {
			if repo, ok := m.store.(interface {
				RecoverAutomationHandover(context.Context, string, time.Time) (bool, error)
			}); ok {
				recovered, err := repo.RecoverAutomationHandover(ctx, run.ID, m.now())
				if err != nil {
					return err
				}
				if recovered {
					continue
				}
			}
			if isPendingEvent(run) {
				continue
			}
			deferred, err := m.deferredScheduledRun(ctx, &run)
			if err != nil {
				return err
			}
			if deferred {
				continue
			}
			if revision, ok := run.Metadata[actionRevisionKey].(string); ok && revision != "" && !isActRun(run) {
				m.pendingLinked = append(m.pendingLinked, run)
				continue
			}
			if isActRun(run) {
				// Recovery needs the projected definitions and the session restart checkpoint.
				m.pendingActs = append(m.pendingActs, run.ID)
				continue
			}
			live, err := m.runSessionLive(ctx, run)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				m.logger.Warn("automation.run.reconciliation_skipped", "run_id", run.ID, "error", err)
				continue
			}
			if live {
				continue
			}
			if _, err := m.store.SettleRun(ctx, run, RunFailed, runOrphanedAfterRestart, m.now()); err != nil {
				return fmt.Errorf("reconcile run %q: %w", run.ID, err)
			}
			m.logger.Info("automation.run.reconciled", "run_id", run.ID, "session_id", run.SessionID,
				"reason", runOrphanedAfterRestart)
		}
	}
	return nil
}

func (m *Manager) deferredScheduledRun(ctx context.Context, run *Run) (bool, error) {
	if run.Status != RunScheduled || run.JobID == "" || run.FireID == "" || run.SessionID != "" {
		return false, nil
	}
	state, err := m.store.GetSchedulerState(ctx, run.JobID)
	if err != nil && !errors.Is(err, ErrSchedulerStateNotFound) {
		return false, fmt.Errorf("automation: read deferred fire for run %q: %w", run.ID, err)
	}
	return state.DeferredUntil != nil && state.LastScheduledAt != nil && state.LastFireID == run.FireID &&
		scheduledRunID(run.JobID, *state.LastScheduledAt) == run.ID, nil
}

// CancelRun settles an orphan without interrupting a live execution.
func (m *Manager) CancelRun(ctx context.Context, id string) (Run, error) {
	if ctx == nil {
		return Run{}, errors.New("automation: cancel run context is required")
	}
	run, err := m.GetRun(ctx, id)
	if err != nil {
		return Run{}, err
	}
	if run.Status == RunDelegated {
		return Run{}, ErrRunActive
	}
	if run.Status != RunScheduled && run.Status != RunRunning {
		return run, nil
	}
	// An admission without a session can still be creating its execution.
	if isActRun(run) {
		return m.cancelActRun(ctx, run)
	}
	if run.SessionID == "" {
		return Run{}, ErrRunActive
	}
	live, err := m.runSessionLive(ctx, run)
	if err != nil {
		return Run{}, err
	}
	if live {
		return Run{}, ErrRunActive
	}
	return m.store.SettleRun(ctx, run, RunCancelled, "operator_canceled", m.now())
}

func (m *Manager) cancelActRun(ctx context.Context, run Run) (Run, error) {
	if run.QueueSessionID == "" || m.dispatcher == nil || m.dispatcher.act == nil {
		return Run{}, ErrRunActive
	}
	if runtime, ok := m.dispatcher.act.(interface {
		CancelQueuedAct(context.Context, string, string, string) (bool, error)
	}); ok {
		canceled, err := runtime.CancelQueuedAct(ctx, run.QueueSessionID, run.ID, run.TurnID)
		if err != nil {
			return Run{}, err
		}
		if canceled {
			return m.GetRun(ctx, run.ID)
		}
	}
	state, turn, err := m.dispatcher.act.AutomationActReceipt(ctx, run.QueueSessionID, run.ID)
	if err != nil && !errors.Is(err, session.ErrActDeferred) {
		return Run{}, err
	}
	if state == "skipped" && turn == run.TurnID {
		if err := m.finishAct(ctx, run, RunCancelled, "operator_canceled", nil); err != nil {
			return Run{}, err
		}
		return m.GetRun(ctx, run.ID)
	}
	return Run{}, ErrRunActive
}

func (m *Manager) runSessionLive(ctx context.Context, run Run) (bool, error) {
	if run.TaskID != "" || run.TaskRunID != "" || run.LoopRunID != "" {
		return true, nil
	}
	if run.SessionID == "" {
		return false, nil
	}
	info, err := m.sessions.Status(ctx, run.SessionID)
	if errors.Is(err, session.ErrSessionNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read session %q for run %q: %w", run.SessionID, run.ID, err)
	}
	if info == nil {
		return false, errors.New("automation: session lookup returned no status")
	}
	return info.State != session.StateStopped, nil
}
