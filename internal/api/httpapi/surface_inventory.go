package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/gin-gonic/gin"
)

type surfaceInspector interface {
	InspectSurfaces(context.Context, string) ([]session.SurfaceInspection, error)
}

type surfaceClearer interface {
	ClearSurface(context.Context, string, string, int) error
}

func (h *Handlers) clearSessionSurface(c *gin.Context) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil || caller.AppIngress || !strings.EqualFold(strings.TrimSpace(caller.Kind), "human") {
		core.RespondError(
			c,
			http.StatusForbidden,
			errors.New("only an authenticated operator may clear a surface"),
			h.MaskInternalErrors,
		)
		return
	}
	var request contract.ClearSurfaceRequest
	if err := c.ShouldBindJSON(&request); err != nil || request.ExpectedRevision <= 0 {
		core.RespondError(
			c,
			http.StatusBadRequest,
			errors.New("expected_revision must be positive"),
			h.MaskInternalErrors,
		)
		return
	}
	clearer, ok := h.Sessions.(surfaceClearer)
	if !ok {
		core.RespondError(
			c,
			http.StatusNotImplemented,
			errors.New("session surfaces are unavailable"),
			h.MaskInternalErrors,
		)
		return
	}
	if err := clearer.ClearSurface(
		c.Request.Context(),
		sessionID,
		c.Param("surface_id"),
		request.ExpectedRevision,
	); err != nil {
		core.RespondError(c, statusForSurfaceError(err), err, h.MaskInternalErrors)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) listSessionSurfaces(c *gin.Context) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	inspector, ok := h.Sessions.(surfaceInspector)
	if !ok {
		core.RespondError(
			c,
			http.StatusNotImplemented,
			errors.New("session surfaces are unavailable"),
			h.MaskInternalErrors,
		)
		return
	}
	surfaces, err := inspector.InspectSurfaces(c.Request.Context(), sessionID)
	if err != nil {
		core.RespondError(c, core.StatusForSessionError(err), err, h.MaskInternalErrors)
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
