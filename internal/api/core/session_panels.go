package core

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/sessionpanel"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

func RegisterSessionPanelRoutes(sessions gin.IRouter, handlers *BaseHandlers) {
	panels := sessions.Group("/:session_id/panels")
	panels.GET("", handlers.listSessionPanels)
	panels.GET("/:panel", handlers.readSessionPanel)
	panels.POST("/:panel/open", handlers.openSessionPanel)
	panels.POST("/:panel/actions", handlers.invokeSessionPanelAction)
}

func (h *BaseHandlers) listSessionPanels(c *gin.Context) {
	scope, ok := h.sessionPanelScope(c)
	if !ok {
		return
	}
	result, err := h.SessionPanels.List(c.Request.Context(), scope)
	respondSessionPanel(c, http.StatusOK, result, err)
}

func (h *BaseHandlers) readSessionPanel(c *gin.Context) {
	scope, ok := h.sessionPanelScope(c)
	if !ok {
		return
	}
	query, err := sessionPanelQuery(c)
	if err != nil {
		respondSessionPanel(c, 0, nil, err)
		return
	}
	result, err := h.SessionPanels.Read(c.Request.Context(), scope, c.Param("panel"), query)
	respondSessionPanel(c, http.StatusOK, result, err)
}

func sessionPanelQuery(c *gin.Context) (sessionpanel.PanelReadQuery, error) {
	query := sessionpanel.PanelReadQuery{Tab: c.Query("tab"), Part: c.Query("part"), Cursor: c.Query("cursor")}
	var err error
	if value, ok := c.GetQuery("after"); ok {
		query.After, err = strconv.ParseInt(value, 10, 64)
		if err != nil {
			return query, panelRequestError("after must be an integer")
		}
	}
	if value, ok := c.GetQuery("limit"); ok {
		query.Limit, err = strconv.Atoi(value)
		if err != nil || query.Limit <= 0 {
			return query, panelRequestError("limit must be a positive integer")
		}
	}
	return query, nil
}

func (h *BaseHandlers) openSessionPanel(c *gin.Context) {
	scope, ok := h.sessionPanelScope(c)
	if !ok {
		return
	}
	var request struct {
		sessionpanel.PanelOpenRequest
		Args json.RawMessage `json:"args,omitempty"` // Never forwarded to the provider.
	}
	if err := decodeStrictJSONBody(c, &request); err != nil {
		respondSessionPanel(c, 0, nil, panelRequestError(err.Error()))
		return
	}
	origin := sessionpanel.OpenOrigin{}
	if owner, bridged := bridgedViewOwner(c); bridged {
		origin.RemoteDevice = owner.DeviceID
	} else {
		origin.AttachmentWorkspace, _ = clientAttachmentWorkspace(c, scope.Workspace)
	}
	result, err := h.SessionPanels.Open(
		c.Request.Context(), scope, c.Param("panel"), request.PanelOpenRequest, origin,
	)
	respondSessionPanel(c, http.StatusCreated, result, err)
}

func (h *BaseHandlers) invokeSessionPanelAction(c *gin.Context) {
	scope, ok := h.sessionPanelScope(c)
	if !ok {
		return
	}
	var request sessionpanel.PanelActionRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		respondSessionPanel(c, 0, nil, panelRequestError(err.Error()))
		return
	}
	result, err := h.SessionPanels.Action(c.Request.Context(), scope, c.Param("panel"), request)
	respondSessionPanel(c, http.StatusOK, result, err)
}

func (h *BaseHandlers) sessionPanelScope(c *gin.Context) (sessionpanel.Scope, bool) {
	if h.SessionPanels == nil {
		respondSessionPanel(c, 0, nil, &sessionpanel.PanelError{
			Status: http.StatusServiceUnavailable, Code: "extension_unavailable",
			Message: "session panel service is unavailable",
		})
		return sessionpanel.Scope{}, false
	}
	workspace, ok := h.resolveWorkspaceScope(c)
	if !ok {
		return sessionpanel.Scope{}, false
	}
	id := strings.TrimSpace(c.Param("session_id"))
	info, err := h.requireSessionInWorkspace(c.Request.Context(), workspace.SessionWorkspaceID(), id)
	if err != nil {
		status := statusForWorkspaceScopedResourceError(err)
		respondSessionPanel(c, 0, nil, &sessionpanel.PanelError{
			Status: status, Code: sessionNotFoundCode, Message: sessionNotFoundMessage,
		})
		return sessionpanel.Scope{}, false
	}
	profile, err := h.sessionProfileScope(c, info.ProfileID, true)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return sessionpanel.Scope{}, false
	}
	if !profile.Matches(info.ProfileID) ||
		(workspace.Resolved.Scope == workspacepkg.ScopeUser && !workspace.AllUserProfiles &&
			workspace.Resolved.ProfileID != info.ProfileID) {
		respondSessionPanel(c, 0, nil, &sessionpanel.PanelError{
			Status: http.StatusNotFound, Code: sessionNotFoundCode, Message: sessionNotFoundMessage,
		})
		return sessionpanel.Scope{}, false
	}
	owners, err := h.profileOwnerIdentities(c.Request.Context())
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return sessionpanel.Scope{}, false
	}
	owner := owners[info.ProfileID]
	return sessionpanel.Scope{
		Profile:   cmdpalette.ScopedProfileLens(cmdpalette.ProfileLensID(info.ProfileID), owner.Name),
		Workspace: info.WorkspaceID, Session: id,
	}, true
}

func panelRequestError(message string) *sessionpanel.PanelError {
	return &sessionpanel.PanelError{Status: http.StatusBadRequest, Code: "invalid_input", Message: message}
}

func respondSessionPanel(c *gin.Context, status int, result any, err error) {
	if err == nil {
		c.JSON(status, result)
		return
	}
	panelError, ok := errors.AsType[*sessionpanel.PanelError](err)
	if !ok {
		panelError = &sessionpanel.PanelError{
			Status: http.StatusInternalServerError, Code: "panel_failed", Message: "session panel request failed",
		}
		if toolError, matched := errors.AsType[*toolspkg.ToolError](err); matched {
			panelError.Status = StatusForToolError(err)
			if panelError.Status < http.StatusBadRequest {
				panelError.Status = http.StatusForbidden
			}
			panelError.Code = string(toolError.Code)
			panelError.Message = toolError.Error()
			panelError.Details = make(map[string]any, len(toolError.RemoteDetails)+1)
			for key, value := range toolError.RemoteDetails {
				panelError.Details[key] = value
			}
			if len(toolError.ReasonCodes) > 0 {
				panelError.Details["reason_codes"] = toolError.ReasonCodes
			}
		}
	}
	c.JSON(FailureStatus(c, panelError.Status, err), contract.SessionPanelErrorResponse{Error: *panelError})
}
