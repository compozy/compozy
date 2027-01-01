package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
)

type activeExecutionCounter interface {
	ListExecutionsByStatus(context.Context, []execution.Status) ([]execution.Execution, error)
}

type sessionExecutionCounter interface {
	ActiveSessionExecutionCount(context.Context) (int, error)
}

func resumeQueuedInputDispatch(sessions SessionManager) {
	if resumer, ok := sessions.(interface{ ResumeQueuedInputDispatch() }); ok {
		resumer.ResumeQueuedInputDispatch()
	}
}

// DrainState is the public daemon admission state.
type DrainState = contract.DrainState

const (
	DrainStateActive   = contract.DrainStateActive
	DrainStateDraining = contract.DrainStateDraining
)

// Drain closes new-work admission without interrupting already admitted work.
func (d *Daemon) Drain(ctx context.Context) error {
	return d.DrainFor(ctx, "")
}

// DrainFor closes admission for the UDS update owner, if the gate was open.
func (d *Daemon) DrainFor(ctx context.Context, owner string) error {
	if d == nil {
		return errors.New("daemon: drain requires a daemon")
	}
	if ctx == nil {
		return errors.New("daemon: drain context is required")
	}
	if err := ctx.Err(); err != nil {
		return fmtDrainContextError("drain", err)
	}
	if _, err := d.admission.Acquire(owner); err == nil {
		d.runtimeLogger().Info("daemon: new-work admission closed", "state", DrainStateDraining)
	} else if !errors.Is(err, admission.ErrDraining) {
		return err
	}
	return nil
}

// Undrain restores new-work admission.
func (d *Daemon) Undrain(ctx context.Context) error {
	return d.UndrainFor(ctx, "")
}

// UndrainFor restores admission if owner still owns the drain.
func (d *Daemon) UndrainFor(ctx context.Context, owner string) error {
	if d == nil {
		return errors.New("daemon: undrain requires a daemon")
	}
	if ctx == nil {
		return errors.New("daemon: undrain context is required")
	}
	if err := ctx.Err(); err != nil {
		return fmtDrainContextError("undrain", err)
	}
	changed, err := d.admission.UndrainFor(owner)
	if err != nil {
		return err
	}
	if changed {
		d.resumeAfterDrain(ctx)
	}
	return nil
}

func (d *Daemon) resumeAfterDrain(ctx context.Context) {
	d.runtimeLogger().Info("daemon: new-work admission restored", "state", DrainStateActive)
	d.mu.Lock()
	sessions := d.sessions
	loops := d.loops
	d.mu.Unlock()
	resumeQueuedInputDispatch(sessions)
	if _, err := d.reactivateQueuedLoopWorkers(store.WithoutMutationCommitGuard(ctx), loops); err != nil {
		d.runtimeLogger().Warn("daemon: reactivate queued Loop workers after drain", "error", err)
	}
}

// DrainState returns the current in-memory daemon admission state.
func (d *Daemon) DrainState() DrainState {
	if d == nil || d.admission.State() == admission.StateActive {
		return DrainStateActive
	}
	return DrainStateDraining
}

// DrainStatus returns the daemon-owned quiesce readout used before process stop.
func (d *Daemon) DrainStatus(ctx context.Context) (contract.DrainStatusResponse, error) {
	if d == nil {
		return contract.DrainStatusResponse{}, errors.New("daemon: drain status requires a daemon")
	}
	if ctx == nil {
		return contract.DrainStatusResponse{}, errors.New("daemon: drain status context is required")
	}
	if err := ctx.Err(); err != nil {
		return contract.DrainStatusResponse{}, fmtDrainContextError("read drain status", err)
	}
	generation := d.admission.DrainGeneration()
	state := d.DrainState()
	admissionInFlight := d.admission.HasInFlight()

	d.mu.Lock()
	booting := d.booting
	sessions := d.sessions
	var claimCounter activeExecutionCounter
	claimsKnown := d.loops == nil
	if d.loops != nil && d.loops.store != nil {
		claimCounter = d.loops.store
		claimsKnown = true
	}
	d.mu.Unlock()

	activeExecutions := 0
	executionsKnown := sessions == nil
	if sessionState, ok := sessions.(sessionExecutionCounter); ok {
		count, err := sessionState.ActiveSessionExecutionCount(ctx)
		if err != nil {
			return contract.DrainStatusResponse{}, fmt.Errorf("daemon: count active session executions: %w", err)
		}
		executionsKnown = true
		activeExecutions = count
	}
	activeClaims := 0
	if claimCounter != nil {
		active, err := claimCounter.ListExecutionsByStatus(ctx, []execution.Status{
			execution.StatusClaimed,
			execution.StatusStarting,
			execution.StatusRunning,
		})
		if err != nil {
			return contract.DrainStatusResponse{}, fmt.Errorf("daemon: count active execution claims: %w", err)
		}
		activeClaims = len(active)
	}
	if d.admission.DrainGeneration() != generation || d.DrainState() != state {
		state = DrainStateActive
	}

	status := composeDrainStatus(
		state,
		activeExecutions,
		activeClaims,
		executionsKnown && !booting,
		claimsKnown && !booting,
	)
	status.SafeToStop = status.SafeToStop && !admissionInFlight
	return status, nil
}

func composeDrainStatus(
	state DrainState,
	activeExecutions int,
	activeClaims int,
	executionsKnown bool,
	claimsKnown bool,
) contract.DrainStatusResponse {
	claimsSettled := claimsKnown && activeClaims == 0
	executionSettled := executionsKnown && activeExecutions == 0
	admissionClosed := state == DrainStateDraining
	return contract.DrainStatusResponse{
		State:                      state,
		AdmissionClosed:            admissionClosed,
		ActiveSessionExecutions:    activeExecutions,
		ActiveTaskClaims:           activeClaims,
		AuthoritativeClaimsSettled: claimsSettled,
		SessionExecutionSettled:    executionSettled,
		SafeToStop:                 admissionClosed && claimsSettled && executionSettled,
	}
}

// IsDraining reports whether new-work admission is closed.
func (d *Daemon) IsDraining() bool {
	return d != nil && d.DrainState() == DrainStateDraining
}

func fmtDrainContextError(operation string, err error) error {
	return fmt.Errorf("daemon: %s context ended: %w", operation, err)
}
