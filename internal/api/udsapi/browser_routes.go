package udsapi

import (
	"github.com/compozy/compozy/internal/api/core"
	"github.com/gin-gonic/gin"
)

func WithBrowser(service core.BrowserService) Option { return func(s *Server) { s.browser = service } }
func registerBrowserRoutes(api gin.IRouter, handlers *Handlers) {

	api.GET("/browser/engine", handlers.BrowserOperation("status"))
	api.POST("/browser/engine/install", handlers.BrowserOperation("install"))
	api.POST("/workspaces/:workspace_id/browsers", handlers.BrowserOperation("open"))
	api.GET("/workspaces/:workspace_id/browsers", handlers.BrowserOperation("list"))
	api.GET("/workspaces/:workspace_id/browsers/:tab_id", handlers.BrowserOperation("get"))
	api.DELETE("/workspaces/:workspace_id/browsers/:tab_id", handlers.BrowserOperation("close"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/navigate", handlers.BrowserOperation("navigate"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/control", handlers.BrowserOperation("control"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/attach-ticket", handlers.BrowserOperation("attach-ticket"))
	api.GET("/workspaces/:workspace_id/browsers/:tab_id/stream", handlers.StreamBrowser)
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/snapshot", handlers.BrowserOperation("snapshot"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/screenshot", handlers.BrowserOperation("save_screenshot"))
	api.GET("/workspaces/:workspace_id/browser-artifacts/:id", handlers.BrowserOperation("artifact"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/act", handlers.BrowserOperation("act"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/wait", handlers.BrowserOperation("wait"))
	api.GET("/workspaces/:workspace_id/browsers/:tab_id/logs", handlers.BrowserOperation("logs"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/evaluate", handlers.BrowserOperation("evaluate"))
}
