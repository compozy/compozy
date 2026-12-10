package daemon

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (n *daemonNativeTools) sessionToolGrantBindings() map[toolspkg.ToolID]nativeToolBinding {
	availability := &toolspkg.NativeAvailabilityGroup{
		Check: func(_ context.Context, scope toolspkg.Scope) toolspkg.Availability {
			if !nativeHumanOperator(scope) {
				return toolspkg.Unavailable(toolspkg.ReasonPolicyDenied)
			}
			if _, ok := n.deps.Sessions.(store.SessionToolGrantStore); !ok {
				return toolspkg.Unavailable(toolspkg.ReasonDependencyMissing)
			}
			return toolspkg.Available()
		},
	}
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionToolGrantList:   {call: n.sessionToolGrants, availability: availability},
		toolspkg.ToolIDSessionToolGrantRevoke: {call: n.sessionToolGrants, availability: availability},
	}
}

func (n *daemonNativeTools) sessionToolGrants(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	if !nativeHumanOperator(scope) {
		return toolspkg.ToolResult{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeDenied,
			req.ToolID,
			"Session tool grants require operator access.",
			toolspkg.ErrToolDenied,
		)
	}
	var input struct {
		SessionID string `json:"session_id"`
		GrantID   string `json:"grant_id"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	service, ok := n.deps.Sessions.(store.SessionToolGrantStore)
	if !ok {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "session tool grants are unavailable")
	}
	workspaceID, err := n.nativeOperatorTargetWorkspace(ctx, scope, req.ToolID, input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	info, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, workspaceID, strings.TrimSpace(input.SessionID))
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if scope.ProfileID != "" && scope.ProfileID != info.ProfileID && !scope.AllProfiles {
		return toolspkg.ToolResult{}, session.ErrSessionNotFound
	}
	if req.ToolID == toolspkg.ToolIDSessionToolGrantList {
		result, err := service.ListSessionToolGrants(ctx, info.ID, false)
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		return structuredResult(contract.SessionToolGrantListResponse{Grants: result}, "")
	}
	return revokeNativeSessionToolGrant(ctx, service, req.ToolID, info.ID, strings.TrimSpace(input.GrantID))
}

func revokeNativeSessionToolGrant(
	ctx context.Context, service store.SessionToolGrantStore, toolID toolspkg.ToolID, sessionID, grantID string,
) (toolspkg.ToolResult, error) {
	if grantID == "" {
		return toolspkg.ToolResult{}, nativeRequiredInputError(toolID, "grant_id")
	}
	result, err := service.RevokeSessionToolGrant(ctx, sessionID, grantID)
	if errors.Is(err, store.ErrSessionToolGrantNotFound) {
		toolErr := toolspkg.NewToolError(contract.SessionToolGrantNotFoundCode, toolID, err.Error(), err)
		toolErr.HTTPStatus = http.StatusNotFound
		return toolspkg.ToolResult{}, toolErr
	}
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(result, "")
}

func nativeHumanOperator(scope toolspkg.Scope) bool {
	return scope.Operator && !scope.Automation &&
		(scope.ActorKind == "" || scope.ActorKind == string(workspaceaccess.ActorHuman))
}

func activeDescribedSessionToolGrants(
	ctx context.Context, sessions nativeToolPolicySessionReader, id string,
) ([]store.SessionToolGrant, error) {
	service, ok := sessions.(store.SessionToolGrantStore)
	if !ok {
		return []store.SessionToolGrant{}, nil
	}
	return service.ListSessionToolGrants(ctx, id, true)
}
