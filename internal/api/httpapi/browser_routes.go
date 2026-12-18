package httpapi

import (
	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
)

func WithBrowser(service core.BrowserService) Option { return func(s *Server) { s.browser = service } }
func registerBrowserRoutes(api operatorRouteGroups, handlers *Handlers) {
	r := api.group("", remoteproto.ScopeBrowserR)
	w := api.group("", remoteproto.ScopeBrowserW)
	admin := api.group("", remoteproto.ScopeAdmin)
	r.GET("/browser/engine", handlers.BrowserOperation("status"))
	admin.POST("/browser/engine/install", handlers.BrowserOperation("install"))
	w.POST("/workspaces/:workspace_id/browsers", handlers.BrowserOperation("open"))
	r.GET("/workspaces/:workspace_id/browsers", handlers.BrowserOperation("list"))
	r.GET("/workspaces/:workspace_id/browsers/:tab_id", handlers.BrowserOperation("get"))
	w.DELETE("/workspaces/:workspace_id/browsers/:tab_id", handlers.BrowserOperation("close"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/navigate", handlers.BrowserOperation("navigate"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/control", handlers.BrowserOperation("control"))
	r.POST("/workspaces/:workspace_id/browsers/:tab_id/attach-ticket", handlers.BrowserOperation("attach-ticket"))
	r.GET("/workspaces/:workspace_id/browsers/:tab_id/stream", handlers.StreamBrowser)
	r.POST("/workspaces/:workspace_id/browsers/:tab_id/snapshot", handlers.BrowserOperation("snapshot"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/screenshot", handlers.BrowserOperation("save_screenshot"))
	r.GET("/workspaces/:workspace_id/browser-artifacts/:id", handlers.BrowserOperation("artifact"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/act", handlers.BrowserOperation("act"))
	r.POST("/workspaces/:workspace_id/browsers/:tab_id/wait", handlers.BrowserOperation("wait"))
	r.GET("/workspaces/:workspace_id/browsers/:tab_id/logs", handlers.BrowserOperation("logs"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/evaluate", handlers.BrowserOperation("evaluate"))
}

func browserUploadLimits(session compozyconfig.SessionConfig) map[string]int64 {
	limits := uploadRouteBodyLimits(session)
	limits["/api/workspaces/:workspace_id/browsers/:tab_id/uploads"] = (256 << 20) + (1 << 20)
	return limits
}
