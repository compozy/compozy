package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/agentinstance"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	goalpkg "github.com/compozy/compozy/internal/loop/goal"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type loopGoalManagedRuntimeStore interface {
	loopGoalPromptRuntimeStore
	goalpkg.BudgetGuard
	goalpkg.PreparedPromptRejectionStore
	GetExecution(context.Context, string) (execution.Execution, error)
}

type loopGoalManagedInputLifecycle struct {
	waits  goalpkg.WaitReader
	store  loopGoalManagedRuntimeStore
	binder *loopActionSessionBinder
	now    func() time.Time
}

var _ session.ManagedInputLifecycle = (*loopGoalManagedInputLifecycle)(nil)

type managedGoalTaskRunMetadata struct {
	Generation       int    `json:"generation"`
	NodeID           string `json:"node_id"`
	ItemIndex        int    `json:"item_index"`
	GoalSegmentEpoch int64  `json:"goal_segment_epoch"`
}

type managedGoalOperation struct {
	key        goalpkg.TurnKey
	entry      store.SessionInputQueueEntry
	checkpoint goalpkg.Checkpoint
	exec       execution.Execution
}

// BeginSubmission rechecks waits and budget in the reserved session slot before any provider effect.
func (l *loopGoalManagedInputLifecycle) BeginSubmission(
	ctx context.Context,
	claim session.ManagedInputClaim,
) (session.ManagedInputSubmission, error) {
	operation, err := l.loadOperation(ctx, claim.Owner)
	if err != nil {
		return session.ManagedInputSubmission{}, l.effectError(claim.Owner, session.EffectKnownFalse, err)
	}
	if l.waits != nil {
		waiting, waitErr := l.waits.HasLiveWait(ctx, looppkg.ActionSessionBinding{
			WorkspaceID: operation.key.WorkspaceID, LoopRunID: operation.key.LoopRunID,
			SessionID: claim.Owner.SessionID, ControlEpoch: claim.Owner.ControlEpoch,
			BindingEpoch: claim.Owner.BindingEpoch,
		})
		if waiting || waitErr != nil {
			return session.ManagedInputSubmission{}, &session.ManagedInputEffectError{
				Owner: claim.Owner, Certainty: session.EffectKnownFalse,
				ReasonCode: string(looppkg.ReasonCodeGoalWaitDeferred),
				Err:        errors.Join(errors.New("goal submission deferred for external work"), waitErr),
			}
		}
	}
	base, reported := managedGoalUsageBase(operation.entry.OperationUsageBaseTokens)
	boundary, turn := managedGoalReadyBoundary(&operation)
	decision, err := l.store.FlushAndCheck(ctx, goalpkg.BudgetBoundarySnapshot{
		Key:                  operation.key,
		ExecutionID:          operation.exec.ID,
		ExpectedControlEpoch: operation.checkpoint.ControlEpoch,
		ExpectedBindingEpoch: operation.checkpoint.BindingEpoch,
		ExpectedPhase:        operation.checkpoint.Phase,
		ExpectedQueueEntryID: operation.checkpoint.QueueEntryID,
		ExpectedPromptID:     operation.checkpoint.PromptID,
		Boundary:             boundary,
		Phase:                loopManagedReadySlotPhase,
		Turn:                 int64(turn),
		OperationID:          operation.entry.PromptID,
		OperationBaseTokens:  base,
		LiveTokensUsed:       base,
		TokensReported:       reported,
	})
	if err != nil {
		return session.ManagedInputSubmission{}, l.effectError(claim.Owner, session.EffectKnownFalse, err)
	}
	if !decision.Allowed {
		if err := l.store.FencePreparedPrompt(ctx, goalpkg.FencePreparedPromptRequest{
			Key:                  operation.key,
			ExpectedControlEpoch: claim.Owner.ControlEpoch,
			ExpectedBindingEpoch: claim.Owner.BindingEpoch,
			ExecutionID:          claim.Owner.TaskRunID,
			QueueEntryID:         claim.Owner.QueueEntryID,
			PromptID:             claim.Owner.PromptID,
			Outcome:              looppkg.ActionPromptOutcomeBudgetFenced,
			Disposition:          decision.Disposition,
			Cause:                decision.Cause,
			BudgetDecision:       decision,
		}); err != nil {
			return session.ManagedInputSubmission{}, l.effectError(claim.Owner, session.EffectUnknown, err)
		}
		l.promptSettled(claim.Owner.QueueEntryID)
		return session.ManagedInputSubmission{}, &session.ManagedInputEffectError{
			Owner:      claim.Owner,
			Certainty:  session.EffectKnownFalse,
			ReasonCode: string(decision.Cause),
			Finalized:  true,
			Err:        errors.New("daemon: managed Goal prompt fenced before submission"),
		}
	}
	claimed, err := l.claimPreparedPrompt(ctx, &operation, decision, base)
	if errors.Is(err, store.ErrDailyBudgetTurnBlocked) {
		// The store committed the daily instance pause, but deliberately left
		// the prepared Goal ticket unclaimed for an operator-authorized retry.
		return session.ManagedInputSubmission{}, err
	}
	if managedGoalInstancePaused(err) {
		// The instance paused after selection: the ticket was never submitted, so it is deferred like an
		// external wait rather than recorded as a failed attempt; resume re-admits it.
		return session.ManagedInputSubmission{}, &session.ManagedInputEffectError{
			Owner: claim.Owner, Certainty: session.EffectKnownFalse,
			ReasonCode: string(looppkg.ReasonCodeGoalWaitDeferred), Err: err,
		}
	}
	if err != nil {
		return l.reconcileClaimError(ctx, &operation, claimed, err)
	}
	return l.submission(&operation, claimed, decision.BudgetVersion), nil
}

