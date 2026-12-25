package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const loopCoordinatorActorRef = "loop-coordinator"

func (g *LoopRepo) reserveLoopCoordinatorExecutionWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	origin actor.Origin,
	now time.Time,
	executionID string,
	idempotencyKey string,
) (execution.Execution, bool, error) {
	return reserveLoopCoordinatorExecution(ctx, exec, run, origin, now, executionID, idempotencyKey)
}

func reserveLoopCoordinatorExecution(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	origin actor.Origin,
	now time.Time,
	executionID string,
	idempotencyKey string,
) (execution.Execution, bool, error) {
	execID := strings.TrimSpace(executionID)
	if execID == "" {
		generated, err := store.NewID("exec")
		if err != nil {
			return execution.Execution{}, false, fmt.Errorf("store: generate loop coordinator execution id: %w", err)
		}
		execID = generated
	}
	res := execution.Reservation{
		ReadScope:      actor.ReadScope{ProfileID: strings.TrimSpace(run.ProfileID)},
		WorkspaceID:    string(run.WorkspaceID),
		RunID:          string(run.ID),
		ExecutionID:    execID,
		Kind:           execution.KindCoordinator,
		Origin:         origin,
		IdempotencyKey: strings.TrimSpace(idempotencyKey),
		QueuedAt:       now.UTC(),
	}
	reserved, created, err := reserveLoopExecutionWithExecutor(ctx, exec, &res)
	if err != nil {
		return execution.Execution{}, false, err
	}
	if !reserved.Existing {
		trackLoopReservation(exec, &created)
	}
	return created, !reserved.Existing, nil
}

func (g *LoopRepo) reserveOrReuseOpenLoopCoordinatorExecutionWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	origin actor.Origin,
	now time.Time,
	idempotencyKey string,
) (execution.Execution, error) {
	return reserveOrReuseOpenLoopCoordinatorExecution(ctx, exec, run, origin, now, idempotencyKey)
}

func reserveOrReuseOpenLoopCoordinatorExecution(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	origin actor.Origin,
	now time.Time,
	idempotencyKey string,
) (execution.Execution, error) {
	openID, err := findOpenCoordinatorExecutionIDWithExecutor(ctx, exec, string(run.ID))
	if err != nil {
		return execution.Execution{}, err
	}
	if openID != "" {
		return getLoopExecutionByIDWithExecutor(ctx, exec, openID)
	}
	created, _, err := reserveLoopCoordinatorExecution(
		ctx, exec, run, origin, now, "", idempotencyKey,
	)
	if err == nil {
		return created, nil
	}
	if !errors.Is(err, execution.ErrConflict) {
		return execution.Execution{}, err
	}
	openID, lookupErr := findOpenCoordinatorExecutionIDWithExecutor(ctx, exec, string(run.ID))
	if lookupErr != nil || openID == "" {
		if lookupErr != nil {
			return execution.Execution{}, lookupErr
		}
		return execution.Execution{}, err
	}
	return getLoopExecutionByIDWithExecutor(ctx, exec, openID)
}

func findOpenCoordinatorExecutionIDWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	loopRunID string,
) (string, error) {
	id, err := sqlcgen.New(exec).FindOpenCoordinatorExecutionID(ctx, strings.TrimSpace(loopRunID))
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: find open coordinator execution for loop %q: %w", loopRunID, err)
	}
	return strings.TrimSpace(id), nil
}

func loopCoordinatorRunID(loopRunID looppkg.RunID, generation int) string {
	return fmt.Sprintf("run.loop.%s.g%d.coordinator", strings.TrimSpace(string(loopRunID)), generation)
}

func loopCoordinatorIdempotencyKey(loopRunID looppkg.RunID, generation int) string {
	return fmt.Sprintf("loop.coordinator.%s.%d", strings.TrimSpace(string(loopRunID)), generation)
}

func loopCoordinatorRecoveryIdempotencyKey(
	loopRunID looppkg.RunID,
	generation int,
	previousExecutionID string,
) string {
	return fmt.Sprintf(
		"loop.coordinator.recovery.%s.%d.%s",
		strings.TrimSpace(string(loopRunID)),
		generation,
		strings.TrimSpace(previousExecutionID),
	)
}

func loopCoordinatorStartOrigin() actor.Origin {
	return actor.Origin{Kind: actor.OriginKindDaemon, Ref: loopCoordinatorActorRef}
}
