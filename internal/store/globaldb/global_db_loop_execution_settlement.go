package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const (
	loopRunEventExecutionCompleted = "execution.completed"
	loopRunEventExecutionFailed    = "execution.failed"
	failureKindOperatorForced      = "operator_forced"
)

// ReserveExecutionSettlement reserves one active execution lease while persistence retries run.
func (g *LoopExecutionRepo) ReserveExecutionSettlement(
	ctx context.Context,
	admission execution.SettlementAdmission,
) (func(), error) {
	if err := g.checkReady(ctx, "reserve execution settlement"); err != nil {
		return nil, err
	}
	return g.settlements.Reserve(ctx, admission, g.ReadExecutionLease)
}

// RecoverExpiredExecutions requeues or exhausts stale leases under the recovery-version handshake.
func (g *LoopExecutionRepo) RecoverExpiredExecutions(
	ctx context.Context,
	recovery execution.ExpiredLeaseRecovery,
) ([]execution.ExpiredLeaseRecoveryResult, error) {
	if err := g.checkReady(ctx, "recover expired loop executions"); err != nil {
		return nil, err
	}
	normalized, err := recovery.Normalize(g.now().UTC())
	if err != nil {
		return nil, err
	}
	recovered := make([]execution.ExpiredLeaseRecoveryResult, 0)
	if err := g.settlements.WithRecoveryLock(func(reserved map[string]string) error {
		return g.withImmediateTransaction(
			ctx,
			"recover expired loop executions",
			func(exec globalSQLExecutor) error {
				items, txErr := g.recoverExpiredExecutionsWithExecutor(ctx, exec, &normalized, reserved)
				if txErr != nil {
					return txErr
				}
				recovered = items
				return nil
			},
		)
	}); err != nil {
		return nil, err
	}
	return recovered, nil
}

func (g *LoopExecutionRepo) recoverExpiredExecutionsWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	normalized *execution.ExpiredLeaseRecovery,
	reserved map[string]string,
) ([]execution.ExpiredLeaseRecoveryResult, error) {
	queries := sqlcgen.New(exec)
	ids, err := queries.ListExpiredLoopExecutionIDs(ctx, nullableExecTime(normalized.Now))
	if err != nil {
		return nil, fmt.Errorf("store: list expired loop executions: %w", err)
	}
	recovered := make([]execution.ExpiredLeaseRecoveryResult, 0, len(ids))
	for _, id := range ids {
		if normalized.Limit > 0 && len(recovered) >= normalized.Limit {
			break
		}
		current, err := getLoopExecutionByIDWithExecutor(ctx, exec, id)
		if err != nil {
			return nil, err
		}
		if !current.Status.ActiveLease() || current.LeaseUntil.IsZero() || current.LeaseUntil.After(normalized.Now) {
			continue
		}
		if normalized.Deferred(&current) {
			continue
		}
		if reservedHash, ok := reserved[current.ID]; ok && reservedHash == current.ClaimTokenHash {
			continue
		}
		item, applied, err := recoverOneExpiredExecution(ctx, exec, queries, &current, normalized)
		if err != nil {
			return nil, err
		}
		if applied {
			recovered = append(recovered, item)
		}
	}
	return recovered, nil
}

