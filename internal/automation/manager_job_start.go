package automation

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// DefaultJobWaitTimeout bounds an explicit completion wait.
const DefaultJobWaitTimeout = time.Minute

// ParseJobWaitTimeout validates the optional completion-wait budget.
func ParseJobWaitTimeout(wait bool, raw string) (time.Duration, error) {
	if !wait {
		if raw != "" {
			return 0, errors.New("automation: timeout requires wait=true")
		}
		return 0, nil
	}
	if raw == "" {
		return DefaultJobWaitTimeout, nil
	}
	timeout, err := time.ParseDuration(raw)
	if err != nil || timeout <= 0 || timeout > 24*time.Hour {
		return 0, errors.New("automation: timeout must be a positive duration no greater than 24h")
	}
	return timeout, nil
}

type manualDispatchResult struct {
	run *Run
	err error
}

// StartJob returns the admission receipt, optionally waiting for completion within waitTimeout.
func (m *Manager) StartJob(ctx context.Context, id string, waitTimeout time.Duration) (Run, error) {
	if ctx == nil {
		return Run{}, errors.New("automation: start job context is required")
	}
	if waitTimeout < 0 || waitTimeout > 24*time.Hour {
		return Run{}, errors.New("automation: wait timeout must be between zero and 24h")
	}
	job, err := m.manualJob(ctx, strings.TrimSpace(id))
	if err != nil {
		return Run{}, err
	}
	admitted := make(chan Run, 1)
	done := make(chan manualDispatchResult, 1)
	if err := m.startManualDispatch(ctx, job, admitted, done); err != nil {
		return Run{}, err
	}

	if job.EffectiveDeliveryMode() == DeliveryModeAct && waitTimeout > 0 {
		select {
		case result := <-done:
			receipt, err := manualDispatchRun(result)
			if err != nil || receipt.Status != RunRunning {
				return receipt, err
			}
			return m.waitAct(ctx, receipt, waitTimeout)
		case <-ctx.Done():
			return Run{}, ctx.Err()
		}
	}
	return waitManualDispatch(ctx, admitted, done, waitTimeout)
}

func waitManualDispatch(
	ctx context.Context,
	admitted <-chan Run,
	done <-chan manualDispatchResult,
	waitTimeout time.Duration,
) (Run, error) {
	var receipt Run
	select {
	case receipt = <-admitted:
	case result := <-done:
		// Prefer the admission snapshot even if a short turn has already completed.
		select {
		case receipt = <-admitted:
			if waitTimeout == 0 {
				return receipt, nil
			}
		default:
		}
		return manualDispatchRun(result)
	case <-ctx.Done():
		return Run{}, ctx.Err()
	}
	if waitTimeout == 0 {
		return receipt, nil
	}
	timer := time.NewTimer(waitTimeout)
	defer timer.Stop()
	select {
	case result := <-done:
		return manualDispatchRun(result)
	case <-timer.C:
		// The input queue can cancel a receipt without a terminal provider event.
		return m.GetRun(ctx, receipt.ID)
	case <-ctx.Done():
		return receipt, nil
	}
}

func (m *Manager) startManualDispatch(
	ctx context.Context, job Job, admitted chan<- Run, done chan<- manualDispatchResult,
) error {
	return m.startOwnedDispatch(ctx, func(ctx context.Context, accept func()) {
		var once sync.Once
		run, err := m.dispatcher.Dispatch(ctx, DispatchRequest{
			Kind: DispatchKindManual, Job: &job, retainRunID: true,
			onAdmitted: func(run Run) {
				accept()
				once.Do(func() { admitted <- run })
			},
		})
		if err != nil {
			m.logger.Error("automation.manual_dispatch.failed", "job_id", job.ID, "error", err)
		}
		done <- manualDispatchResult{run: run, err: err}
	})
}

func manualDispatchRun(result manualDispatchResult) (Run, error) {
	if result.run != nil {
		return *result.run, result.err
	}
	if result.err != nil {
		return Run{}, result.err
	}
	return Run{}, errors.New("automation: manual job dispatch returned no run")
}

func (m *Manager) waitAct(ctx context.Context, receipt Run, timeout time.Duration) (Run, error) {
	ready := make(chan struct{})
	m.actWaiters.Store(receipt.ID, ready)
	defer m.actWaiters.Delete(receipt.ID)
	// Register before the read. The turn can finish before enqueue returns.
	current, err := m.GetRun(ctx, receipt.ID)
	if err != nil || current.Status != RunRunning {
		return current, err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ready:
		return m.GetRun(ctx, receipt.ID)
	case <-timer.C:
		// The input queue can cancel a receipt without a terminal provider event.
		return m.GetRun(ctx, receipt.ID)
	case <-ctx.Done():
		return receipt, nil
	}
}
