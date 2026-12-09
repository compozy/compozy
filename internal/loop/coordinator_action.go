package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/tools"
)

type coordinatorActionRunContext struct {
	loopRun   Run
	resolved  *ResolvedDefinition
	effective EffectiveConfig
	node      dsl.Node
	meta      coordinatorActionRunMetadata
}

// CoordinatorControlKindLoopAction identifies a Loop-owned action-control completion envelope.
const CoordinatorControlKindLoopAction = "loop_action"

const coordinatorControlKindLoopAction = CoordinatorControlKindLoopAction

// ExecuteActionRun executes one queued loop action node execution through the configured action registry.
func (r *CoordinatorRunner) ExecuteActionRun(
	ctx context.Context,
	exec *execution.Execution,
	principal actor.Context,
) (execution.ActionResult, error) {
	if r == nil || r.actionRegistry == nil {
		return execution.ActionResult{}, fmt.Errorf(
			"%w: coordinator action registry is required",
			ErrActionDependencyMissing,
		)
	}
	if exec == nil {
		return execution.ActionResult{}, fmt.Errorf("%w: action execution is required", ErrValidation)
	}
	if !exec.Kind.Normalize().IsAction() {
		return execution.ActionResult{}, fmt.Errorf(
			"%w: execution %q is %q, not an action execution",
			ErrValidation,
			exec.ID,
			exec.Kind.Normalize(),
		)
	}
	actionCtx, err := r.resolveActionRun(ctx, exec)
	if err != nil {
		return execution.ActionResult{}, err
	}
	ctx = actionContextWithExtensionOwner(ctx, actionCtx.resolved)
	outputs, err := r.readActionGenerationOutputs(ctx, &actionCtx)
	if err != nil {
		return execution.ActionResult{}, err
	}
	history, err := r.readGenerationHistory(ctx, actionCtx.loopRun, actionCtx.meta.Generation)
	if err != nil {
		return execution.ActionResult{}, err
	}
	provenanceParentSessionID := ""
	actionKind := dsl.ActionKind(actionCtx.node.Kind)
	if actionKind == dsl.ActionGoal || actionKind == dsl.ActionRunAgent {
		provenanceParentSessionID, err = r.provenanceParentSessionID(ctx, actionCtx.loopRun)
		if err != nil {
			return execution.ActionResult{}, err
		}
	}
	input, err := actionExecutionInput(
		exec,
		principal,
		actionCtx.loopRun,
		actionCtx.resolved,
		actionCtx.effective,
		actionCtx.node,
		actionCtx.meta,
		outputs,
		history,
		provenanceParentSessionID,
	)
	if err != nil {
		return execution.ActionResult{}, actionMaterializationFailure(err)
	}
	if err := r.configureActionExecutionInput(ctx, exec, &actionCtx, &input); err != nil {
		return execution.ActionResult{}, err
	}
	executor, err := r.resolvePinnedActionExecutor(ctx, input.ToolScope, &actionCtx)
	if err != nil {
		return execution.ActionResult{}, err
	}
	if err := r.admitActionTarget(ctx, exec.ID, actionCtx.node, input); err != nil {
		return execution.ActionResult{}, err
	}
	result, err := executeActionExecution(ctx, r.actionRegistry, executor, actionCtx.node, input)
	return result, actionMaterializationFailure(err)
}

func actionMaterializationFailure(err error) error {
	if err == nil || !errors.Is(err, ErrActionMaterialization) {
		return err
	}
	return newSafeActionFailureError(
		reasonError(ReasonCodeActionMaterializationFailed, err, nil),
		NewActionFailure(
			string(ReasonCodeActionMaterializationFailed),
			"an authored node value could not be materialized",
			"fix the node template or its referenced data",
		),
	)
}

func (r *CoordinatorRunner) readActionGenerationOutputs(
	ctx context.Context,
	actionCtx *coordinatorActionRunContext,
) ([]GenerationOutput, error) {
	outputs, err := r.outputs.ListGenerationOutputs(
		ctx,
		actionCtx.loopRun.WorkspaceID,
		actionCtx.loopRun.ID,
		actionCtx.meta.Generation,
	)
	if err != nil {
		return nil, err
	}
	return generationOutputRuntimeView(ctx, r.outputs, generationOutputRuntimeScope{
		workspaceID: actionCtx.loopRun.WorkspaceID,
		runID:       actionCtx.loopRun.ID,
		generation:  actionCtx.meta.Generation,
	}, outputs)
}

