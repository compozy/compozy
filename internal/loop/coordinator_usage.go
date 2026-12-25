package loop

import (
	"context"
	"sync/atomic"

	"github.com/compozy/compozy/internal/loop/gate"
)

type coordinatorUsageContextKey struct{}

// coordinatorUsage sums the tokens of the judges that one coordinator execution ran. A judge spends its
// tokens also when a busy database repeats the evaluation, or when its plan fails or is replaced.
type coordinatorUsage struct {
	tokens atomic.Int64
}

var _ gate.JudgeUsageReporter = (*coordinatorUsage)(nil)

// ReportJudgeTokensUsed adds the token total of one gate evaluation.
func (u *coordinatorUsage) ReportJudgeTokensUsed(tokens int64) {
	if tokens > 0 {
		u.tokens.Add(tokens)
	}
}

func contextWithCoordinatorUsage(ctx context.Context, usage *coordinatorUsage) context.Context {
	return context.WithValue(ctx, coordinatorUsageContextKey{}, usage)
}

// coordinatorJudgeUsageReporter returns nil when the evaluation does not run in a coordinator execution.
func coordinatorJudgeUsageReporter(ctx context.Context) gate.JudgeUsageReporter {
	usage, ok := ctx.Value(coordinatorUsageContextKey{}).(*coordinatorUsage)
	if !ok {
		return nil
	}
	return usage
}