func (l *loopGoalManagedInputLifecycle) RecordDriverAttached(
	ctx context.Context,
	receipt session.ManagedInputReceipt,
) error {
	operation, err := l.loadOperation(ctx, receipt.Owner)
	if err != nil {
		return err
	}
	return l.store.RecordGoalDriverAttached(ctx, goalpkg.DriverAttachmentRequest{
		Key:                  operation.key,
		ExpectedControlEpoch: receipt.Owner.ControlEpoch,
		ExpectedBindingEpoch: receipt.Owner.BindingEpoch,
		ExecutionID:          receipt.Owner.TaskRunID,
		QueueEntryID:         receipt.Owner.QueueEntryID,
		PromptID:             receipt.Owner.PromptID,
		SessionID:            receipt.Owner.SessionID,
		BindingHandle:        operation.checkpoint.BindingHandle,
		DispatchToken:        receipt.DispatchToken,
		DriverTurnID:         receipt.DriverTurnID,
		AttachedAt:           l.currentTime(),
	})
}

func (l *loopGoalManagedInputLifecycle) RecordRejected(
	ctx context.Context,
	rejection session.ManagedInputRejection,
) error {
	if !rejection.EffectKnownFalse {
		return errors.New("daemon: managed Goal rejection lacks effect-known-false proof")
	}
	operation, err := l.loadOperation(ctx, rejection.Owner)
	if err != nil {
		return err
	}
	err = l.store.RejectPreparedGoalPrompt(ctx, goalpkg.RejectPreparedPromptRequest{
		Key:                  operation.key,
		ExpectedControlEpoch: rejection.Owner.ControlEpoch,
		ExpectedBindingEpoch: rejection.Owner.BindingEpoch,
		ExecutionID:          rejection.Owner.TaskRunID,
		QueueEntryID:         rejection.Owner.QueueEntryID,
		PromptID:             rejection.Owner.PromptID,
		ReasonCode:           managedGoalReasonCode(rejection.ReasonCode),
	})
	if err == nil {
		l.promptSettled(rejection.Owner.QueueEntryID)
	}
	return err
}

func (l *loopGoalManagedInputLifecycle) RecordAmbiguous(
	ctx context.Context,
	receipt session.ManagedInputReceipt,
) error {
	operation, err := l.loadOperation(ctx, receipt.Owner)
	if err != nil {
		entry, lookupErr := l.store.GetSessionInputQueueEntryByID(ctx, receipt.Owner.QueueEntryID)
		if lookupErr == nil && managedGoalEntrySettled(&entry) {
			return nil
		}
		return errors.Join(err, lookupErr)
	}
	err = l.store.MarkAmbiguous(ctx, goalpkg.AmbiguousRequest{
		Key:                  operation.key,
		ExpectedControlEpoch: receipt.Owner.ControlEpoch,
		ExpectedBindingEpoch: receipt.Owner.BindingEpoch,
		ExecutionID:          receipt.Owner.TaskRunID,
		QueueEntryID:         receipt.Owner.QueueEntryID,
		PromptID:             receipt.Owner.PromptID,
		Cause:                looppkg.ReasonCodeGoalRecoveryAmbiguous,
	})
	if err == nil {
		l.promptSettled(receipt.Owner.QueueEntryID)
	}
	return err
}

