package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/requestorigin"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

// #nosec G101 -- this is a Gin request-context key, not credential material.
const appTokenOriginKey = "compozy.app_token_origin"

// #nosec G101 -- this is a Gin request-context key, not credential material.
const resolvedOwnOriginKey = "compozy.resolved_own_origin"

// #nosec G101 -- this is a Gin request-context key, not credential material.
const appTokenIDKey = "compozy.app_token_id"

// localAppSource names each caller that sends no Origin header in the log.
const localAppSource = "no-origin"

// AppAccessPolicy resolves a physical route to its canonical operation decisions.
type AppAccessPolicy func(method, route string) bool

type AppTokenAuthenticator interface {
	AuthenticateAppToken(context.Context, string) (apptoken.Token, error)
	TouchAppTokenLastSeen(context.Context, string, uint64) error
	AppTokenOriginAllowed(string) bool
	AcquireMutation(context.Context, string, uint64) (context.Context, error)
	RevalidateForCommit(context.Context, string, uint64) error
	Connections() remotehost.ConnectionRegistry
}

func WithAppTokenAuth(auth AppTokenAuthenticator, policy AppAccessPolicy) Option {
	return func(server *Server) { server.appTokenAuth = auth; server.appAccess = policy }
}

func WithAppTokenAuthLimiter(limiter *remotehost.AuthFailureLimiter) Option {
	return func(server *Server) { server.appTokenLimiter = limiter }
}

func (s *Server) appTokenAuthMiddleware() gin.HandlerFunc {
	limiter := s.appTokenLimiter
	if limiter == nil {
		limiter = remotehost.NewParallelAuthFailureLimiter(
			apptoken.AuthFailureLimit,
			apptoken.AuthParallelLimit,
			apptoken.AuthFailureWindow,
			s.now,
		)
	}
	return func(c *gin.Context) { s.admitAppTokenRequest(c, limiter) }
}

func (s *Server) admitAppTokenRequest(c *gin.Context, limiter *remotehost.AuthFailureLimiter) {
	origin := strings.TrimSpace(c.GetHeader("Origin"))
	foreign := false
	if origin != "" {
		allowedOrigin, ownOrigin := resolveAllowedOrigin(
			origin,
			requestorigin.RequestSchemeForTarget(c.Request),
			c.Request.Host,
			s.host,
		)
		if ownOrigin {
			c.Set(resolvedOwnOriginKey, allowedOrigin)
		} else {
			foreign = true
		}
	}
	secret := appTokenBearer(c.Request)
	if !foreign && !apptoken.HasPrefix(secret) {
		c.Next()
		return
	}
	normalized, normalizeErr := apptoken.NormalizeOrigin(origin)
	if foreign && !s.admitAppTokenOrigin(c, origin, normalized, normalizeErr, secret) {
		return
	}
	source := normalized
	if origin == "" {
		source = localAppSource
	} else if normalizeErr != nil {
		source = "invalid-origin"
	}
	token, ok := s.authenticateAppToken(c, limiter, source, secret, foreign)
	if !ok {
		return
	}
	s.serveAppTokenRequest(c, token, foreign, origin)
}

func (s *Server) admitAppTokenOrigin(
	c *gin.Context,
	origin, normalized string,
	normalizeErr error,
	secret string,
) bool {
	if normalizeErr != nil {
		s.warnAppTokenAccess(c, "app_token.origin_denied", "invalid-origin", "")
		core.RespondAppTokenError(c, apptoken.ErrOriginNotAllowed, true)
		return false
	}
	allowed := s.appTokenAuth != nil && s.appTokenAuth.AppTokenOriginAllowed(normalized)
	if allowed {
		setBrowserAccessHeaders(c.Writer.Header())
		c.Header("Access-Control-Allow-Origin", origin)
	}
	if !allowed && (c.Request.Method == http.MethodOptions || secret == "") {
		s.warnAppTokenAccess(c, "app_token.origin_denied", normalized, "")
		core.RespondAppTokenError(c, apptoken.ErrOriginNotAllowed, true)
		return false
	}
	if c.Request.Method == http.MethodOptions {
		c.Set(appTokenOriginKey, origin)
		c.Header("Access-Control-Max-Age", "600")
		c.Next()
		return false
	}
	return true
}

