package httpapi

import (
	"log/slog"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/ginutil"
	"github.com/compozy/compozy/internal/remotehost"
)

const requestLogMessage = "httpapi: request"

// requestLoggingMiddleware logs the requests of the local listener. The routes of engine name the target of a request
// for another computer.
func requestLoggingMiddleware(logger *slog.Logger, engine *gin.Engine) gin.HandlerFunc {
	return (&ginutil.RequestLog{
		Logger:  logger,
		Message: requestLogMessage,
		Surface: ginutil.SurfaceHTTP,
		Caller: func(c *gin.Context) []slog.Attr {
			attrs := []slog.Attr{clientIDAttr(c)}
			if tokenID := c.GetString(appTokenIDKey); tokenID != "" {
				attrs = append(attrs, slog.String("app_token_id", tokenID))
			}
			return attrs
		},
		Routes: sync.OnceValue(engine.Routes),
	}).Middleware()
}

// remoteRequestLoggingMiddleware logs the requests that a phone or another computer sent to this one.
func remoteRequestLoggingMiddleware(logger *slog.Logger) gin.HandlerFunc {
	return (&ginutil.RequestLog{
		Logger:  logger,
		Message: requestLogMessage,
		Surface: ginutil.SurfaceRemote,
		Caller: func(c *gin.Context) []slog.Attr {
			attrs := []slog.Attr{clientIDAttr(c)}
			if principal, ok := remotehost.PrincipalFromContext(c.Request.Context()); ok {
				attrs = append(attrs,
					slog.String("device_id", string(principal.DeviceID)),
					slog.String("device_kind", string(principal.Kind)))
			}
			return attrs
		},
	}).Middleware()
}

func webhookRequestLoggingMiddleware(logger *slog.Logger) gin.HandlerFunc {
	return (&ginutil.RequestLog{
		Logger: logger, Message: requestLogMessage, Surface: ginutil.SurfaceWebhook,
	}).Middleware()
}

// clientIDAttr keeps client IDs that are opaque labels, never credentials or arbitrary log content.
func clientIDAttr(c *gin.Context) slog.Attr {
	return slog.String("client_id", ginutil.RequestLabel(c.GetHeader("X-Compozy-Client-ID")))
}
