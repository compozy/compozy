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

var _ looppkg.GoalControlStore = (*GoalRepo)(nil)

// LoadAwaitingGoalControl returns the one node checkpoint that currently owns Run re-entry.
func (g *GoalRepo) LoadAwaitingGoalControl(
	ctx context.Context,
	workspaceID looppkg.WorkspaceID,
	runID looppkg.RunID,
) (looppkg.GoalControlState, bool, error) {
	if err := g.checkReady(ctx, "load awaiting Goal control"); err != nil {
		return looppkg.GoalControlState{}, false, err
	}
	if strings.TrimSpace(string(runID)) == "" {
		return looppkg.GoalControlState{}, false, fmt.Errorf(
			"%w: workspace_id and run_id are required",
			looppkg.ErrValidation,
		)
	}
	row, found, err := loadAwaitingGoalControlWithExecutor(ctx, g.readDB, workspaceID, runID)
	if err != nil || !found {
		return looppkg.GoalControlState{}, found, err
	}
	return row.state, true, nil
}

// ReactivateGoalRun atomically grants control, clears the Run gate, and queues one successor segment.
func (g *GoalRepo) ReactivateGoalRun(
	ctx context.Context,
	req looppkg.GoalReactivationRequest,
) (looppkg.GoalReactivationResult, error) {
	if err := g.checkReady(ctx, "reactivate Goal run"); err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	if err := validateGoalReactivationRequest(req); err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	decisions, err := normalizeGoalReentryDecisions(req.Decisions, g.now)
	if err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	var result looppkg.GoalReactivationResult
	err = g.withImmediateTransaction(ctx, "reactivate Goal run", func(exec globalSQLExecutor) error {
		applied, applyErr := g.reactivateGoalRunWithExecutor(ctx, exec, req, decisions)
		if applyErr != nil {
			return applyErr
		}
		result = applied
		return nil
	})
	if err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	return result, nil
}

func (g *GoalRepo) reactivateGoalRunWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	req looppkg.GoalReactivationRequest,
	decisions []looppkg.GateDecisionRecord,
) (looppkg.GoalReactivationResult, error) {
	q := sqlcgen.New(exec)
	if err := releaseInstanceRunPause(ctx, q, string(req.State.LoopRunID)); err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	current, err := loadGoalReentryRowWithExecutor(ctx, exec, req.State)
	if err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	if !goalReentryStillAwaiting(current, req.State) {
		return g.replayedGoalReactivation(ctx, exec, current, req)
	}
	if err := validateGoalReentryControl(&current, req.State); err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	oldRun, err := g.loadCompletedGoalSegment(ctx, exec, current)
	if err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	successor, nextEpoch, grantID, err := g.reserveGoalReentrySuccessor(ctx, exec, current, &oldRun)
	if err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	return g.applyGoalReentry(ctx, exec, req, decisions, current, &successor, nextEpoch, grantID)
}

func validateGoalReentryControl(
	current *goalReentryRow,
	expected looppkg.GoalControlState,
) error {
	current.state.Cause = goalControlCause(current.state)
	if current.state.Cause == "" {
		return goalReentryStaleError("Goal control cause is invalid")
	}
	if current.state.Cause != expected.Cause || current.state.GoalStatus != expected.GoalStatus {
		return goalReentryStaleError("Goal control cause changed")
	}
	return nil
}

func (g *GoalRepo) loadCompletedGoalSegment(
	ctx context.Context,
	exec globalSQLExecutor,
	current goalReentryRow,
) (execution.Execution, error) {
	oldRun, err := getLoopExecutionByIDWithExecutor(ctx, exec, current.state.ExecutionID)
	if err != nil {
		return execution.Execution{}, err
	}
	if oldRun.Status.Normalize() != execution.StatusCompleted || !oldRun.IsLoopWorker() {
		return execution.Execution{}, goalReentryStaleError("previous Goal segment is not completed")
	}
	metadata, ok, err := loopNodeMetadataFromExecution(&oldRun)
	if err != nil {
		return execution.Execution{}, err
	}
	if !ok || metadata.Generation != current.state.Generation ||
		metadata.NodeID != string(current.state.NodeID) || metadata.ItemIndex != current.state.ItemIndex {
		return execution.Execution{}, goalReentryStaleError("Goal worker metadata changed")
	}
	return oldRun, nil
}

