package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/requestorigin"
	"github.com/compozy/compozy/internal/config"
	"github.com/gin-gonic/gin"
)

const (
	sessionAttachmentUploadRoutePath = "/api/workspaces/:workspace_id/sessions/:session_id/attachments"
)

var errLoopbackAPIRequired = errors.New(
	"remote HTTP API access is disabled unless the daemon is bound to a loopback host",
)

var (
	errOriginNotAllowed      = errors.New("origin not allowed")
	errRequestHostNotAllowed = errors.New("request host not allowed")
	errCrossOriginNotAllowed = errors.New("cross-origin request not allowed")
)

var errRequestBodyTooLarge = core.ErrRequestBodyTooLarge

const maxAPIRequestBodyBytes int64 = 4 << 20

func requestLoggingMiddleware(logger *slog.Logger) gin.HandlerFunc {
	if logger == nil {
		logger = slog.Default()
	}

	return func(c *gin.Context) {
		started := time.Now()
		c.Next()

		level := requestLogLevel(c.Request.Method, c.Writer.Status())
		if !logger.Enabled(c.Request.Context(), level) {
			return
		}
		logger.Log(
			c.Request.Context(), level,
			"httpapi: request",
			"method", c.Request.Method,
			"path", c.FullPath(),
			"status", c.Writer.Status(),
			"latency_ms", time.Since(started).Milliseconds(),
			"client_ip", c.ClientIP(),
			"client_id", requestClientID(c.GetHeader("X-Compozy-Client-ID")),
			"app_token_id", c.GetString(appTokenIDKey),
		)
	}
}

func requestLogLevel(method string, status int) slog.Level {
	switch {
	case status >= http.StatusInternalServerError:
		return slog.LevelError
	case status >= http.StatusBadRequest:
		return slog.LevelWarn
	case method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions:
		return slog.LevelDebug
	default:
		return slog.LevelInfo
	}
}

// Client IDs are opaque labels, never credentials or arbitrary log content.
func requestClientID(value string) string {
	if value == "" || len(value) > 80 {
		return "unidentified"
	}
	for _, char := range value {
		switch {
		case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z',
			char >= '0' && char <= '9', char == '-', char == '_':
		default:
			return "unidentified"
		}
	}
	return value
}

func corsMiddleware(boundHost string) gin.HandlerFunc {
	return corsMiddlewareWithForwardedTarget(boundHost, false)
}

func corsMiddlewareWithForwardedTarget(boundHost string, allowForwardedTarget bool) gin.HandlerFunc {
	loopback := requestorigin.IsLoopbackHost(requestorigin.CanonicalHost(boundHost))
	return func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		headers := c.Writer.Header()
		setBrowserAccessHeaders(headers)
		if origin != "" {
			var allowedOrigin string
			var ok bool
			if appOrigin := c.GetString(appTokenOriginKey); appOrigin != "" {
				allowedOrigin, ok = appOrigin, true
			} else if !allowForwardedTarget {
				if cachedOwn := c.GetString(resolvedOwnOriginKey); cachedOwn != "" {
					allowedOrigin, ok = cachedOwn, true
				}
			}
			if !ok {
				allowedOrigin, ok = requestorigin.ResolveAllowedOriginForTarget(
					origin,
					requestorigin.RequestSchemeForTarget(c.Request, allowForwardedTarget),
					c.Request.Host,
					boundHost,
					allowForwardedTarget,
				)
			}
			if !ok {
				abortForbiddenRequest(c, errOriginNotAllowed)
				return
			}
			headers.Set("Access-Control-Allow-Origin", allowedOrigin)
		}

		// Preflight and public routes can bypass the API route guard.
		if loopback && !requestorigin.RequestTargetAllowedForMode(c.Request, boundHost, allowForwardedTarget) {
			abortForbiddenRequest(c, errRequestHostNotAllowed)
			return
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func setBrowserAccessHeaders(headers http.Header) {
	headers.Set(
		"Access-Control-Allow-Headers",
		"Authorization, Content-Type, Last-Event-ID, Accept, Cache-Control, X-Compozy-Client-ID",
	)
	headers.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	headers.Set(
		"Access-Control-Expose-Headers",
		"Content-Type, Last-Event-ID, x-vercel-ai-ui-message-stream",
	)
	headers.Set("Vary", "Origin")
}

func resolveAllowedOrigin(origin string, requestScheme string, requestHost string, boundHost string) (string, bool) {
	return requestorigin.ResolveAllowedOriginForTarget(origin, requestScheme, requestHost, boundHost, false)
}

func browserRequestProtectionMiddleware(boundHost string) gin.HandlerFunc {
	return browserRequestProtectionMiddlewareWithForwardedTarget(boundHost, false)
}

func browserRequestProtectionMiddlewareWithForwardedTarget(
	boundHost string,
	allowForwardedTarget bool,
) gin.HandlerFunc {
	loopback := requestorigin.IsLoopbackHost(requestorigin.CanonicalHost(boundHost))
	protection := http.NewCrossOriginProtection()
	return func(c *gin.Context) {
		if (loopback || requestorigin.HasBrowserRequestMetadata(c.Request)) &&
			!requestorigin.RequestTargetAllowedForMode(c.Request, boundHost, allowForwardedTarget) {
			abortForbiddenRequest(c, errRequestHostNotAllowed)
			return
		}
		if c.GetString(appTokenOriginKey) != "" {
			c.Next()
			return
		}
		if err := protection.Check(c.Request); err != nil {
			abortForbiddenRequest(c, errCrossOriginNotAllowed)
			return
		}
		c.Next()
	}
}

func abortForbiddenRequest(c *gin.Context, err error) {
	if isOpenAICompatiblePath(c) {
		core.RespondOpenAIError(c, http.StatusForbidden, err, false)
	} else {
		c.AbortWithStatusJSON(http.StatusForbidden, contract.ErrorPayload{Error: err.Error()})
	}
	c.Abort()
}

func errorMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if len(c.Errors) == 0 || c.Writer.Written() {
			return
		}
		core.RespondError(c, http.StatusInternalServerError, c.Errors.Last(), true)
	}
}

