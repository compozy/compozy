package core

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/components"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/transcriptblock"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const componentBlockIDParam = "block_id"

func (h *BaseHandlers) SessionComponentActions(c *gin.Context) {
	info, _, ok := h.componentActionSession(c)
	if !ok {
		return
	}
	c.Header(cacheControlHeader, cacheControlNoStore)
	ids, err := h.SessionComponents.AvailableActions(c.Request.Context(), info, c.Param(componentBlockIDParam))
	if err != nil {
		h.respondComponentActionError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionComponentActionsResponse{AvailableActionIDs: ids})
}

func (h *BaseHandlers) RunSessionComponentAction(c *gin.Context) {
	info, caller, ok := h.componentActionSession(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	var request *contract.RunSessionComponentActionRequest
	if err := decodeStrictJSONBody(c, &request); err != nil || request == nil {
		h.respondComponentActionError(c, components.ErrActionInvalidInput)
		return
	}
	result, err := h.SessionComponents.RunAction(c.Request.Context(), info, caller, components.ActionReference{
		BlockID: c.Param(componentBlockIDParam), ActionID: c.Param("action_id"),
		ViewSession: request.ViewSession, Revision: request.Revision, DraftVariant: request.DraftVariant,
	})
	if err != nil {
		h.respondComponentActionError(c, err)
		return
	}
	out := contract.SessionComponentActionResult{
		Kind: result.Kind, ApprovalID: result.ApprovalID, InputID: result.InputID, App: result.App,
	}
	status := http.StatusOK
	if result.ApprovalID != "" {
		status = http.StatusAccepted
	} else if result.Kind == transcriptblock.ActionTool {
		out.ToolCall = &contract.SessionComponentActionToolCall{Status: "completed"}
	}
	c.JSON(status, contract.RunSessionComponentActionResponse{Result: out})
}

func (h *BaseHandlers) componentActionSession(c *gin.Context) (*session.Info, session.PromptCaller, bool) {
	info, ok := h.componentSession(c, false)
	if !ok {
		return nil, session.PromptCaller{}, false
	}
	caller, err := h.PromptCallerForWorkspace(c, info.WorkspaceID)
	if err != nil || caller.AppIngress || !strings.EqualFold(caller.Kind, string(workspaceaccess.ActorHuman)) {
		h.respondComponentActionError(c, components.ErrActionForbidden)
		return nil, session.PromptCaller{}, false
	}
	return info, caller, true
}

func (h *BaseHandlers) respondComponentActionError(c *gin.Context, err error) {
	for _, failure := range []struct {
		code    error
		status  int
		message string
	}{
		{components.ErrActionBlockNotFound, http.StatusNotFound, "Component block not found."},
		{components.ErrActionNotFound, http.StatusNotFound, "Component action not found."},
		{cmdpalette.ErrLiveViewNotFound, http.StatusNotFound, "Component live session not found."},
		{components.ErrActionForbidden, http.StatusForbidden, "This action is unavailable in this session."},
		{extensionpkg.ErrComponentExtensionInactive, http.StatusConflict, "The extension is inactive."},
		{components.ErrActionStale, http.StatusConflict,
			"The component has updated. Read the current frame and try again."},
		{components.ErrActionInvalidInput, http.StatusUnprocessableEntity, "Action failed: invalid input."},
	} {
		if errors.Is(err, failure.code) {
			c.JSON(failure.status, contract.ErrorPayload{Code: failure.code.Error(), Error: failure.message})
			return
		}
	}
	h.respondError(c, StatusForSessionError(err), err)
}
