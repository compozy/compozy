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
	registerBrowserCatalogRoutes(api, handlers)

	api.POST("/workspaces/:workspace_id/browsers/:tab_id/navigate", handlers.BrowserOperation("navigate"))
	api.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/certificate-trust",
		handlers.BrowserOperation("certificate-trust"),
	)
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/control", handlers.BrowserOperation("control"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/attach-ticket", handlers.BrowserOperation("attach-ticket"))
	api.GET("/workspaces/:workspace_id/browsers/:tab_id/stream", handlers.StreamBrowser)
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/snapshot", handlers.BrowserOperation("snapshot"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/screenshot", handlers.BrowserOperation("save_screenshot"))
	api.GET("/workspaces/:workspace_id/browser-artifacts/:id", handlers.BrowserOperation("artifact"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/act", handlers.BrowserOperation("act"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/find", handlers.BrowserOperation("find"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/wait", handlers.BrowserOperation("wait"))
	api.GET("/workspaces/:workspace_id/browsers/:tab_id/logs", handlers.BrowserOperation("logs"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/evaluate", handlers.BrowserOperation("evaluate"))
	api.POST("/browser/desktop-relay/ticket", handlers.BrowserOperation("relay-ticket"))
	api.GET("/browser/desktop-relay", handlers.DesktopRelay)
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/runtime", handlers.BrowserOperation("runtime"))
	api.GET("/workspaces/:workspace_id/browser-profiles", handlers.BrowserOperation("profiles"))
	api.POST("/workspaces/:workspace_id/browser-profiles", handlers.BrowserOperation("profile-create"))
	api.GET("/workspaces/:workspace_id/browser-profiles/:id/clear-preview", handlers.BrowserOperation("profile-clear"))
	api.POST("/workspaces/:workspace_id/browser-profiles/:id/clear", handlers.BrowserOperation("profile-clear"))
	api.DELETE("/workspaces/:workspace_id/browser-profiles/:id", handlers.BrowserOperation("profile-delete"))
	api.GET("/browser/import-sources", handlers.BrowserOperation("import-sources"))
	api.POST("/workspaces/:workspace_id/browser-profiles/:id/import", handlers.BrowserOperation("profile-import"))
	api.POST(
		"/workspaces/:workspace_id/browser-profiles/:id/cookies/import-batch",
		handlers.BrowserOperation("cookie-batch"),
	)
	registerBrowserAnnotationRoutes(api, handlers)
	api.GET("/workspaces/:workspace_id/browser-servers", handlers.BrowserOperation("servers"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/uploads", handlers.BrowserMedia("uploads"))
	api.GET("/workspaces/:workspace_id/browsers/:tab_id/downloads/:download_id", handlers.BrowserMedia("download"))
	api.GET("/workspaces/:workspace_id/browsers/:tab_id/pdf", handlers.BrowserMedia("pdf"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/login-requests", handlers.BrowserOperation("request-login"))
	api.GET("/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id", handlers.BrowserOperation("login-get"))
	api.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id/resolve",
		handlers.BrowserOperation("login-resolve"),
	)
	api.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id/ack",
		handlers.BrowserOperation("login-ack"),
	)
	api.GET("/workspaces/:workspace_id/browser-vault-policies", handlers.BrowserOperation("vault-policies"))
	api.PUT("/workspaces/:workspace_id/browser-vault-policies", handlers.BrowserOperation("vault-put"))
	api.DELETE("/workspaces/:workspace_id/browser-vault-policies", handlers.BrowserOperation("vault-delete"))
	api.GET("/workspaces/:workspace_id/browser-journal", handlers.BrowserOperation("journal-list"))
	api.GET("/workspaces/:workspace_id/browser-journal/export", handlers.BrowserOperation("journal-export"))
	api.GET("/workspaces/:workspace_id/browser-journal/facets", handlers.BrowserOperation("journal-facets"))
	api.GET("/workspaces/:workspace_id/browser-journal/recent-visits", handlers.BrowserOperation("recent-visits"))
	api.GET("/workspaces/:workspace_id/browsers/:tab_id/downloads", handlers.BrowserOperation("downloads"))
	api.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/downloads/:download_id/dismiss",
		handlers.BrowserOperation("download-dismiss"),
	)

	registerProfileBrowserRoutes(api, handlers)
}

func registerBrowserAnnotationRoutes(api gin.IRouter, handlers *Handlers) {
	api.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/annotations/start",
		handlers.BrowserOperation("annotation-start"),
	)
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/pick", handlers.BrowserOperation("pick"))
	api.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/annotations/:sid/style-preview",
		handlers.BrowserOperation("style-preview"),
	)
	api.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/annotations/:sid/commit",
		handlers.BrowserOperation("annotation-commit"),
	)
	api.DELETE(
		"/workspaces/:workspace_id/browsers/:tab_id/annotations/:sid",
		handlers.BrowserOperation("annotation-cancel"),
	)
}

func registerProfileBrowserRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/browsers", handlers.BrowserOperation("all-list"))
	api.GET("/browser-profiles", handlers.BrowserOperation("profiles"))
	api.POST("/browser-profiles", handlers.BrowserOperation("profile-create"))
	api.GET("/browser-profiles/:id/clear-preview", handlers.BrowserOperation("profile-clear"))
	api.POST("/browser-profiles/:id/clear", handlers.BrowserOperation("profile-clear"))
	api.DELETE("/browser-profiles/:id", handlers.BrowserOperation("profile-delete"))
	api.POST("/browser-profiles/:id/cookies/import", handlers.BrowserOperation("profile-import"))
	api.POST("/browser-profiles/:id/cookies/import-batch", handlers.BrowserOperation("cookie-batch"))
	api.GET("/browser-servers", handlers.BrowserOperation("all-servers"))
	api.GET("/browser-vault-policies", handlers.BrowserOperation("vault-policies"))
	api.PUT("/browser-vault-policies", handlers.BrowserOperation("vault-put"))
	api.DELETE("/browser-vault-policies", handlers.BrowserOperation("vault-delete"))
	api.GET("/browser-journal", handlers.BrowserOperation("all-journal-list"))
	api.GET("/browser-journal/facets", handlers.BrowserOperation("all-journal-facets"))
	api.GET("/browser-journal/recent-visits", handlers.BrowserOperation("recent-visits"))
}

func registerBrowserCatalogRoutes(api gin.IRouter, handlers *Handlers) {
	api.PATCH("/workspaces/:workspace_id/browsers/:tab_id", handlers.BrowserOperation("update"))
	api.POST("/workspaces/:workspace_id/browser-close", handlers.BrowserOperation("bulk-close"))
	api.POST("/workspaces/:workspace_id/browsers/:tab_id/reopen", handlers.BrowserOperation("reopen"))
	api.POST("/workspaces/:workspace_id/browser-reopen", handlers.BrowserOperation("reopen-latest"))
	api.GET("/workspaces/:workspace_id/browser-login-requests", handlers.BrowserOperation("login-list"))
	api.GET("/browsers/catalog-stream", handlers.BrowserOperation("catalog-stream"))
}
