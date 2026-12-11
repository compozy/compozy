package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionpanel"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type nativePanelInput struct {
	SessionID string `json:"session_id"`
	Panel     string `json:"panel,omitempty"`
	sessionpanel.PanelReadQuery
}

func (n *daemonNativeTools) sessionPanelBindings() map[toolspkg.ToolID]nativeToolBinding {
	availability := n.dependencyAvailability(func() bool {
		return n.deps.SessionPanels != nil && n.deps.SessionPanels() != nil
	})
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionPanelList: {call: n.sessionPanelRead, availability: availability},
		toolspkg.ToolIDSessionPanelRead: {call: n.sessionPanelRead, availability: availability},
	}
}

func (n *daemonNativeTools) sessionPanelRead(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativePanelInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if n.deps.SessionPanels == nil || n.deps.SessionPanels() == nil {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "session panels are unavailable")
	}
	workspaceID, err := n.nativeOperatorTargetWorkspace(ctx, scope, req.ToolID, input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	profile, err := n.nativeCmdPaletteProfileLens(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	target := sessionpanel.Scope{Profile: profile, Workspace: workspaceID, Session: strings.TrimSpace(input.SessionID)}
	service := n.deps.SessionPanels()
	if req.ToolID == toolspkg.ToolIDSessionPanelList {
		result, err := service.List(ctx, target)
		if err != nil {
			return toolspkg.ToolResult{}, nativeSessionPanelError(req.ToolID, err)
		}
		return structuredResult(result, fmt.Sprintf("%d session panels", len(result.Panels)))
	}
	result, err := service.Read(ctx, target, input.Panel, input.PanelReadQuery)
	if err != nil {
		return toolspkg.ToolResult{}, nativeSessionPanelError(req.ToolID, err)
	}
	return structuredResult(result, "")
}

func (n *daemonNativeTools) nativeOperatorTargetWorkspace(
	ctx context.Context, scope toolspkg.Scope, id toolspkg.ToolID, target string,
) (string, error) {
	if !scope.Operator || scope.WorkspaceID != "" || scope.SessionID != "" {
		return n.nativeCmdPaletteWorkspaceID(ctx, id, "", scope)
	}
	info, err := n.deps.Sessions.Status(ctx, strings.TrimSpace(target))
	if errors.Is(err, session.ErrSessionNotFound) || (err == nil && info == nil) {
		return "", nativeSessionPanelError(id, &sessionpanel.PanelError{
			Code: "session_not_found", Message: "session not found", Status: http.StatusNotFound,
		})
	}
	if err != nil {
		return "", err
	}
	return info.WorkspaceID, nil
}

func nativeSessionPanelError(id toolspkg.ToolID, err error) error {
	if panel, ok := errors.AsType[*sessionpanel.PanelError](err); ok {
		result := toolspkg.NewToolError(toolspkg.ErrorCode(panel.Code), id, panel.Message, err)
		result.HTTPStatus = panel.Status
		return result
	}
	return err
}
