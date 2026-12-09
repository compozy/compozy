package loop

import (
	"context"
	"strings"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/execution"
)

const coordinatorGateStatusEvaluated = "evaluated"

func (r *CoordinatorRunner) dispatchGenerationPre(
	ctx context.Context,
	exec *execution.Execution,
	run Run,
	intent GenerationIntent,
) (bool, CoordinatorCompletionPlan) {
	if r.hooks == nil {
		return false, CoordinatorCompletionPlan{}
	}
	payload := hookspkg.LoopGenerationPrePayload{
		Event:            hookspkg.HookLoopGenerationPre,
		Timestamp:        r.now().UTC(),
		LoopContext:      coordinatorLoopContext(exec, run, int(intent.Generation)),
		Origin:           hookspkg.LoopGenerationOrigin(intent.Origin),
		ParentGeneration: intent.ParentGeneration,
		Status:           string(run.Status),
	}
	hookCtx, cancel := loopPostCommitContext(ctx)
	defer cancel()
	result, err := r.hooks.DispatchLoopGenerationPre(hookCtx, payload)
	if result.Denied {
		return true, deniedGenerationPlan(run, int(intent.Generation), StatusFailed, result.DenyReason)
	}
	if err != nil {
		r.logger.Warn(
			"loop: generation pre hook failed open",
			"loop_run_id", run.ID,
			"loop_name", run.LoopName,
			"generation", intent.Generation,
			"origin", intent.Origin,
			"parent_generation", intent.ParentGeneration,
			"error", err,
		)
	}
	return false, CoordinatorCompletionPlan{}
}

func (r *CoordinatorRunner) dispatchGenerationPost(
	ctx context.Context,
	exec *execution.Execution,
	run Run,
	intent GenerationIntent,
) {
	if r.hooks == nil {
		return
	}
	payload := hookspkg.LoopGenerationPostPayload{
		Event:            hookspkg.HookLoopGenerationPost,
		Timestamp:        r.now().UTC(),
		LoopContext:      coordinatorLoopContext(exec, run, int(intent.Generation)),
		Origin:           hookspkg.LoopGenerationOrigin(intent.Origin),
		ParentGeneration: intent.ParentGeneration,
		Status:           "planned",
	}
	hookCtx, cancel := loopPostCommitContext(ctx)
	defer cancel()
	if _, err := r.hooks.DispatchLoopGenerationPost(hookCtx, payload); err != nil {
		r.logger.Warn(
			"loop: generation post hook failed open",
			"loop_run_id", run.ID,
			"loop_name", run.LoopName,
			"generation", intent.Generation,
			"origin", intent.Origin,
			"parent_generation", intent.ParentGeneration,
			"error", err,
		)
	}
}

func (r *CoordinatorRunner) dispatchGateHooks(
	ctx context.Context,
	exec *execution.Execution,
	run Run,
	plan CoordinatorCompletionPlan,
) CoordinatorCompletionPlan {
	if r.hooks == nil {
		return plan
	}
	payload, err := GenerationSnapshotPayloadFrom(plan.Snapshot.Payload)
	if err != nil {
		r.logger.Warn(
			"loop: decode gate hook payload failed open",
			"loop_run_id", run.ID,
			"loop_name", run.LoopName,
			"generation", plan.Snapshot.Generation,
			"error", err,
		)
		return plan
	}
	if len(payload.Verdicts) == 0 {
		return plan
	}
	bestGeneration := cloneInt64(run.BestGeneration)
	if payload.BestUpdate != nil {
		bestGeneration = new(payload.BestUpdate.Generation)
	}
	hookCtx, cancel := loopPostCommitContext(ctx)
	defer cancel()
	var deniedTerminal *CoordinatorTerminal
	for _, verdict := range payload.Verdicts {
		pre := r.loopGateHookPayload(
			exec,
			run,
			plan,
			hookspkg.HookLoopGatePre,
			verdict.GateID,
			string(verdict.Outcome),
			verdict.Score,
			bestGeneration,
		)
		result, dispatchErr := r.hooks.DispatchLoopGatePre(hookCtx, pre)
		if result.Denied && plan.Terminal == nil && deniedTerminal == nil {
			deniedTerminal = deniedCoordinatorTerminal(StatusBlocked, result.DenyReason)
		} else if dispatchErr != nil {
			r.logGateHookFailure(run, plan.Snapshot.Generation, verdict.GateID, "pre", dispatchErr)
		}
	}
	if deniedTerminal != nil {
		plan.Terminal = deniedTerminal
	}
	for _, verdict := range payload.Verdicts {
		post := r.loopGateHookPayload(
			exec,
			run,
			plan,
			hookspkg.HookLoopGatePost,
			verdict.GateID,
			string(verdict.Outcome),
			verdict.Score,
			bestGeneration,
		)
		if _, dispatchErr := r.hooks.DispatchLoopGatePost(hookCtx, post); dispatchErr != nil {
			r.logGateHookFailure(run, plan.Snapshot.Generation, verdict.GateID, "post", dispatchErr)
		}
	}
	return plan
}

