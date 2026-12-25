package udsapi

import (
	"log/slog"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/ginutil"
)

// requestLoggingMiddleware logs the requests of the CLI and of agents. The routes of engine name the target of a
// request for another computer.
func requestLoggingMiddleware(logger *slog.Logger, engine *gin.Engine) gin.HandlerFunc {
	return (&ginutil.RequestLog{
		Logger:  logger,
		Message: "udsapi: request",
		Surface: ginutil.SurfaceUDS,
		Caller:  agentCallerAttrs,
		Routes:  sync.OnceValue(engine.Routes),
	}).Middleware()
}

// agentCallerAttrs names the session that sent the request. A request of a person has no caller identity.
func agentCallerAttrs(c *gin.Context) []slog.Attr {
	sessionID, agent := c.GetHeader(agentidentity.HeaderSessionID), c.GetHeader(agentidentity.HeaderAgent)
	attrs := make([]slog.Attr, 0, 2)
	if sessionID != "" {
		attrs = append(attrs, slog.String("caller_session_id", ginutil.RequestLabel(sessionID)))
	}
	if agent != "" {
		attrs = append(attrs, slog.String("caller_agent", ginutil.RequestLabel(agent)))
	}
	return attrs
}
