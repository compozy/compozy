package tools

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/profiling"
)

const callScopeFieldProfileID = "profile_id"

type dispatchTarget struct {
	computer   ComputerCall
	remote     *RemoteCaller
	descriptor Descriptor
	handle     Handle
	view       ToolView
	evaluator  *EffectivePolicyEvaluator
	audit      *checkInDispatch
}

func (r *RuntimeRegistry) dispatch(
	ctx context.Context,
	scope Scope,
	req CallRequest,
) (result ToolResult, callErr error) {
	ctx, callErr = r.ensureLiveCatalog(ctx, scope, req.ToolID)
	if callErr != nil {
		return ToolResult{}, callErr
	}
	ctx = withCallScopeAccess(ctx)
	handlerCtx := ctx
	ctx = r.ReadContext(EnsureProjectionListings(ctx))
	if r.useCachedMCPForDispatch(req.ToolID) {
		ctx = WithCachedMCPProjection(ctx)
	}
	inputs, err := r.policyInputsReadOnly(ctx, scope)
	audit := &checkInDispatch{
		recorder:   r.checkInRecorder,
		policy:     inputs.CheckIn,
		input:      req.Input,
		descriptor: Descriptor{ID: req.ToolID},
		started:    time.Now(),
	}
	if req.ToolID == ToolIDComputerSetupAnswer {
		audit.input = nil
	}
	defer func() {
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := r.recordActCall(finishCtx, scope, audit, callErr); err != nil {
			slog.ErrorContext(
				finishCtx,
				"automation: record Act tool call",
				"session_id",
				scope.SessionID,
				"tool_id",
				req.ToolID,
				"error",
				err,
			)
		}
		if err := audit.finish(finishCtx, callErr); err != nil {
			callErr = err
		}
	}()
	if err != nil {
		audit.denyReason = string(ReasonCheckInPolicyUnavailable)
		return ToolResult{}, err
	}
	// Recheck explicit denies even if a client retained an older listing.
	if req.RoutedBy == ToolIDToolCall &&
		(matchesToolPattern(inputs.DenyTools, req.RoutedBy) || matchesToolPattern(inputs.Agent.DenyTools, req.RoutedBy)) {
		return ToolResult{}, NewToolError(ErrorCodeDenied, req.RoutedBy,
			"Tool policy denies this call.", ErrToolDenied, ReasonPolicyDenied)
	}
	started := time.Now().UTC()
	// The record exists before normalization so a cross-workspace admission there marks it.
	if err := contextErr(ctx, req.ToolID); err != nil {
		return ToolResult{}, err
	}
	req, err = r.normalizeDispatchCallRequest(ctx, scope, req)
	if err != nil {
		return ToolResult{}, err
	}
	if err := req.ToolID.Validate(); err != nil {
		return ToolResult{}, invalidInputError(req.ToolID, "tool id is invalid", err)
	}
	req, err = splitComputerInput(req)
	if err != nil {
		return ToolResult{}, err
	}
	return r.dispatchAdmitted(ctx, handlerCtx, scope, req, audit, started)
}

func (r *RuntimeRegistry) dispatchAdmitted(
	ctx, handlerCtx context.Context,
	scope Scope,
	req CallRequest,
	audit *checkInDispatch,
	started time.Time,
) (result ToolResult, callErr error) {
	target, err := r.resolveDispatchTarget(ctx, scope, req)
	target.audit = audit
	target.remote = scope.RemoteCaller
	if req.RoutedBy == ToolIDToolCall {
		defer func() {
			if callErr != nil {
				callErr = routedFailure(callErr, target.descriptor)
				return
			}
			result.EffectiveToolID = target.descriptor.ID
			result.RequiresStructured = target.descriptor.RequiresStructuredResult()
		}()
	}
	if target.descriptor.ID != "" {
		audit.descriptor = target.descriptor
		setCallSpanRisk(ctx, target.descriptor.Risk)
	}
	if contextError := contextErr(ctx, req.ToolID); contextError != nil {
		err = contextError
	}
	if err != nil {
		if target.descriptor.ID == "" {
			return ToolResult{}, normalizeToolError(req.ToolID, err)
		}
		return ToolResult{}, r.failDispatch(ctx, &target, req, started, err, ToolCallFailed)
	}
	if err := ProposalOperatorGuard(scope, req.ToolID); err != nil {
		return ToolResult{}, r.failDispatch(ctx, &target, req, started, err, ToolCallDenied)
	}
	if err := r.prepareComputerDispatch(ctx, scope, &target, &req, started); err != nil {
		return ToolResult{}, err
	}
	// These synchronous catalog readers consume the admitted snapshot. Mutation handlers keep
	// the original context so synthetic rows and post-mutation reads cannot reuse stale authority.
	if target.descriptor.Source.Kind == SourceBuiltin && AccessOf(target.descriptor) == AccessRead {
		switch target.descriptor.ID {
		case ToolIDToolList, ToolIDToolSearch, ToolIDToolInfo:
			handlerCtx = ctx
		}
	}
	profiling.Do(handlerCtx, func(handlerCtx context.Context) {
		result, err = r.executeDispatchTarget(ctx, handlerCtx, scope, req, &target, started)
	}, "tool", string(target.descriptor.ID), "session_id", scope.SessionID)
	return result, err
}