func (r *CoordinatorRunner) loopGateHookPayload(
	exec *execution.Execution,
	run Run,
	plan CoordinatorCompletionPlan,
	event hookspkg.HookEvent,
	gateID string,
	outcome string,
	score *float64,
	bestGeneration *int64,
) hookspkg.LoopGatePayload {
	status, reasonCode := loopGateHookPlanState(plan)
	return hookspkg.LoopGatePayload{
		Event: event, Timestamp: r.now().UTC(),
		LoopContext:    coordinatorLoopContext(exec, run, plan.Snapshot.Generation),
		GateID:         gateID,
		Outcome:        outcome,
		Score:          cloneFloat64(score),
		BestGeneration: cloneInt64(bestGeneration),
		Status:         status,
		ReasonCode:     reasonCode,
	}
}

func loopGateHookPlanState(plan CoordinatorCompletionPlan) (string, string) {
	if plan.Terminal == nil {
		return coordinatorGateStatusEvaluated, ""
	}
	return plan.Terminal.Status, plan.Terminal.ReasonCode
}

func (r *CoordinatorRunner) logGateHookFailure(
	run Run,
	generation int,
	gateID string,
	phase string,
	err error,
) {
	r.logger.Warn(
		"loop: gate hook failed open",
		"loop_run_id", run.ID,
		"loop_name", run.LoopName,
		"generation", generation,
		"gate_id", gateID,
		"phase", phase,
		"error", err,
	)
}

func deniedGenerationPlan(
	run Run,
	generation int,
	status Status,
	reason string,
) CoordinatorCompletionPlan {
	return CoordinatorCompletionPlan{
		Snapshot: GenerationSnapshot{
			LoopRunID:  string(run.ID),
			Generation: generation,
			Payload:    GenerationSnapshotPayload{},
		},
		Terminal: deniedCoordinatorTerminal(status, reason),
	}
}

func deniedCoordinatorTerminal(status Status, reason string) *CoordinatorTerminal {
	terminal := &CoordinatorTerminal{
		Status:     string(status),
		Cause:      string(TransitionCauseContract),
		ReasonCode: "hook_denied",
	}
	if trimmed := strings.TrimSpace(reason); trimmed != "" {
		terminal.ReasonCode = trimmed
	}
	return terminal
}

func coordinatorLoopContext(exec *execution.Execution, run Run, generation int) hookspkg.LoopContext {
	var execID, runKind, sessionID, originKind, originRef string
	if exec != nil {
		execID = strings.TrimSpace(exec.ID)
		runKind = string(exec.Kind.Normalize())
		sessionID = strings.TrimSpace(exec.SessionID)
		originKind = string(exec.Origin.Kind.Normalize())
		originRef = strings.TrimSpace(exec.Origin.Ref)
	}
	return hookspkg.LoopContext{
		ExecutionID:     execID,
		ProfileID:       strings.TrimSpace(run.ProfileID),
		LoopRunID:       string(run.ID),
		ParentLoopRunID: string(run.ParentLoopRunID),
		WorkspaceID:     string(run.WorkspaceID),
		LoopName:        strings.TrimSpace(run.LoopName),
		Generation:      generation,
		RunID:           execID,
		RunKind:         runKind,
		SessionID:       sessionID,
		OriginKind:      originKind,
		OriginRef:       originRef,
	}
}
