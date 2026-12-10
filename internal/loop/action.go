package loop

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/tools"
)

type actionRegistryConfig struct {
	runtime                 tools.Registry
	runAgent                ActionExecutor
	runLoop                 ActionExecutor
	transform               ActionExecutor
	goal                    ActionExecutor
	sessionBinder           ActionSessionBinder
	subagentAwaiter         ActionSubagentAwaiter
	subagentAwaiterResolver ActionSubagentAwaiterResolver
	loopStarter             ActionLoopStarter
	eventReader             ActionEventRangeReader
	toolWorkspace           ActionToolWorkspaceRootResolver
	maxResultBytes          int64
}

// ActionRegistryOption configures the loop action registry.
type ActionRegistryOption func(*actionRegistryConfig)

// WithActionRunAgentExecutor overrides the reserved run-agent executor.
func WithActionRunAgentExecutor(executor ActionExecutor) ActionRegistryOption {
	return func(cfg *actionRegistryConfig) {
		cfg.runAgent = executor
	}
}

// WithActionRunLoopExecutor overrides the reserved run-loop executor.
func WithActionRunLoopExecutor(executor ActionExecutor) ActionRegistryOption {
	return func(cfg *actionRegistryConfig) {
		cfg.runLoop = executor
	}
}

// WithActionTransformExecutor overrides the reserved transform executor.
func WithActionTransformExecutor(executor ActionExecutor) ActionRegistryOption {
	return func(cfg *actionRegistryConfig) {
		cfg.transform = executor
	}
}

// WithActionGoalExecutor wires the Goal convergence executor without importing the child package.
func WithActionGoalExecutor(executor ActionExecutor) ActionRegistryOption {
	return func(cfg *actionRegistryConfig) {
		cfg.goal = executor
	}
}

// WithActionSessionBinder wires ACP session binding for run-agent.
func WithActionSessionBinder(binder ActionSessionBinder) ActionRegistryOption {
	return func(cfg *actionRegistryConfig) {
		cfg.sessionBinder = binder
	}
}

// WithActionSubagentAwaiter wires host-mediated subagent observation for run-agent.
func WithActionSubagentAwaiter(awaiter ActionSubagentAwaiter) ActionRegistryOption {
	return func(cfg *actionRegistryConfig) {
		cfg.subagentAwaiter = awaiter
	}
}

// ActionSubagentAwaiterResolver resolves host-mediated subagent observation when a run starts.
type ActionSubagentAwaiterResolver func() ActionSubagentAwaiter

// WithActionSubagentAwaiterResolver wires subagent observation that becomes available after registry boot.
func WithActionSubagentAwaiterResolver(resolver ActionSubagentAwaiterResolver) ActionRegistryOption {
	return func(cfg *actionRegistryConfig) {
		cfg.subagentAwaiterResolver = resolver
	}
}

// WithActionToolWorkspaceRootResolver wires trusted workspace roots for registry-backed tool actions.
func WithActionToolWorkspaceRootResolver(resolver ActionToolWorkspaceRootResolver) ActionRegistryOption {
	return func(cfg *actionRegistryConfig) {
		cfg.toolWorkspace = resolver
	}
}

// WithActionLoopStarter wires child loop starts for run-loop.
func WithActionLoopStarter(starter ActionLoopStarter) ActionRegistryOption {
	return func(cfg *actionRegistryConfig) {
		cfg.loopStarter = starter
	}
}

// WithActionEventRangeReader wires async event-range harvest.
func WithActionEventRangeReader(reader ActionEventRangeReader) ActionRegistryOption {
	return func(cfg *actionRegistryConfig) {
		cfg.eventReader = reader
	}
}

// WithActionDefaultMaxResultBytes sets the configured outer result bound for Loop actions.
func WithActionDefaultMaxResultBytes(maxBytes int64) ActionRegistryOption {
	return func(cfg *actionRegistryConfig) {
		cfg.maxResultBytes = maxBytes
	}
}

// ActionRegistry resolves open action kinds through reserved executors or RuntimeRegistry.
type ActionRegistry struct {
	runtime        tools.Registry
	runAgent       ActionExecutor
	runLoop        ActionExecutor
	transform      ActionExecutor
	goal           ActionExecutor
	events         ActionEventRangeReader
	toolWorkspace  ActionToolWorkspaceRootResolver
	maxResultBytes int64
}