func (g *GoalRepo) reserveGoalReentrySuccessor(
	ctx context.Context,
	exec globalSQLExecutor,
	current goalReentryRow,
	oldRun *execution.Execution,
) (execution.Execution, int64, int64, error) {
	nextEpoch := current.state.ControlEpoch + 1
	grantID := int64(1)
	if current.grantID.Valid {
		grantID = current.grantID.Int64 + 1
	}
	successorRunID := looppkg.GoalSegmentRunID(
		current.state.LoopRunID,
		current.state.Generation,
		current.state.NodeID,
		current.state.ItemIndex,
		nextEpoch,
	)
	successorMetadata, err := goalSuccessorMetadata(oldRun.Metadata, nextEpoch)
	if err != nil {
		return execution.Execution{}, 0, 0, err
	}
	idempotencyKey := looppkg.GoalSegmentIdempotencyKey(
		current.state.LoopRunID,
		current.state.Generation,
		current.state.NodeID,
		current.state.ItemIndex,
		nextEpoch,
	)
	requiredCaps, preferredCaps, err := loadExecutionCapabilitiesWithExecutor(ctx, exec, oldRun.ID)
	if err != nil {
		return execution.Execution{}, 0, 0, err
	}
	res := execution.Reservation{
		ReadScope:             actor.ReadScope{ProfileID: oldRun.ProfileID},
		WorkspaceID:           oldRun.WorkspaceID,
		RunID:                 string(current.state.LoopRunID),
		ExecutionID:           successorRunID,
		Kind:                  execution.KindGoalSegment,
		Generation:            new(int64(current.state.Generation)),
		NodeID:                string(current.state.NodeID),
		ItemIndex:             new(int64(current.state.ItemIndex)),
		CellEpoch:             oldRun.CellEpoch,
		GoalControlEpoch:      new(nextEpoch),
		Origin:                oldRun.Origin,
		IdempotencyKey:        idempotencyKey,
		AgentName:             oldRun.AgentName,
		DesignationGroupID:    oldRun.DesignationGroupID,
		PreviousExecutionID:   oldRun.ID,
		RequiredCapabilities:  requiredCaps,
		PreferredCapabilities: preferredCaps,
		Metadata:              successorMetadata,
		QueuedAt:              g.now(),
	}
	reserved, successor, err := reserveLoopExecutionWithExecutor(ctx, exec, &res)
	if err != nil {
		return execution.Execution{}, 0, 0, err
	}
	if reserved.Existing {
		return execution.Execution{}, 0, 0, goalReentryStaleError(
			"successor segment already existed before grant",
		)
	}
	trackLoopReservation(exec, &successor)
	return successor, nextEpoch, grantID, nil
}

func loadExecutionCapabilitiesWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	executionID string,
) (required []string, preferred []string, err error) {
	rows, err := sqlcgen.New(exec).ListLoopExecutionCapabilities(ctx, executionID)
	if err != nil {
		return nil, nil, fmt.Errorf("store: list capabilities for execution %q: %w", executionID, err)
	}
	for _, row := range rows {
		switch row.Preference {
		case execCapabilityRequired:
			required = append(required, row.CapabilityID)
		case execCapabilityPreferred:
			preferred = append(preferred, row.CapabilityID)
		}
	}
	return required, preferred, nil
}

func (g *GoalRepo) applyGoalReentry(
	ctx context.Context,
	exec globalSQLExecutor,
	req looppkg.GoalReactivationRequest,
	decisions []looppkg.GateDecisionRecord,
	current goalReentryRow,
	successor *execution.Execution,
	nextEpoch int64,
	grantID int64,
) (looppkg.GoalReactivationResult, error) {
	turnLimit := current.state.TurnLimit + req.TurnIncrement
	clearOperation, err := goalReentryClearsOperation(ctx, exec, current)
	if err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	if err := updateGoalPromptOwnerForReentry(
		ctx,
		exec,
		req,
		current,
		successor.ID,
		nextEpoch,
		clearOperation,
		g.now(),
	); err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	if err := updateGoalCheckpointForReentry(
		ctx,
		exec,
		req,
		current,
		successor.ID,
		nextEpoch,
		grantID,
		turnLimit,
		clearOperation,
		g.now(),
	); err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	if err := updateGoalOutputForReentry(ctx, exec, current, successor.ID, turnLimit); err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	if err := shiftGoalReentryClocks(ctx, exec, current, g.now().UTC()); err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	for _, decision := range decisions {
		if err := insertLoopGateDecision(ctx, exec, decision); err != nil {
			return looppkg.GoalReactivationResult{}, err
		}
	}
	if err := g.transitionGoalRunForReentry(ctx, exec, req, current); err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	if err := incrementGoalBudgetVersion(ctx, exec, current.state.LoopRunID); err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	return looppkg.GoalReactivationResult{
		Run:          *successor,
		ControlEpoch: nextEpoch,
		GrantID:      grantID,
	}, nil
}

