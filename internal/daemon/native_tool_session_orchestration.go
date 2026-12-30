package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type nativeSessionWaiter interface {
	WaitForBadge(context.Context, session.WaitRequest) (session.WaitOutcome, error)
}

const (
	nativePayloadOutcomeKey   = "outcome"
	nativePayloadRequestIDKey = "request_id"
	nativePayloadStateKey     = "state"
)

func (n *daemonNativeTools) sessionWait(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeSessionWaitInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	target, _, err := n.nativeOrchestrationTarget(ctx, scope, req.ToolID, input.SessionID, true)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	timeout := session.WaitTimeoutDefault
	if input.TimeoutMS > 0 {
		timeout = time.Duration(input.TimeoutMS) * time.Millisecond
	}
	badges := make([]session.Badge, 0, len(input.Until))
	for _, value := range input.Until {
		badges = append(badges, session.Badge(strings.TrimSpace(value)))
	}
	waiter, ok := n.deps.Sessions.(nativeSessionWaiter)
	if !ok {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "session wait service is unavailable")
	}
	outcome, err := waiter.WaitForBadge(ctx, session.WaitRequest{
		SessionID: target, Until: badges, Timeout: timeout,
	})
	if err != nil {
		return toolspkg.ToolResult{}, nativeSessionOrchestrationError(req.ToolID, err)
	}
	payload := map[string]any{
		watchEventsPayloadSessionIDKey: target,
		nativePayloadOutcomeKey:        outcome.Outcome,
		"waited_ms":                    outcome.Waited.Milliseconds(),
		"revision":                     outcome.Revision,
	}
	if outcome.State != "" {
		payload[nativePayloadStateKey] = outcome.State
	}
	return structuredResult(payload, string(outcome.Outcome))
}

func (n *daemonNativeTools) sessionApprove(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeSessionApproveInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if input.ApprovalID != "" {
		return n.approveHeld(ctx, scope, req.ToolID, input)
	}
	target, _, err := n.nativeApprovalTarget(ctx, scope, req.ToolID, input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, nativeApprovalSelfError(req.ToolID, err)
	}
	ctx = session.WithToolActor(ctx, scope)
	decision := strings.TrimSpace(input.Decision)
	if scope.RemoteCaller != nil {
		decision, err = session.AlwaysOnApprovalDecision(ctx, scope.SenderKey(), decision, n.deps.Sessions.Status)
		if err != nil {
			return toolspkg.ToolResult{}, nativeSessionOrchestrationError(req.ToolID, err)
		}
	}
	result, err := n.deps.Sessions.ApprovePermission(
		ctx,
		target,
		acp.ApproveRequest{
			RequestID:  strings.TrimSpace(input.RequestID),
			Decision:   decision,
			ResolvedBy: session.ResolvedByFromContext(ctx, session.PendingInteractionActorOperator),
		},
	)
	if err != nil {
		return toolspkg.ToolResult{}, nativeSessionOrchestrationError(req.ToolID, err)
	}
	payload := map[string]any{
		nativePayloadOutcomeKey:       result.Outcome,
		nativePayloadRequestIDKey:     result.RequestID,
		watchEventsPayloadDecisionKey: result.Decision,
	}
	if result.ResolvedDecision != "" {
		payload["resolved_decision"] = result.ResolvedDecision
	}
	return structuredResult(payload, result.Outcome)
}