func (r *CoordinatorRunner) resolvePinnedActionExecutor(
	ctx context.Context,
	scope tools.Scope,
	actionCtx *coordinatorActionRunContext,
) (ActionExecutor, error) {
	var pinnedSchema *ToolSchemaSnapshot
	if !dsl.IsReservedActionKind(actionCtx.node.Kind) {
		snapshot, ok := actionCtx.resolved.ToolSchemas[actionCtx.node.Kind]
		if !ok {
			return nil, reasonError(
				ReasonCodeActionContractStale,
				fmt.Errorf("%w: pinned action schema is missing", ErrActionInvalidOutput),
				map[string]string{actionKindMetaKey: actionCtx.node.Kind},
			)
		}
		pinnedSchema = &snapshot
	}
	return r.actionRegistry.ResolvePinned(
		ctx,
		scope,
		actionCtx.node.Kind,
		pinnedSchema,
		nodeResultView(actionCtx.node),
	)
}

func executeActionExecution(
	ctx context.Context,
	registry *ActionRegistry,
	executor ActionExecutor,
	node dsl.Node,
	input ActionExecutionInput,
) (execution.ActionResult, error) {
	raw, err := executor.Execute(ctx, node, input)
	if err != nil {
		return execution.ActionResult{}, err
	}
	if raw.Control != nil {
		if err := raw.Control.Validate(); err != nil {
			return execution.ActionResult{}, err
		}
		if raw.Control.Disposition != ActionDispositionSucceeded {
			return actionControlExecutionResult(raw)
		}
	}
	output, err := registry.Harvest(ctx, executor, node, raw)
	if err != nil {
		return execution.ActionResult{}, err
	}
	payload, err := actionRunResultPayload(output)
	if err != nil {
		return execution.ActionResult{}, err
	}
	return execution.ActionResult{Value: payload, TokensUsed: raw.TokensUsed}, nil
}

func actionControlExecutionResult(raw ActionRawResult) (execution.ActionResult, error) {
	payload, err := json.Marshal(raw.Control)
	if err != nil {
		return execution.ActionResult{}, fmt.Errorf("loop: marshal action coordinator control: %w", err)
	}
	return execution.ActionResult{
		TokensUsed: raw.TokensUsed,
		CoordinatorControl: &execution.ControlResult{
			Kind:    coordinatorControlKindLoopAction,
			Payload: payload,
		},
	}, nil
}

// ActionRunTimeout returns the parsed node timeout for one queued loop action execution.
func (r *CoordinatorRunner) ActionRunTimeout(
	ctx context.Context,
	exec *execution.Execution,
) (time.Duration, bool, error) {
	limit, err := r.actionRunLimit(ctx, exec)
	return limit.duration, limit.enabled, err
}

// ActionRunTimeoutReason returns the failure code selected by the same
// deterministic timeout/deadline calculation as ActionRunTimeout.
func (r *CoordinatorRunner) ActionRunTimeoutReason(
	ctx context.Context,
	exec *execution.Execution,
) (string, error) {
	limit, err := r.actionRunLimit(ctx, exec)
	return limit.reasonCode, err
}

type actionRunLimit struct {
	duration   time.Duration
	enabled    bool
	reasonCode string
}

func (r *CoordinatorRunner) actionRunLimit(
	ctx context.Context,
	exec *execution.Execution,
) (actionRunLimit, error) {
	actionCtx, err := r.resolveActionRun(ctx, exec)
	if err != nil {
		return actionRunLimit{}, err
	}
	outputs, err := r.outputs.ListGenerationOutputs(
		ctx, actionCtx.loopRun.WorkspaceID, actionCtx.loopRun.ID, actionCtx.meta.Generation,
	)
	if err != nil {
		return actionRunLimit{}, err
	}
	output, _ := generationOutputForActionMetadata(outputs, actionCtx.meta)
	return effectiveActionRunLimit(actionCtx.node, actionCtx.effective, output, r.now().UTC())
}