func (g *GoalRepo) replayedGoalReactivation(
	ctx context.Context,
	exec globalSQLExecutor,
	current goalReentryRow,
	req looppkg.GoalReactivationRequest,
) (looppkg.GoalReactivationResult, error) {
	nextEpoch := req.State.ControlEpoch + 1
	expectedRunID := looppkg.GoalSegmentRunID(
		req.State.LoopRunID,
		req.State.Generation,
		req.State.NodeID,
		req.State.ItemIndex,
		nextEpoch,
	)
	if current.state.ControlEpoch != nextEpoch || current.outputStatus != goalGenerationOutputEnqueued ||
		current.outputExecutionID != expectedRunID || !current.grantID.Valid ||
		current.grantKind.String != string(req.Kind) || current.grantCause.String != string(req.State.Cause) ||
		!current.grantTurn.Valid || current.grantTurn.Int64 != int64(goalReentryGrantTurn(req)) ||
		current.grantScope.String != string(req.Scope) || !current.grantConsumed.Valid ||
		(current.grantConsumed.Int64 != 0) != goalReentryGrantConsumed(req.Kind) {
		return looppkg.GoalReactivationResult{}, goalReentryStaleError("Goal control epoch changed")
	}
	run, err := getLoopExecutionByIDWithExecutor(ctx, exec, expectedRunID)
	if err != nil {
		return looppkg.GoalReactivationResult{}, err
	}
	return looppkg.GoalReactivationResult{
		Run:          run,
		ControlEpoch: nextEpoch,
		GrantID:      current.grantID.Int64,
		Existing:     true,
	}, nil
}

func updateGoalCheckpointForReentry(
	ctx context.Context,
	exec globalSQLExecutor,
	req looppkg.GoalReactivationRequest,
	current goalReentryRow,
	successorRunID string,
	nextEpoch int64,
	grantID int64,
	turnLimit int,
	clearOperation bool,
	now time.Time,
) error {
	phase, err := goalCheckpointPhaseForReentry(ctx, exec, current, clearOperation)
	if err != nil {
		return err
	}
	grantTurn, err := goalSQLNullInt64(goalReentryGrantTurn(req))
	if err != nil {
		return err
	}
	affected, err := sqlcgen.New(exec).UpdateGoalCheckpointForReentry(ctx, sqlcgen.UpdateGoalCheckpointForReentryParams{
		NextControlEpoch: nextEpoch, Phase: phase, TurnLimit: int64(turnLimit),
		SuccessorExecutionID: goalNullableString(successorRunID), ClearOperation: boolToInt(clearOperation),
		ControlGrantID: grantID, ControlGrantKind: goalNullableString(string(req.Kind)),
		ControlGrantCause: goalNullableString(string(req.State.Cause)), ControlGrantTurn: grantTurn,
		ControlGrantScope:    goalNullableString(string(req.Scope)),
		ControlGrantConsumed: int64(boolToInt(goalReentryGrantConsumed(req.Kind))),
		UpdatedAt:            store.FormatTimestamp(now), LoopRunID: string(current.state.LoopRunID),
		Generation: int64(current.state.Generation), NodeID: string(current.state.NodeID),
		ItemIndex: int64(current.state.ItemIndex), ExpectedControlEpoch: current.state.ControlEpoch,
		ExpectedExecutionID: goalNullableString(current.state.ExecutionID),
	})
	if err != nil {
		return fmt.Errorf("store: reactivate Goal checkpoint: %w", err)
	}
	return requireGoalAffectedCount(affected, "reactivate Goal checkpoint")
}