func (l *loopGoalManagedInputLifecycle) RecordTerminal(
	ctx context.Context,
	terminal session.ManagedInputTerminal,
) error {
	operation, err := l.loadOwnedOperation(ctx, terminal.Owner, true)
	if err != nil {
		return err
	}
	result := looppkg.ActionPromptResult{
		PromptID:       terminal.Owner.PromptID,
		Outcome:        looppkg.ActionPromptOutcome(strings.TrimSpace(terminal.Outcome)),
		Text:           terminal.Text,
		Structured:     append(json.RawMessage(nil), terminal.Structured...),
		EventStartSeq:  terminal.EventStartSeq,
		EventEndSeq:    terminal.EventEndSeq,
		TokensUsed:     terminal.TokensUsed,
		TokensReported: terminal.TokensReported,
		StopReason:     looppkg.ActionStopReason(strings.TrimSpace(string(terminal.StopReason))),
		ReasonCode:     managedGoalReasonCode(terminal.ReasonCode),
	}
	err = l.store.FinalizeGoalPrompt(ctx, goalpkg.FinalizePromptRequest{
		Key:                  operation.key,
		ExpectedControlEpoch: terminal.Owner.ControlEpoch,
		ExpectedBindingEpoch: terminal.Owner.BindingEpoch,
		ExecutionID:          terminal.Owner.TaskRunID,
		QueueEntryID:         terminal.Owner.QueueEntryID,
		PromptID:             terminal.Owner.PromptID,
		SessionID:            terminal.Owner.SessionID,
		BindingHandle:        operation.checkpoint.BindingHandle,
		DispatchToken:        terminal.DispatchToken,
		Result:               result,
		TerminalAt:           terminal.TerminalAt,
	})
	if err == nil {
		l.promptSettled(terminal.Owner.QueueEntryID)
	}
	return err
}

func (l *loopGoalManagedInputLifecycle) loadOperation(
	ctx context.Context,
	owner session.ManagedInputOwner,
) (managedGoalOperation, error) {
	return l.loadOwnedOperation(ctx, owner, false)
}

func (l *loopGoalManagedInputLifecycle) loadOwnedOperation(
	ctx context.Context,
	owner session.ManagedInputOwner,
	terminal bool,
) (managedGoalOperation, error) {
	if l == nil || l.store == nil {
		return managedGoalOperation{}, errors.New("daemon: managed Goal lifecycle store is unavailable")
	}
	if err := validateManagedGoalOwner(owner); err != nil {
		return managedGoalOperation{}, err
	}
	entry, err := l.store.GetSessionInputQueueEntryByID(ctx, owner.QueueEntryID)
	if err != nil {
		return managedGoalOperation{}, err
	}
	if !managedGoalEntryMatchesOwner(&entry, owner) {
		return managedGoalOperation{}, fmt.Errorf("%w: managed Goal queue owner changed", looppkg.ErrTransitionConflict)
	}
	exec, err := l.store.GetExecution(ctx, owner.TaskRunID)
	if err != nil {
		return managedGoalOperation{}, err
	}
	metadata, err := decodeManagedGoalTaskMetadata(exec.Metadata)
	if err != nil {
		return managedGoalOperation{}, err
	}
	if !managedGoalExecutionMatchesOwner(&exec, metadata, owner) {
		return managedGoalOperation{}, fmt.Errorf(
			"%w: managed Goal execution owner changed",
			looppkg.ErrTransitionConflict,
		)
	}
	run, err := l.store.GetLoopRunByID(ctx, looppkg.RunID(owner.LoopRunID))
	if err != nil {
		return managedGoalOperation{}, err
	}
	key := goalpkg.TurnKey{
		WorkspaceID: run.WorkspaceID,
		LoopRunID:   run.ID,
		Generation:  metadata.Generation,
		NodeID:      looppkg.NodeID(metadata.NodeID),
		ItemIndex:   metadata.ItemIndex,
	}
	checkpoint, err := l.store.LoadCheckpoint(ctx, key)
	if err != nil {
		return managedGoalOperation{}, err
	}
	if !managedGoalCheckpointMatchesOwner(checkpoint, owner) &&
		(!terminal || entry.TerminalReasonCode != string(looppkg.ReasonCodeGoalControlRevokedInFlight)) {
		return managedGoalOperation{}, fmt.Errorf(
			"%w: managed Goal checkpoint owner changed",
			looppkg.ErrTransitionConflict,
		)
	}
	return managedGoalOperation{key: key, entry: entry, checkpoint: checkpoint, exec: exec}, nil
}

