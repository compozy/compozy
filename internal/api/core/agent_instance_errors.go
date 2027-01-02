package core

import (
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) instanceError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errMonthlyBudgetOperator):
		c.JSON(http.StatusForbidden, contract.ErrorPayload{Code: personOnlyErrorCode, Error: err.Error()})
		return
	case errors.Is(err, session.ErrSessionNotFound):
		h.respondError(c, http.StatusNotFound, err)
		return
	case errors.Is(err, session.ErrSessionNotActive):
		h.respondError(c, http.StatusConflict, err)
		return
	}
	if errors.Is(err, errInvalidPeersQuery) {
		h.respondError(c, http.StatusUnprocessableEntity, err)
		return
	}
	if errors.Is(err, store.ErrWorkspaceArchived) {
		c.JSON(
			http.StatusConflict,
			contract.ErrorPayload{Code: "workspace_archived", Error: "This workspace is archived."},
		)
		return
	}
	for _, mapping := range []struct {
		domain error
		status int
	}{
		{agentinstance.ErrForbidden, http.StatusForbidden},
		{agentinstance.ErrSkillAutoApproveOperatorOnly, http.StatusForbidden},
		{agentinstance.ErrWorkspaceAccessDenied, http.StatusForbidden},
		{agentinstance.ErrSessionNotRoot, http.StatusUnprocessableEntity},
		{agentinstance.ErrScopeMismatch, http.StatusUnprocessableEntity},
		{agentinstance.ErrInstanceMoving, http.StatusConflict},
		{agentinstance.ErrInstanceMoved, http.StatusConflict},
		{agentinstance.ErrPaused, http.StatusConflict},
		{agentinstance.ErrBudgetHistoryUncertain, http.StatusConflict},
		{agentinstance.ErrDepth, http.StatusForbidden},
		{agentinstance.ErrNotFound, http.StatusNotFound},
		{agentinstance.ErrDefinitionMissing, http.StatusNotFound},
		{agentinstance.ErrExists, http.StatusConflict},
		{agentinstance.ErrConflict, http.StatusConflict},
		{agentinstance.ErrStarting, http.StatusConflict},
		{agentinstance.ErrLimit, http.StatusTooManyRequests},
		{agentinstance.ErrNotAlwaysOn, http.StatusUnprocessableEntity},
	} {
		if errors.Is(err, mapping.domain) {
			limit := 0
			if h.AgentInstances != nil {
				limit = h.AgentInstances.MaxActiveInstances
			}
			c.JSON(
				mapping.status,
				contract.ErrorPayload{
					Error: agentinstance.ErrorMessage(err, limit), Code: mapping.domain.Error(),
					Retryable: errors.Is(err, agentinstance.ErrInstanceMoving),
				},
			)
			return
		}
	}
	h.respondError(c, http.StatusInternalServerError, err)
}
