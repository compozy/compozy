package globaldb

import (
	"context"
	"fmt"
	"strings"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/goal"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// MarkAmbiguous finalizes one already-started Goal operation without replaying or allocating a successor.
func (g *GoalRepo) MarkAmbiguous(ctx context.Context, req goal.AmbiguousRequest) error {
	if err := g.checkReady(ctx, "mark Goal prompt ambiguous"); err != nil {
		return err
	}
	if err := validateGoalAmbiguousRequest(req); err != nil {
		return err
	}
	now := g.now().UTC()
	return g.withImmediateTransaction(ctx, "mark Goal prompt ambiguous", func(exec globalSQLExecutor) error {
		return markGoalPromptAmbiguousWithExecutor(ctx, exec, req, now)
	})
}

func markGoalPromptAmbiguousWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	req goal.AmbiguousRequest,
	now time.Time,
) error {
	if err := validateGoalRunWorkspace(ctx, exec, req.Key); err != nil {
		return err
	}
	checkpoint, err := loadGoalCheckpointWithExecutor(ctx, exec, req.Key)
	if err != nil {
		return err
	}
	if !ambiguousGoalOwnerMatches(checkpoint, req) {
		return goalControlStaleError("ambiguous Goal operation owner changed")
	}
	paused := checkpoint.ControlCause == looppkg.ReasonCode(looppkg.TransitionCausePauseBoundary)
	if checkpoint.Phase == goalCheckpointPhaseAwaitingControl && (checkpoint.ControlCause == req.Cause || paused) {
		return nil
	}
	if err := validateActiveGoalPromptBinding(
		ctx,
		exec,
		req.Key,
		checkpoint.BindingHandle,
		req.ExpectedBindingEpoch,
		checkpoint.SessionID,
	); err != nil {
		return err
	}
	row, err := loadGoalPromptRow(ctx, exec, req.Key.LoopRunID, req.PromptID)
	if err != nil {
		return err
	}
	if err := requireGoalPromptOwner(
		&row, req.Key, req.ExecutionID, req.QueueEntryID, req.ExpectedBindingEpoch,
	); err != nil {
		return err
	}
	if err := ensureAmbiguousGoalQueueTerminal(ctx, exec, &row, req, now); err != nil {
		return err
	}
	if checkpoint.PromptKind != goalPromptKindCompact {
		if err := finalizeAmbiguousGoalTurn(ctx, exec, req, now); err != nil {
			return err
		}
		if err := appendGoalTurnCompletedEvent(ctx, exec, req.Key, req.PromptID, now); err != nil {
			return err
		}
	}
	controlRequest := req
	actorKind, actorID := globalDBActorSystem, "goal-recovery"
	pending, pauseActorKind, pauseActorID, _, err := pendingGoalPauseActor(ctx, exec, req.Key.LoopRunID)
	if err != nil {
		return err
	}
	if pending {
		controlRequest.Cause = looppkg.ReasonCode(looppkg.TransitionCausePauseBoundary)
		actorKind, actorID = pauseActorKind, pauseActorID
	}
	if err := checkpointAmbiguousGoalPrompt(ctx, exec, controlRequest, now); err != nil {
		return err
	}
	if err := projectGoalCheckpointCounts(
		ctx, exec, req.Key, goalStatusPaused, checkpoint.TurnsUsed, checkpoint.TurnLimit,
	); err != nil {
		return err
	}
	return appendGoalStatusChangedEvent(
		ctx,
		exec,
		req.Key,
		checkpoint.Status,
		goalStatusPaused,
		controlRequest.Cause,
		actorKind,
		actorID,
		now,
	)
}

func ambiguousGoalOwnerMatches(checkpoint goal.Checkpoint, req goal.AmbiguousRequest) bool {
	return checkpoint.ControlEpoch == req.ExpectedControlEpoch &&
		checkpoint.BindingEpoch == req.ExpectedBindingEpoch &&
		checkpoint.ExecutionID == strings.TrimSpace(req.ExecutionID) &&
		checkpoint.QueueEntryID == strings.TrimSpace(req.QueueEntryID) &&
		checkpoint.PromptID == strings.TrimSpace(req.PromptID)
}

