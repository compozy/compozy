package udsapi

import (
	"github.com/compozy/compozy/internal/api/core"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/nativeapps"
)

type udsExtendedServices struct {
	resources        core.ResourceService
	extensions       ExtensionService
	hostedMCP        *mcppkg.HostedService
	mcpHostAPI       mcppkg.HostAPIInvoker
	windowManager    core.WindowManagerProvider
	nativeApps       *nativeapps.Service
	browser          core.BrowserService
	browserLogins    core.BrowserLoginService
	terminal         core.TerminalProvider
	appTokens        core.AppTokenManager
	openAPI          *core.OpenAPIDocument
	ingress          core.IngressService
	migrationNotices core.MigrationNoticeStore
}

// WithWindowManagerProvider injects the per-profile window managers.
func WithWindowManagerProvider(provider core.WindowManagerProvider) Option {
	return func(server *Server) {
		server.windowManager = provider
	}
}

func WithTerminalProvider(provider core.TerminalProvider) Option {
	return func(server *Server) {
		server.terminal = provider
	}
}

func WithNativeApps(service *nativeapps.Service) Option {
	return func(s *Server) { s.nativeApps = service }
}
