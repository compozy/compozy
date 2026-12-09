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

const (
	loopRunTerminalReason       = "loop_run_terminal"
	reconciledRunTerminalReason = "reconciled_run_terminal"
	runMissingReason            = "run_missing"
)

type loopSettlementOutcome struct {
	result         looppkg.SettleResult
	recordsSettled int
}

// settleLoopRunTerminal is the sole authority for terminal Loop execution settlement.
func settleLoopRunTerminal(
	ctx context.Context,
	exec globalSQLExecutor,
	runID string,
	cause looppkg.TerminalCause,
) (looppkg.SettleResult, error) {
	outcome, err := settleLoopRunTerminalWithReason(ctx, exec, runID, cause, loopRunTerminalReason)
	return outcome.result, err
}

func settleLoopRunTerminalWithReason(
	ctx context.Context,
	exec globalSQLExecutor,
	runID string,
	cause looppkg.TerminalCause,
	reason string,
) (loopSettlementOutcome, error) {
	trimmedRunID := strings.TrimSpace(runID)
	if trimmedRunID == "" {
		return loopSettlementOutcome{}, fmt.Errorf("%w: loop run id is required", looppkg.ErrValidation)
	}
	coordinatorStatus, err := loopSettlementTarget(cause)
	if err != nil {
		return loopSettlementOutcome{}, err
	}
	cancelReason := strings.TrimSpace(reason)
	if cancelReason == "" {
		cancelReason = loopRunTerminalReason
	}
	now := time.Now().UTC()
	queries := sqlcgen.New(exec)
	liveIDs, err := queries.ListLiveLoopExecutionIDs(ctx, trimmedRunID)
	if err != nil {
		return loopSettlementOutcome{}, fmt.Errorf("store: list live executions for Loop %q: %w", trimmedRunID, err)
	}
	affected, err := queries.CancelOpenLoopExecutions(ctx, sqlcgen.CancelOpenLoopExecutionsParams{
		EndedAt:   nullableExecTime(now),
		Error:     nullableExecString(cancelReason),
		LoopRunID: trimmedRunID,
	})
	if err != nil {
		return loopSettlementOutcome{}, fmt.Errorf("store: cancel live executions for Loop %q: %w", trimmedRunID, err)
	}
	cellsSettled := 0
	for _, execID := range liveIDs {
		current, loadErr := getLoopExecutionByIDWithExecutor(ctx, exec, execID)
		if loadErr != nil {
			return loopSettlementOutcome{}, fmt.Errorf("store: load terminal Loop execution %q: %w", execID, loadErr)
		}
		if current.IsLoopWorker() {
			cellsSettled++
		}
		if err := closeTerminalRunAgentBinding(ctx, exec, &current, now); err != nil {
			return loopSettlementOutcome{}, fmt.Errorf(
				"store: close terminal Loop execution %q binding: %w", execID, err,
			)
		}
	}
	return loopSettlementOutcome{
		result: looppkg.SettleResult{
			CellsSettled:      cellsSettled,
			RunsCanceled:      int(affected),
			CoordinatorStatus: coordinatorStatus,
		},
		recordsSettled: int(affected),
	}, nil
}

func loopSettlementTarget(cause looppkg.TerminalCause) (execution.Status, error) {
	switch cause {
	case looppkg.TerminalCauseDone, looppkg.TerminalCauseNoOp:
		return execution.StatusCompleted, nil
	case looppkg.TerminalCauseFailed, looppkg.TerminalCauseExhausted, looppkg.TerminalCauseStalled:
		return execution.StatusFailed, nil
	case looppkg.TerminalCauseCanceled, looppkg.TerminalCauseRunMissing:
		return execution.StatusCanceled, nil
	default:
		return "", fmt.Errorf("%w: unsupported terminal cause %q", looppkg.ErrValidation, cause)
	}
}

func terminalCauseForLoopStatus(status looppkg.Status) (looppkg.TerminalCause, error) {
	switch status {
	case looppkg.StatusDone:
		return looppkg.TerminalCauseDone, nil
	case looppkg.StatusNoOp:
		return looppkg.TerminalCauseNoOp, nil
	case looppkg.StatusBlocked, looppkg.StatusFailed:
		return looppkg.TerminalCauseFailed, nil
	case looppkg.StatusExhausted:
		return looppkg.TerminalCauseExhausted, nil
	case looppkg.StatusStalled:
		return looppkg.TerminalCauseStalled, nil
	case looppkg.StatusCanceled:
		return looppkg.TerminalCauseCanceled, nil
	default:
		return "", fmt.Errorf("%w: unsupported terminal loop status %q", looppkg.ErrValidation, status)
	}
}