func (r *RuntimeRegistry) executeDispatchTarget(
	ctx context.Context,
	handlerCtx context.Context,
	scope Scope,
	req CallRequest,
	target *dispatchTarget,
	started time.Time,
) (ToolResult, error) {
	patchedReq, err := r.prepareDispatch(ctx, scope, req, target, started)
	if err != nil {
		return ToolResult{}, err
	}
	var complete func(ToolResult, error)
	if !patchedReq.ApprovedDispatch() && r.repeatGate != nil && !scope.HumanOperator() && scope.SessionID != "" {
		complete, err = r.repeatGate(scope, patchedReq)
		if err != nil {
			return ToolResult{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallDenied)
		}
	}
	disposition, err := r.requestApproval(ctx, scope, target, &patchedReq)
	if err != nil {
		return ToolResult{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallDenied)
	}
	if disposition == DispositionHeld {
		return r.heldResult(ctx, target, patchedReq, started)
	}
	if target.computer != nil {
		handlerCtx, err = target.computer.Recheck(handlerCtx)
		if err != nil {
			return ToolResult{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallDenied)
		}
	}
	result, err := r.invokeDispatchTarget(ctx, handlerCtx, scope, patchedReq, target, started)
	if complete != nil && (target.audit == nil || target.audit.invoked) {
		complete(result, err)
	}
	return result, err
}

func (r *RuntimeRegistry) prepareDispatch(
	ctx context.Context,
	scope Scope,
	req CallRequest,
	target *dispatchTarget,
	started time.Time,
) (CallRequest, error) {
	req.Input = normalizeCallInput(req.Input)
	if err := r.ensureDispatchTargetCallable(ctx, target, req, started); err != nil {
		return CallRequest{}, err
	}
	req, err := r.bindCallInput(ctx, scope, target.descriptor, req)
	if err != nil {
		if emitErr := r.emit(ctx, target, req, ToolCallStarted, ToolEventData{
			StartedAt: started,
			Input:     req.Input,
		}); emitErr != nil {
			return CallRequest{}, emitErr
		}
		return CallRequest{}, r.failDispatch(ctx, target, req, started, err, callInputFailureEvent(err))
	}
	if err := r.emit(ctx, target, req, ToolCallStarted, ToolEventData{
		StartedAt: started,
		Input:     req.Input,
	}); err != nil {
		return CallRequest{}, err
	}
	if err := validateCallInput(target.descriptor, req.Input); err != nil {
		if target.audit != nil {
			target.audit.denyReason = string(ReasonCheckInInputInvalid)
		}
		return CallRequest{}, r.failDispatch(ctx, target, req, started, err, ToolCallFailed)
	}
	patchedReq, err := r.applyPreCallHook(ctx, scope, target, req, started)
	if err != nil {
		return CallRequest{}, err
	}
	if err := checkPinnedResultView(target.descriptor, patchedReq); err != nil {
		return CallRequest{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallDenied)
	}
	if err := contextErr(ctx, target.descriptor.ID); err != nil {
		return CallRequest{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallFailed)
	}
	// Hooks may change dry-run or checks-off into a mutating operation.
	if target.evaluator != nil {
		decision, err := target.evaluator.evaluateCallContext(ctx, scope, target.descriptor, patchedReq.Input)
		if err != nil {
			return CallRequest{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallDenied)
		}
		target.view.Decision = applyAvailabilityDecision(decision, target.view.Availability)
		if err := r.ensureDispatchTargetCallable(ctx, target, patchedReq, started); err != nil {
			return CallRequest{}, err
		}
	}
	if err := r.authorizeDispatchInput(ctx, scope, target.descriptor, patchedReq); err != nil {
		return CallRequest{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallDenied)
	}
	if err := contextErr(ctx, target.descriptor.ID); err != nil {
		return CallRequest{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallFailed)
	}
	if target.computer != nil {
		if err := target.computer.Authorize(ctx, patchedReq); err != nil {
			return CallRequest{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallDenied)
		}
	}
	return patchedReq, nil
}

