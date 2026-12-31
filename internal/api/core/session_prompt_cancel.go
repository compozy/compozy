package core

import (
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/gin-gonic/gin"
)

// CancelSessionPrompt cancels one active turn through the canonical idempotent path.
func (h *BaseHandlers) CancelSessionPrompt(c *gin.Context) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	result, err := h.Sessions.CancelPrompt(c.Request.Context(), sessionID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionPromptCancelResponse{
		SessionID: sessionID,
		Outcome:   string(result.Outcome),
		TurnID:    result.TurnID,
	})
}

// CancelSessionQuotaWait cancels any pending provider quota wait for one session (Don't continue).
func (h *BaseHandlers) CancelSessionQuotaWait(c *gin.Context) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	canceler, ok := h.Sessions.(SessionQuotaWaitManager)
	if !ok {
		h.respondError(c, http.StatusNotImplemented, errors.New("quota wait cancel is unavailable"))
		return
	}
	result, err := canceler.CancelQuotaWait(c.Request.Context(), sessionID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionQuotaWaitCancelResponse{
		SessionID:      sessionID,
		Canceled:       result.Canceled,
		CanceledReplay: result.CanceledReplay,
		CanceledCount:  result.CanceledCount,
	})
}
