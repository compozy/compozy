package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type loopCoordinatorCandidate struct {
	loopRunID   string
	workspaceID string
	loopName    string
	generation  int
}

func oldestQueuedLoopRunReadyForPromotion(
	ctx context.Context,
	exec globalSQLExecutor,
	workspaceID string,
	profileID string,
	loopName string,
) (*loopCoordinatorCandidate, error) {
	if loopName == "" {
		return nil, nil
	}
	row, err := sqlcgen.New(exec).OldestQueuedLoopRunReadyForPromotion(
		ctx,
		sqlcgen.OldestQueuedLoopRunReadyForPromotionParams{
			WorkspaceID: workspaceID,
			ProfileID:   strings.TrimSpace(profileID),
			LoopName:    loopName,
		},
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf(
			"store: find queued loop promotion candidate for %q/%q: %w", workspaceID, loopName, err,
		)
	}
	return &loopCoordinatorCandidate{
		loopRunID:   row.ID,
		workspaceID: row.WorkspaceID,
		loopName:    row.LoopName,
		generation:  int(row.Generation),
	}, nil
}

func (g *LoopRepo) reconcileMissingRunningLoopCoordinators(
	ctx context.Context,
	exec globalSQLExecutor,
	origin actor.Origin,
	now time.Time,
) ([]execution.Execution, error) {
	missing, err := loopRunsMissingActiveCoordinator(ctx, exec)
	if err != nil {
		return nil, err
	}
	enqueued := make([]execution.Execution, 0, len(missing))
	for _, candidate := range missing {
		current, err := getLoopRunByIDWithExecutor(ctx, exec, loop.RunID(strings.TrimSpace(candidate.loopRunID)))
		if err != nil {
			return nil, err
		}
		generation := candidate.generation + 1
		previousExecID, err := lastCoordinatorExecutionIDForLoopRun(ctx, exec, string(current.ID))
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		created, added, err := g.reserveLoopCoordinatorExecutionWithExecutor(
			ctx,
			exec,
			current,
			origin,
			now,
			"",
			loopCoordinatorRecoveryIdempotencyKey(current.ID, generation, previousExecID),
		)
		if err != nil {
			return nil, err
		}
		if added {
			enqueued = append(enqueued, created)
		}
	}
	return enqueued, nil
}

func (g *LoopRepo) promoteQueuedLoopCoordinators(
	ctx context.Context,
	exec globalSQLExecutor,
	origin actor.Origin,
	now time.Time,
) ([]execution.Execution, error) {
	promotable, err := queuedLoopRunsReadyForPromotion(ctx, exec)
	if err != nil {
		return nil, err
	}
	enqueued := make([]execution.Execution, 0, len(promotable))
	for _, candidate := range promotable {
		created, added, err := g.promoteQueuedLoopCoordinator(ctx, exec, candidate, origin, now)
		if err != nil {
			return nil, err
		}
		if added {
			enqueued = append(enqueued, created)
		}
	}
	return enqueued, nil
}

func (g *LoopRepo) promoteQueuedLoopCoordinator(
	ctx context.Context,
	exec globalSQLExecutor,
	candidate loopCoordinatorCandidate,
	origin actor.Origin,
	now time.Time,
) (execution.Execution, bool, error) {
	current, err := getLoopRunByIDWithExecutor(ctx, exec, loop.RunID(strings.TrimSpace(candidate.loopRunID)))
	if err != nil {
		return execution.Execution{}, false, err
	}
	if err := updateLoopBoundaryStatusWithExecutor(
		ctx, exec, current, loop.StatusRunning, loop.TransitionCausePromote, now, candidate.generation,
	); err != nil {
		return execution.Execution{}, false, err
	}
	generation := candidate.generation + 1
	return g.reserveLoopCoordinatorExecutionWithExecutor(
		ctx,
		exec,
		current,
		origin,
		now,
		loopCoordinatorRunID(current.ID, generation),
		loopCoordinatorIdempotencyKey(current.ID, generation),
	)
}

func loopRunsMissingActiveCoordinator(
	ctx context.Context,
	exec globalSQLExecutor,
) ([]loopCoordinatorCandidate, error) {
	rows, err := sqlcgen.New(exec).ListLoopRunsMissingActiveCoordinator(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list running loops missing coordinator: %w", err)
	}
	candidates := make([]loopCoordinatorCandidate, 0, len(rows))
	for _, row := range rows {
		candidates = append(candidates, loopCoordinatorCandidate{loopRunID: row.ID, generation: int(row.Generation)})
	}
	return candidates, nil
}

func queuedLoopRunsReadyForPromotion(
	ctx context.Context,
	exec globalSQLExecutor,
) ([]loopCoordinatorCandidate, error) {
	rows, err := sqlcgen.New(exec).ListQueuedLoopRunsReadyForPromotion(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list queued loops ready for promotion: %w", err)
	}
	candidates := make([]loopCoordinatorCandidate, 0, len(rows))
	for _, row := range rows {
		candidates = append(candidates, loopCoordinatorCandidate{
			loopRunID:   row.ID,
			workspaceID: row.WorkspaceID,
			loopName:    row.LoopName,
			generation:  int(row.Generation),
		})
	}
	return candidates, nil
}

func lastCoordinatorExecutionIDForLoopRun(
	ctx context.Context,
	exec globalSQLExecutor,
	loopRunID string,
) (string, error) {
	execID, err := sqlcgen.New(exec).GetLastCoordinatorExecutionIDForLoopRun(ctx, strings.TrimSpace(loopRunID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		return "", fmt.Errorf("store: find last coordinator execution for loop run %q: %w", loopRunID, err)
	}
	return strings.TrimSpace(execID), nil
}

func errorsIsNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
