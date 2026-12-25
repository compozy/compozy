package gate

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/loop/dsl"
)

const blockerGateTimeout = "gate_timeout"

// errGateTimeout is the cause of a context that ended at the authored gate timeout. A cancellation or
// a deadline of the caller has a different cause, so it does not become a timeout verdict.
var errGateTimeout = errors.New("loop gate: authored timeout elapsed")

func contextWithGateTimeout(ctx context.Context, gate Gate) (context.Context, context.CancelFunc) {
	if gate.Timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeoutCause(ctx, gate.Timeout, errGateTimeout)
}

func gateTimedOut(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), errGateTimeout)
}

// timeoutResult reports a criterion that the gate timeout stopped. The cause stays visible as a
// warning, because it can also carry a failed cleanup.
func timeoutResult(gate Gate, criterion dsl.GateCriterion, cause error) CriterionResult {
	result := CriterionResult{
		ID:      criterion.ID,
		Type:    criterion.Type,
		Outcome: VerdictOutcomeTimeout,
		BlockingIssues: []BlockingIssue{{
			ID:   blockerGateTimeout,
			Note: fmt.Sprintf("gate %q did not finish in %s", gate.ID, gate.Timeout),
		}},
	}
	if cause != nil {
		result.Warnings = []DiagnosticWarning{{Code: blockerGateTimeout, Message: cause.Error()}}
	}
	return result
}