func updateGoalPromptOwnerForReentry(
	ctx context.Context,
	exec globalSQLExecutor,
	req looppkg.GoalReactivationRequest,
	current goalReentryRow,
	successorRunID string,
	nextEpoch int64,
	clearOperation bool,
	now time.Time,
) error {
	if strings.TrimSpace(current.state.QueueEntryID) == "" ||
		strings.TrimSpace(current.state.PromptID) == "" ||
		clearOperation {
		return nil
	}
	clearControlFence := req.Kind == looppkg.GoalGrantPlainResume
	affected, err := sqlcgen.New(exec).
		UpdateGoalPromptOwnerForReentry(ctx, sqlcgen.UpdateGoalPromptOwnerForReentryParams{
			SuccessorExecutionID: successorRunID,
			NextOwnerEpoch:       goalNullableInt64(&nextEpoch),
			ClearControlFence:    boolToInt(clearControlFence),
			UpdatedAt:            store.FormatTimestamp(now),
			ID:                   current.state.QueueEntryID,
			LoopRunID:            goalNullableString(string(current.state.LoopRunID)),
			PromptID:             goalNullableString(current.state.PromptID),
			ExpectedOwnerEpoch: goalNullableInt64(
				&current.state.ControlEpoch,
			),
			ExpectedExecutionID: current.state.ExecutionID,
		})
	if err != nil {
		return fmt.Errorf("store: reassign Goal prompt to successor segment: %w", err)
	}
	return requireGoalAffectedCount(affected, "reassign Goal prompt to successor segment")
}

func updateGoalOutputForReentry(
	ctx context.Context,
	exec globalSQLExecutor,
	current goalReentryRow,
	successorRunID string,
	turnLimit int,
) error {
	turnsUsed64, turnLimit64 := int64(current.state.TurnsUsed), int64(turnLimit)
	affected, err := sqlcgen.New(exec).UpdateGoalOutputForReentry(ctx, sqlcgen.UpdateGoalOutputForReentryParams{
		SuccessorExecutionID: goalNullableString(successorRunID), GoalTurnsUsed: goalNullableInt64(&turnsUsed64),
		GoalTurnLimit: goalNullableInt64(&turnLimit64), LoopRunID: string(current.state.LoopRunID),
		Generation: int64(current.state.Generation), NodeID: string(current.state.NodeID),
		ItemIndex: int64(current.state.ItemIndex), ExpectedStatus: looppkg.GenerationOutputStatusAwaitingGoal,
		ExpectedExecutionID: goalNullableString(current.state.ExecutionID),
	})
	if err != nil {
		return fmt.Errorf("store: reactivate Goal generation output: %w", err)
	}
	return requireGoalAffectedCount(affected, "reactivate Goal generation output")
}

func (g *GoalRepo) transitionGoalRunForReentry(
	ctx context.Context,
	exec globalSQLExecutor,
	req looppkg.GoalReactivationRequest,
	current goalReentryRow,
) error {
	loopRun, err := getLoopRunByIDWithExecutor(ctx, exec, current.state.LoopRunID)
	if err != nil {
		return err
	}
	if loopRun.WorkspaceID != current.state.WorkspaceID || loopRun.Status != current.state.RunStatus ||
		loopRun.ActiveGateID != current.state.GateID {
		return goalReentryStaleError("Loop Run control changed")
	}
	cause := looppkg.TransitionCauseApproval
	if current.state.RunStatus == looppkg.StatusPaused {
		cause = looppkg.TransitionCauseOperatorResume
	}
	if err := updateLoopBoundaryStatusWithExecutor(
		ctx,
		exec,
		loopRun,
		looppkg.StatusRunning,
		cause,
		g.now(),
		current.state.Generation,
	); err != nil {
		return err
	}
	if err := sqlcgen.New(exec).ClearGoalRunControlActor(ctx, string(current.state.LoopRunID)); err != nil {
		return fmt.Errorf("store: clear Goal control actor: %w", err)
	}
	return appendLoopRunEventWithExecutor(
		ctx,
		exec,
		current.state.LoopRunID,
		current.state.WorkspaceID,
		loopRunEventGoalStatusChanged,
		map[string]any{
			loopRunEventPayloadKeyNodeID:     string(current.state.NodeID),
			loopRunEventPayloadKeyItemIndex:  current.state.ItemIndex,
			loopRunEventPayloadKeyGeneration: current.state.Generation,
			loopRunEventPayloadKeyFrom:       current.state.GoalStatus,
			loopRunEventPayloadKeyTo:         goalStatusActive,
			loopRunEventPayloadKeyCause:      string(current.state.Cause),
			loopRunEventPayloadKeyActorKind:  string(req.Actor.Actor.Kind.Normalize()),
			loopRunEventPayloadKeyActorID:    strings.TrimSpace(req.Actor.Actor.Ref),
		},
		g.now(),
	)
}
