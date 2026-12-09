package loop

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/loop/gate"
)

const (
	generationOutputPending        = "pending"
	generationOutputEnqueued       = "enqueued"
	generationOutputRunning        = "running"
	generationOutputRetrying       = "retrying"
	generationOutputWaiting        = "waiting"
	generationOutputPaused         = "paused"
	generationOutputAwaitingChild  = "awaiting_child"
	generationOutputControlPending = GenerationOutputStatusControlPending
	generationOutputAwaitingGoal   = GenerationOutputStatusAwaitingGoal
	generationOutputSucceeded      = "succeeded"
	generationOutputPartial        = "partial"
	generationOutputFailed         = "failed"
	generationOutputCanceled       = "canceled"
	generationOutputQuarantined    = "quarantined"

	childLoopTimeoutReason     = "child_loop_timeout"
	blockingIssuesRepeatedCode = "blocking_issues_repeated"
)

const (
	// GenerationOutputStatusControlPending identifies a completed worker whose Loop control is unsettled.
	GenerationOutputStatusControlPending = "control_pending"
	// GenerationOutputStatusAwaitingGoal identifies a settled pause or approval gate awaiting re-entry.
	GenerationOutputStatusAwaitingGoal = "awaiting_goal"
)

// GenerationOutputStatusParked reports whether a cell is deliberately excluded
// from scheduling, rerun, and no-progress arithmetic.
func GenerationOutputStatusParked(status string) bool {
	switch strings.TrimSpace(status) {
	case generationOutputPaused,
		generationOutputWaiting,
		generationOutputAwaitingGoal,
		generationOutputQuarantined:
		return true
	default:
		return false
	}
}

// CoordinatorExecutionReader is the execution read seam required by the loop coordinator.
type CoordinatorExecutionReader interface {
	GetExecution(ctx context.Context, id string) (execution.Execution, error)
}

// GenerationOutputLister reads loop-owned generation output snapshots.
type GenerationOutputLister interface {
	ListGenerationOutputs(
		ctx context.Context,
		workspaceID WorkspaceID,
		runID RunID,
		generation int,
	) ([]GenerationOutput, error)
}

// GenerationOutputReader lists snapshots and hydrates externalized output payloads for the coordinator.
type GenerationOutputReader interface {
	GenerationOutputLister
	GenerationOutputPayloadReader
}

// NodeAttemptReader reads the immutable attempt ledger for lifecycle planning and repair context.
type NodeAttemptReader interface {
	ListNodeAttempts(
		ctx context.Context,
		workspaceID WorkspaceID,
		runID RunID,
	) ([]NodeAttempt, error)
}

// NodeControlReader reads cross-generation parked state for succession planning.
type NodeControlReader interface {
	ListNodeControls(context.Context, WorkspaceID, RunID) ([]NodeControl, error)
}

// GateDecisionReader reads persisted human decisions for coordinator gate re-evaluation.
type GateDecisionReader interface {
	ListLoopGateDecisions(
		ctx context.Context,
		ws WorkspaceID,
		runID RunID,
		generation int,
		gateID NodeID,
	) (map[string]gate.HumanDecision, error)
}

// CoordinatorRunner computes loop generation plans without mutating execution storage.
type CoordinatorRunner struct {
	candidateVerifier  WorktreeCandidateVerifier
	executions         CoordinatorExecutionReader
	store              Store
	outputs            GenerationOutputReader
	attempts           NodeAttemptReader
	controls           NodeControlReader
	verdicts           gate.VerdictReader
	hooks              HookDispatcher
	gateEvaluator      gate.GateEvaluator
	actionRegistry     *ActionRegistry
	runtimeCatalog     WorkspaceRuntimeCatalog
	targetHealth       TargetHealth
	targetProbes       sync.Map
	logger             *slog.Logger
	now                func() time.Time
	retryRand          func() float64
	watchPoller        WatchPoller
	watchEventsLedger  WatchEventsLedger
	watchSilenceWindow time.Duration
}

var _ CoordinatorPlanner = (*CoordinatorRunner)(nil)

// NewCoordinatorRunner constructs the in-daemon loop generation coordinator.
func NewCoordinatorRunner(
	executions CoordinatorExecutionReader,
	loopStore Store,
	outputs GenerationOutputReader,
	logger *slog.Logger,
	opts ...CoordinatorRunnerOption,
) (*CoordinatorRunner, error) {
	if executions == nil {
		return nil, fmt.Errorf("%w: execution reader is required", ErrValidation)
	}
	if loopStore == nil {
		return nil, fmt.Errorf("%w: loop store is required", ErrValidation)
	}
	if outputs == nil {
		return nil, fmt.Errorf("%w: generation output reader is required", ErrValidation)
	}
	if logger == nil {
		logger = slog.Default()
	}
	runner := &CoordinatorRunner{
		executions:         executions,
		store:              loopStore,
		outputs:            outputs,
		logger:             logger,
		now:                time.Now,
		retryRand:          rand.Float64,
		watchSilenceWindow: DefaultWatchSilenceWindow,
	}
	if verdicts, ok := outputs.(gate.VerdictReader); ok {
		runner.verdicts = verdicts
	}
	if attempts, ok := outputs.(NodeAttemptReader); ok {
		runner.attempts = attempts
	}
	if controls, ok := loopStore.(NodeControlReader); ok {
		runner.controls = controls
	}
	for _, opt := range opts {
		opt(runner)
	}
	return runner, nil
}

