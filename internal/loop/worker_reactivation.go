package loop

import (
	"context"

	"github.com/compozy/compozy/internal/loop/execution"
)

// WorkerRunActivator hands a committed Loop worker run to the daemon runtime.
type WorkerRunActivator interface {
	ActivateWorkerRun(context.Context, *execution.Execution)
}

// WorkerRunActivatorFunc adapts a function to WorkerRunActivator.
type WorkerRunActivatorFunc func(context.Context, *execution.Execution)

// ActivateWorkerRun implements WorkerRunActivator.
func (f WorkerRunActivatorFunc) ActivateWorkerRun(ctx context.Context, run *execution.Execution) {
	if f != nil {
		f(ctx, run)
	}
}
