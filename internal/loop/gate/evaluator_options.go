package gate

import (
	"time"

	"github.com/compozy/compozy/internal/loop/dsl"
)

// Evaluator evaluates gate criteria using injected runtime boundaries.
type Evaluator struct {
	commands               CommandRunner
	judges                 JudgeRunner
	tools                  ToolCaller
	maxRevisionsCeiling    int
	brokenJudgeStreakLimit int
	autonomyRecorder       AutonomyEventRecorder
	now                    func() time.Time
}

var _ GateEvaluator = (*Evaluator)(nil)

// Option configures an Evaluator.
type Option func(*Evaluator)

// WithAutonomyEventRecorder injects optional best-effort autonomy history recording.
func WithAutonomyEventRecorder(recorder AutonomyEventRecorder) Option {
	return func(e *Evaluator) { e.autonomyRecorder = recorder }
}

// WithCommandRunner injects command criterion execution.
func WithCommandRunner(runner CommandRunner) Option {
	return func(e *Evaluator) {
		e.commands = runner
	}
}

// WithJudgeRunner injects agent-judge criterion execution.
func WithJudgeRunner(runner JudgeRunner) Option {
	return func(e *Evaluator) {
		e.judges = runner
	}
}

// WithToolCaller injects tools/call dispatch for extension criteria.
func WithToolCaller(caller ToolCaller) Option {
	return func(e *Evaluator) {
		e.tools = caller
	}
}

// WithMaxRevisionsCeiling overrides the structural max_revisions ceiling.
func WithMaxRevisionsCeiling(ceiling int) Option {
	return func(e *Evaluator) {
		e.maxRevisionsCeiling = ceiling
	}
}

// WithBrokenJudgeStreakLimit overrides the ADR-012 broken judge streak limit.
func WithBrokenJudgeStreakLimit(limit int) Option {
	return func(e *Evaluator) {
		e.brokenJudgeStreakLimit = limit
	}
}

// NewEvaluator creates an evaluator with deterministic defaults.
func NewEvaluator(opts ...Option) *Evaluator {
	evaluator := &Evaluator{
		maxRevisionsCeiling:    dsl.GateMaxRevisionsCeiling,
		brokenJudgeStreakLimit: DefaultBrokenJudgeStreakLimit,
		now:                    time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(evaluator)
		}
	}
	if evaluator.maxRevisionsCeiling <= 0 {
		evaluator.maxRevisionsCeiling = dsl.GateMaxRevisionsCeiling
	}
	if evaluator.brokenJudgeStreakLimit <= 0 {
		evaluator.brokenJudgeStreakLimit = DefaultBrokenJudgeStreakLimit
	}
	if evaluator.now == nil {
		evaluator.now = time.Now
	}
	return evaluator
}
