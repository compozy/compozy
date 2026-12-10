package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/ui/a2ui"
	"github.com/gin-gonic/gin"
)

// surfaceReader is the narrow surface contract the action route needs.
type surfaceReader interface {
	Surface(context.Context, string, string) (*a2ui.Surface, error)
}

// postSurfaceAction accepts one authenticated A2UI action and queues it as the
// next prompt through the existing busy-input path.
func (h *Handlers) postSurfaceAction(c *gin.Context) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	surfaceID := strings.TrimSpace(c.Param("surface_id"))
	if surfaceID == "" {
		core.RespondError(c, http.StatusBadRequest, errors.New("surface id is required"), h.MaskInternalErrors)
		return
	}
	var request contract.SurfaceActionRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.Logger.Debug("api: decode surface action failed", "transport", "httpapi", "error", err)
		core.RespondError(c, http.StatusBadRequest, err, h.MaskInternalErrors)
		return
	}
	if err := request.Validate(); err != nil {
		core.RespondError(c, http.StatusBadRequest, err, h.MaskInternalErrors)
		return
	}
	reader, ok := h.Sessions.(surfaceReader)
	if !ok {
		core.RespondError(c, http.StatusNotImplemented, errors.New("session surfaces are unavailable"), h.MaskInternalErrors)
		return
	}
	surface, err := reader.Surface(c.Request.Context(), sessionID, surfaceID)
	if err != nil {
		core.RespondError(c, statusForSurfaceError(err), err, h.MaskInternalErrors)
		return
	}
	validator, err := a2ui.NewValidator()
	if err != nil {
		core.RespondError(c, http.StatusInternalServerError, err, h.MaskInternalErrors)
		return
	}
	if err := validator.ValidateAction(surface, request.Action, request.ExpectedRevision); err != nil {
		core.RespondError(c, statusForSurfaceError(err), err, h.MaskInternalErrors)
		return
	}
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil {
		core.RespondError(c, http.StatusForbidden, err, h.MaskInternalErrors)
		return
	}
	if caller.AppIngress || strings.EqualFold(caller.Kind, "agent") {
		core.RespondError(
			c,
			http.StatusForbidden,
			errors.New("only an authenticated operator may dispatch a surface action"),
			h.MaskInternalErrors,
		)
		return
	}
	message, err := a2ui.ActionPromptMessage(request.Action)
	if err != nil {
		core.RespondError(c, http.StatusInternalServerError, err, h.MaskInternalErrors)
		return
	}
	deliveryContext, cancelDelivery := context.WithCancel(c.Request.Context())
	defer cancelDelivery()
	result, err := h.Sessions.SendPrompt(
		context.WithoutCancel(c.Request.Context()),
		sessionID,
		session.SendPromptOpts{
			Message:         message,
			MessageID:       "surface-action:" + request.IdempotencyKey,
			IdempotencyKey:  request.IdempotencyKey,
			Mode:            session.BusyInputModeQueue,
			DeliveryContext: deliveryContext,
			Caller:          caller,
		},
	)
	if err != nil {
		core.RespondError(c, core.StatusForSessionError(err), err, h.MaskInternalErrors)
		return
	}
	core.RespondPromptResult(c, result, h.MaskInternalErrors)
}

// statusForSurfaceError maps a named A2UI failure to the public status code.
func statusForSurfaceError(err error) int {
	reason, ok := a2ui.ReasonOf(err)
	if !ok {
		return core.StatusForSessionError(err)
	}
	switch reason {
	case a2ui.ReasonIntegrityError, a2ui.ReasonStaleRevision, a2ui.ReasonUnknownAction:
		return http.StatusConflict
	case a2ui.ReasonBudgetExceeded:
		return http.StatusRequestEntityTooLarge
	case a2ui.ReasonUnsupportedFeature:
		return http.StatusUnprocessableEntity
	default:
		return http.StatusBadRequest
	}
}
