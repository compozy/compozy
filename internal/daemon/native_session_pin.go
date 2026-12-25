package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/api/core"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) sessionPin(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input scopedSessionInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := n.nativeWorkspaceID(ctx, req.ToolID, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	target, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, workspaceID, input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if scope.AllProfiles || target.ProfileID != scope.ProfileID {
		return toolspkg.ToolResult{}, nativeScopeMismatchError(req.ToolID, "profile")
	}
	manager, ok := n.deps.Sessions.(core.SessionPinManager)
	if !ok {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "Session pins are unavailable.")
	}
	change := manager.Pin
	if req.ToolID == toolspkg.ToolIDSessionUnpin {
		change = manager.Unpin
	}
	info, err := change(ctx, workspaceID, target.ID)
	if err != nil {
		return toolspkg.ToolResult{}, core.NativeToolError(req.ToolID, err)
	}
	return sessionRecordViews.result(
		req.View,
		core.SessionPayloadFromInfo(info, n.deps.Config.Session.Spawn.MaxChildren),
	)
}
