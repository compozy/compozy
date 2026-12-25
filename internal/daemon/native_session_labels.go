package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) sessionLabels(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	s, ok := n.deps.Sessions.(store.SessionLabelStore)
	if !ok {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, store.LabelFailure("unavailable", nil).Error())
	}
	profile, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if profile.AllProfiles {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, store.InvalidLabel("profile", "choose one profile"))
	}
	result := sessionLabelResult(req)
	switch req.ToolID {
	case toolspkg.ToolIDSessionLabelCatalog:
		var input struct {
			Archived bool   `json:"archived"`
			Limit    int    `json:"limit"`
			Cursor   string `json:"cursor"`
		}
		if err := decodeNativeInput(req, &input); err != nil {
			return toolspkg.ToolResult{}, err
		}
		return result(s.ReadLabelCatalog(ctx, profile.ProfileID, input.Archived, input.Limit, input.Cursor))
	case toolspkg.ToolIDSessionLabelManage:
		if err := n.requireWorkspaceLayoutAuthority(ctx, req.ToolID, scope); err != nil {
			return toolspkg.ToolResult{}, err
		}
		var e store.SessionLabelEdit
		if err := decodeNativeInput(req, &e); err != nil {
			return toolspkg.ToolResult{}, err
		}
		return result(s.EditLabelCatalog(ctx, profile.ProfileID, e))
	}
	var input struct {
		Workspace string `json:"workspace"`
		SessionID string `json:"session_id"`
		store.RootLabelChange
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	ws, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	info, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, ws, input.SessionID)
	if err != nil || info == nil || info.ProfileID != profile.ProfileID {
		return result(nil, store.LabelFailure("not_found", nil))
	}
	o := store.LabelOwner{ProfileID: profile.ProfileID, WorkspaceID: ws, SessionID: info.ID}
	if req.ToolID == toolspkg.ToolIDSessionLabelsGet {
		return result(s.RootLabels(ctx, o))
	}
	return result(s.ChangeRootLabels(ctx, o, input.RootLabelChange))
}

func sessionLabelResult(req toolspkg.CallRequest) func(any, error) (toolspkg.ToolResult, error) {
	return func(value any, err error) (toolspkg.ToolResult, error) {
		if err != nil {
			if errors.Is(err, listcursor.ErrInvalid) {
				failure := toolspkg.NewToolError(
					toolspkg.ErrorCodeInvalidInput, req.ToolID, listcursor.ErrInvalid.Error(),
					errors.Join(toolspkg.ErrToolInvalidInput, listcursor.ErrInvalid), toolspkg.ReasonSchemaInvalid,
				)
				failure.PublicMessage = listcursor.ErrInvalid.Error()
				return toolspkg.ToolResult{}, failure
			}
			if e, ok := errors.AsType[*store.LabelError](err); ok && e.Code != "session_labels_unavailable" {
				return toolspkg.ToolResult{}, nativeInputError(req.ToolID, e)
			}
			return toolspkg.ToolResult{}, nativeUnavailableError(
				req.ToolID,
				store.LabelFailure("unavailable", nil).Error(),
			)
		}
		return structuredResult(value, "Session labels")
	}
}

// sessionLabelManageAvailability mirrors the invoke-time workspace-layout
// authority for the manage op so tool_info and projections report the tool as
// not callable for a session that lacks the unrestricted grant. It first
// repeats the handler's label-store capability assertion, then the authority
// decision. It is scoped (Shared false): the authority answer depends on the
// caller's own session.
func (n *daemonNativeTools) sessionLabelManageAvailability() *toolspkg.NativeAvailabilityGroup {
	return &toolspkg.NativeAvailabilityGroup{
		Check: func(ctx context.Context, scope toolspkg.Scope) toolspkg.Availability {
			if _, ok := n.deps.Sessions.(store.SessionLabelStore); !ok {
				return toolspkg.Unavailable(toolspkg.ReasonDependencyMissing)
			}
			err := n.requireWorkspaceLayoutAuthority(ctx, toolspkg.ToolIDSessionLabelManage, scope)
			if err == nil {
				return toolspkg.Available()
			}
			if reason, ok := toolspkg.ReasonOf(err); ok && reason == toolspkg.ReasonWorkspaceAccessDenied {
				return toolspkg.Unavailable(toolspkg.ReasonWorkspaceAccessDenied)
			}
			return toolspkg.Unavailable(toolspkg.ReasonBackendUnhealthy)
		},
	}
}
