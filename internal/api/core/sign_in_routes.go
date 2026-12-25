package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/account"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type SignInRequirement uint8

const (
	SignInAnonymous SignInRequirement = iota + 1
	SignInLocal
	SignInAccount
	SignInAgentContinuation
)

type signInRouteKey struct {
	method string
	path   string
}

type signInRoutePolicy struct {
	requirement SignInRequirement
	stream      bool
	maybeFollow bool
}

// SignInRoutes records the policy at registration using Gin's actual route
// matrix, including every concrete method registered by Any.
type SignInRoutes struct {
	engine *gin.Engine
	routes map[signInRouteKey]signInRoutePolicy
	base   *BaseHandlers
}

func NewSignInRoutes(router gin.IRouter, base *BaseHandlers) *SignInRoutes {
	engine, ok := router.(*gin.Engine)
	if !ok {
		panic("invariant: sign-in routes require their listener's root engine")
	}
	table := &SignInRoutes{engine: engine, routes: make(map[signInRouteKey]signInRoutePolicy), base: base}
	router.Use(table.serve)
	return table
}

func (t *SignInRoutes) RequireSignedIn(requirement SignInRequirement, register func()) {
	if t == nil {
		// Encrypted tunnels are authenticated by remotehost before routing.
		register()
		return
	}
	if requirement < SignInAnonymous || requirement > SignInAgentContinuation {
		panic("invariant: invalid route sign-in requirement")
	}
	before := t.engine.Routes()
	// Gin's route ordering is by method/tree, not by registration order.
	known := make(map[signInRouteKey]struct{}, len(before))
	for _, route := range before {
		known[signInRouteKey{method: route.Method, path: route.Path}] = struct{}{}
	}
	register()
	for _, route := range t.engine.Routes() {
		key := signInRouteKey{method: route.Method, path: route.Path}
		if _, exists := known[key]; !exists && t.routes[key].requirement == 0 {
			t.routes[key] = signInRoutePolicy{
				requirement: requirement,
				stream:      isOperatorStreamRoute(route.Method, route.Path),
				maybeFollow: route.Method == http.MethodGet && strings.HasSuffix(route.Path, "/extensions/:name/logs"),
			}
		}
	}
}

func RegisterAgentKernelRoutes(api gin.IRouter, handlers *BaseHandlers, signIn *SignInRoutes) {
	agent := api.Group("/agent")
	signIn.RequireSignedIn(SignInLocal, func() {
		agent.POST("/spawn", handlers.AgentSpawn)
	})
	signIn.RequireSignedIn(SignInAgentContinuation, func() {
		agent.GET("/me", handlers.AgentMe)
		agent.GET("/context", handlers.AgentContext)
		agent.GET("/soul", handlers.AgentSoul)
		agent.POST("/soul/validate", handlers.ValidateAgentSoul)
		agent.POST("/notify", handlers.AgentNotify)
	})
}

func RegisterRemoteHostRoutes(routes gin.IRouter, handlers *BaseHandlers, signIn *SignInRoutes) {
	signIn.RequireSignedIn(SignInAnonymous, func() {
		routes.GET("", handlers.RemoteStatus)
		routes.POST("/link", handlers.LinkRemote)
	})
	signIn.RequireSignedIn(SignInAccount, func() {
		routes.DELETE("/link", handlers.UnlinkRemote)
		registerRemoteHostSettingsRoutes(routes, handlers)
	})
}

// RegisterRemoteHostAdminRoutes exposes the settings a remote admin can manage.
func RegisterRemoteHostAdminRoutes(routes gin.IRouter, handlers *BaseHandlers) {
	routes.GET("", handlers.RemoteStatus)
	registerRemoteHostSettingsRoutes(routes, handlers)
}

func registerRemoteHostSettingsRoutes(routes gin.IRouter, handlers *BaseHandlers) {
	routes.PATCH("", handlers.PatchRemoteStatus)
	routes.GET("/devices", handlers.ListRemoteDevices)
	routes.PATCH("/devices/:id", handlers.PatchRemoteDevice)
	routes.DELETE("/devices/:id", handlers.RevokeRemoteDevice)
	routes.POST("/push/test", handlers.SendRemoteTestPush)
}