func (l *loopGoalManagedInputLifecycle) claimPreparedPrompt(
	ctx context.Context,
	operation *managedGoalOperation,
	decision goalpkg.BudgetDecision,
	usageBase int64,
) (goalpkg.ClaimedPrompt, error) {
	owner := operationOwner(operation)
	if operation.entry.PromptKind == loopManagedPromptKindCompact {
		return l.store.ClaimPreparedCompaction(ctx, goalpkg.ClaimPreparedCompactionRequest{
			Key: operation.key, ExpectedControlEpoch: owner.ControlEpoch, ExecutionID: owner.TaskRunID,
			QueueEntryID: owner.QueueEntryID, PromptID: owner.PromptID, SessionID: owner.SessionID,
			BindingHandle: operation.checkpoint.BindingHandle, BindingEpoch: owner.BindingEpoch,
			UsageBaseTokens: usageBase, UsageBaseReported: operation.entry.OperationUsageBaseTokens != nil,
			UsageSequence: operation.checkpoint.UsageSequence, BudgetDecision: decision,
		})
	}
	actorKind, actorID := managedGoalDispatchActor(&operation.exec)
	return l.store.ClaimPreparedWorkPrompt(ctx, goalpkg.ClaimPreparedWorkPromptRequest{
		Key: operation.key, ExpectedControlEpoch: owner.ControlEpoch, ExecutionID: owner.TaskRunID,
		QueueEntryID: owner.QueueEntryID, PromptID: owner.PromptID, SessionID: owner.SessionID,
		BindingHandle: operation.checkpoint.BindingHandle, BindingEpoch: owner.BindingEpoch,
		UsageBaseTokens: usageBase, UsageBaseReported: operation.entry.OperationUsageBaseTokens != nil,
		BudgetDecision: decision, ActorKind: actorKind, ActorID: actorID,
	})
}

func (l *loopGoalManagedInputLifecycle) reconcileClaimError(
	ctx context.Context,
	operation *managedGoalOperation,
	claimed goalpkg.ClaimedPrompt,
	cause error,
) (session.ManagedInputSubmission, error) {
	owner := operationOwner(operation)
	entry, err := l.store.GetSessionInputQueueEntryByID(ctx, operation.entry.ID)
	if err != nil {
		return session.ManagedInputSubmission{}, l.effectError(
			owner,
			session.EffectUnknown,
			errors.Join(cause, err),
		)
	}
	if claimed.DispatchToken != "" && entry.DispatchTokenHash == managedGoalDispatchTokenHash(claimed.DispatchToken) &&
		(entry.Status == store.SessionInputQueueStatusDispatching || entry.Status == store.SessionInputQueueStatusSent) {
		return l.submission(operation, claimed, 0), nil
	}
	if entry.Status == store.SessionInputQueueStatusQueued && entry.DispatchTokenHash == "" &&
		entry.TerminalAt == nil && entry.FenceKind == "" {
		return session.ManagedInputSubmission{}, l.effectError(
			owner,
			session.EffectKnownFalse,
			cause,
		)
	}
	if managedGoalEntrySettled(&entry) {
		return session.ManagedInputSubmission{}, &session.ManagedInputEffectError{
			Owner:      owner,
			Certainty:  session.EffectKnownFalse,
			ReasonCode: firstNonEmptyManagedGoal(entry.TerminalReasonCode, entry.FenceReasonCode),
			Finalized:  true,
			Err:        cause,
		}
	}
	if markErr := l.store.MarkAmbiguous(ctx, goalpkg.AmbiguousRequest{
		Key:                  operation.key,
		ExpectedControlEpoch: owner.ControlEpoch,
		ExpectedBindingEpoch: owner.BindingEpoch,
		ExecutionID:          owner.TaskRunID,
		QueueEntryID:         owner.QueueEntryID,
		PromptID:             owner.PromptID,
		Cause:                looppkg.ReasonCodeGoalRecoveryAmbiguous,
	}); markErr != nil {
		return session.ManagedInputSubmission{}, l.effectError(
			owner,
			session.EffectUnknown,
			errors.Join(cause, markErr),
		)
	}
	l.promptSettled(owner.QueueEntryID)
	return session.ManagedInputSubmission{}, &session.ManagedInputEffectError{
		Owner:      owner,
		Certainty:  session.EffectUnknown,
		ReasonCode: string(looppkg.ReasonCodeGoalRecoveryAmbiguous),
		Finalized:  true,
		Err:        cause,
	}
}

