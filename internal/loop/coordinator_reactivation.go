package loop

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
)

// CoordinatorReactivationRequest atomically returns a parked non-Goal Run to execution.
type CoordinatorReactivationRequest struct {
	Run           Run
	Cause         TransitionCause
	Actor         actor.Context
	Decisions     []GateDecisionRecord
	ReactivatedAt time.Time
}

// CoordinatorReactivationResult identifies the durable coordinator wake reserved by reactivation.
type CoordinatorReactivationResult struct {
	Run execution.Execution
}

// CoordinatorControlStore owns atomic non-Goal control reactivation.
type CoordinatorControlStore interface {
	ReactivateLoopCoordinator(
		context.Context,
		*CoordinatorReactivationRequest,
	) (CoordinatorReactivationResult, error)
}

// CoordinatorRunActivator starts a committed coordinator wake.
type CoordinatorRunActivator interface {
	ActivateCoordinatorRun(context.Context, *execution.Execution)
}

// CoordinatorRunActivatorFunc adapts a function to CoordinatorRunActivator.
type CoordinatorRunActivatorFunc func(context.Context, *execution.Execution)

// ActivateCoordinatorRun implements CoordinatorRunActivator.
func (f CoordinatorRunActivatorFunc) ActivateCoordinatorRun(ctx context.Context, run *execution.Execution) {
	if f != nil {
		f(ctx, run)
	}
}