func recoverOneExpiredExecution(
	ctx context.Context,
	exec globalSQLExecutor,
	queries *sqlcgen.Queries,
	current *execution.Execution,
	normalized *execution.ExpiredLeaseRecovery,
) (execution.ExpiredLeaseRecoveryResult, bool, error) {
	prevStatus := current.Status
	prevSessionID := current.SessionID
	prevLeaseUntil := current.LeaseUntil
	prevClaimHash := current.ClaimTokenHash
	exhausted := current.Kind != execution.KindCoordinator &&
		current.Attempt+current.RecoveryCount >= current.MaxAttempts
	var (
		affected int64
		err      error
	)
	if exhausted {
		affected, err = queries.ExhaustExpiredLoopExecution(ctx, sqlcgen.ExhaustExpiredLoopExecutionParams{
			Error:                  nullableExecString(execution.LeaseRecoveryExhaustedReason),
			EndedAt:                nullableExecTime(normalized.Now),
			ID:                     current.ID,
			ExpectedStatus:         string(prevStatus),
			ExpectedClaimTokenHash: nullableExecString(prevClaimHash),
		})
	} else {
		var delta int64
		if current.Kind != execution.KindCoordinator {
			delta = 1
		}
		affected, err = queries.RequeueExpiredLoopExecution(ctx, sqlcgen.RequeueExpiredLoopExecutionParams{
			RecoveryDelta:          delta,
			ID:                     current.ID,
			ExpectedStatus:         string(prevStatus),
			ExpectedClaimTokenHash: nullableExecString(prevClaimHash),
		})
	}
	if err != nil {
		return execution.ExpiredLeaseRecoveryResult{}, false, fmt.Errorf(
			"store: recover expired execution %q: %w", current.ID, err,
		)
	}
	if affected == 0 {
		return execution.ExpiredLeaseRecoveryResult{}, false, nil
	}
	if exhausted {
		if err := closeTerminalRunAgentBinding(ctx, exec, current, normalized.Now); err != nil {
			return execution.ExpiredLeaseRecoveryResult{}, false, err
		}
		if err := settleExhaustedExpiredWorkerSideEffects(ctx, exec, current, normalized); err != nil {
			return execution.ExpiredLeaseRecoveryResult{}, false, err
		}
	}
	updated, err := getLoopExecutionByIDWithExecutor(ctx, exec, current.ID)
	if err != nil {
		return execution.ExpiredLeaseRecoveryResult{}, false, err
	}
	return execution.ExpiredLeaseRecoveryResult{
		Execution:              updated,
		PreviousStatus:         prevStatus,
		PreviousSessionID:      prevSessionID,
		PreviousLeaseUntil:     prevLeaseUntil,
		PreviousClaimTokenHash: prevClaimHash,
		Reason:                 normalized.Reason,
		Exhausted:              exhausted,
	}, true, nil
}

func settleExhaustedExpiredWorkerSideEffects(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	normalized *execution.ExpiredLeaseRecovery,
) error {
	if !current.IsLoopWorker() {
		_, err := refreshLoopTokensUsedWithExecutor(ctx, exec, current.LoopRunID)
		return err
	}
	if err := recordLoopNodeTerminalWithExecutor(
		ctx, exec, current, loopNodeOutcomeFailure, nil, exhaustedLeaseFailureOutputRef(), normalized.Now,
	); err != nil {
		return err
	}
	if err := appendExecutionOutcomeEventWithExecutor(
		ctx, exec, current, loopRunEventExecutionFailed, execution.LeaseRecoveryExhaustedReason, normalized.Now,
	); err != nil {
		return err
	}
	return enqueueExhaustedWorkerCoordinatorWake(ctx, exec, current, normalized)
}

func exhaustedLeaseFailureOutputRef() string {
	failure := looppkg.NewActionFailure(
		execution.LeaseRecoveryExhaustedReason,
		"execution lease expired and recovery budget was exhausted",
		"Inspect execution diagnostics and retry or amend the Loop node.",
	)
	if ref, ok := looppkg.ActionFailureOutputRef(failure); ok {
		return ref
	}
	return execution.LeaseRecoveryExhaustedReason
}

func enqueueExhaustedWorkerCoordinatorWake(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	normalized *execution.ExpiredLeaseRecovery,
) error {
	loopRunID := strings.TrimSpace(current.LoopRunID)
	if loopRunID == "" {
		return nil
	}
	loopRun, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(loopRunID))
	if errors.Is(err, looppkg.ErrRunNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !loopRun.Status.Live() {
		return nil
	}
	origin := normalized.Actor.Origin
	if origin.Kind.Normalize() == "" || strings.TrimSpace(origin.Ref) == "" {
		origin = actor.Origin{Kind: actor.OriginKindDaemon, Ref: "daemon.loop-lease-recovery"}
	}
	wakeKey := fmt.Sprintf("loop.coordinator.lease_exhausted.%s.%s", loopRunID, current.ID)
	_, err = reserveOrReuseOpenLoopCoordinatorExecution(ctx, exec, loopRun, origin, normalized.Now, wakeKey)
	return err
}