func effectiveActionRunLimit(
	node dsl.Node,
	effective EffectiveConfig,
	output GenerationOutput,
	now time.Time,
) (actionRunLimit, error) {
	timeout, err := parseActionTimeout(node.Timeout)
	if err != nil {
		return actionRunLimit{}, err
	}
	limit := actionRunLimit{
		duration: timeout, enabled: timeout > 0, reasonCode: string(ReasonCodeActionTimeout),
	}
	resolved, err := ResolveNodeLifecycleConfig(node, nil, effective.Lifecycle)
	if err != nil {
		return actionRunLimit{}, err
	}
	if resolved.Deadline == nil || output.FirstScheduledAt == nil {
		return limit, nil
	}
	remaining := output.FirstScheduledAt.UTC().Add(*resolved.Deadline).Sub(now.UTC())
	if remaining <= 0 {
		remaining = time.Nanosecond
	}
	if !limit.enabled || remaining <= limit.duration {
		limit.duration = remaining
		limit.enabled = true
		limit.reasonCode = string(FailureBudgetExhausted)
	}
	return limit, nil
}

func generationOutputForActionMetadata(
	outputs []GenerationOutput,
	meta coordinatorActionRunMetadata,
) (GenerationOutput, bool) {
	for _, output := range outputs {
		if output.NodeID == meta.NodeID && output.ItemIndex == meta.ItemIndex {
			return output, true
		}
	}
	return GenerationOutput{}, false
}

func (r *CoordinatorRunner) resolveActionRun(
	ctx context.Context,
	exec *execution.Execution,
) (coordinatorActionRunContext, error) {
	if exec == nil {
		return coordinatorActionRunContext{}, fmt.Errorf("%w: action execution is required", ErrValidation)
	}
	meta, err := parseCoordinatorActionRunMetadata(exec.Metadata)
	if err != nil {
		return coordinatorActionRunContext{}, err
	}
	loopRunID := RunID(strings.TrimSpace(exec.LoopRunID))
	if loopRunID == "" {
		return coordinatorActionRunContext{}, fmt.Errorf(
			"%w: action execution has no loop_run_id",
			ErrValidation,
		)
	}
	loopRun, err := r.store.GetLoopRunByID(ctx, loopRunID)
	if err != nil {
		return coordinatorActionRunContext{}, err
	}
	resolved, effective, err := r.resolvedLoopForAction(ctx, loopRun)
	if err != nil {
		return coordinatorActionRunContext{}, err
	}
	node, err := actionNodeForRun(resolved.Definition.Graph, meta.NodeID)
	if err != nil {
		return coordinatorActionRunContext{}, err
	}
	if dsl.ActionKind(node.Kind) == dsl.ActionGoal && meta.GoalSegmentEpoch < 1 {
		return coordinatorActionRunContext{}, fmt.Errorf(
			"%w: Goal action execution metadata requires goal_segment_epoch",
			ErrValidation,
		)
	}
	return coordinatorActionRunContext{
		loopRun:   loopRun,
		resolved:  resolved,
		effective: effective,
		node:      node,
		meta:      meta,
	}, nil
}

func actionExecutionInput(
	exec *execution.Execution,
	principal actor.Context,
	loopRun Run,
	resolved *ResolvedDefinition,
	effective EffectiveConfig,
	node dsl.Node,
	meta coordinatorActionRunMetadata,
	outputs []GenerationOutput,
	history GenerationHistory,
	provenanceParentSessionID string,
) (ActionExecutionInput, error) {
	topology := newResolvedControlTopology(resolved)
	namespace, err := runtimeNamespaceWithHistory(
		loopRun,
		meta.Generation,
		resolved.Definition.Graph,
		topology,
		outputs,
		history,
		node.ID,
		meta.ItemIndex,
	)
	if err != nil {
		return ActionExecutionInput{}, err
	}
	contract, err := MaterializeContract(resolved.Definition.Contract, loopRun.Inputs)
	if err != nil {
		return ActionExecutionInput{}, err
	}
	input := ActionExecutionInput{
		GrantCeiling:     loopRun.GrantCeilingSnapshot(),
		WorkspaceID:      loopRun.WorkspaceID,
		LoopRunID:        loopRun.ID,
		Generation:       meta.Generation,
		NodeID:           node.ID,
		ItemIndex:        meta.ItemIndex,
		Attempt:          meta.Attempt,
		CellEpoch:        meta.Epoch,
		SessionSharedKey: meta.SessionHandle,
		RepairFailures:   actionRepairFailures(history),
		Namespace:        namespace,
		Contract:         &contract,
		ToolScope:        actionToolScope(loopRun, principal),
		Actor:            &principal,
		CorrelationID:    strings.TrimSpace(exec.ID),
		RuntimeSelection: &ActionRuntimeSelection{
			Defaults:    effective.RuntimeDefaults,
			ConfigRules: cloneRuntimeRules(effective.RuntimeRules),
			RunRules:    cloneRuntimeRules(effective.RunRuntimeRules),
		},
		OriginSessionID:           loopRun.Origin.SessionID,
		ProvenanceParentSessionID: strings.TrimSpace(provenanceParentSessionID),
		GoalContextNudgeRatio:     new(loopRun.GoalContextNudgeRatio),
		GoalSegmentEpoch:          meta.GoalSegmentEpoch,
		Environment:               new(effective.Environment),
	}
	input.SetOriginProvenance(
		loopRun.Origin.CreationProfileRef,
		loopRun.Origin.PolicySpecDigest,
		loopRun.Origin.CreationDigest,
	)
	if meta.ContinuationKind == deathResumeContinuationKind {
		input.DeathResume = &DeathResumeContext{
			SourceExecutionID: meta.ResumeFromExecutionID,
			SourceSessionID:   meta.ResumeFromSessionID,
			Checkpoint:        meta.DeathCheckpoint.Clone(),
		}
	}
	return input, nil
}

