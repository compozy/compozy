package session

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/toolruntime"
)

// ACPDriverAdapter adapts the concrete ACP driver to the session-local interface.
type ACPDriverAdapter struct {
	driver *acp.Driver
}

var _ AgentDriver = (*ACPDriverAdapter)(nil)
var _ ScopedInterrupter = (*ACPDriverAdapter)(nil)
var (
	_ RuntimeConfigurator   = (*ACPDriverAdapter)(nil)
	_ StartupPromptReplacer = (*ACPDriverAdapter)(nil)
)
var _ ForkDriver = (*ACPDriverAdapter)(nil)
var _ AgentExitVerifier = (*ACPDriverAdapter)(nil)
var _ AgentKiller = (*ACPDriverAdapter)(nil)
var _ AgentCooperativeCanceler = (*ACPDriverAdapter)(nil)
var _ AgentStopBudgeter = (*ACPDriverAdapter)(nil)

// NewACPDriverAdapter wraps the provided ACP driver for use by the session manager.
func NewACPDriverAdapter(driver *acp.Driver) *ACPDriverAdapter {
	return &ACPDriverAdapter{driver: driver}
}

// Start launches a new ACP-backed runtime process. A failed start returns the process that its cleanup
// could not stop.
func (a *ACPDriverAdapter) Start(ctx context.Context, opts acp.StartOpts) (*AgentProcess, error) {
	proc, err := a.driver.Start(ctx, opts)
	return wrapACPProcess(proc), err
}

// Prompt streams prompt events from the wrapped ACP runtime.
func (a *ACPDriverAdapter) Prompt(
	ctx context.Context,
	proc *AgentProcess,
	req acp.PromptRequest,
) (<-chan acp.AgentEvent, error) {
	native, err := a.nativeProcess(proc)
	if err != nil {
		return nil, err
	}
	return a.driver.Prompt(ctx, native, req)
}

// Cancel lets higher layers stop prompt work without bypassing ACP-owned lifecycle handling.
func (a *ACPDriverAdapter) Cancel(ctx context.Context, proc *AgentProcess) error {
	native, err := a.nativeProcess(proc)
	if err != nil {
		return err
	}
	return a.driver.Cancel(ctx, native)
}

// CancelCooperatively requests agent cancellation without detaching the prompt stream.
func (a *ACPDriverAdapter) CancelCooperatively(ctx context.Context, proc *AgentProcess) error {
	native, err := a.nativeProcess(proc)
	if err != nil {
		return err
	}
	return a.driver.CancelCooperatively(ctx, native)
}

// ConfigureRuntime applies mutable ACP settings to the active process.
func (a *ACPDriverAdapter) ConfigureRuntime(
	ctx context.Context,
	proc *AgentProcess,
	config acp.RuntimeConfig,
) error {
	native, err := a.nativeProcess(proc)
	if err != nil {
		return err
	}
	return a.driver.ConfigureRuntime(ctx, native, config)
}

// ForkSession calls ACP session/fork on the process's bound session for cwd.
func (a *ACPDriverAdapter) ForkSession(
	ctx context.Context,
	proc *AgentProcess,
	cwd string,
) (acp.ForkSessionResult, error) {
	native, err := a.nativeProcess(proc)
	if err != nil {
		return acp.ForkSessionResult{}, err
	}
	return native.ForkSession(ctx, cwd, nil)
}

// NotifyExtension delivers one fire-and-forget extension notification over the
// live agent connection.
func (a *ACPDriverAdapter) NotifyExtension(
	ctx context.Context,
	proc *AgentProcess,
	method string,
	params any,
) error {
	native, err := a.nativeProcess(proc)
	if err != nil {
		return err
	}
	return a.driver.NotifyExtension(ctx, native, method, params)
}

// Interrupt signals only registered tool processes scoped to the session turn.
func (a *ACPDriverAdapter) Interrupt(
	ctx context.Context,
	sessionID string,
	turnID string,
) (toolruntime.InterruptReport, error) {
	return a.driver.Interrupt(ctx, toolruntime.InterruptScope{
		SessionID: sessionID,
		TurnID:    turnID,
		Reason:    "prompt canceled",
	})
}

// Stop stops the wrapped ACP runtime process.
func (a *ACPDriverAdapter) Stop(ctx context.Context, proc *AgentProcess) error {
	native, err := a.nativeProcess(proc)
	if err != nil {
		return err
	}
	return a.driver.Stop(ctx, native)
}

// StopBudget reports how long a Stop of the wrapped ACP runtime may run.
func (a *ACPDriverAdapter) StopBudget() time.Duration {
	return a.driver.StopBudget()
}

// VerifyExit asks the ACP process owner for termination evidence.
func (a *ACPDriverAdapter) VerifyExit(proc *AgentProcess) (bool, error) {
	native, err := a.nativeProcess(proc)
	if err != nil {
		return false, err
	}
	return a.driver.VerifyExit(native)
}

func (a *ACPDriverAdapter) nativeProcess(proc *AgentProcess) (*acp.AgentProcess, error) {
	if proc == nil {
		return nil, errors.New("session: agent process is required")
	}

	native, ok := proc.native.(*acp.AgentProcess)
	if !ok || native == nil {
		return nil, errors.New("session: unsupported agent process implementation")
	}
	return native, nil
}

// ReplacePendingStartupPrompt updates first-turn startup guidance the process has not sent.
func (a *ACPDriverAdapter) ReplacePendingStartupPrompt(
	proc *AgentProcess,
	prompt string,
	manifest acp.StartupManifest,
) bool {
	native, err := a.nativeProcess(proc)
	return err == nil && native.ReplacePendingStartupPrompt(prompt, manifest)
}

// Kill requests the final forced termination phase from the process owner.
func (a *ACPDriverAdapter) Kill(ctx context.Context, proc *AgentProcess) error {
	native, err := a.nativeProcess(proc)
	if err != nil {
		return err
	}
	return a.driver.Kill(ctx, native)
}

func wrapACPProcess(proc *acp.AgentProcess) *AgentProcess {
	if proc == nil {
		return nil
	}

	return &AgentProcess{
		PID:                 proc.PID,
		AgentName:           proc.AgentName,
		Command:             proc.Command,
		Args:                append([]string(nil), proc.Args...),
		Cwd:                 proc.Cwd,
		SessionID:           proc.SessionID,
		caps:                proc.CapsSnapshot(),
		StartedAt:           proc.StartedAt,
		KernelToken:         proc.KernelToken,
		providerRouteID:     proc.ProviderRouteIdentity(),
		done:                proc.Done(),
		waitFn:              proc.Wait,
		stderrFn:            proc.Stderr,
		exitStatusFn:        proc.ExitStatus,
		healthStateFn:       proc.HealthState,
		capsSnapshotFn:      proc.CapsSnapshot,
		capsSnapshotOwned:   true,
		commandsSnapshotFn:  proc.LatestAdvertisedCommands,
		pendingPermissionFn: proc.HasPendingPermission,
		approvePermissionFn: func(ctx context.Context, req acp.ApproveRequest) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return proc.ResolvePermission(req)
		},
		requestPermissionFn: func(
			ctx context.Context,
			req acp.RequestPermissionRequest,
		) (acp.RequestPermissionResponse, error) {
			if err := ctx.Err(); err != nil {
				return acp.RequestPermissionResponse{}, err
			}
			return proc.RequestPermission(ctx, req)
		},
		toolHostFn: proc.ToolHost,
		native:     proc,
	}
}
