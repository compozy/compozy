package globaldb

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
)

func applyCoordinatorBoundaryWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	current *execution.Execution,
	state *coordinatorBoundaryState,
	finalizer looppkg.GenerationStateFinalizer,
) (looppkg.CoordinatorCompletionResult, error) {
	contextPayload, err := coordinatorResultContext(state.loopRun, state.loopRun.Generation, state.loopRun.Status)
	if err != nil {
		return looppkg.CoordinatorCompletionResult{}, err
	}
	result := looppkg.CoordinatorCompletionResult{
		LoopRunID:  strings.TrimSpace(state.snapshot.LoopRunID),
		Context:    contextPayload,
		TokensUsed: state.tokensUsed,
	}
	err = dispatchCoordinatorBoundaryWithExecutor(ctx, exec, mutation, current, state, finalizer, &result)
	return result, err
}

func dispatchCoordinatorBoundaryWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	current *execution.Execution,
	state *coordinatorBoundaryState,
	finalizer looppkg.GenerationStateFinalizer,
	result *looppkg.CoordinatorCompletionResult,
) error {
	loopRun := state.loopRun
	budgetExceeded := loopBudgetExceeded(
		loopRun, state.tokensUsed, mutation.At, coordinatorPlanHasParkedOutputs(&mutation.Plan),
	)
	switch {
	case loopRun.Status == looppkg.StatusWatching && mutation.Plan.Terminal != nil:
		return applyCoordinatorTerminalBoundary(ctx, exec, mutation, state.snapshot, loopRun, result)
	case loopRun.Status == looppkg.StatusWatching && coordinatorPlanHasContinuation(&mutation.Plan):
		return applyCoordinatorWatchReadyBoundaryWithExecutor(
			ctx, exec, mutation, current, state, finalizer, result,
		)
	case loopRun.Status != looppkg.StatusRunning:
		return applyCoordinatorYieldBoundary(ctx, exec, state.snapshot, result)
	case shouldDeferCoordinatorBoundary(&mutation.Plan, &loopRun, budgetExceeded):
		return applyCoordinatorYieldBoundary(ctx, exec, state.snapshot, result)
	case shouldApplyCoordinatorBudgetExceededBoundary(&mutation.Plan, budgetExceeded):
		return applyCoordinatorBudgetExceededBoundaryWithExecutor(
			ctx, exec, mutation, current, state, finalizer, result,
		)
	case mutation.Plan.Terminal != nil:
		return applyCoordinatorTerminalBoundary(ctx, exec, mutation, state.snapshot, loopRun, result)
	case mutation.Plan.Yield:
		return applyCoordinatorYieldBoundary(ctx, exec, state.snapshot, result)
	case loopRun.PauseRequested && loopRun.Status == looppkg.StatusRunning:
		return applyCoordinatorPauseBoundary(ctx, exec, mutation, state.snapshot, loopRun, result)
	default:
		return applyCoordinatorContinueBoundaryWithExecutor(
			ctx, exec, mutation, current, state, finalizer, result,
		)
	}
}

func applyCoordinatorYieldBoundary(
	ctx context.Context,
	exec globalSQLExecutor,
	snapshot looppkg.GenerationSnapshot,
	result *looppkg.CoordinatorCompletionResult,
) error {
	if snapshot.Generation > 0 {
		if err := updateLoopGenerationWithExecutor(ctx, exec, result.LoopRunID, snapshot.Generation); err != nil {
			return err
		}
		if err := updateCoordinatorResultContext(result, snapshot.Generation, ""); err != nil {
			return err
		}
	}
	return nil
}

func applyCoordinatorPauseBoundary(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	snapshot looppkg.GenerationSnapshot,
	loopRun looppkg.Run,
	result *looppkg.CoordinatorCompletionResult,
) error {
	if err := updateLoopBoundaryStatusWithExecutor(
		ctx, exec, loopRun, looppkg.StatusPaused, looppkg.TransitionCausePauseBoundary,
		mutation.At, snapshot.Generation,
	); err != nil {
		return err
	}
	if err := updateCoordinatorResultContext(result, snapshot.Generation, looppkg.StatusPaused); err != nil {
		return err
	}
	result.Paused = true
	return nil
}

func applyCoordinatorWatchReadyBoundaryWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	current *execution.Execution,
	state *coordinatorBoundaryState,
	finalizer looppkg.GenerationStateFinalizer,
	result *looppkg.CoordinatorCompletionResult,
) error {
	if err := updateLoopBoundaryStatusWithExecutor(
		ctx, exec, state.loopRun, looppkg.StatusRunning, looppkg.TransitionCauseWatchPoll,
		mutation.At, state.snapshot.Generation,
	); err != nil {
		return err
	}
	if err := updateCoordinatorResultContext(result, state.snapshot.Generation, looppkg.StatusRunning); err != nil {
		return err
	}
	return applyCoordinatorContinueBoundaryWithExecutor(ctx, exec, mutation, current, state, finalizer, result)
}