func (g *LoopExecutionRepo) settleLoopExecutionWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *execution.TerminalMutation,
) error {
	previous := mutation.Previous()
	current, err := getLoopExecutionByIDWithExecutor(ctx, exec, previous.ExecutionID)
	if err != nil {
		return err
	}
	switch mutation.Status() {
	case execution.StatusCompleted:
		return settleCompletedLoopExecution(ctx, exec, &current, mutation)
	case execution.StatusFailed:
		return settleFailedLoopExecution(ctx, exec, &current, mutation)
	default:
		return fmt.Errorf("%w: unsupported execution settlement status %q", execution.ErrValidation, mutation.Status())
	}
}

func settleCompletedLoopExecution(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	mutation *execution.TerminalMutation,
) error {
	resultPayload := normalizeExecJSON(mutation.Result())
	affected, err := sqlcgen.New(exec).SettleLoopExecution(ctx, sqlcgen.SettleLoopExecutionParams{
		Status:         string(execution.StatusCompleted),
		ResultJson:     nullableExecRawJSON(resultPayload),
		FailureKind:    "",
		TokensUsed:     mutation.TokensUsed(),
		EndedAt:        nullableExecTime(mutation.At()),
		ID:             current.ID,
		ClaimTokenHash: nullableExecString(current.ClaimTokenHash),
	})
	if err != nil {
		return fmt.Errorf("store: settle completed execution %q: %w", current.ID, err)
	}
	if affected == 0 {
		return execution.ErrConflict
	}
	current.TokensUsed = max(current.TokensUsed, mutation.TokensUsed())
	if err := settleCompletedActionSideEffects(
		ctx, exec, current, resultPayload, mutation.ControlPending(), mutation.At(),
	); err != nil {
		return err
	}
	return nil
}

func settleCompletedActionSideEffects(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	resultPayload json.RawMessage,
	controlPending bool,
	at time.Time,
) error {
	if !current.IsLoopWorker() {
		return nil
	}
	if controlPending {
		recorded, err := updateLoopNodeOutputStatusWithExecutor(
			ctx,
			exec,
			current,
			strings.TrimSpace(current.LoopRunID),
			looppkg.GenerationOutputStatusControlPending,
			"",
		)
		if err != nil {
			return err
		}
		if !recorded {
			return fmt.Errorf(
				"%w: coordinator control output for execution %q was fenced",
				looppkg.ErrStaleGenerationOutput,
				current.ID,
			)
		}
		if _, err := refreshLoopTokensUsedWithExecutor(ctx, exec, current.LoopRunID); err != nil {
			return err
		}
	} else if err := recordLoopNodeTerminalWithExecutor(
		ctx, exec, current, "success", resultPayload, "", at,
	); err != nil {
		return err
	}
	if err := closeTerminalRunAgentBinding(ctx, exec, current, at); err != nil {
		return err
	}
	return appendExecutionOutcomeEventWithExecutor(ctx, exec, current, loopRunEventExecutionCompleted, "", at)
}

func settleFailedLoopExecution(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	mutation *execution.TerminalMutation,
) error {
	failure := mutation.Failure()
	if current.Kind == execution.KindCoordinator {
		failure = execution.CanonicalCoordinatorFailure(failure)
	}
	failureKind := failureKindFromMetadata(failure.Metadata)
	affected, err := sqlcgen.New(exec).SettleLoopExecution(ctx, sqlcgen.SettleLoopExecutionParams{
		Status:         string(execution.StatusFailed),
		Error:          nullableExecString(failure.Error),
		FailureKind:    failureKind,
		TokensUsed:     mutation.TokensUsed(),
		EndedAt:        nullableExecTime(mutation.At()),
		ID:             current.ID,
		ClaimTokenHash: nullableExecString(current.ClaimTokenHash),
	})
	if err != nil {
		return fmt.Errorf("store: settle failed execution %q: %w", current.ID, err)
	}
	if affected == 0 {
		return execution.ErrConflict
	}
	current.TokensUsed = max(current.TokensUsed, mutation.TokensUsed())
	return settleFailedExecutionSideEffects(ctx, exec, current, failure, mutation.At())
}