func (l *loopGoalManagedInputLifecycle) submission(
	operation *managedGoalOperation,
	claimed goalpkg.ClaimedPrompt,
	budgetVersion int64,
) session.ManagedInputSubmission {
	if operation.checkpoint.PromptKind != loopManagedPromptKindCompact {
		l.binder.notifyGoalToolsChanged()
	}
	owner := operationOwner(operation)
	meta := session.ManagedInputPromptMeta{
		LoopRunID: owner.LoopRunID, NodeID: string(operation.key.NodeID), PromptID: owner.PromptID,
		Kind: owner.PromptKind, Generation: int64(operation.key.Generation), ItemIndex: operation.key.ItemIndex,
		PromptAttempt: owner.PromptAttempt,
	}
	if owner.PromptKind != loopManagedPromptKindCompact {
		turn := claimed.Checkpoint.TurnsUsed
		meta.Turn = &turn
	}
	delivery := session.PromptDeliveryNormal
	if owner.PromptKind == loopManagedPromptKindCompact {
		delivery = session.PromptDeliveryMaintenance
	}
	return session.ManagedInputSubmission{
		Delivery: delivery,
		Owner:    owner, PromptMeta: meta, DispatchToken: claimed.DispatchToken,
		BudgetVersion: budgetVersion, StartedAt: l.currentTime(),
		UsageReporter: l.usageReporter(owner.QueueEntryID),
	}
}

func (l *loopGoalManagedInputLifecycle) effectError(
	owner session.ManagedInputOwner,
	certainty session.EffectCertainty,
	err error,
) error {
	return &session.ManagedInputEffectError{
		Owner: owner, Certainty: certainty,
		ReasonCode: string(looppkg.ReasonCodeGoalPromptRequestFailed), Err: err,
	}
}

func (l *loopGoalManagedInputLifecycle) currentTime() time.Time {
	if l != nil && l.now != nil {
		return l.now().UTC()
	}
	return time.Now().UTC()
}

func managedGoalReadyBoundary(operation *managedGoalOperation) (goalpkg.BudgetBoundary, int) {
	if operation.entry.PromptKind == loopManagedPromptKindCompact {
		return goalpkg.BudgetBeforeCompact, operation.checkpoint.TurnsUsed
	}
	return goalpkg.BudgetBeforeWork, operation.checkpoint.TurnsUsed + 1
}

func managedGoalUsageBase(value *int64) (int64, bool) {
	if value == nil {
		return 0, false
	}
	return max(*value, 0), true
}

func managedGoalDispatchActor(exec *execution.Execution) (string, string) {
	if exec != nil {
		kind := strings.TrimSpace(string(exec.ClaimedBy.Kind.Normalize()))
		ref := strings.TrimSpace(exec.ClaimedBy.Ref)
		if kind != "" && ref != "" {
			return kind, ref
		}
	}
	return string(actorpkg.KindDaemon), loopActionRuntimeActorRef
}

func managedGoalEntrySettled(entry *store.SessionInputQueueEntry) bool {
	return entry.TerminalAt != nil || strings.TrimSpace(entry.FenceKind) != ""
}

func managedGoalDispatchTokenHash(token string) string {
	digest := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(digest[:])
}

// managedGoalInstancePaused reports the store's in-transaction refusal of a claim on a paused lineage.
func managedGoalInstancePaused(err error) bool {
	reason, ok := errors.AsType[*looppkg.ReasonError](err)
	return ok && reason != nil && string(reason.Code) == agentinstance.ErrPaused.Error()
}

func managedGoalReasonCode(value string) looppkg.ReasonCode {
	return looppkg.ReasonCode(strings.TrimSpace(value))
}
