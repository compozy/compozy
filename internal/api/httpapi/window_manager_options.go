package httpapi

import (
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/ingress"
	"github.com/compozy/compozy/internal/nativeapps"
	"github.com/compozy/compozy/internal/remotehost"
)

type httpExtendedServices struct {
	resources        core.ResourceService
	extensions       ExtensionService
	windowManager    core.WindowManagerProvider
	nativeApps       *nativeapps.Service
	browser          core.BrowserService
	browserLogins    core.BrowserLoginService
	terminal         core.TerminalProvider
	appTokens        core.AppTokenManager
	openAPI          *core.OpenAPIDocument
	ingress          core.IngressService
	migrationNotices core.MigrationNoticeStore
	appTokenAuth     AppTokenAuthenticator
	appTokenLimiter  *remotehost.AuthFailureLimiter
	appAccess        AppAccessPolicy
	ingressLimiter   *ingress.DeliveryLimiter
}

// WithWindowManagerProvider injects the per-profile window managers.
func WithWindowManagerProvider(provider core.WindowManagerProvider) Option {
	return func(server *Server) {
		server.windowManager = provider
	}
}

// WithTerminalProvider injects the per-profile terminal managers.
func WithTerminalProvider(provider core.TerminalProvider) Option {
	return func(server *Server) {
		server.terminal = provider
	}
}

func WithNativeApps(service *nativeapps.Service) Option {
	return func(s *Server) { s.nativeApps = service }
}