func ensureAmbiguousGoalQueueTerminal(
	ctx context.Context,
	exec globalSQLExecutor,
	row *goalPromptRow,
	req goal.AmbiguousRequest,
	now time.Time,
) error {
	if row.terminalAt != nil {
		if row.terminalKind.Valid && row.terminalKind.String == string(looppkg.ActionPromptOutcomeAmbiguous) &&
			row.terminalReason.Valid && row.terminalReason.String == string(req.Cause) {
			return nil
		}
		return goalControlStaleError("Goal operation already has a non-ambiguous terminal")
	}
	affected, err := sqlcgen.New(exec).
		EnsureAmbiguousGoalQueueTerminal(ctx, sqlcgen.EnsureAmbiguousGoalQueueTerminalParams{
			TerminalReasonCode: goalNullableString(string(req.Cause)),
			TerminalAt:         store.FormatTimestamp(now),
			FailedAt: store.FormatTimestamp(
				now,
			),
			FailureSummary: string(req.Cause),
			UpdatedAt:      store.FormatTimestamp(now),
			ID:             strings.TrimSpace(req.QueueEntryID),
			LoopRunID:      goalNullableString(string(req.Key.LoopRunID)),
			PromptID:       goalNullableString(req.PromptID),
		})
	if err != nil {
		return fmt.Errorf("store: mark Goal queue terminal ambiguous: %w", err)
	}
	return requireGoalAffectedCount(affected, "mark Goal queue terminal ambiguous")
}

func finalizeAmbiguousGoalTurn(
	ctx context.Context,
	exec globalSQLExecutor,
	req goal.AmbiguousRequest,
	now time.Time,
) error {
	affected, err := sqlcgen.New(exec).FinalizeAmbiguousGoalTurn(ctx, sqlcgen.FinalizeAmbiguousGoalTurnParams{
		ReasonCode: goalNullableString(string(req.Cause)), EndedAt: store.FormatTimestamp(now),
		LoopRunID: string(req.Key.LoopRunID), Generation: int64(req.Key.Generation),
		NodeID: string(req.Key.NodeID), ItemIndex: int64(req.Key.ItemIndex), PromptID: strings.TrimSpace(req.PromptID),
	})
	if err != nil {
		return fmt.Errorf("store: finalize ambiguous Goal turn: %w", err)
	}
	return requireGoalAffectedCount(affected, "finalize ambiguous Goal turn")
}

func checkpointAmbiguousGoalPrompt(
	ctx context.Context,
	exec globalSQLExecutor,
	req goal.AmbiguousRequest,
	now time.Time,
) error {
	affected, err := sqlcgen.New(exec).CheckpointAmbiguousGoalPrompt(ctx, sqlcgen.CheckpointAmbiguousGoalPromptParams{
		ControlCause: goalNullableString(string(req.Cause)), UpdatedAt: store.FormatTimestamp(now),
		LoopRunID: string(req.Key.LoopRunID), Generation: int64(req.Key.Generation),
		NodeID: string(req.Key.NodeID), ItemIndex: int64(req.Key.ItemIndex),
		ControlEpoch: req.ExpectedControlEpoch, BindingEpoch: goalNullableInt64(&req.ExpectedBindingEpoch),
		ExecutionID: goalNullableString(req.ExecutionID), QueueEntryID: goalNullableString(req.QueueEntryID),
		PromptID: goalNullableString(req.PromptID),
	})
	if err != nil {
		return fmt.Errorf("store: checkpoint ambiguous Goal operation: %w", err)
	}
	return requireGoalAffectedCount(affected, "checkpoint ambiguous Goal operation")
}

func validateGoalAmbiguousRequest(req goal.AmbiguousRequest) error {
	if err := req.Key.Validate(); err != nil {
		return err
	}
	if req.ExpectedControlEpoch < 1 || req.ExpectedBindingEpoch < 1 ||
		strings.TrimSpace(req.ExecutionID) == "" || strings.TrimSpace(req.QueueEntryID) == "" ||
		strings.TrimSpace(req.PromptID) == "" ||
		(req.Cause != looppkg.ReasonCodeGoalRecoveryAmbiguous &&
			req.Cause != looppkg.ReasonCodeGoalControlRevokedInFlight) {
		return fmt.Errorf("%w: ambiguous Goal operation identity is invalid", looppkg.ErrValidation)
	}
	return nil
}