// NewActionRegistry creates the runtime action adapter over the existing tools registry.
func NewActionRegistry(runtime tools.Registry, opts ...ActionRegistryOption) (*ActionRegistry, error) {
	if runtime == nil {
		return nil, reasonError(
			ReasonCodeActionDependencyMissing,
			ErrActionDependencyMissing,
			map[string]string{actionDependencyMetaKey: "runtime_registry"},
		)
	}
	cfg := &actionRegistryConfig{
		runtime:        runtime,
		maxResultBytes: execution.MaxActionResultBytes,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	if cfg.transform == nil {
		cfg.transform = TransformActionExecutor{}
	}
	if cfg.maxResultBytes < 0 || cfg.maxResultBytes > execution.MaxActionResultBytes {
		return nil, fmt.Errorf(
			"%w: action result limit must be between 0 and %d bytes",
			ErrValidation,
			execution.MaxActionResultBytes,
		)
	}
	if cfg.maxResultBytes == 0 {
		cfg.maxResultBytes = execution.MaxActionResultBytes
	}
	if cfg.runLoop == nil {
		cfg.runLoop = &RunLoopActionExecutor{starter: cfg.loopStarter}
	}
	if cfg.runAgent == nil {
		cfg.runAgent = &RunAgentActionExecutor{
			binder:                  cfg.sessionBinder,
			subagentAwaiter:         cfg.subagentAwaiter,
			subagentAwaiterResolver: cfg.subagentAwaiterResolver,
		}
	}
	return &ActionRegistry{
		runtime:        runtime,
		runAgent:       cfg.runAgent,
		runLoop:        cfg.runLoop,
		transform:      cfg.transform,
		goal:           cfg.goal,
		events:         cfg.eventReader,
		toolWorkspace:  cfg.toolWorkspace,
		maxResultBytes: cfg.maxResultBytes,
	}, nil
}

// Resolve returns the executor for a scoped action kind. Reserved kinds win before
// falling through to the existing RuntimeRegistry.
func (r *ActionRegistry) Resolve(ctx context.Context, scope tools.Scope, kind string) (ActionExecutor, error) {
	return r.resolve(ctx, scope, kind, nil, "", false)
}

// ResolvePinned returns an executor only when an open tool still matches the Run-owned schema contract.
func (r *ActionRegistry) ResolvePinned(
	ctx context.Context,
	scope tools.Scope,
	kind string,
	expected *ToolSchemaSnapshot,
	resultView tools.ResultView,
) (ActionExecutor, error) {
	return r.resolve(ctx, scope, kind, expected, resultView, true)
}

func (r *ActionRegistry) resolve(
	ctx context.Context,
	scope tools.Scope,
	kind string,
	expected *ToolSchemaSnapshot,
	resultView tools.ResultView,
	requirePinned bool,
) (ActionExecutor, error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: resolve action context is required", ErrValidation)
	}
	trimmed := strings.TrimSpace(kind)
	switch dsl.ActionKind(trimmed) {
	case dsl.ActionRunAgent:
		return r.runAgent, nil
	case dsl.ActionRunLoop:
		return r.runLoop, nil
	case dsl.ActionTransform:
		return r.transform, nil
	case dsl.ActionGoal:
		if r.goal == nil {
			return nil, reasonError(
				ReasonCodeActionDependencyMissing,
				ErrActionDependencyMissing,
				map[string]string{actionDependencyMetaKey: "goal_executor"},
			)
		}
		return r.goal, nil
	}
	id := tools.ToolID(trimmed)
	if err := id.Validate(); err != nil {
		return nil, unknownActionKindError(trimmed, err)
	}
	if tools.IsTerminalTool(id) {
		return nil, reasonError(
			ReasonCodeActionDependencyMissing,
			fmt.Errorf(
				"%w: terminal tools require an active session run and cannot execute as loop actions",
				ErrActionDependencyMissing,
			),
			map[string]string{actionDependencyMetaKey: "session_run_identity"},
		)
	}
	view, err := r.runtime.Get(ctx, scope, id)
	if err != nil {
		return nil, unknownActionKindError(trimmed, err)
	}
	if requirePinned {
		if err := validatePinnedActionContract(trimmed, view.Descriptor, expected, resultView); err != nil {
			return nil, err
		}
	}
	return &ToolCallActionExecutor{
		runtime:               r.runtime,
		hasResultViews:        view.Descriptor.ResultViews() != nil,
		pinnedView:            pinnedActionResultView(view.Descriptor, resultView, requirePinned),
		toolID:                id,
		eventReader:           r.events,
		workspaceRootResolver: r.toolWorkspace,
		maxResultBytes: tools.EffectiveResultLimit(
			view.Descriptor.ExecutionMetadata().MaxResultBytes,
			r.maxResultBytes,
		),
	}, nil
}

func unknownActionKindError(kind string, err error) error {
	return reasonError(
		ReasonCodeUnknownActionKind,
		errors.Join(ErrActionUnknownKind, err),
		map[string]string{actionKindMetaKey: kind},
	)
}