func (t *SignInRoutes) Validate() {
	for _, route := range t.engine.Routes() {
		key := signInRouteKey{method: route.Method, path: route.Path}
		if t.routes[key].requirement == 0 {
			panic("invariant: route has no sign-in requirement: " + route.Method + " " + route.Path)
		}
	}
}

func (t *SignInRoutes) serve(c *gin.Context) {
	if t.base == nil || t.base.Account == nil {
		return
	}
	policy := t.routes[signInRouteKey{method: c.Request.Method, path: c.FullPath()}]
	if policy.requirement == 0 || policy.requirement == SignInAnonymous {
		return
	}
	if policy.requirement == SignInAgentContinuation && t.base.runningAgentCaller(c) {
		return
	}
	service := t.base.Account
	err := service.AdmitNewWork()
	if err == nil && policy.requirement == SignInAccount {
		current := service.Status()
		switch {
		case current.State != account.SignedIn && current.Gate != account.GateOff:
			err = account.ErrSignInRequired
		case current.Source == account.SourceToken:
			err = account.ErrTokenLocalOnly
		}
	}
	if err != nil {
		RespondRemoteError(c, err)
		return
	}
	// Bind operator lifetime cancellation only on streaming, WebSocket, prompt, or
	// proxied routes so ordinary short-lived JSON GET requests avoid cancel/AfterFunc churn.
	if shouldBindOperatorStream(policy, c) {
		t.bindOperatorStream(service.OperatorLifetime(), c)
	}
}

func isOperatorStreamRoute(method, path string) bool {
	if path == ComputerBridgeRoute || strings.HasSuffix(path, "/prompt") {
		return true
	}
	if method != http.MethodGet {
		return false
	}
	if strings.HasSuffix(path, "/stream") ||
		strings.HasSuffix(path, "/catalog-stream") ||
		strings.HasSuffix(path, "/log-tail") {
		return true
	}
	return strings.Contains(path, "/loop-runs/") && strings.HasSuffix(path, "/events")
}

func shouldBindOperatorStream(policy signInRoutePolicy, c *gin.Context) bool {
	if policy.stream {
		return true
	}
	if policy.maybeFollow && isFollowStreamQuery(c) {
		return true
	}
	if c.Request.Header.Get("Upgrade") != "" && websocket.IsWebSocketUpgrade(c.Request) {
		return true
	}
	if c.Request.Method == http.MethodGet {
		if accept := c.GetHeader("Accept"); accept != "" && strings.Contains(accept, contentTypeEventStream) {
			return true
		}
	}
	return false
}

func isFollowStreamQuery(c *gin.Context) bool {
	if c.Request == nil || c.Request.URL == nil || c.Request.URL.RawQuery == "" {
		return false
	}
	follow, err := ParseOptionalBool(c.Query("follow"))
	return err == nil && follow
}

func (h *BaseHandlers) runningAgentCaller(c *gin.Context) bool {
	credentials := agentCallerCredentialsFromRequest(c)
	if !hasAgentCallerIdentityCredentials(credentials) {
		return false
	}
	_, err := h.resolveAgentCaller(c.Request.Context(), credentials, c.FullPath())
	return err == nil
}

const signInCloseCode = 4401

func (t *SignInRoutes) bindOperatorStream(lifetime context.Context, c *gin.Context) {
	if lifetime == nil {
		return
	}
	ctx, cancel := context.WithCancelCause(c.Request.Context())
	defer cancel(nil)
	stop := context.AfterFunc(lifetime, func() { cancel(context.Cause(lifetime)) })
	defer stop()
	c.Request = c.Request.WithContext(ctx)
	c.Next()
	if errors.Is(context.Cause(lifetime), account.ErrSignInRequired) &&
		strings.HasPrefix(c.Writer.Header().Get("Content-Type"), contentTypeEventStream) {
		t.base.writeSSEBestEffort(c.Writer, SSEMessage{Name: account.ErrSignInRequired.Code, Data: struct {
			Code int `json:"code"`
		}{Code: signInCloseCode}})
	}
}

func closeForSignIn(ctx context.Context, conn *websocket.Conn) error {
	if errors.Is(context.Cause(ctx), account.ErrSignInRequired) {
		return conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(signInCloseCode, account.ErrSignInRequired.Code),
			time.Now().Add(time.Second))
	}
	return nil
}
