package daemon

import (
	"context"
	"log/slog"
	"strings"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

type loopWorkerRunActivator struct {
	state *bootState
}

var _ looppkg.WorkerRunActivator = loopWorkerRunActivator{}

func (a loopWorkerRunActivator) ActivateWorkerRun(ctx context.Context, exec execution.Execution) {
	if a.state == nil || a.state.loops == nil {
		a.logUnavailable(&exec, "Loop runtime is unavailable")
		return
	}
	dispatcher := a.state.loops.activation.Load()
	if dispatcher == nil {
		a.logUnavailable(&exec, "activation dispatcher is unavailable")
		return
	}
	dispatcher.ActivateExecution(ctx, &exec)
}

func (a loopWorkerRunActivator) logUnavailable(exec *execution.Execution, reason string) {
	logger := slog.Default()
	if a.state != nil && a.state.logger != nil {
		logger = a.state.logger
	}
	executionID := ""
	if exec != nil {
		executionID = strings.TrimSpace(exec.ID)
	}
	logger.Error(
		"daemon: committed Loop worker could not enter activation dispatcher",
		"reason", strings.TrimSpace(reason),
		daemonExecutionIDKey, executionID,
	)
}