func applyCoordinatorBudgetExceededBoundaryWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	current *execution.Execution,
	state *coordinatorBoundaryState,
	finalizer looppkg.GenerationStateFinalizer,
	result *looppkg.CoordinatorCompletionResult,
) error {
	if state.loopRun.BudgetApprovalSeq > 0 {
		consumed, err := consumeLoopBudgetApprovalWithExecutor(ctx, exec, state.loopRun.ID)
		if err != nil {
			return err
		}
		if consumed {
			return applyCoordinatorContinueBoundaryWithExecutor(
				ctx, exec, mutation, current, state, finalizer, result,
			)
		}
	}
	return applyCoordinatorBudgetBoundary(ctx, exec, mutation, state.snapshot, state.loopRun, result)
}

func applyCoordinatorContinueBoundaryWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	current *execution.Execution,
	state *coordinatorBoundaryState,
	finalizer looppkg.GenerationStateFinalizer,
	result *looppkg.CoordinatorCompletionResult,
) error {
	enqueued, remapped, err := reserveCoordinatorPlanExecutionsWithExecutor(
		ctx, exec, &mutation.Plan, current, mutation.Actor.Origin, mutation.At,
	)
	if err != nil {
		return err
	}
	snapshot := state.snapshot
	if state.postReserveSnapshot != nil {
		if err := remapSnapshotOutputExecutionIDs(state.postReserveSnapshot, remapped); err != nil {
			return err
		}
		if err := finalizer.WriteGenerationSnapshot(ctx, exec, *state.postReserveSnapshot); err != nil {
			return err
		}
		if err := applyCoordinatorGenerationSnapshotIntentsWithExecutor(
			ctx, exec, state.loopRun, *state.postReserveSnapshot, mutation.At,
		); err != nil {
			return err
		}
		quarantinedContinuations := quarantinedLoopContinuationOutputs(state.postReserveSnapshot)
		if len(quarantinedContinuations) == 0 || len(mutation.Plan.NodeCells) > 0 {
			snapshot = *state.postReserveSnapshot
		}
	}
	result.EnqueuedExecutions = enqueued
	return applyCoordinatorYieldBoundary(ctx, exec, snapshot, result)
}

func remapSnapshotOutputExecutionIDs(
	snapshot *looppkg.GenerationSnapshot,
	remapped map[string]string,
) error {
	if snapshot == nil || len(remapped) == 0 {
		return nil
	}
	payload, err := looppkg.GenerationSnapshotPayloadFrom(snapshot.Payload)
	if err != nil {
		return err
	}
	changed := false
	for i := range payload.Outputs {
		if nextID, ok := remapped[payload.Outputs[i].ExecutionID]; ok {
			payload.Outputs[i].ExecutionID = nextID
			changed = true
		}
	}
	if changed {
		snapshot.Payload = payload
	}
	return nil
}

func applyCoordinatorBudgetBoundary(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	snapshot looppkg.GenerationSnapshot,
	loopRun looppkg.Run,
	result *looppkg.CoordinatorCompletionResult,
) error {
	budgetStatus := looppkg.StatusExhausted
	if loopRun.BudgetOnExceeded == dsl.BudgetExceededEscalate {
		budgetStatus = looppkg.StatusNeedsApproval
	}
	payload, err := looppkg.GenerationSnapshotPayloadFrom(snapshot.Payload)
	if err != nil {
		return err
	}
	if err := updateLoopBoundaryStatusWithEffects(
		ctx, exec, loopRun, budgetStatus, looppkg.TransitionCauseBudget,
		mutation.At, snapshot.Generation, nil, nil, payload.BoundaryEffects[budgetStatus],
	); err != nil {
		return err
	}
	if budgetStatus == looppkg.StatusNeedsApproval {
		if err := activateLoopApprovalWithExecutor(ctx, exec, loopRun.ID, looppkg.BudgetGateID, nil, true); err != nil {
			return err
		}
		if err := appendLoopNeedsApprovalEventWithExecutor(
			ctx, exec, loopRun, looppkg.BudgetGateID, snapshot.Generation,
			"Budget approval requested", "",
			[]map[string]string{
				loopApprovalFact("Tokens used", fmt.Sprintf("%d", loopRun.TokensUsed)),
				loopApprovalFact("Token budget", fmt.Sprintf("%d", loopRun.BudgetTokens)),
				loopApprovalFact("Wall-clock budget", fmt.Sprintf("%ds", loopRun.BudgetWallSec)),
			},
			mutation.At,
		); err != nil {
			return err
		}
	}
	if budgetStatus.Terminal() {
		if err := sweepOrphanedLoopOutputBlobsWithExecutor(ctx, exec); err != nil {
			return err
		}
	}
	if err := updateCoordinatorResultContext(result, snapshot.Generation, budgetStatus); err != nil {
		return err
	}
	result.Terminal = loopStatusIsTerminalOrApproval(budgetStatus)
	return nil
}