func settleFailedExecutionSideEffects(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	failure execution.Failure,
	at time.Time,
) error {
	if current.Kind == execution.KindCoordinator {
		return settleCoordinatorFailureLoopWithExecutor(ctx, exec, current, failure, at)
	}
	if !current.IsLoopWorker() {
		return nil
	}
	if err := recordLoopNodeTerminalWithExecutor(
		ctx, exec, current, loopNodeOutcomeFailure, nil, loopFailureOutputRef(failure), at,
	); err != nil {
		return err
	}
	return appendExecutionOutcomeEventWithExecutor(ctx, exec, current, loopRunEventExecutionFailed, failure.Error, at)
}

func settleCoordinatorFailureLoopWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	failure execution.Failure,
	at time.Time,
) error {
	if current.Kind != execution.KindCoordinator {
		return nil
	}
	loopRunID := strings.TrimSpace(current.LoopRunID)
	if loopRunID == "" {
		return nil
	}
	loopRun, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(loopRunID))
	if errors.Is(err, looppkg.ErrRunNotFound) || err != nil {
		if errors.Is(err, looppkg.ErrRunNotFound) {
			return nil
		}
		return err
	}
	if _, err := refreshLoopTokensUsedWithExecutor(ctx, exec, loopRunID); err != nil {
		return err
	}
	if loopRun.Status.Terminal() {
		return nil
	}
	details, ok := execution.CoordinatorFailureFromFailure(failure)
	if !ok {
		return nil
	}
	return updateLoopBoundaryStatusWithFailure(
		ctx,
		exec,
		loopRun,
		looppkg.StatusFailed,
		looppkg.TransitionCauseCoordinatorFailure,
		at,
		loopRun.Generation,
		&details,
	)
}

func appendExecutionOutcomeEventWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	kind string,
	errMsg string,
	at time.Time,
) error {
	if !current.IsLoopWorker() {
		return nil
	}
	nodeID := ""
	if current.NodeID != nil {
		nodeID = strings.TrimSpace(*current.NodeID)
	}
	payload := map[string]any{
		loopRunEventPayloadKeyExecutionID: current.ID,
		loopRunEventPayloadKeyKind:        string(current.Kind),
		loopRunEventPayloadKeyNodeID:      nodeID,
		watchEventsPayloadAttemptKey:      current.Attempt,
		columnTokensUsed:                  current.TokensUsed,
		execMetadataAgentNameKey:          current.AgentName,
	}
	if strings.TrimSpace(errMsg) != "" {
		payload["error"] = strings.TrimSpace(errMsg)
	}
	return appendLoopRunEventWithExecutor(
		ctx,
		exec,
		looppkg.RunID(current.LoopRunID),
		looppkg.WorkspaceID(current.WorkspaceID),
		kind,
		payload,
		at,
	)
}

func refreshLoopTokensUsedWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	loopRunID string,
) (int64, error) {
	tokensUsed, err := sqlcgen.New(exec).SumLoopExecutionTokens(ctx, strings.TrimSpace(loopRunID))
	if err != nil {
		return 0, fmt.Errorf("store: sum loop run %q execution tokens: %w", loopRunID, err)
	}
	affected, err := sqlcgen.New(exec).UpdateLoopRunTokens(ctx, sqlcgen.UpdateLoopRunTokensParams{
		TokensUsed: tokensUsed,
		ID:         strings.TrimSpace(loopRunID),
	})
	if err != nil {
		return 0, fmt.Errorf("store: refresh loop run %q tokens_used: %w", loopRunID, err)
	}
	if affected == 0 {
		return 0, fmt.Errorf("store: loop run %q: %w", loopRunID, looppkg.ErrRunNotFound)
	}
	return tokensUsed, nil
}

func failureKindFromMetadata(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var envelope struct {
		FailureKind string `json:"failure_kind"`
	}
	if json.Unmarshal(raw, &envelope) == nil && strings.TrimSpace(envelope.FailureKind) == failureKindOperatorForced {
		return failureKindOperatorForced
	}
	return ""
}