func (r *CoordinatorRunner) resolvedLoopForAction(
	ctx context.Context,
	loopRun Run,
) (*ResolvedDefinition, EffectiveConfig, error) {
	resolved, err := r.resolvePinnedDefinition(ctx, loopRun)
	if err != nil {
		return nil, EffectiveConfig{}, err
	}
	resolved, err = controlExecutionResolved(resolved)
	if err != nil {
		return nil, EffectiveConfig{}, err
	}
	effective, err := pinnedEffectiveConfig(resolved)
	if err != nil {
		return nil, EffectiveConfig{}, err
	}
	return coordinatorResolvedWithEffectiveConfig(resolved, effective), effective, nil
}

func actionNodeForRun(graph dsl.Graph, nodeID string) (dsl.Node, error) {
	node, ok := graphNode(graph, dsl.NodeID(nodeID))
	if !ok {
		return dsl.Node{}, fmt.Errorf("%w: action node %q not found", ErrValidation, nodeID)
	}
	if node.Class != dsl.NodeClassAction {
		return dsl.Node{}, fmt.Errorf(
			"%w: node %q is %q, not %q",
			ErrValidation,
			node.ID,
			node.Class,
			dsl.NodeClassAction,
		)
	}
	return node, nil
}

func actionContextWithExtensionOwner(ctx context.Context, resolved *ResolvedDefinition) context.Context {
	if resolved == nil {
		return ctx
	}
	return tools.WithTrustedExtensionOwner(ctx, resolved.ExtensionOwner)
}

func actionToolScope(run Run, principal actor.Context) tools.Scope {
	return tools.Scope{
		ProfileID:   strings.TrimSpace(run.ProfileID),
		WorkspaceID: string(run.WorkspaceID),
		ActorKind:   string(principal.Actor.Kind.Normalize()),
	}
}

func actionRunResultPayload(output ActionOutput) (json.RawMessage, error) {
	if len(bytes.TrimSpace(output.Structured)) > 0 {
		return cloneRawMessage(output.Structured), nil
	}
	if output.Value != nil {
		data, err := json.Marshal(output.Value)
		if err != nil {
			return nil, fmt.Errorf("loop: marshal action output value: %w", err)
		}
		return data, nil
	}
	payload := map[string]any{}
	if strings.TrimSpace(output.Text) != "" {
		payload[resultTextKey] = output.Text
	}
	if strings.TrimSpace(output.SessionID) != "" {
		payload["session_id"] = output.SessionID
	}
	if strings.TrimSpace(string(output.ChildLoopRunID)) != "" {
		payload[metadataLoopRunIDKey] = string(output.ChildLoopRunID)
	}
	if strings.TrimSpace(output.Status) != "" {
		payload["status"] = output.Status
	}
	if len(payload) == 0 {
		payload["status"] = string(ActionPromptOutcomeCompleted)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("loop: marshal action output payload: %w", err)
	}
	return data, nil
}