// Run returns the coordinator plan for a claimed coordinator execution.
func (r *CoordinatorRunner) Run(
	ctx context.Context,
	executionID string,
) (CoordinatorCompletionPlan, error) {
	trimmedID := strings.TrimSpace(executionID)
	if trimmedID == "" {
		return CoordinatorCompletionPlan{}, fmt.Errorf(
			"%w: execution id is required",
			ErrValidation,
		)
	}
	exec, err := r.executions.GetExecution(ctx, trimmedID)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	if !exec.Kind.Normalize().IsCoordinator() {
		return CoordinatorCompletionPlan{}, fmt.Errorf(
			"%w: execution %q is %q, not %q",
			ErrValidation,
			exec.ID,
			exec.Kind.Normalize(),
			execution.KindCoordinator,
		)
	}
	loopRunID := RunID(strings.TrimSpace(exec.LoopRunID))
	if loopRunID == "" {
		return CoordinatorCompletionPlan{}, fmt.Errorf(
			"%w: coordinator execution has no loop_run_id",
			ErrValidation,
		)
	}
	loopRun, err := r.store.GetLoopRunByID(ctx, loopRunID)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	resolved, err := r.resolvePinnedDefinition(ctx, loopRun)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	plan, err := r.buildCoordinatorPlan(ctx, &exec, loopRun, resolved)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	plan, err = r.applyPausedNodeControls(ctx, loopRun, plan)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	if err := attachCoordinatorEffectIntents(loopRun, resolved, &plan); err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	if err := attachCoordinatorParentCloseIntents(loopRun, resolved, &plan); err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	return plan, nil
}

func (r *CoordinatorRunner) buildCoordinatorPlan(
	ctx context.Context,
	exec *execution.Execution,
	run Run,
	resolved *ResolvedDefinition,
) (CoordinatorCompletionPlan, error) {
	executionResolved, err := controlExecutionResolved(resolved)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	resolved = executionResolved
	effective, err := pinnedEffectiveConfig(resolved)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	resolved = coordinatorResolvedWithEffectiveConfig(resolved, effective)
	def := resolved.Definition
	graph := def.Graph
	fanOutWidth := coordinatorFanOutWidth(effective)
	if len(graph.Nodes) == 0 {
		plan := noOpCoordinatorPlan(run)
		return r.dispatchGateHooks(ctx, exec, run, plan), nil
	}
	if plan, found, err := r.buildExistingGenerationPlan(
		ctx, exec, run, resolved, effective, fanOutWidth,
	); err != nil {
		return CoordinatorCompletionPlan{}, err
	} else if found {
		return r.dispatchGateHooks(ctx, exec, run, plan), nil
	}
	generation := run.Generation + 1
	if terminal := iterationCapTerminal(run, generation); terminal != nil {
		plan := terminalCoordinatorPlan(run, terminal)
		return r.dispatchGateHooks(ctx, exec, run, plan), nil
	}
	intent := GenerationIntent{
		Generation:       int64(generation),
		ParentGeneration: 0,
		Origin:           OriginInitial,
	}
	if denied, plan := r.dispatchGenerationPre(ctx, exec, run, intent); denied {
		return plan, nil
	}
	history, err := r.readGenerationHistory(ctx, run, generation)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	plan, err := r.buildInitialControlAwareCoordinatorPlan(
		ctx,
		exec,
		run,
		generation,
		resolved,
		effective,
		fanOutWidth,
		history,
		r.now().UTC(),
	)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	r.dispatchGenerationPost(ctx, exec, run, intent)
	return r.dispatchGateHooks(ctx, exec, run, plan), nil
}

func (r *CoordinatorRunner) buildExistingGenerationPlan(
	ctx context.Context,
	exec *execution.Execution,
	run Run,
	resolved *ResolvedDefinition,
	effective EffectiveConfig,
	fanOutWidth int,
) (CoordinatorCompletionPlan, bool, error) {
	if run.Generation <= 0 {
		return CoordinatorCompletionPlan{}, false, nil
	}
	outputs, err := r.outputs.ListGenerationOutputs(ctx, run.WorkspaceID, run.ID, run.Generation)
	if err != nil {
		return CoordinatorCompletionPlan{}, false, err
	}
	if len(outputs) == 0 {
		return CoordinatorCompletionPlan{}, false, nil
	}
	if plan, pending, planErr := r.buildPendingRequeuePlan(
		ctx,
		exec,
		run,
		resolved.Definition.Graph,
		outputs,
	); pending || planErr != nil {
		return plan, pending, planErr
	}
	outputs, err = generationOutputRuntimeView(ctx, r.outputs, generationOutputRuntimeScope{
		workspaceID: run.WorkspaceID,
		runID:       run.ID,
		generation:  run.Generation,
	}, outputs)
	if err != nil {
		return CoordinatorCompletionPlan{}, false, err
	}
	plan, err := r.buildGenerationFinisherPlan(
		ctx, exec, run, run.Generation, resolved, effective, fanOutWidth, outputs,
	)
	if err != nil {
		return CoordinatorCompletionPlan{}, false, err
	}
	return plan, true, nil
}
