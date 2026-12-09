package globaldb

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// SetLoopRunPauseRequested updates the durable operator pause intent and its authenticated actor.
func (g *LoopRepo) SetLoopRunPauseRequested(
	ctx context.Context,
	ws looppkg.WorkspaceID,
	runID looppkg.RunID,
	requested bool,
	principal actor.Context,
) error {
	if err := g.checkReady(ctx, "set loop run pause requested"); err != nil {
		return err
	}
	if err := principal.Validate(); err != nil {
		return fmt.Errorf("%w: pause actor: %w", looppkg.ErrValidation, err)
	}
	workspaceID := strings.TrimSpace(string(ws))
	trimmedRunID := strings.TrimSpace(string(runID))
	if trimmedRunID == "" {
		return fmt.Errorf("%w: workspace_id and run_id are required", looppkg.ErrValidation)
	}
	now := g.now()
	return g.withImmediateTransaction(ctx, "set loop run pause requested", func(exec globalSQLExecutor) error {
		changed, err := setLoopRunPauseState(
			ctx,
			exec,
			workspaceID,
			trimmedRunID,
			requested,
			principal,
			now,
		)
		if err != nil || !changed {
			return err
		}
		return projectLoopPauseToGoals(ctx, exec, trimmedRunID, requested, principal, now)
	})
}

func setLoopRunPauseState(
	ctx context.Context,
	exec globalSQLExecutor,
	workspaceID string,
	runID string,
	requested bool,
	principal actor.Context,
	now time.Time,
) (bool, error) {
	q := sqlcgen.New(exec)
	if !requested {
		if err := requireInstanceRunResumable(ctx, q, runID); err != nil {
			return false, err
		}
	}
	expectedPause := 1
	if requested {
		expectedPause = 0
	}
	rows, err := sqlcgen.New(exec).SetLoopRunPauseState(ctx, sqlcgen.SetLoopRunPauseStateParams{
		Requested: int64(boolToInt(requested)), ActorKind: nullString(string(principal.Actor.Kind.Normalize())),
		ActorID: nullString(strings.TrimSpace(principal.Actor.Ref)), RequestedAt: nullableLoopTime(now),
		WorkspaceID: workspaceID, ID: runID, ExpectedPause: int64(expectedPause),
	})
	if err != nil {
		return false, fmt.Errorf("store: set loop run %q pause_requested: %w", runID, err)
	}
	if rows == 1 {
		if requested {
			return true, recordInstanceRunPause(ctx, q, runID, principal, now)
		}
		return true, q.DeleteInstancePausedRun(ctx, runID)
	}
	return equivalentLoopPauseState(ctx, exec, workspaceID, runID, requested, principal)
}

func equivalentLoopPauseState(
	ctx context.Context,
	exec globalSQLExecutor,
	workspaceID string,
	runID string,
	requested bool,
	principal actor.Context,
) (bool, error) {
	row, err := sqlcgen.New(exec).GetLoopRunPauseState(ctx, sqlcgen.GetLoopRunPauseStateParams{
		WorkspaceID: workspaceID, ID: runID,
	})
	if err != nil {
		if err == sql.ErrNoRows {
			return false, fmt.Errorf("%w: %s", looppkg.ErrRunNotFound, runID)
		}
		return false, fmt.Errorf("store: load loop run %q pause state: %w", runID, err)
	}
	if row.Status != string(looppkg.StatusRunning) {
		return false, fmt.Errorf(
			"%w: loop run %q status changed to %q",
			looppkg.ErrTransitionConflict,
			runID,
			row.Status,
		)
	}
	if !requested && row.PauseRequested == 0 {
		return false, nil
	}
	if requested && row.PauseRequested == 1 && row.ControlActorKind.Valid && row.ControlActorID.Valid &&
		strings.TrimSpace(row.ControlActorKind.String) == string(principal.Actor.Kind.Normalize()) &&
		strings.TrimSpace(row.ControlActorID.String) == strings.TrimSpace(principal.Actor.Ref) {
		return false, nil
	}
	return false, fmt.Errorf("%w: loop run %q pause writer changed", looppkg.ErrTransitionConflict, runID)
}

func projectLoopPauseToGoals(ctx context.Context, exec globalSQLExecutor, runID string,
	requested bool, principal actor.Context, now time.Time) error {
	if err := sqlcgen.New(exec).ProjectLoopPauseToGoalCheckpoints(
		ctx,
		sqlcgen.ProjectLoopPauseToGoalCheckpointsParams{
			Requested: boolToInt(requested), ActorKind: nullString(string(principal.Actor.Kind.Normalize())),
			ActorID: nullString(strings.TrimSpace(principal.Actor.Ref)), RequestedAt: nullableLoopTime(now),
			UpdatedAt: now, LoopRunID: runID,
		},
	); err != nil {
		return fmt.Errorf("store: project loop pause intent to Goal checkpoints: %w", err)
	}
	return nil
}
