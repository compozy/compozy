package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/ginutil"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/tools/builtin"
)

func WithDelegationPeer(peer http.Handler) Option {
	return func(s *Server) { s.delegationPeer = peer }
}

func WithRemoteHost(service core.RemoteHostService) Option {
	return func(server *Server) { server.remote = service }
}

func registerRemoteHostRoutes(api gin.IRouter, handlers *Handlers, signIn *core.SignInRoutes) {
	routes := api.Group("/remote", handlers.privilegedMutationGuard())
	core.RegisterRemoteHostRoutes(routes, handlers.BaseHandlers, signIn)
}

// operatorRouteGroups is the shared entry point for local and remote operator
// route registration. Remote groups never expose the unscoped root router.
type operatorRouteGroups struct {
	router gin.IRouter
	remote bool
}

type RemoteRoutes struct{ router *gin.Engine }

func NewRemoteRoutes(register func(*RemoteRoutes)) http.Handler {
	return buildRemoteRoutes(slog.Default(), false, register)
}

func (r *RemoteRoutes) Group(path string, scope remoteproto.Scope, middleware ...gin.HandlerFunc) *gin.RouterGroup {
	group := (operatorRouteGroups{router: r.router, remote: true}).group(path, scope)
	group.Use(middleware...)
	return group
}

// DelegationHandlers resolves capacity with the same catalogs and profile as the peer router.
func DelegationHandlers(opts ...Option) *core.BaseHandlers {
	server := &Server{}
	applyOptions(server, opts)
	server.applyDefaults()
	server.configureAddress()
	return newHandlers(server.handlerConfig(nil)).BaseHandlers
}

// NewRemoteOperatorHandler uses the same dependencies as the local HTTP API.
// The remote host authenticates the request and owns its lifetime before dispatch.
func NewRemoteOperatorHandler(browser bool, opts ...Option) http.Handler {
	server := &Server{}
	applyOptions(server, opts)
	server.applyDefaults()
	server.configureAddress()
	handlers := newHandlers(server.handlerConfig(nil))
	handlers.delegationPeer = server.delegationPeer
	handlers.Browser = server.browser
	handlers.BrowserLogins = server.browserLogins
	return newRemoteOperatorRouter(handlers, browser)
}

func newRemoteOperatorRouter(handlers *Handlers, browser bool) *gin.Engine {
	return buildRemoteRoutes(handlers.Logger, browser, func(routes *RemoteRoutes) {
		routes.router.Use(requestBodyLimitMiddlewareWithUploadLimits(
			maxAPIRequestBodyBytes,
			uploadRouteBodyLimits(handlers.Config.Session),
		), mobileOperationGate(), remoteCompression(handlers.Logger))
		// Each authenticated computer can read this without a scope. A phone never calls another agent.
		routes.router.GET(contract.RemoteAgentReachPath, handlers.AgentReach)
		api := routes.router.Group("/api", sameOriginFetchGuard, handlers.WorkspaceReferenceGuard)
		operator := operatorRouteGroups{router: api, remote: true}
		registerOperatorRoutes(operator, handlers)
		registerSignedOutOperatorRoutes(operator, handlers)
		if !browser {
			if handlers.delegationPeer != nil {
				peer := operator.group("/remote/delegations", remoteproto.ScopeSessions)
				for _, operation := range []string{"admit", "prepare", "payload", "start", "follow", "cancel", "export", "close"} {
					peer.POST("/"+operation, RequireScope(remoteproto.ScopeFilesW), gin.WrapH(handlers.delegationPeer))
				}
			}
			operator.group("", remoteproto.ScopeSessions).POST(core.MonitorSessionsPath, handlers.RemoteMonitorSessions)
			operator.group("", remoteproto.ScopeTerminal).
				POST(core.MonitorTerminalsPath, handlers.RemoteMonitorTerminals)
		}
		core.RegisterRemoteReplyRoutes(
			operator.group("/remote/replies", remoteproto.ScopeSessions),
			handlers.BaseHandlers,
		)
		admin := operator.group("", remoteproto.ScopeAdmin)
		core.RegisterRemoteHostAdminRoutes(admin.Group("/remote"), handlers.BaseHandlers)
		core.RegisterIngressRoutes(admin, handlers.BaseHandlers, handlers.privilegedMutationGuard())
		core.RegisterMigrationNoticeRoutes(admin, handlers.BaseHandlers, handlers.privilegedMutationGuard())
		registerAppTokenRoutes(admin, handlers)
		operator.group("", remoteproto.ScopeSessions).GET("/openapi.json", handlers.GetOpenAPIDocument)
		registerResourceEndpoints(operator.group("", remoteproto.ScopeSettings), handlers, true)
	})
}

func buildRemoteRoutes(logger *slog.Logger, browser bool, register func(*RemoteRoutes)) *gin.Engine {
	router := ginutil.NewEngine()
	router.RedirectTrailingSlash = false
	router.Use(
		filePreviewBoundary(), remoteRequestLoggingMiddleware(logger), ginutil.Recovery(logger),
		remoteOperatorBoundary(browser), core.ProfileLabels,
	)
	ginutil.QuietDebug(func() {
		register(&RemoteRoutes{router})
	})
	router.NoRoute(func(c *gin.Context) { core.RespondRemoteError(c, remotehost.ErrRouteNotRemote) })
	return router
}

func remoteOperatorBoundary(browser bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := remotehost.RejectClaimToken(c.Request); err != nil {
			core.RespondRemoteError(c, err)
			return
		}
		if err := remotehost.OperatorRouteRejection(c.Request.URL.Path, browser); err != nil {
			core.RespondRemoteError(c, err)
			return
		}
		// Agent caller headers are local credentials. A remote request can only
		// act as its authenticated device, including over an unbridged tunnel.
		c.Request.Header.Del(agentidentity.HeaderSessionID)
		c.Request.Header.Del(agentidentity.HeaderAgent)
		ctx := toolspkg.WithoutComputerForwarding(c.Request.Context())
		if principal, remote := remotehost.PrincipalFromContext(ctx); remote {
			// Interaction answers from a remote device record "device:<id>" as the resolver.
			ctx = session.WithActingDevice(ctx, string(principal.DeviceID))
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

func (r operatorRouteGroups) group(path string, scope remoteproto.Scope) *gin.RouterGroup {
	if !scope.Valid() {
		panic("invariant: remote route group requires a declared scope")
	}
	if r.remote {
		return r.router.Group(path, RequireScope(scope))
	}
	return r.router.Group(path)
}

func (r operatorRouteGroups) toolInvoke(privileged, handler gin.HandlerFunc) {
	const path = "/tools/:id/invoke"
	if r.remote {
		r.router.POST(path, RequireToolScope(builtin.RemoteToolScope), handler)
		return
	}
	r.router.POST(path, privileged, handler)
}

func RequireScope(scope remoteproto.Scope) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, _ := remotehost.PrincipalFromContext(c.Request.Context())
		if err := remotehost.CheckScope(p, requiredRemoteScope(c, scope)); err != nil {
			core.RespondRemoteError(c, err)
			return
		}
		c.Next()
	}
}

func RequireToolScope(resolve func(string) (remoteproto.Scope, bool)) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, _ := remotehost.PrincipalFromContext(c.Request.Context())
		if err := remotehost.CheckToolScope(p, c.Param("id"), resolve); err != nil {
			core.RespondRemoteError(c, err)
			return
		}
		c.Next()
	}
}
