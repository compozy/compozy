package core

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	contract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/gin-gonic/gin"
)

// SessionCommandInvokeManager admits one operator agent-command invocation.
type SessionCommandInvokeManager interface {
	RequestAgentCommand(
		context.Context,
		string,
		session.AgentCommandRequest,
	) (session.AgentCommandResult, error)
}

// InvokeSessionCommand accepts one advertised agent command and returns its receipt.
func (h *BaseHandlers) InvokeSessionCommand(c *gin.Context) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	var request contract.SessionCommandInvokeRequest
	if err := c.ShouldBindJSON(&request); err != nil && !errors.Is(err, io.EOF) {
		h.respondError(c, http.StatusBadRequest, invalidPromptRequestError{cause: err})
		return
	}
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil {
		h.respondError(c, http.StatusForbidden, err)
		return
	}
	manager, ok := h.Sessions.(SessionCommandInvokeManager)
	if !ok {
		h.respondError(
			c,
			http.StatusServiceUnavailable,
			errors.New("api: session command invocation is unavailable"),
		)
		return
	}
	source := operatorViaHTTP
	if strings.HasPrefix(c.Request.UserAgent(), operatorCLIUserAgent) {
		source = operatorViaCLI
	} else if strings.HasPrefix(c.GetHeader("X-Compozy-Client-ID"), "web-") {
		source = operatorViaWeb
	}
	requestCtx := session.WithCompactionRequestedBy(context.WithoutCancel(c.Request.Context()), source)
	result, err := manager.RequestAgentCommand(
		requestCtx,
		sessionID,
		session.AgentCommandRequest{
			Name:                    c.Param("name"),
			Args:                    request.Args,
			AllowUnadvertised:       request.AllowUnadvertised,
			ExpectedCatalogRevision: request.ExpectedCatalogRevision,
			MessageID:               request.MessageID,
			IdempotencyKey:          request.IdempotencyKey,
			Caller:                  caller,
		},
	)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	drainAgentCommandEvents(result.Events)
	c.JSON(http.StatusAccepted, SessionCommandInvokePayload(result))
}

// SessionCommandInvokePayload maps the domain receipt to its public contract.
func SessionCommandInvokePayload(result session.AgentCommandResult) contract.SessionCommandInvokeResponse {
	return contract.SessionCommandInvokeResponse{
		SessionID:       result.SessionID,
		TurnID:          result.TurnID,
		Kind:            "agent_command",
		ResolvedCommand: result.ResolvedCommand,
		Advertised:      result.Advertised,
		Status:          "accepted",
		Replayed:        result.Replayed,
	}
}

// drainAgentCommandEvents keeps the durable delivery pump from blocking when the
// caller only asked for the accepted receipt.
func drainAgentCommandEvents(events <-chan acp.AgentEvent) {
	if events == nil {
		return
	}
	go func() {
		for range events {
			continue
		}
	}()
}