func (r *RuntimeRegistry) applyPreCallHook(
	ctx context.Context,
	scope Scope,
	target *dispatchTarget,
	req CallRequest,
	started time.Time,
) (CallRequest, error) {
	if r.hooks == nil {
		return req, nil
	}
	hookReq := req
	if scope.RemoteCaller != nil || req.ApprovedDispatch() {
		hookReq.Input = bytes.Clone(req.Input)
	}
	patchedReq, err := r.runPreCallHook(ctx, scope, target, hookReq)
	if err == nil && (scope.RemoteCaller != nil || req.ApprovedDispatch()) &&
		!bytes.Equal(req.Input, patchedReq.Input) {
		err = NewToolError(
			ErrorCodeDenied,
			req.ToolID,
			"A target hook cannot change the approved input.",
			ErrToolDenied,
			ReasonHookDenied,
		)
	}
	if err != nil {
		if target.audit != nil {
			target.audit.denyReason = string(ReasonCheckInHookDenied)
		}
		return CallRequest{}, r.failDispatch(ctx, target, req, started, err, ToolCallDenied)
	}
	patchedReq, err = r.bindCallInput(ctx, scope, target.descriptor, patchedReq)
	if err != nil {
		return CallRequest{}, r.failDispatch(
			ctx,
			target,
			patchedReq,
			started,
			err,
			callInputFailureEvent(err),
		)
	}
	if err := validateCallInput(target.descriptor, patchedReq.Input); err != nil {
		if target.audit != nil {
			target.audit.denyReason = string(ReasonCheckInInputInvalid)
		}
		return CallRequest{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallFailed)
	}
	return patchedReq, nil
}

func (r *RuntimeRegistry) invokeDispatchTarget(
	ctx context.Context,
	handlerCtx context.Context,
	scope Scope,
	patchedReq CallRequest,
	target *dispatchTarget,
	started time.Time,
) (result ToolResult, callErr error) {
	if target.audit != nil {
		target.audit.input = patchedReq.Input
		target.audit.approvalLabel = patchedReq.ApprovalLabel
		if err := target.audit.begin(ctx, ""); err != nil {
			return ToolResult{}, err
		}
	}
	if patchedReq.automationEffects != nil {
		confirm, cached, err := patchedReq.beginAutomationEffect(ctx, target.descriptor)
		if err != nil {
			return ToolResult{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallDenied)
		}
		if cached != nil {
			return *cached, nil
		}
		if confirm != nil {
			defer func() {
				if callErr == nil {
					callErr = confirmAutomationEffect(ctx, patchedReq.ToolID, confirm, result)
				}
			}()
		}
		patchedReq.automationEffects = nil
	}
	if op := patchedReq.operation; op != nil {
		cached, err := op.begin(ctx, &patchedReq, target.descriptor)
		if err != nil {
			return ToolResult{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallDenied)
		}
		if cached != nil {
			return *cached, nil
		}
		defer func() { result, callErr = op.finish(ctx, result, callErr) }()
	} else if patchedReq.replay != nil {
		if err := patchedReq.replay.claim(ctx, nil); err != nil {
			return ToolResult{}, r.failDispatch(ctx, target, patchedReq, started, err, ToolCallDenied)
		}
	}
	patchedReq.replay = nil
	patchedReq.disposition = nil
	if target.audit != nil {
		target.audit.invoked = true
	}
	if patchedReq.ForwardComputer != "" && target.descriptor.ExecutionMetadata().ComputerMode != ComputerModeSource {
		return r.invokeComputerCall(ctx, scope, target, patchedReq, started)
	}
	return r.invokeDispatchHandler(ctx, handlerCtx, scope, patchedReq, target, started)
}