func (n *daemonNativeTools) sessionClarifyAnswer(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeSessionClarifyAnswerInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	target, info, err := n.nativeApprovalTarget(ctx, scope, req.ToolID, input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, nativeApprovalSelfError(req.ToolID, err)
	}
	ctx = session.WithToolActor(ctx, scope)
	if err := session.AuthorizeSessionApproval(
		ctx,
		scope.SenderKey(),
		target,
		n.deps.Sessions.Status,
		n.deps.WorkspaceAccess,
	); err != nil {
		return toolspkg.ToolResult{}, nativeSessionOrchestrationError(req.ToolID, err)
	}
	broker := n.clarifyBroker()
	if broker == nil {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "clarification broker is unavailable")
	}
	var choiceIndex *int
	if input.Choice != nil {
		index := *input.Choice - 1
		choiceIndex = &index
	}
	result, err := broker.Answer(ctx, toolspkg.Scope{RemoteCaller: scope.RemoteCaller,
		WorkspaceID: info.WorkspaceID, SessionID: target, AgentName: info.AgentName, Operator: true,
	}, strings.TrimSpace(input.RequestID), toolspkg.ClarifyAnswerRequest{
		ChoiceIndex: choiceIndex, Text: strings.TrimSpace(input.Text), Cancel: input.Cancel, Answers: input.Answers,
	})
	if err != nil {
		return toolspkg.ToolResult{}, nativeSessionOrchestrationError(req.ToolID, err)
	}
	payload := map[string]any{
		nativePayloadOutcomeKey:   result.Outcome,
		nativePayloadRequestIDKey: result.RequestID,
	}
	if result.ResolvedAnswer != "" {
		payload["resolved_answer"] = result.ResolvedAnswer
	}
	return structuredResult(payload, result.Outcome)
}

func (n *daemonNativeTools) sessionPromptCancel(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeSessionTargetInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	target, _, err := n.nativeOrchestrationTarget(ctx, scope, req.ToolID, input.SessionID, true)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	result, err := n.deps.Sessions.CancelPrompt(session.WithToolActor(ctx, scope), target)
	if err != nil {
		return toolspkg.ToolResult{}, nativeSessionOrchestrationError(req.ToolID, err)
	}
	payload := map[string]any{
		watchEventsPayloadSessionIDKey: target,
		nativePayloadOutcomeKey:        result.Outcome,
	}
	if result.TurnID != "" {
		payload["turn_id"] = result.TurnID
	}
	return structuredResult(payload, string(result.Outcome))
}

func (n *daemonNativeTools) nativeOrchestrationTarget(
	ctx context.Context,
	scope toolspkg.Scope,
	id toolspkg.ToolID,
	sessionID string,
	denySelf bool,
) (string, *session.Info, error) {
	target, err := requiredNativeString(id, "session_id", sessionID)
	if err != nil {
		return "", nil, err
	}
	if denySelf && target == scope.SenderKey() {
		return "", nil, nativeSelfTargetError(id)
	}
	if toolspkg.SessionTargetAuthorized(ctx, target) || (scope.Operator && nativePolicySessionTargetTool(id)) {
		info, err := n.deps.Sessions.Status(ctx, target)
		if err != nil {
			return "", nil, nativeSessionOrchestrationError(id, err)
		}
		if info == nil || info.Type == session.SessionTypeTriage {
			return "", nil, nativeSessionOrchestrationError(id, session.ErrSessionNotFound)
		}
		return target, info, nil
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, id, "", scope)
	if err != nil {
		return "", nil, err
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return "", nil, nativeInputError(id, err)
	}
	info, err := n.nativeSessionInWorkspace(ctx, scope, id, workspaceID, target)
	if err != nil {
		if toolErr, ok := errors.AsType[*toolspkg.ToolError](err); ok && toolErr != nil {
			return "", nil, err
		}
		return "", nil, nativeSessionOrchestrationError(id, err)
	}
	if !scope.Operator && target != scope.SessionID && info.ProfileID != scope.ProfileID {
		return "", nil, toolspkg.NewWorkspaceAccessDeniedError(id,
			"this operation requires a session in the caller's workspace and profile")
	}
	return target, info, nil
}

func nativeSelfTargetError(id toolspkg.ToolID) error {
	err := errors.New("daemon: session orchestration cannot target the caller session")
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeDenied, id, err.Error(), fmt.Errorf("%w: %w", toolspkg.ErrToolDenied, err),
		toolspkg.ReasonSelfTargetDenied, toolspkg.ReasonPolicyDenied,
	)
}