func requestBodyLimitMiddleware(maxBytes int64) gin.HandlerFunc {
	return requestBodyLimitMiddlewareWithUploadLimits(maxBytes, nil)
}

// uploadRouteBodyLimits maps each POST upload route to its own body ceiling above the default.
func uploadRouteBodyLimits(session config.SessionConfig) map[string]int64 {
	return map[string]int64{
		sessionAttachmentUploadRoutePath: core.SessionAttachmentRequestBodyLimit(session.Attachments.MaxFileBytes),
		// The multipart handler enforces 50 MiB per file and 256 MiB across all files.
		"/api/workspaces/:workspace_id/browsers/:tab_id/uploads": (256 << 20) + core.SessionAttachmentMultipartOverheadBytes,
		contract.VoiceTranscriptionPath:                          core.VoiceTranscriptionRequestBodyLimit(session.Voice.MaxBytes),
	}
}

func requestBodyLimitMiddlewareWithUploadLimits(maxBytes int64, uploadLimits map[string]int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if maxBytes <= 0 || c.Request == nil || c.Request.Body == nil || c.Request.Body == http.NoBody {
			c.Next()
			return
		}
		if !strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.Next()
			return
		}
		limit := maxBytes
		if uploadLimit := uploadLimits[c.FullPath()]; c.Request.Method == http.MethodPost && uploadLimit > 0 {
			limit = uploadLimit
		}
		if c.Request.Method == http.MethodPost && c.FullPath() == "/api/session-moves/peer/:move_id/prepare" {
			// Maximum configured bundle and transcript, plus the bounded multipart envelope.
			limit = (2 << 30) + (64 << 20) + (4 << 20)
		}
		if c.Request.ContentLength > limit {
			core.RespondError(c, http.StatusRequestEntityTooLarge, errRequestBodyTooLarge, false)
			c.Abort()
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}

func loopbackAPIGuard(boundHost string) gin.HandlerFunc {
	allowed := requestorigin.IsLoopbackHost(requestorigin.CanonicalHost(boundHost))
	return func(c *gin.Context) {
		if allowed {
			c.Next()
			return
		}
		if isOpenAICompatiblePath(c) {
			core.RespondOpenAIError(c, http.StatusForbidden, errLoopbackAPIRequired, false)
		} else {
			core.RespondError(c, http.StatusForbidden, errLoopbackAPIRequired, false)
		}
		c.Abort()
	}
}

func isOpenAICompatiblePath(c *gin.Context) bool {
	if c == nil || c.Request == nil || c.Request.URL == nil {
		return false
	}
	return strings.HasPrefix(c.Request.URL.Path, "/api/openai/")
}
