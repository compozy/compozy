package daemon

import (
	"context"
	"log/slog"
	"strings"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
)

type loopCoordinatorRunActivator struct {
	state *bootState
}

var _ looppkg.CoordinatorRunActivator = loopCoordinatorRunActivator{}

func (a loopCoordinatorRunActivator) ActivateCoordinatorRun(ctx context.Context, exec execution.Execution) {
	if a.state == nil || a.state.loops == nil || a.state.loops.coordinatorBackstop == nil {
		a.logFailure(&exec, "coordinator backstop is unavailable", nil)
		return
	}
	actor, err := actorpkg.DeriveDaemonContext("loop-control-activation", "loop.control")
	if err != nil {
		a.logFailure(&exec, "derive coordinator activation actor", err)
		return
	}
	activationCtx, cancel := context.WithTimeout(
		store.WithoutMutationCommitGuard(ctx),
		execution.DefaultLeaseDuration,
	)
	defer cancel()
	if _, err := a.state.loops.coordinatorBackstop.RunLoopCoordinatorBackstop(
		activationCtx,
		time.Now().UTC(),
		actor,
	); err != nil {
		a.logFailure(&exec, "start coordinator backstop", err)
	}
}

func (a loopCoordinatorRunActivator) logFailure(exec *execution.Execution, reason string, err error) {
	logger := slog.Default()
	if a.state != nil && a.state.logger != nil {
		logger = a.state.logger
	}
	executionID := ""
	if exec != nil {
		executionID = strings.TrimSpace(exec.ID)
	}
	args := []any{
		loopActionRuntimeReasonKey, strings.TrimSpace(reason),
		daemonExecutionIDKey, executionID,
	}
	if err != nil {
		args = append(args, "error", err)
	}
	logger.Error("daemon: committed Loop coordinator wake could not start", args...)
}