func nativeApprovalSelfError(id toolspkg.ToolID, err error) error {
	if reason, ok := toolspkg.ReasonOf(err); !ok || reason != toolspkg.ReasonSelfTargetDenied {
		return err
	}
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeDenied, id, err.Error(), fmt.Errorf("%w: %w", toolspkg.ErrToolDenied, err),
		toolspkg.ReasonApprovalSelfDenied, toolspkg.ReasonPolicyDenied,
	)
}

func nativeSessionOrchestrationError(id toolspkg.ToolID, err error) error {
	if errors.Is(err, session.ErrSideSpawnUnsupported) {
		return nativeDeriveToolError(id, err)
	}
	if err == nil {
		return nil
	}
	status := core.StatusForSessionError(err)
	switch {
	case id == toolspkg.ToolIDSessionClarifyAnswer && errors.Is(err, store.ErrSessionInputQueueFull):
		refusal := toolspkg.NewToolError(
			toolspkg.ErrorCodeUnavailable, id, "The session input queue is full. Retry when it has capacity.",
			errors.Join(toolspkg.ErrToolUnavailable, err), toolspkg.ReasonCode("queue_full"),
		)
		refusal.HTTPStatus = http.StatusServiceUnavailable
		refusal.Retryable = true
		return refusal
	case errors.Is(err, session.ErrApprovalOutsideLineage):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeDenied,
			id,
			err.Error(),
			err,
			toolspkg.ReasonCode("session_approve_outside_lineage"),
		)
	case errors.Is(err, toolspkg.ErrClarifyInvalid):
		status = 422
	case errors.Is(err, toolspkg.ErrClarifyNotFound):
		status = 404
	case errors.Is(err, toolspkg.ErrClarifyPending), errors.Is(err, toolspkg.ErrClarifyCanceled):
		status = 409
	case errors.Is(err, session.ErrSpawnPermissionDenied),
		errors.Is(err, session.ErrSpawnLimitExceeded),
		errors.Is(err, session.ErrSpawnValidation):
		return nativeSpawnRefusalError(id, err)
	case errors.Is(err, session.ErrInvalidRuntimeOverride):
		return nativeRuntimeOverrideError(id, err)
	case errors.Is(err, session.ErrWaitValidation),
		errors.Is(err, session.ErrWaitStateInvalid):
		status = 422
	}
	return nativeHTTPStatusToolError(id, err, status)
}

// The explicit approval grant crosses only boundaries already allowed by workspace policy.
func (n *daemonNativeTools) nativeApprovalTarget(ctx context.Context, scope toolspkg.Scope,
	id toolspkg.ToolID, target string) (string, *session.Info, error) {
	resolved, err := requiredNativeString(id, "session_id", target)
	if err != nil {
		return "", nil, err
	}
	target = resolved
	if scope.SessionID != "" && !scope.Operator {
		caller, err := n.deps.Sessions.Status(ctx, scope.SessionID)
		if err != nil {
			return "", nil, err
		}
		if caller != nil && caller.EffectiveSessionApproval == resourceScopeWorkspaceKind {
			lineage, err := session.IsAlwaysOnLineage(ctx, scope.SessionID, n.deps.Sessions.Status)
			if err != nil {
				return "", nil, err
			}
			if lineage {
				if err := session.AuthorizeSessionApproval(
					ctx,
					scope.SessionID,
					target,
					n.deps.Sessions.Status,
					n.deps.WorkspaceAccess,
				); err != nil {
					return "", nil, nativeSessionOrchestrationError(id, err)
				}
				info, err := n.deps.Sessions.Status(ctx, target)
				if err != nil {
					return "", nil, err
				}
				if info.Type == session.SessionTypeTriage {
					return "", nil, session.ErrSessionNotFound
				}
				return target, info, nil
			}
		}
	}
	return n.nativeOrchestrationTarget(ctx, scope, id, target, true)
}
