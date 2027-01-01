package core

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/gin-gonic/gin"
)

type InterruptionManager interface {
	ClaimInterruption(context.Context, session.InterruptionClaim) (session.ClaimResult, error)
}

func (h *BaseHandlers) ContinueInterruptedSession(c *gin.Context) {
	scope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	var req contract.ContinueInterruptedRequest
	if err := decodeStrictJSONBody(c, &req); err != nil || strings.TrimSpace(req.InterruptionID) == "" {
		h.respondError(c, http.StatusBadRequest, errors.New("Specify an interruption ID."))
		return
	}
	ctx := c.Request.Context()
	info, err := h.Sessions.Status(ctx, c.Param("session_id"))
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	if !h.requireSessionInProfile(c, info, scope) {
		return
	}
	manager, ok := h.Sessions.(InterruptionManager)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("Session continuation is unavailable."))
		return
	}
	_, err = manager.ClaimInterruption(ctx, session.InterruptionClaim{
		SessionID: info.ID, InterruptionID: strings.TrimSpace(req.InterruptionID), Actor: "operator",
	})
	if refused, ok := errors.AsType[*session.InterruptionError](err); ok {
		c.JSON(
			http.StatusConflict,
			contract.ContinueInterruptedError{Code: refused.Code, Reason: refused.Reason, Error: refused.Error()},
		)
		return
	}
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	c.JSON(http.StatusAccepted, contract.ContinueInterruptedResponse{SessionID: info.ID, Status: "continuing"})
}
