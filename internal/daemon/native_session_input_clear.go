package daemon

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) sessionInputsClear(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionInputListInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionID, err := n.nativeSessionInputScope(ctx, scope, req.ToolID, input.Workspace, input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	result, err := n.deps.Sessions.ClearPendingInputs(
		session.WithToolActor(ctx, scope), sessionID, nativeSessionPromptCaller(scope, req.ToolID),
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(
		core.SessionInputClearPayload(result),
		fmt.Sprintf("Cleared %d queued entries", result.ClearedCount),
	)
}

func (n *daemonNativeTools) sessionInputToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionInputsList: {
			call:         n.sessionInputsList,
			availability: availability,
		},
		toolspkg.ToolIDSessionInputsClear: {
			call:         n.sessionInputsClear,
			availability: availability,
		},
		toolspkg.ToolIDSessionInputReplace: {
			call:         n.sessionInputReplace,
			availability: availability,
		},
		toolspkg.ToolIDSessionInputCancel: {
			call:         n.sessionInputCancel,
			availability: availability,
		},
		toolspkg.ToolIDSessionInputPromote: {
			call:         n.sessionInputPromote,
			availability: availability,
		},
	}
}