func applyCoordinatorTerminalBoundary(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	snapshot looppkg.GenerationSnapshot,
	loopRun looppkg.Run,
	result *looppkg.CoordinatorCompletionResult,
) error {
	terminalStatus := looppkg.Status(mutation.Plan.Terminal.Status)
	if !terminalStatus.Valid() {
		return fmt.Errorf(
			"%w: coordinator terminal status is invalid: %q",
			execution.ErrValidation,
			mutation.Plan.Terminal.Status,
		)
	}
	cause := looppkg.TransitionCause(strings.TrimSpace(mutation.Plan.Terminal.Cause))
	if strings.TrimSpace(string(cause)) == "" {
		cause = looppkg.TransitionCauseContract
	}
	payload, err := looppkg.GenerationSnapshotPayloadFrom(snapshot.Payload)
	if err != nil {
		return err
	}
	if err := updateLoopBoundaryStatusWithEffects(
		ctx, exec, loopRun, terminalStatus, cause, mutation.At, snapshot.Generation,
		nil, mutation.Plan.Terminal, payload.BoundaryEffects[terminalStatus],
	); err != nil {
		return err
	}
	if terminalStatus == looppkg.StatusNeedsApproval {
		if err := activateCoordinatorHumanApproval(ctx, exec, mutation, snapshot.Generation, loopRun); err != nil {
			return err
		}
	}
	if terminalStatus.Terminal() {
		if err := sweepOrphanedLoopOutputBlobsWithExecutor(ctx, exec); err != nil {
			return err
		}
	}
	if err := updateCoordinatorResultContext(result, snapshot.Generation, terminalStatus); err != nil {
		return err
	}
	result.Terminal = loopStatusIsTerminalOrApproval(terminalStatus)
	return nil
}

func activateCoordinatorHumanApproval(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	generation int,
	loopRun looppkg.Run,
) error {
	gateID := looppkg.NodeID(strings.TrimSpace(mutation.Plan.Terminal.GateID))
	if gateID == "" {
		return fmt.Errorf("%w: coordinator terminal gate_id is required for needs-approval", execution.ErrValidation)
	}
	criteria, err := activeHumanCriteriaFromTerminal(mutation.Plan.Terminal)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(criteria)
	if err != nil {
		return fmt.Errorf("store: marshal active human criteria: %w", err)
	}
	if err := activateLoopApprovalWithExecutor(ctx, exec, loopRun.ID, gateID, encoded, false); err != nil {
		return err
	}
	prompts := make([]string, 0, len(criteria))
	for _, criterion := range criteria {
		if prompt := strings.TrimSpace(criterion.Prompt); prompt != "" {
			prompts = append(prompts, prompt)
		}
	}
	return appendLoopNeedsApprovalEventWithExecutor(
		ctx, exec, loopRun, gateID, generation, "Human approval requested",
		strings.Join(prompts, "\n\n"),
		[]map[string]string{
			loopApprovalFact("Gate", string(gateID)),
			loopApprovalFact("Criteria", fmt.Sprintf("%d", len(criteria))),
		},
		mutation.At,
	)
}

func applyCoordinatorRunStopsWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	specs []looppkg.CoordinatorStopSpec,
	now time.Time,
) error {
	stoppedAny := false
	for _, spec := range specs {
		normalized := spec.Normalize()
		child, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(normalized.LoopRunID))
		if err != nil {
			return err
		}
		if child.Status.Terminal() {
			continue
		}
		if err := updateLoopBoundaryStatusWithEffects(
			ctx, exec, child, looppkg.StatusFailed, looppkg.TransitionCauseContract,
			now, child.Generation, nil, nil, nil,
		); err != nil {
			return err
		}
		stoppedAny = true
	}
	if stoppedAny {
		return sweepOrphanedLoopOutputBlobsWithExecutor(ctx, exec)
	}
	return nil
}

func validateCoordinatorParentClosesWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	parentRunID looppkg.RunID,
	plan *looppkg.CoordinatorCompletionPlan,
) error {
	if len(plan.ParentCloses) == 0 {
		return nil
	}
	if plan.Terminal == nil {
		return fmt.Errorf("%w: parent-close actions require a terminal parent", execution.ErrValidation)
	}
	for _, raw := range plan.ParentCloses {
		spec := raw.Normalize()
		child, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(spec.ChildLoopRunID))
		if err != nil {
			return err
		}
		if child.ParentLoopRunID != parentRunID || spec.ParentLoopRunID != string(parentRunID) {
			return fmt.Errorf(
				"%w: child Loop run %q is not owned by parent %q",
				looppkg.ErrTransitionConflict, child.ID, parentRunID,
			)
		}
		if spec.ParentStatus != strings.TrimSpace(plan.Terminal.Status) {
			return fmt.Errorf(
				"%w: parent-close status %q does not match terminal %q",
				execution.ErrValidation, spec.ParentStatus, plan.Terminal.Status,
			)
		}
	}
	return nil
}
