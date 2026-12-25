package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type loopCoordinatorCandidate struct {
	promote     bool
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

func (g *LoopRepo) recoverLoopCandidate(
	ctx context.Context,
	exec globalSQLExecutor,
	candidate loopCoordinatorCandidate,
	origin actor.Origin,
	now time.Time,
) (execution.Execution, bool, error) {
	// A failed reservation must also undo its promotion without discarding other runs.
	if _, err := exec.ExecContext(ctx, "SAVEPOINT loop_recovery"); err != nil {
		return execution.Execution{}, false, fmt.Errorf("store: begin Loop recovery: %w", err)
	}
	recoverOne := g.restoreMissingCoordinator
	if candidate.promote {
		recoverOne = g.promoteQueuedLoopCoordinator
	}
	created, added, err := recoverOne(ctx, exec, candidate, origin, now)
	if err != nil {
		if ctx.Err() != nil {
			return execution.Execution{}, false, ctx.Err()
		}
		if _, rollbackErr := exec.ExecContext(ctx, "ROLLBACK TO loop_recovery"); rollbackErr != nil {
			return execution.Execution{}, false, errors.Join(err, rollbackErr)
		}
		slog.WarnContext(
			ctx,
			"globaldb: cannot recover Loop coordinator",
			"loop_run_id",
			candidate.loopRunID,
			"error",
			err,
		)
		added = false
	}
	if _, releaseErr := exec.ExecContext(ctx, "RELEASE loop_recovery"); releaseErr != nil {
		return execution.Execution{}, false, errors.Join(err, releaseErr)
	}
	return created, added, nil
}

func (g *LoopRepo) restoreMissingCoordinator(
	ctx context.Context,
	exec globalSQLExecutor,
	candidate loopCoordinatorCandidate,
	origin actor.Origin,
	now time.Time,
) (execution.Execution, bool, error) {
	current, err := getLoopRunByIDWithExecutor(ctx, exec, loop.RunID(candidate.loopRunID))
	if err != nil {
		return execution.Execution{}, false, err
	}
	previousExecID, err := lastCoordinatorExecutionIDForLoopRun(ctx, exec, string(current.ID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return execution.Execution{}, false, err
	}
	return g.reserveLoopCoordinatorExecutionWithExecutor(
		ctx, exec, current, origin, now, "",
		loopCoordinatorRecoveryIdempotencyKey(current.ID, candidate.generation+1, previousExecID),
	)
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
	profileID string,
) ([]loopCoordinatorCandidate, error) {
	rows, err := sqlcgen.New(exec).ListLoopRunsMissingActiveCoordinator(ctx, profileID)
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
	profileID string,
) ([]loopCoordinatorCandidate, error) {
	rows, err := sqlcgen.New(exec).ListQueuedLoopRunsReadyForPromotion(ctx, profileID)
	if err != nil {
		return nil, fmt.Errorf("store: list queued loops ready for promotion: %w", err)
	}
	candidates := make([]loopCoordinatorCandidate, 0, len(rows))
	for _, row := range rows {
		candidates = append(candidates, loopCoordinatorCandidate{
			promote:     true,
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