func (s *Server) authenticateAppToken(
	c *gin.Context, limiter *remotehost.AuthFailureLimiter, source, secret string, foreign bool,
) (apptoken.Token, bool) {
	limited := source
	if source == localAppSource {
		limited = localAppLimitKey(secret)
	}
	if !limiter.Allow(limited, false) {
		s.warnAppTokenAccess(c, "app_token.rate_limited", source, "")
		c.Header("Retry-After", "60")
		core.RespondAppTokenError(c, apptoken.ErrRateLimited, true)
		return apptoken.Token{}, false
	}
	failed := false
	defer func() {
		if failed {
			limiter.Failure(limited, false)
		} else {
			limiter.Complete(limited)
		}
	}()
	if secret == "" {
		failed = true
		s.warnAppTokenAuthFailure(c, source, apptoken.ErrRequired)
		core.RespondAppTokenError(c, apptoken.ErrRequired, true)
		return apptoken.Token{}, false
	}
	if s.appTokenAuth == nil {
		failed = true
		s.warnAppTokenAuthFailure(c, source, apptoken.ErrUnauthenticated)
		core.RespondAppTokenError(c, apptoken.ErrUnauthenticated, true)
		return apptoken.Token{}, false
	}
	token, err := s.appTokenAuth.AuthenticateAppToken(c.Request.Context(), secret)
	if err != nil {
		failed = errors.Is(err, apptoken.ErrUnauthenticated) || errors.Is(err, apptoken.ErrRevoked)
		if failed {
			s.warnAppTokenAuthFailure(c, source, err)
		}
		core.RespondAppTokenError(c, err, true)
		return apptoken.Token{}, false
	}
	if foreign && !slices.Contains(token.Origins, source) {
		failed = true
		s.warnAppTokenAccess(c, "app_token.origin_denied", source, token.ID)
		core.RespondAppTokenError(c, apptoken.ErrOriginNotAllowed, true)
		return apptoken.Token{}, false
	}
	if isOperatorSessionMove(c) {
		c.AbortWithStatusJSON(
			http.StatusForbidden,
			contract.ErrorPayload{Code: "move_operator_only", Error: "Only the operator can move a session."},
		)
		return apptoken.Token{}, false
	}
	// Even without Origin, apps cannot select daemon image destinations or submit operator performance data.
	if c.FullPath() == "/api"+componentImageRoute || c.FullPath() == "/api"+clientPerformanceRoute ||
		(foreign && (s.appAccess == nil || !s.appAccess(c.Request.Method, c.FullPath()))) {
		s.warnAppTokenAccess(c, "app_token.route_forbidden", source, token.ID)
		core.RespondAppTokenError(c, apptoken.ErrRouteForbidden, true)
		return apptoken.Token{}, false
	}
	return token, true
}

// isOperatorSessionMove names the session moves that only the operator can start or decide.
func isOperatorSessionMove(c *gin.Context) bool {
	if c.Request.Method != http.MethodPost {
		return false
	}
	switch c.FullPath() {
	case "/api/session-moves",
		"/api/session-moves/preflight",
		"/api/session-moves/:move_id/cancel",
		"/api/session-moves/:move_id/confirm",
		"/api/session-moves/requests/:request_id/dismiss":
		return true
	default:
		return false
	}
}

func (s *Server) serveAppTokenRequest(c *gin.Context, token apptoken.Token, foreign bool, origin string) {
	ctx := core.ContextWithAppToken(c.Request.Context(), token)
	if isAppTokenMutationRequest(c.Request) {
		mutationCtx, err := s.appTokenAuth.AcquireMutation(ctx, token.ID, token.RevokeEpoch)
		if err != nil {
			core.RespondAppTokenError(c, err, true)
			return
		}
		defer remotehost.ReleaseMutation(mutationCtx)
		ctx = store.ContextWithMutationCommitFence(mutationCtx, func(commitCtx context.Context) error {
			return s.appTokenAuth.RevalidateForCommit(commitCtx, token.ID, token.RevokeEpoch)
		})
	}
	if isAppTokenStreamRequest(c.Request) {
		registry := s.appTokenAuth.Connections()
		if registry == nil {
			core.RespondAppTokenError(c, apptoken.ErrUnauthenticated, true)
			return
		}
		streamCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		done := make(chan struct{})
		handle := registry.RegisterWaitable(token.ID, cancel, done)
		defer func() { close(done); registry.Deregister(token.ID, handle) }()
		ctx = streamCtx
	}
	if err := s.appTokenAuth.RevalidateForCommit(ctx, token.ID, token.RevokeEpoch); err != nil {
		core.RespondAppTokenError(c, err, true)
		return
	}
	if err := s.appTokenAuth.TouchAppTokenLastSeen(ctx, token.ID, token.RevokeEpoch); err != nil {
		core.RespondAppTokenError(c, err, true)
		return
	}
	if foreign {
		c.Set(appTokenOriginKey, origin)
	}
	c.Set(appTokenIDKey, token.ID)
	c.Request = c.Request.WithContext(ctx)
	c.Next()
}

// localAppLimitKey separates the processes that send no Origin header, so a revoked token blocks only its
// own retries. The 1,024 keys stay below the number of sources that the limiter tracks. The key derives from
// the secret, so do not log it.
func localAppLimitKey(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return fmt.Sprintf("%s:%03x", localAppSource, binary.BigEndian.Uint16(sum[:2])>>6)
}

func appTokenBearer(request *http.Request) string {
	auth := strings.TrimSpace(request.Header.Get("Authorization"))
	if auth == "" {
		return ""
	}
	parts := strings.Fields(auth)
	if len(parts) >= 2 && strings.EqualFold(parts[0], "Bearer") {
		if len(parts) == 2 {
			return parts[1]
		}
		return strings.Join(parts[1:], " ")
	}
	return ""
}

func (s *Server) warnAppTokenAccess(c *gin.Context, event, origin, tokenID string) {
	logger := s.logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.WarnContext(c.Request.Context(), event,
		"origin", origin, "remote", c.Request.RemoteAddr,
		"app_token_id", tokenID, "route", c.FullPath())
}

func (s *Server) warnAppTokenAuthFailure(c *gin.Context, origin string, err error) {
	logger := s.logger
	if logger == nil {
		logger = slog.Default()
	}
	_, reason := core.AppTokenErrorStatus(err, true)
	logger.WarnContext(c.Request.Context(), "app_token.auth_failed",
		"origin", origin, "remote", c.Request.RemoteAddr, "reason", reason)
}
