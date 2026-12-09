package globaldb

import (
	"context"
	"fmt"
	"strings"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func updateLoopBoundaryStatusWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	current looppkg.Run,
	to looppkg.Status,
	cause looppkg.TransitionCause,
	at time.Time,
	generation int,
) error {
	return updateLoopBoundaryStatusWithEffects(ctx, exec, current, to, cause, at, generation, nil, nil, nil)
}

func updateLoopBoundaryStatusWithFailure(
	ctx context.Context,
	exec globalSQLExecutor,
	current looppkg.Run,
	to looppkg.Status,
	cause looppkg.TransitionCause,
	at time.Time,
	generation int,
	failure *execution.CoordinatorFailure,
) error {
	return updateLoopBoundaryStatusWithEffects(ctx, exec, current, to, cause, at, generation, failure, nil, nil)
}

func updateLoopBoundaryStatusWithEffects(
	ctx context.Context,
	exec globalSQLExecutor,
	current looppkg.Run,
	to looppkg.Status,
	cause looppkg.TransitionCause,
	at time.Time,
	generation int,
	failure *execution.CoordinatorFailure,
	terminal *looppkg.CoordinatorTerminal,
	effects []looppkg.RenderedEffectIntent,
) error {
	if current.Status == to {
		return updateLoopGenerationWithExecutor(ctx, exec, string(current.ID), generation)
	}
	if !to.Valid() {
		return fmt.Errorf("%w: loop status is invalid: %q", looppkg.ErrValidation, to)
	}
	if strings.TrimSpace(string(cause)) == "" {
		return fmt.Errorf("%w: transition cause is required", looppkg.ErrValidation)
	}
	completionPartial, err := loopBoundaryCompletionPartial(ctx, exec, current.ID, generation, to.Terminal())
	if err != nil {
		return err
	}
	affected, err := sqlcgen.New(exec).TransitionLoopCoordinatorBoundary(
		ctx,
		sqlcgen.TransitionLoopCoordinatorBoundaryParams{
			ToStatus:            string(to),
			Generation:          int64(generation),
			NeedsApprovalStatus: string(looppkg.StatusNeedsApproval),
			CompletionPartial:   completionPartial,
			CompletedAt:         completedAtForLoopStatus(to, at),
			ID:                  string(current.ID),
			FromStatus:          string(current.Status),
		},
	)
	if err != nil {
		return fmt.Errorf("store: transition loop run %q at coordinator boundary: %w", current.ID, err)
	}
	if affected == 0 {
		return fmt.Errorf(
			"%w: run_id=%s from=%s to=%s", looppkg.ErrTransitionConflict, current.ID, current.Status, to,
		)
	}
	if err := appendLoopRunStatusEventWithFailureAndEffects(
		ctx, exec, current.ID, current.WorkspaceID, current.Status, to, cause, failure, terminal, effects, at,
	); err != nil {
		return err
	}
	if !to.Terminal() {
		return nil
	}
	terminalCause, err := terminalCauseForLoopStatus(to)
	if err != nil {
		return err
	}
	_, err = settleLoopRunTerminal(ctx, exec, string(current.ID), terminalCause)
	return err
}

func loopBoundaryCompletionPartial(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
	generation int,
	terminal bool,
) (int64, error) {
	if !terminal {
		return 0, nil
	}
	var completionPartial int64
	if err := exec.QueryRowContext(
		ctx,
		`SELECT EXISTS(SELECT 1 FROM loop_generation_outputs
		 WHERE loop_run_id = ? AND generation = ? AND status = 'partial')`,
		runID,
		generation,
	).Scan(&completionPartial); err != nil {
		return 0, fmt.Errorf("store: inspect partial Loop completion: %w", err)
	}
	return completionPartial, nil
}

func updateLoopGenerationWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	loopRunID string,
	generation int,
) error {
	if generation <= 0 {
		return nil
	}
	affected, err := sqlcgen.New(exec).UpdateLoopRunGeneration(ctx, sqlcgen.UpdateLoopRunGenerationParams{
		Generation: int64(generation),
		ID:         loopRunID,
	})
	if err != nil {
		return fmt.Errorf("store: update loop run %q generation: %w", loopRunID, err)
	}
	if affected == 0 {
		return fmt.Errorf("store: loop run %q: %w", loopRunID, looppkg.ErrRunNotFound)
	}
	return nil
}

func consumeLoopBudgetApprovalWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
) (bool, error) {
	affected, err := sqlcgen.New(exec).ConsumeLoopBudgetApproval(ctx, string(runID))
	if err != nil {
		return false, fmt.Errorf("store: consume loop run %q budget approval: %w", runID, err)
	}
	return affected > 0, nil
}

func loopBudgetExceeded(run looppkg.Run, tokensUsed int64, now time.Time, wallClockParked bool) bool {
	if run.BudgetTokens > 0 && tokensUsed >= int64(run.BudgetTokens) {
		return true
	}
	if wallClockParked || run.BudgetWallSec <= 0 || run.StartedAt.IsZero() {
		return false
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return !now.UTC().Before(run.StartedAt.UTC().Add(time.Duration(run.BudgetWallSec) * time.Second))
}

func coordinatorPlanHasParkedOutputs(plan *looppkg.CoordinatorCompletionPlan) bool {
	payload, err := looppkg.GenerationSnapshotPayloadFrom(plan.Snapshot.Payload)
	if err != nil {
		return false
	}
	for i := range payload.Outputs {
		if looppkg.GenerationOutputStatusParked(payload.Outputs[i].Status) {
			return true
		}
	}
	return false
}

func shouldApplyCoordinatorBudgetExceededBoundary(
	plan *looppkg.CoordinatorCompletionPlan,
	budgetExceeded bool,
) bool {
	return !plan.Yield && plan.Terminal == nil && budgetExceeded
}

func coordinatorPlanHasContinuation(plan *looppkg.CoordinatorCompletionPlan) bool {
	return len(plan.NodeExecutions) > 0 || plan.NextCoordinator != nil
}

func shouldDeferCoordinatorBoundary(
	plan *looppkg.CoordinatorCompletionPlan,
	loopRun *looppkg.Run,
	budgetExceeded bool,
) bool {
	if !plan.GenerationInFlight {
		return false
	}
	return plan.Terminal != nil || budgetExceeded || loopRun.PauseRequested
}

func loopStatusIsTerminalOrApproval(status looppkg.Status) bool {
	switch status {
	case looppkg.StatusDone, looppkg.StatusNoOp, looppkg.StatusBlocked,
		looppkg.StatusFailed, looppkg.StatusExhausted, looppkg.StatusStalled,
		looppkg.StatusCanceled, looppkg.StatusNeedsApproval:
		return true
	default:
		return false
	}
}
