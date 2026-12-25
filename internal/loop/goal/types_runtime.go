package goal

import (
	"context"

	"github.com/compozy/compozy/internal/loop"
)

// PromptRecoveryIdentity is the complete persisted identity eligible for event reconciliation.
type PromptRecoveryIdentity struct {
	Key                  TurnKey
	ExpectedControlEpoch int64
	ExpectedBindingEpoch int64
	QueueEntryID         string
	PromptID             string
	SessionID            string
}

// PromptRecovery proves an exact terminal result from correlated session events.
type PromptRecovery interface {
	ReconcileTerminalFromEvents(
		context.Context,
		PromptRecoveryIdentity,
	) (loop.ActionPromptResult, bool, error)
}

// BudgetBoundary identifies one synchronous nested-budget fence.
type BudgetBoundary string

const (
	BudgetBeforeWork    BudgetBoundary = "before_work"
	BudgetAfterWork     BudgetBoundary = "after_work"
	BudgetBeforeCompact BudgetBoundary = "before_compact"
	BudgetAfterCompact  BudgetBoundary = "after_compact"
	BudgetBeforeJudge   BudgetBoundary = "before_judge"
	BudgetAfterJudge    BudgetBoundary = "after_judge"
)

// BudgetBoundarySnapshot carries cumulative task usage at one effect boundary.
type BudgetBoundarySnapshot struct {
	Key                  TurnKey
	ExecutionID          string
	ExpectedControlEpoch int64
	ExpectedBindingEpoch int64
	ExpectedPhase        string
	ExpectedQueueEntryID string
	ExpectedPromptID     string
	Boundary             BudgetBoundary
	Phase                string
	Turn                 int64
	OperationID          string
	OperationBaseTokens  int64
	LiveTokensUsed       int64
	TokensReported       bool
}

// BudgetGuard owns the budget fences of a Goal.
type BudgetGuard interface {
	// FlushAndCheck synchronously flushes usage and returns a short-lived durable decision.
	FlushAndCheck(context.Context, BudgetBoundarySnapshot) (BudgetDecision, error)
	// BudgetAllows applies the rule of FlushAndCheck to the recorded usage without a write.
	// Its answer authorizes no effect: only a decision of FlushAndCheck does.
	BudgetAllows(context.Context, BudgetBoundarySnapshot) (bool, error)
}

// ExecutorStore is the durable Goal state needed by the convergence worker.
type ExecutorStore interface {
	WaitStore
	TurnStore
	JudgeStore
}
