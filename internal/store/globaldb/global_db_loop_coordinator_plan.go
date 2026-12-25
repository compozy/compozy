package globaldb

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var (
	_ looppkg.CoordinatorPlanStore = (*LoopExecutionRepo)(nil)
	_ looppkg.CoordinatorPlanStore = (*GlobalDB)(nil)
)

type coordinatorBoundaryState struct {
	snapshot            looppkg.GenerationSnapshot
	postReserveSnapshot *looppkg.GenerationSnapshot
	loopRun             looppkg.Run
	tokensUsed          int64
}

type reservedCoordinatorWake struct {
	spec        looppkg.CoordinatorWakeSpec
	executionID string
}

// ApplyLoopCoordinatorPlan atomically settles one claimed coordinator execution and applies
// its Loop generation snapshot, cell state, next-action reservations, and boundary transitions.
func (g *LoopExecutionRepo) ApplyLoopCoordinatorPlan(
	ctx context.Context,
	mutation *looppkg.CoordinatorPlanMutation,
	finalizer looppkg.GenerationStateFinalizer,
) (looppkg.CoordinatorCompletionResult, error) {
	if err := g.checkReady(ctx, "apply loop coordinator plan"); err != nil {
		return looppkg.CoordinatorCompletionResult{}, err
	}
	if mutation == nil || finalizer == nil {
		return looppkg.CoordinatorCompletionResult{}, fmt.Errorf(
			"%w: coordinator plan mutation and generation finalizer are required",
			execution.ErrValidation,
		)
	}
	normalized, err := normalizeCoordinatorPlanMutation(mutation, g.now())
	if err != nil {
		return looppkg.CoordinatorCompletionResult{}, err
	}
	var (
		result          looppkg.CoordinatorCompletionResult
		postCommitWakes []reservedCoordinatorWake
		committed       = normalized
	)
	if err := g.withImmediateTransaction(
		ctx,
		"apply loop coordinator plan",
		func(exec globalSQLExecutor) error {
			attempt := normalized
			applied, applyErr := g.applyCoordinatorPlanWithExecutor(ctx, exec, &attempt, finalizer)
			if applyErr != nil {
				return applyErr
			}
			reserved, reserveErr := g.reserveCoordinatorPostCommitWakes(attempt.Plan.PostCommitWakes)
			if reserveErr != nil {
				return reserveErr
			}
			result = applied
			committed = attempt
			postCommitWakes = reserved
			return nil
		},
	); err != nil {
		return looppkg.CoordinatorCompletionResult{}, err
	}
	if err := g.enqueueCoordinatorPostCommitWakes(
		ctx, postCommitWakes, committed.Actor.Origin, committed.At,
	); err != nil {
		return result, err
	}
	return result, nil
}

func normalizeCoordinatorPlanMutation(
	mutation *looppkg.CoordinatorPlanMutation,
	defaultNow time.Time,
) (looppkg.CoordinatorPlanMutation, error) {
	fence, err := mutation.Fence.Normalize()
	if err != nil {
		return looppkg.CoordinatorPlanMutation{}, err
	}
	if err := mutation.Actor.Validate(); err != nil {
		return looppkg.CoordinatorPlanMutation{}, fmt.Errorf("%w: %w", execution.ErrValidation, err)
	}
	if mutation.TokensUsed < 0 {
		return looppkg.CoordinatorPlanMutation{}, fmt.Errorf(
			"%w: coordinator tokens used must not be negative", execution.ErrValidation,
		)
	}
	at := mutation.At
	if at.IsZero() {
		at = defaultNow
	}
	plan := mutation.Plan.Normalize()
	return looppkg.CoordinatorPlanMutation{
		Fence:      fence,
		Plan:       plan,
		TokensUsed: mutation.TokensUsed,
		Actor:      mutation.Actor,
		At:         at.UTC(),
	}, nil
}

func (g *LoopExecutionRepo) applyCoordinatorPlanWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	finalizer looppkg.GenerationStateFinalizer,
) (looppkg.CoordinatorCompletionResult, error) {
	current, loopRun, err := prepareCoordinatorPlanWithExecutor(ctx, exec, mutation)
	if err != nil {
		return looppkg.CoordinatorCompletionResult{}, err
	}
	superseded := protectCanceledLoopFromStaleCoordinator(mutation, &loopRun)
	state, err := finalizeCoordinatorGenerationWithExecutor(ctx, exec, mutation, &current, finalizer)
	if err != nil {
		return looppkg.CoordinatorCompletionResult{}, err
	}
	result, err := applyCoordinatorBoundaryWithExecutor(ctx, exec, mutation, &current, &state, finalizer)
	if err != nil {
		return looppkg.CoordinatorCompletionResult{}, err
	}
	result.PlanSuperseded = superseded
	if !superseded {
		if err := reserveCoordinatorConcurrentProgressWithExecutor(
			ctx, exec, mutation, &current, &result,
		); err != nil {
			return looppkg.CoordinatorCompletionResult{}, err
		}
	}
	updated, err := getLoopExecutionByIDWithExecutor(ctx, exec, current.ID)
	if err != nil {
		return looppkg.CoordinatorCompletionResult{}, err
	}
	result.Execution = updated
	return result, nil
}

func prepareCoordinatorPlanWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
) (execution.Execution, looppkg.Run, error) {
	current, err := getLoopExecutionByIDWithExecutor(ctx, exec, mutation.Fence.ExecutionID)
	if err != nil {
		return execution.Execution{}, looppkg.Run{}, err
	}
	if current.Kind != execution.KindCoordinator {
		return execution.Execution{}, looppkg.Run{}, fmt.Errorf(
			"%w: execution %q is %q, not coordinator",
			execution.ErrInvalidStatusTransition,
			current.ID,
			current.Kind,
		)
	}
	if current.Key() != mutation.Fence.Key {
		return execution.Execution{}, looppkg.Run{}, execution.ErrConflict
	}
	loopRun, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(current.LoopRunID))
	if err != nil {
		return execution.Execution{}, looppkg.Run{}, err
	}
	if loopRun.Status == looppkg.StatusCanceled {
		if err := requireCanceledCoordinatorCompletion(&current, mutation.Fence.ClaimToken); err != nil {
			return execution.Execution{}, looppkg.Run{}, err
		}
		return current, loopRun, nil
	}
	if !actor.VerifyClaimToken(mutation.Fence.ClaimToken, current.ClaimTokenHash) {
		return execution.Execution{}, looppkg.Run{}, execution.ErrInvalidClaimToken
	}
	if !current.Status.ActiveLease() {
		return execution.Execution{}, looppkg.Run{}, execution.ErrInvalidStatusTransition
	}
	if !current.LeaseUntil.After(mutation.At) {
		return execution.Execution{}, looppkg.Run{}, execution.ErrLeaseExpired
	}
	return current, loopRun, nil
}

func protectCanceledLoopFromStaleCoordinator(
	mutation *looppkg.CoordinatorPlanMutation,
	run *looppkg.Run,
) bool {
	if run.Status != looppkg.StatusCanceled {
		return false
	}
	mutation.Plan = looppkg.CoordinatorCompletionPlan{
		Snapshot: looppkg.GenerationSnapshot{
			LoopRunID:  string(run.ID),
			Generation: max(1, run.Generation),
		},
		Yield: true,
	}
	return true
}

func requireCanceledCoordinatorCompletion(current *execution.Execution, rawToken string) error {
	if strings.TrimSpace(current.ClaimTokenHash) == "" ||
		!actor.VerifyClaimToken(rawToken, current.ClaimTokenHash) {
		return fmt.Errorf("%w: execution %q token mismatch", execution.ErrInvalidClaimToken, current.ID)
	}
	if current.Status != execution.StatusCanceled {
		return fmt.Errorf("%w: execution %q is not canceled", execution.ErrInvalidStatusTransition, current.ID)
	}
	return nil
}

func finalizeCoordinatorGenerationWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	current *execution.Execution,
	finalizer looppkg.GenerationStateFinalizer,
) (coordinatorBoundaryState, error) {
	loopRunID := strings.TrimSpace(current.LoopRunID)
	if err := validateCoordinatorSnapshotLoopIdentity(&mutation.Plan, loopRunID); err != nil {
		return coordinatorBoundaryState{}, err
	}
	if err := ensureCoordinatorPlanCellsWithExecutor(ctx, exec, &mutation.Plan, loopRunID, mutation.At); err != nil {
		return coordinatorBoundaryState{}, err
	}
	if err := completeCoordinatorExecutionWithExecutor(
		ctx, exec, current, mutation.TokensUsed, mutation.At,
	); err != nil {
		return coordinatorBoundaryState{}, err
	}
	snapshot := mutation.Plan.Snapshot
	if strings.TrimSpace(snapshot.LoopRunID) == "" {
		snapshot.LoopRunID = loopRunID
	}
	postReserve := normalizePostReserveSnapshot(mutation.Plan.PostReserveSnapshot, snapshot, loopRunID)
	if err := finalizer.WriteGenerationSnapshot(ctx, exec, snapshot); err != nil {
		return coordinatorBoundaryState{}, err
	}
	if err := applyCoordinatorRunStopsWithExecutor(ctx, exec, mutation.Plan.RunStops, mutation.At); err != nil {
		return coordinatorBoundaryState{}, err
	}
	if err := validateCoordinatorParentClosesWithExecutor(
		ctx, exec, looppkg.RunID(loopRunID), &mutation.Plan,
	); err != nil {
		return coordinatorBoundaryState{}, err
	}
	tokensUsed, err := refreshLoopTokensUsedWithExecutor(ctx, exec, loopRunID)
	if err != nil {
		return coordinatorBoundaryState{}, err
	}
	loopRun, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(loopRunID))
	if err != nil {
		return coordinatorBoundaryState{}, err
	}
	if snapshot.Generation > loopRun.Generation {
		if err := updateLoopGenerationWithExecutor(ctx, exec, loopRunID, snapshot.Generation); err != nil {
			return coordinatorBoundaryState{}, err
		}
	}
	if err := applyCoordinatorGenerationSnapshotIntentsWithExecutor(
		ctx, exec, loopRun, snapshot, mutation.At,
	); err != nil {
		return coordinatorBoundaryState{}, err
	}
	loopRun.Generation = max(loopRun.Generation, snapshot.Generation)
	return coordinatorBoundaryState{
		snapshot:            snapshot,
		postReserveSnapshot: postReserve,
		loopRun:             loopRun,
		tokensUsed:          tokensUsed,
	}, nil
}

func completeCoordinatorExecutionWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	tokensUsed int64,
	now time.Time,
) error {
	affected, err := sqlcgen.New(exec).CompleteCoordinatorExecution(ctx, sqlcgen.CompleteCoordinatorExecutionParams{
		EndedAt:        nullableExecTime(now),
		ResultJson:     nullableExecRawJSON(execution.CoordinatorCompletedResult()),
		TokensUsed:     tokensUsed,
		ID:             current.ID,
		ClaimTokenHash: nullableExecString(current.ClaimTokenHash),
	})
	if err != nil {
		return fmt.Errorf("store: complete coordinator execution %q: %w", current.ID, err)
	}
	if affected == 0 {
		return fmt.Errorf("store: coordinator execution %q: %w", current.ID, execution.ErrNotFound)
	}
	return nil
}

func (g *LoopExecutionRepo) reserveCoordinatorPostCommitWakes(
	specs []looppkg.CoordinatorWakeSpec,
) ([]reservedCoordinatorWake, error) {
	reserved := make([]reservedCoordinatorWake, 0, len(specs))
	for _, spec := range specs {
		execID, err := g.newID(loopExecutionIDPrefix)
		if err != nil {
			return nil, fmt.Errorf("store: generate coordinator wake execution id: %w", err)
		}
		reserved = append(reserved, reservedCoordinatorWake{spec: spec.Normalize(), executionID: execID})
	}
	return reserved, nil
}

func (g *LoopExecutionRepo) enqueueCoordinatorPostCommitWakes(
	ctx context.Context,
	wakes []reservedCoordinatorWake,
	origin actor.Origin,
	now time.Time,
) error {
	if len(wakes) == 0 {
		return nil
	}
	if g.loops == nil {
		return fmt.Errorf("%w: loop repository is unavailable for coordinator wakes", execution.ErrValidation)
	}
	for _, wake := range wakes {
		if _, _, err := g.loops.enqueueLoopCoordinatorWakeWithID(
			ctx, wake.spec.LoopRunID, wake.executionID, wake.spec.IdempotencyKey, origin, now,
		); err != nil {
			return fmt.Errorf("store: enqueue coordinator post-commit wake %q: %w", wake.spec.LoopRunID, err)
		}
	}
	return nil
}

func reserveCoordinatorConcurrentProgressWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CoordinatorPlanMutation,
	current *execution.Execution,
	result *looppkg.CoordinatorCompletionResult,
) error {
	if !mutation.Plan.GenerationInFlight || len(mutation.Plan.PostCommitWakes) > 0 || current.QueuedAt.IsZero() {
		return nil
	}
	loopRun, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(strings.TrimSpace(current.LoopRunID)))
	if err != nil {
		return err
	}
	if loopRun.Status != looppkg.StatusRunning || !loopRun.LastProgressAt.After(current.QueuedAt) {
		return nil
	}
	openID, err := findOpenCoordinatorExecutionIDWithExecutor(ctx, exec, current.LoopRunID)
	if err != nil || openID != "" {
		return err
	}
	execID, err := store.NewID(loopExecutionIDPrefix)
	if err != nil {
		return fmt.Errorf("store: generate concurrent-progress coordinator execution id: %w", err)
	}
	res := execution.Reservation{
		ReadScope:      actor.ReadScope{ProfileID: loopRun.ProfileID},
		WorkspaceID:    string(loopRun.WorkspaceID),
		RunID:          string(loopRun.ID),
		ExecutionID:    execID,
		Kind:           execution.KindCoordinator,
		Origin:         mutation.Actor.Origin,
		IdempotencyKey: coordinatorConcurrentProgressWakeKey(current.LoopRunID, current.ID),
		QueuedAt:       mutation.At,
	}
	reserved, enqueued, err := reserveLoopExecutionWithExecutor(ctx, exec, &res)
	if err != nil {
		return fmt.Errorf("store: reserve concurrent-progress coordinator wake: %w", err)
	}
	if !reserved.Existing {
		result.EnqueuedExecutions = append(result.EnqueuedExecutions, enqueued)
	}
	return nil
}

func coordinatorConcurrentProgressWakeKey(loopRunID string, coordinatorExecutionID string) string {
	return fmt.Sprintf(
		"loop.coordinator.concurrent_progress.%s.%s",
		strings.TrimSpace(loopRunID),
		strings.TrimSpace(coordinatorExecutionID),
	)
}