func (r *RuntimeRegistry) invokeDispatchHandler(
	ctx, handlerCtx context.Context,
	scope Scope,
	patchedReq CallRequest,
	target *dispatchTarget,
	started time.Time,
) (ToolResult, error) {
	handlerReq := patchedReq
	handlerReq.operation = nil
	patchedReq.View, handlerReq.Input = resolveResultView(target.descriptor, patchedReq.Input)
	handlerReq.View = patchedReq.View
	// A backend may mutate before returning an error; denied and read-only native calls do not invalidate.
	if r.projectionInvalidator != nil &&
		(target.descriptor.Source.Kind != SourceBuiltin || AccessOf(target.descriptor) != AccessRead) {
		defer r.projectionInvalidator()
	}
	// Admission snapshots must not escape into handlers that mutate and then read again.
	providerResult, err := target.handle.Call(handlerCtx, handlerReq)
	patchedReq.operation.observeBackend(providerResult, err)
	if target.audit != nil {
		target.audit.semanticError = bytes.Equal(providerResult.Metadata["is_error"], []byte("true"))
	}
	if contextError := contextErr(ctx, target.descriptor.ID); contextError != nil && !patchedReq.operation.hasAnswer() {
		err = contextError
	}
	if err != nil {
		normalized := normalizeBackendError(target.descriptor.ID, err)
		normalized = r.runPostErrorHook(ctx, scope, target, patchedReq, normalized)
		return ToolResult{}, r.failDispatch(ctx, target, patchedReq, started, normalized, ToolCallFailed)
	}
	if callScopeAccessFrom(ctx).outsideCallerScope() {
		providerResult = redactOutsideScopeResult(providerResult)
	}
	return r.completeDispatch(ctx, scope, target, patchedReq, started, providerResult)
}

func normalizeCallRequest(scope Scope, req CallRequest) (CallRequest, error) {
	if req.ToolID == ToolIDNativeAppAct {
		req.SensitiveInputFields = append(req.SensitiveInputFields, "text")
	}
	if err := bindCallScopeField(req.ToolID, callScopeFieldProfileID, scope.ProfileID, &req.ProfileID); err != nil {
		return CallRequest{}, err
	}
	if err := bindCallScopeField(req.ToolID, "session_id", scope.SessionID, &req.SessionID); err != nil {
		return CallRequest{}, err
	}
	if err := bindCallScopeField(req.ToolID, "run_id", scope.RunID, &req.RunID); err != nil {
		return CallRequest{}, err
	}
	if err := bindCallScopeGeneration(req.ToolID, scope.Generation, &req.Generation); err != nil {
		return CallRequest{}, err
	}
	if err := bindCallScopeField(req.ToolID, "workspace_id", scope.WorkspaceID, &req.WorkspaceID); err != nil {
		return CallRequest{}, err
	}
	if err := bindCallScopeField(req.ToolID, "agent_name", scope.AgentName, &req.AgentName); err != nil {
		return CallRequest{}, err
	}
	if err := bindCallScopeField(req.ToolID, "actor_kind", scope.ActorKind, &req.ActorKind); err != nil {
		return CallRequest{}, err
	}
	return req, nil
}

func bindCallScopeGeneration(id ToolID, trusted int64, supplied *int64) error {
	if supplied == nil {
		return nil
	}
	if *supplied == 0 {
		*supplied = trusted
		return nil
	}
	if trusted != 0 && *supplied != trusted {
		return callScopeMismatchError(id, "generation")
	}
	return nil
}

func bindCallScopeField(id ToolID, field string, trusted string, supplied *string) error {
	if supplied == nil {
		return nil
	}
	trusted = strings.TrimSpace(trusted)
	current := strings.TrimSpace(*supplied)
	if current == "" {
		*supplied = trusted
		return nil
	}
	if trusted != "" && current != trusted {
		return callScopeMismatchError(id, field)
	}
	*supplied = current
	return nil
}

func callScopeMismatchError(id ToolID, field string) error {
	return NewToolError(
		ErrorCodeDenied,
		id,
		fmt.Sprintf("tool %q call %s conflicts with caller scope", id, field),
		ErrToolDenied,
		ReasonScopeMismatch,
	)
}

func validateHookCallRequestIdentity(original CallRequest, patched CallRequest) error {
	checks := []struct {
		field string
		left  string
		right string
	}{
		{field: "tool_call_id", left: original.ToolCallID, right: patched.ToolCallID},
		{field: "turn_id", left: original.TurnID, right: patched.TurnID},
		{field: "run_id", left: original.RunID, right: patched.RunID},
		{field: callScopeFieldProfileID, left: original.ProfileID, right: patched.ProfileID},
		{field: "session_id", left: original.SessionID, right: patched.SessionID},
		{field: "workspace_id", left: original.WorkspaceID, right: patched.WorkspaceID},
		{field: "agent_name", left: original.AgentName, right: patched.AgentName},
		{field: "actor_kind", left: original.ActorKind, right: patched.ActorKind},
		{field: "approval_token", left: original.ApprovalToken, right: patched.ApprovalToken},
	}
	if original.Generation != patched.Generation {
		return callScopeMismatchError(original.ToolID, "generation")
	}
	for _, check := range checks {
		if strings.TrimSpace(check.left) != strings.TrimSpace(check.right) {
			return callScopeMismatchError(original.ToolID, check.field)
		}
	}
	return nil
}
