package core

import (
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

func RegisterSessionToolGrantRoutes(sessions gin.IRouter, handlers *BaseHandlers) {
	sessions.GET("/:session_id/tool-grants", handlers.listSessionToolGrants)
	sessions.DELETE("/:session_id/tool-grants/:grant", handlers.revokeSessionToolGrant)
}

func (h *BaseHandlers) sessionToolGrantAccess(c *gin.Context) (store.SessionToolGrantStore, string, bool) {
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil || caller.Kind != "human" || caller.AppIngress {
		c.JSON(http.StatusForbidden, contract.ErrorPayload{
			Code: "permission_denied", Error: "Session tool grants require operator access.",
		})
		return nil, "", false
	}
	_, id, _, ok := h.routeSessionInWorkspace(c)
	if !ok {
		return nil, "", false
	}
	service, ok := h.Sessions.(store.SessionToolGrantStore)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, session.ErrSessionToolGrantsUnavailable)
	}
	return service, id, ok
}

func (h *BaseHandlers) listSessionToolGrants(c *gin.Context) {
	service, id, ok := h.sessionToolGrantAccess(c)
	if !ok {
		return
	}
	result, err := service.ListSessionToolGrants(c.Request.Context(), id, false)
	if err != nil {
		h.respondError(c, sessionToolGrantErrorStatus(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionToolGrantListResponse{Grants: result})
}

func (h *BaseHandlers) revokeSessionToolGrant(c *gin.Context) {
	service, id, ok := h.sessionToolGrantAccess(c)
	if !ok {
		return
	}
	result, err := service.RevokeSessionToolGrant(c.Request.Context(), id, strings.TrimSpace(c.Param("grant")))
	if errors.Is(err, store.ErrSessionToolGrantNotFound) {
		c.JSON(http.StatusNotFound, contract.ErrorPayload{
			Code: contract.SessionToolGrantNotFoundCode, Error: err.Error(),
		})
		return
	}
	if err != nil {
		h.respondError(c, sessionToolGrantErrorStatus(err), err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func sessionToolGrantErrorStatus(err error) int {
	if errors.Is(err, session.ErrSessionToolGrantsUnavailable) {
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}
