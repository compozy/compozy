package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

// WorkspaceIDResolver canonicalizes workspace references before policy evaluation.
type WorkspaceIDResolver func(context.Context, string) (string, error)

// WithWorkspaceIDResolver wires workspace-reference canonicalization into dispatch.
func WithWorkspaceIDResolver(resolver WorkspaceIDResolver) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.workspaceIDResolver = resolver
	}
}

// normalizeDispatchCallRequest validates trusted identity before approval or backend dispatch.
func (r *RuntimeRegistry) normalizeDispatchCallRequest(
	ctx context.Context,
	scope Scope,
	req CallRequest,
) (CallRequest, error) {
	for _, binding := range []struct {
		field    string
		trusted  string
		supplied *string
	}{
		{field: callScopeFieldProfileID, trusted: scope.ProfileID, supplied: &req.ProfileID},
		{field: "session_id", trusted: scope.SessionID, supplied: &req.SessionID},
		{field: "run_id", trusted: scope.RunID, supplied: &req.RunID},
		{field: "agent_name", trusted: scope.AgentName, supplied: &req.AgentName},
		{field: "actor_kind", trusted: scope.ActorKind, supplied: &req.ActorKind},
	} {
		if err := bindCallScopeField(req.ToolID, binding.field, binding.trusted, binding.supplied); err != nil {
			return CallRequest{}, err
		}
	}
	if err := bindCallScopeGeneration(req.ToolID, scope.Generation, &req.Generation); err != nil {
		return CallRequest{}, err
	}
	trustedWorkspaceID := strings.TrimSpace(scope.WorkspaceID)
	requestedWorkspaceID := strings.TrimSpace(req.WorkspaceID)
	if requestedWorkspaceID == "" {
		req.WorkspaceID = trustedWorkspaceID
		return req, nil
	}
	if trustedWorkspaceID != "" && trustedWorkspaceID == requestedWorkspaceID {
		req.WorkspaceID = requestedWorkspaceID
		return req, nil
	}
	if r == nil || r.workspaceIDResolver == nil {
		return CallRequest{}, workspaceAccessDeniedError(req.ToolID)
	}
	canonicalWorkspaceID, err := r.workspaceIDResolver(ctx, requestedWorkspaceID)
	if err != nil || strings.TrimSpace(canonicalWorkspaceID) == "" {
		return CallRequest{}, workspaceAccessDeniedError(req.ToolID)
	}
	requestedWorkspaceID = strings.TrimSpace(canonicalWorkspaceID)
	if trustedWorkspaceID != "" && trustedWorkspaceID == requestedWorkspaceID {
		req.WorkspaceID = requestedWorkspaceID
		return req, nil
	}
	if r == nil || r.workspaceAccess == nil {
		return CallRequest{}, workspaceAccessDeniedError(req.ToolID)
	}
	actor := workspaceAccessActorFromScope(scope)
	target := workspaceaccess.ScopeTarget(requestedWorkspaceID, scope.ProfileID)
	decision, err := r.workspaceAccess.Authorize(ctx, workspaceaccess.Request{
		Actor:  actor,
		Target: target,
		Seam:   workspaceaccess.SeamTool,
	})
	if err != nil || !decision.Allowed {
		return CallRequest{}, workspaceAccessDeniedError(req.ToolID)
	}
	workspaceaccess.RecordDispatchDecision(ctx, actor.SessionID, target, decision)
	if !scope.Operator {
		// The handler now runs against another workspace's data, so its result is redacted.
		MarkOutsideCallerScope(ctx)
	}
	req.WorkspaceID = requestedWorkspaceID
	return req, nil
}

func workspaceAccessActorFromScope(scope Scope) workspaceaccess.ActorRef {
	kind := workspaceaccess.ActorKind(strings.TrimSpace(scope.ActorKind))
	if kind == "" && strings.TrimSpace(scope.SessionID) != "" {
		kind = workspaceaccess.ActorAgentSession
	}
	if scope.RemoteCaller != nil {
		kind = workspaceaccess.ActorRemoteAgent
	} else if scope.Operator && kind == "" {
		kind = workspaceaccess.ActorHuman
	}
	return workspaceaccess.ActorRef{
		Kind:        kind,
		SessionID:   scope.SenderKey(),
		WorkspaceID: strings.TrimSpace(scope.WorkspaceID),
		AgentName:   strings.TrimSpace(scope.AgentName),
		Operator:    scope.Operator,
	}
}

func workspaceAccessDeniedError(id ToolID) error {
	return NewWorkspaceAccessDeniedError(id, workspaceaccess.DenialHint)
}

// NewWorkspaceAccessDeniedError builds the workspace-access denial every native seam returns.
// The guidance names only the denying axis, never the target, so it is safe to show on every
// public transport (HTTP, UDS, hosted MCP) instead of the generic "tool invocation denied".
func NewWorkspaceAccessDeniedError(id ToolID, guidance string) *ToolError {
	message := fmt.Sprintf("tool %q denied: %s", id, guidance)
	toolErr := NewToolError(ErrorCodeDenied, id, message, ErrToolDenied, ReasonWorkspaceAccessDenied)
	toolErr.PublicMessage = message
	return toolErr
}
