package terminal

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/toolruntime"
)

func (m *Service) processRegistration(
	ctx context.Context,
	item *session,
	spec ProcSpec,
) (processCheckpoint, error) {
	if m.registerProcess == nil {
		return nil, nil
	}
	info := item.Info()
	origin := item.origin
	argv := diagnostics.RedactArgs(spec.Argv)
	handle, err := m.registerProcess(ctx, toolruntime.RegisterConfig{
		Source: toolruntime.ProcessSourceTerminal,
		Owner: toolruntime.ProcessOwner{
			SessionID:           origin.SessionID,
			RunID:               origin.RunID,
			Generation:          origin.Generation,
			TerminalKernelToken: processToken(item.proc), TerminalRun: info.Run, TerminalID: string(info.ID),
		},
		PID:            item.proc.PID(),
		ProcessGroupID: item.proc.ProcessGroupID(),
		Command:        argv[0],
		Args:           argv[1:],
		Cwd:            spec.Cwd,
		StartedAt:      item.proc.StartedAt(),
		Detached:       !item.consumerOwned,
		Interrupt: func(interruptCtx context.Context, _ toolruntime.ProcessRecord) error {
			_, interruptErr := item.close(interruptCtx, SignalHUP, "runtime_interrupt", Actor{
				Kind: ActorKindSystem, ID: "toolruntime", ProfileID: info.ProfileID,
			})
			return interruptErr
		},
	})
	if err != nil {
		return nil, fmt.Errorf("terminal: register process %q: %w", info.ID, err)
	}
	// Registration exposes the interrupt callback before it returns the checkpoint handle.
	item.mu.Lock()
	item.processRecord = handle
	item.mu.Unlock()
	return handle, nil
}
