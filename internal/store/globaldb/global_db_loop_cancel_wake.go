package globaldb

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

func (g *LoopRepo) reserveCancellationCoordinator(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	mutation looppkg.CancellationMutation,
) (*execution.Execution, error) {
	coordinator, err := g.reserveOrReuseOpenLoopCoordinatorExecutionWithExecutor(
		ctx,
		exec,
		run,
		cancellationWakeOrigin(),
		mutation.RequestedAt.UTC(),
		cancellationWakeIdempotencyKey(mutation),
	)
	if err != nil {
		return nil, err
	}
	return &coordinator, nil
}

func cancellationWakeOrigin() actor.Origin {
	return actor.Origin{
		Kind: actor.OriginKindDaemon,
		Ref:  "loop.cancellation:cancel",
	}
}

func cancellationWakeIdempotencyKey(mutation looppkg.CancellationMutation) string {
	target := "run:" + string(mutation.RunID)
	if mutation.NodeID != "" {
		target = "node:" + string(mutation.NodeID)
	}
	return fmt.Sprintf(
		"loop.cancel.%s.%s.%s.%d",
		mutation.RunID,
		target,
		"cancel",
		mutation.RequestedAt.UTC().UnixNano(),
	)
}
