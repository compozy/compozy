package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

func (r *RuntimeRegistry) runPreCallHook(
	ctx context.Context,
	scope Scope,
	target *dispatchTarget,
	req CallRequest,
) (CallRequest, error) {
	if r.hooks == nil {
		return req, nil
	}
	patched, decision, err := r.hooks.PreCall(ctx, scope, target.descriptor, req)
	if err != nil {
		return req, normalizeHookError(target.descriptor.ID, err)
	}
	patched = mergeHookCallRequest(req, patched)
	if patched.ToolID != req.ToolID {
		return req, NewToolError(
			ErrorCodeDenied,
			req.ToolID,
			fmt.Sprintf("tool %q pre-call hook attempted to change tool_id", req.ToolID),
			ErrToolDenied,
			ReasonHookDenied,
		)
	}
	if !decision.Callable {
		reasons := appendUniqueReasons(append([]ReasonCode(nil), decision.ReasonCodes...), ReasonHookDenied)
		return req, NewToolError(
			ErrorCodeDenied,
			req.ToolID,
			fmt.Sprintf("tool %q denied by pre-call hook", req.ToolID),
			ErrToolDenied,
			reasons...,
		)
	}
	if err := validateHookCallRequestIdentity(req, patched); err != nil {
		return req, err
	}
	patched.Input = normalizeCallInput(patched.Input)
	return patched, nil
}

func (r *RuntimeRegistry) requestApproval(
	ctx context.Context,
	scope Scope,
	target *dispatchTarget,
	req *CallRequest,
) (Disposition, error) {
	if err := r.applyApproval(ctx, scope, target, req); err != nil {
		return "", err
	}
	if req != nil && req.disposition != nil {
		return req.disposition.kind, nil
	}
	return DispositionGranted, nil
}

func (r *RuntimeRegistry) applyApproval(
	ctx context.Context,
	scope Scope,
	target *dispatchTarget,
	req *CallRequest,
) error {
	if scope.RemoteCaller != nil && req != nil {
		req.ApprovalGranted = true
		req.ApprovalLabel = "approved_on_source"
		return nil
	}
	if target == nil {
		return nil
	}
	if !r.requiresApproval(scope, target, req) {
		return nil
	}
	if req == nil {
		return approvalBridgeError(
			target.descriptor.ID,
			"tool approval request is unavailable",
			ErrToolApprovalRequired,
			ReasonApprovalUnreachable,
		)
	}
	if r.approvalBridge == nil {
		return approvalBridgeError(
			target.descriptor.ID,
			"tool approval channel is unavailable",
			ErrToolApprovalRequired,
			ReasonApprovalUnreachable,
		)
	}
	view := cloneToolView(&target.view)
	approval := *req
	if !approval.ApprovedDispatch() {
		approval.disposition = &approvalDisposition{kind: DispositionGranted}
	}
	if approval.ForwardComputer != "" {
		input, err := InputWithComputer(approval.Input, approval.ForwardComputer)
		if err != nil {
			return err
		}
		approval.Input = input
	}
	if err := approval.verifyApprovedInput(); err != nil {
		return err
	}
	if err := r.approvalBridge.RequestToolApproval(ctx, scope, &approval, &view); err != nil {
		return normalizeApprovalBridgeError(target.descriptor.ID, err)
	}
	if approval.disposition != nil && approval.disposition.kind == DispositionHeld {
		req.disposition = approval.disposition
		return nil
	}
	req.operation = approval.operation
	if !target.view.Decision.ApprovalRequired && !approval.ApprovalGranted {
		return nil
	}
	approval.Input = req.Input
	*req = approval
	req.ApprovalGranted = true
	req.ApprovalLabel = strings.TrimSpace(req.ApprovalLabel)
	if req.ApprovalLabel == "" {
		req.ApprovalLabel = "approved_once"
	}
	return nil
}

func (r *RuntimeRegistry) requiresApproval(scope Scope, target *dispatchTarget, req *CallRequest) bool {
	gate, applies := r.approvalBridge.(interface{ ChecksBoundActions() bool })
	everyAction := applies && gate.ChecksBoundActions() && !scope.Operator && scope.SessionID != "" &&
		(target.evaluator == nil || target.evaluator.inputs.CheckIn == nil)
	return target.view.Decision.ApprovalRequired || everyAction || (req != nil && req.ApprovedDispatch())
}

func normalizeApprovalBridgeError(id ToolID, err error) error {
	if err == nil {
		return nil
	}
	if toolErr, ok := errors.AsType[*ToolError](err); ok {
		return normalizeToolError(id, toolErr)
	}
	switch {
	case errors.Is(err, context.Canceled):
		return approvalBridgeError(id, "tool approval was canceled", ErrToolApprovalRequired, ReasonApprovalCanceled)
	case errors.Is(err, context.DeadlineExceeded):
		return approvalBridgeError(id, "tool approval timed out", ErrToolApprovalRequired, ReasonApprovalTimedOut)
	case errors.Is(err, ErrToolApprovalRequired):
		return approvalBridgeError(id, "tool approval was not granted", err)
	default:
		return approvalBridgeError(id, "tool approval failed", fmt.Errorf("%w: %w", ErrToolApprovalRequired, err))
	}
}

func approvalBridgeError(id ToolID, message string, err error, reasons ...ReasonCode) *ToolError {
	allReasons := appendUniqueReasons([]ReasonCode{ReasonApprovalRequired}, reasons...)
	return NewToolError(
		ErrorCodeApprovalRequired,
		id,
		fmt.Sprintf("%s for %q", message, id),
		err,
		allReasons...,
	)
}

func mergeHookCallRequest(original CallRequest, patched CallRequest) CallRequest {
	patched.replay = original.replay
	patched.ForwardComputer = original.ForwardComputer
	patched.PinnedView = original.PinnedView
	patched.TrustedWorkspaceRoot = original.TrustedWorkspaceRoot
	patched.TrustedWorktreeID = original.TrustedWorktreeID
	patched.View = ""
	if patched.ToolID == "" {
		patched.ToolID = original.ToolID
	}
	if patched.ToolCallID == "" {
		patched.ToolCallID = original.ToolCallID
	}
	if patched.TurnID == "" {
		patched.TurnID = original.TurnID
	}
	if patched.RunID == "" {
		patched.RunID = original.RunID
	}
	if patched.Generation == 0 {
		patched.Generation = original.Generation
	}
	if patched.SessionID == "" {
		patched.SessionID = original.SessionID
	}
	if patched.WorkspaceID == "" {
		patched.WorkspaceID = original.WorkspaceID
	}
	if patched.AgentName == "" {
		patched.AgentName = original.AgentName
	}
	if patched.ActorKind == "" {
		patched.ActorKind = original.ActorKind
	}
	if patched.CorrelationID == "" {
		patched.CorrelationID = original.CorrelationID
	}
	if len(patched.Input) == 0 {
		patched.Input = original.Input
	}
	if len(patched.SensitiveInputFields) == 0 {
		patched.SensitiveInputFields = append([]string(nil), original.SensitiveInputFields...)
	}
	if patched.ApprovalToken == "" {
		patched.ApprovalToken = original.ApprovalToken
	}
	return patched
}
