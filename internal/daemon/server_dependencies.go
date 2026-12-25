package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/session"
)

func (d *Daemon) prepareServerDependencies(ctx context.Context, state *bootState) error {
	if state == nil {
		return errors.New("daemon: server dependency state is required")
	}
	loopAPI, err := newDaemonLoopAPIService(state, d.homePaths, d.now, d.checkLocalExecution)
	if err != nil {
		return err
	}
	state.deps.Loops = loopAPI
	state.deps.TelemetryStatus = state.ensureTelemetry().Status
	state.deps.HeldSources = state.heldSources.HeldSourceDiagnostics
	if installer, ok := state.sessions.(goalCommandHandlerInstaller); ok {
		if handler, handlerOK := loopAPI.(session.GoalCommandHandler); handlerOK {
			installer.SetGoalCommandHandler(handler)
		}
	}
	return ctx.Err()
}
