package loop

import "github.com/compozy/compozy/internal/loop/execution"

// TerminalCause is the terminal outcome that determines Loop execution settlement.
type TerminalCause string

const (
	TerminalCauseDone       TerminalCause = "done"
	TerminalCauseNoOp       TerminalCause = "no-op"
	TerminalCauseFailed     TerminalCause = "failed"
	TerminalCauseExhausted  TerminalCause = "exhausted"
	TerminalCauseStalled    TerminalCause = "stalled"
	TerminalCauseCanceled   TerminalCause = "canceled"
	TerminalCauseRunMissing TerminalCause = "run_missing"
)

// SettleResult summarizes one atomic Loop execution-record settlement.
type SettleResult struct {
	CellsSettled      int
	RunsCanceled      int
	CoordinatorStatus execution.Status
}
