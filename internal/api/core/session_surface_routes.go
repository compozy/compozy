package core

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/ui/a2ui"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

// surfaceInspector reads the live surface inventory of one session.
type surfaceInspector interface {
	InspectSurfaces(context.Context, string) ([]session.SurfaceInspection, error)
}

// surfaceClearer records the tombstone of one live surface.
type surfaceClearer interface {
	ClearSurface(context.Context, string, string, int) error
}

// RegisterSessionSurfaceRoutes registers the operator surface routes on a workspace sessions group.
// Both transports serve the same contract, so the published transport list stays truthful.
func RegisterSessionSurfaceRoutes(sessions gin.IRouter, handlers *BaseHandlers) {
	sessions.GET("/:session_id/surfaces", handlers.ListSessionSurfaces)
	sessions.POST("/:session_id/surfaces/:surface_id/clear", handlers.ClearSessionSurface)
	sessions.POST("/:session_id/surfaces/:surface_id/actions", handlers.PostSessionSurfaceAction)
}

// ListSessionSurfaces lists the live surfaces of one session.
func (h *BaseHandlers) ListSessionSurfaces(c *gin.Context) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	// The inventory names the surfaces, their revisions and their origin, so only an
	// authenticated human operator reads it: an app token or an agent never may.
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil || !h.surfaceOperatorCaller(caller) {
		h.respondError(c, http.StatusForbidden, errors.New("only an authenticated operator may list surfaces"))
		return
	}
	inspector, ok := h.Sessions.(surfaceInspector)
	if !ok {
		h.respondError(c, http.StatusNotImplemented, errors.New("session surfaces are unavailable"))
		return
	}
	surfaces, err := inspector.InspectSurfaces(c.Request.Context(), sessionID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	result := contract.SurfaceInventoryResponse{Surfaces: make([]contract.SurfaceInspectionPayload, 0, len(surfaces))}
	for _, surface := range surfaces {
		result.Surfaces = append(
			result.Surfaces,
			contract.SurfaceInspectionPayload{
				SurfaceID:      surface.SurfaceID,
				CatalogID:      surface.CatalogID,
				Origin:         surface.Origin,
				Revision:       surface.Revision,
				ComponentCount: surface.ComponentCount,
			},
		)
	}
	c.JSON(http.StatusOK, result)
}

// ClearSessionSurface records the tombstone of one live surface at the revision the operator saw.
func (h *BaseHandlers) ClearSessionSurface(c *gin.Context) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil || !h.surfaceOperatorCaller(caller) {
		h.respondError(c, http.StatusForbidden, errors.New("only an authenticated operator may clear a surface"))
		return
	}
	var request contract.ClearSurfaceRequest
	if err := c.ShouldBindJSON(&request); err != nil || request.ExpectedRevision <= 0 {
		h.respondError(c, http.StatusBadRequest, errors.New("expected_revision must be positive"))
		return
	}
	clearer, ok := h.Sessions.(surfaceClearer)
	if !ok {
		h.respondError(c, http.StatusNotImplemented, errors.New("session surfaces are unavailable"))
		return
	}
	if err := clearer.ClearSurface(
		c.Request.Context(),
		sessionID,
		c.Param("surface_id"),
		request.ExpectedRevision,
	); err != nil {
		h.respondError(c, statusForSurfaceError(err), err)
		return
	}
	c.Status(http.StatusNoContent)
}

// PostSessionSurfaceAction accepts one authenticated A2UI action and queues it as the
// next prompt through the existing busy-input path.
func (h *BaseHandlers) PostSessionSurfaceAction(c *gin.Context) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	surfaceID := strings.TrimSpace(c.Param("surface_id"))
	if surfaceID == "" {
		h.respondError(c, http.StatusBadRequest, errors.New("surface id is required"))
		return
	}
	var request contract.SurfaceActionRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.Logger.Debug("api: decode surface action failed", "transport", h.transportName(), "error", err)
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	if err := request.Validate(); err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil {
		h.respondError(c, http.StatusForbidden, err)
		return
	}
	if !h.surfaceOperatorCaller(caller) {
		h.respondError(
			c,
			http.StatusForbidden,
			errors.New("only an authenticated operator may dispatch a surface action"),
		)
		return
	}
	message, err := a2ui.ActionPromptMessage(request.Action)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	deliveryContext, cancelDelivery := context.WithCancel(c.Request.Context())
	defer cancelDelivery()
	result, err := h.Sessions.SendPrompt(
		context.WithoutCancel(c.Request.Context()),
		sessionID,
		session.SendPromptOpts{
			SurfaceAction: &session.SurfaceActionAdmission{
				SurfaceID: surfaceID, ExpectedRevision: request.ExpectedRevision, Action: request.Action,
			},
			Message:         message,
			MessageID:       "surface-action:" + request.IdempotencyKey,
			IdempotencyKey:  request.IdempotencyKey,
			Mode:            session.BusyInputModeQueue,
			DeliveryContext: deliveryContext,
			Caller:          caller,
		},
	)
	if err != nil {
		h.respondError(c, statusForSurfaceError(err), err)
		return
	}
	RespondPromptResult(c, result, h.MaskInternalErrors)
}

// surfaceOperatorCaller reports whether the caller may operate a surface by hand.
// An app token or an agent never may: only an authenticated human operator does.
func (h *BaseHandlers) surfaceOperatorCaller(caller session.PromptCaller) bool {
	return !caller.AppIngress && strings.EqualFold(strings.TrimSpace(caller.Kind), string(workspaceaccess.ActorHuman))
}

// statusForSurfaceError maps a named A2UI failure to the public status code.
func statusForSurfaceError(err error) int {
	reason, ok := a2ui.ReasonOf(err)
	if !ok {
		return StatusForSessionError(err)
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
