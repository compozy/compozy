package httpapi

import (
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/gin-gonic/gin"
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
	w.PATCH("/workspaces/:workspace_id/browsers/:tab_id", handlers.BrowserOperation("update"))
	w.POST("/workspaces/:workspace_id/browser-close", handlers.BrowserOperation("bulk-close"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/reopen", handlers.BrowserOperation("reopen"))
	w.POST("/workspaces/:workspace_id/browser-reopen", handlers.BrowserOperation("reopen-latest"))
	r.GET("/workspaces/:workspace_id/browser-login-requests", handlers.BrowserOperation("login-list"))
	r.GET("/browsers/catalog-stream", handlers.BrowserOperation("catalog-stream"))

	w.POST("/workspaces/:workspace_id/browsers/:tab_id/navigate", handlers.BrowserOperation("navigate"))
	w.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/certificate-trust",
		handlers.BrowserOperation("certificate-trust"),
	)
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/control", handlers.BrowserOperation("control"))
	r.POST("/workspaces/:workspace_id/browsers/:tab_id/attach-ticket", handlers.BrowserOperation("attach-ticket"))
	r.GET("/workspaces/:workspace_id/browsers/:tab_id/stream", handlers.StreamBrowser)
	r.POST("/workspaces/:workspace_id/browsers/:tab_id/snapshot", handlers.BrowserOperation("snapshot"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/screenshot", handlers.BrowserOperation("save_screenshot"))
	r.GET("/workspaces/:workspace_id/browser-artifacts/:id", handlers.BrowserOperation("artifact"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/act", handlers.BrowserOperation("act"))
	r.POST("/workspaces/:workspace_id/browsers/:tab_id/find", handlers.BrowserOperation("find"))
	r.POST("/workspaces/:workspace_id/browsers/:tab_id/wait", handlers.BrowserOperation("wait"))
	r.GET("/workspaces/:workspace_id/browsers/:tab_id/logs", handlers.BrowserOperation("logs"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/evaluate", handlers.BrowserOperation("evaluate"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/runtime", handlers.BrowserOperation("runtime"))
	r.GET("/workspaces/:workspace_id/browser-profiles", handlers.BrowserOperation("profiles"))
	admin.POST("/workspaces/:workspace_id/browser-profiles", handlers.BrowserOperation("profile-create"))
	admin.GET(
		"/workspaces/:workspace_id/browser-profiles/:id/clear-preview",
		handlers.BrowserOperation("profile-clear"),
	)
	admin.POST("/workspaces/:workspace_id/browser-profiles/:id/clear", handlers.BrowserOperation("profile-clear"))
	admin.DELETE("/workspaces/:workspace_id/browser-profiles/:id", handlers.BrowserOperation("profile-delete"))
	admin.GET("/browser/import-sources", handlers.BrowserOperation("import-sources"))
	admin.POST("/workspaces/:workspace_id/browser-profiles/:id/import", handlers.BrowserOperation("profile-import"))
	admin.POST(
		"/workspaces/:workspace_id/browser-profiles/:id/cookies/import-batch",
		handlers.BrowserOperation("cookie-batch"),
	)
	registerBrowserAnnotationRoutes(w, handlers)
	r.GET("/workspaces/:workspace_id/browser-servers", handlers.BrowserOperation("servers"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/uploads", handlers.BrowserMedia("uploads"))
	r.GET("/workspaces/:workspace_id/browsers/:tab_id/downloads/:download_id", handlers.BrowserMedia("download"))
	r.GET("/workspaces/:workspace_id/browsers/:tab_id/pdf", handlers.BrowserMedia("pdf"))
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/login-requests", handlers.BrowserOperation("request-login"))
	w.GET("/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id", handlers.BrowserOperation("login-get"))
	w.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id/resolve",
		handlers.BrowserOperation("login-resolve"),
	)
	w.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id/ack",
		handlers.BrowserOperation("login-ack"),
	)
	admin.GET("/workspaces/:workspace_id/browser-vault-policies", handlers.BrowserOperation("vault-policies"))
	admin.PUT("/workspaces/:workspace_id/browser-vault-policies", handlers.BrowserOperation("vault-put"))
	admin.DELETE("/workspaces/:workspace_id/browser-vault-policies", handlers.BrowserOperation("vault-delete"))
	r.GET("/workspaces/:workspace_id/browser-journal", handlers.BrowserOperation("journal-list"))
	r.GET("/workspaces/:workspace_id/browser-journal/export", handlers.BrowserOperation("journal-export"))
	r.GET("/workspaces/:workspace_id/browser-journal/facets", handlers.BrowserOperation("journal-facets"))
	r.GET("/workspaces/:workspace_id/browser-journal/recent-visits", handlers.BrowserOperation("recent-visits"))
	r.GET("/workspaces/:workspace_id/browsers/:tab_id/downloads", handlers.BrowserOperation("downloads"))
	w.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/downloads/:download_id/dismiss",
		handlers.BrowserOperation("download-dismiss"),
	)

	registerProfileBrowserRoutes(r, admin, handlers)
}

func registerProfileBrowserRoutes(r, admin gin.IRouter, handlers *Handlers) {
	r.GET("/browsers", handlers.BrowserOperation("all-list"))
	r.GET("/browser-profiles", handlers.BrowserOperation("profiles"))
	admin.POST("/browser-profiles", handlers.BrowserOperation("profile-create"))
	admin.GET("/browser-profiles/:id/clear-preview", handlers.BrowserOperation("profile-clear"))
	admin.POST("/browser-profiles/:id/clear", handlers.BrowserOperation("profile-clear"))
	admin.DELETE("/browser-profiles/:id", handlers.BrowserOperation("profile-delete"))
	admin.POST("/browser-profiles/:id/cookies/import", handlers.BrowserOperation("profile-import"))
	admin.POST("/browser-profiles/:id/cookies/import-batch", handlers.BrowserOperation("cookie-batch"))
	r.GET("/browser-servers", handlers.BrowserOperation("all-servers"))
	admin.GET("/browser-vault-policies", handlers.BrowserOperation("vault-policies"))
	admin.PUT("/browser-vault-policies", handlers.BrowserOperation("vault-put"))
	admin.DELETE("/browser-vault-policies", handlers.BrowserOperation("vault-delete"))
	r.GET("/browser-journal", handlers.BrowserOperation("all-journal-list"))
	r.GET("/browser-journal/facets", handlers.BrowserOperation("all-journal-facets"))
	r.GET("/browser-journal/recent-visits", handlers.BrowserOperation("recent-visits"))
}

func registerBrowserAnnotationRoutes(w gin.IRouter, handlers *Handlers) {
	w.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/annotations/start",
		handlers.BrowserOperation("annotation-start"),
	)
	w.POST("/workspaces/:workspace_id/browsers/:tab_id/pick", handlers.BrowserOperation("pick"))
	w.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/annotations/:sid/style-preview",
		handlers.BrowserOperation("style-preview"),
	)
	w.POST(
		"/workspaces/:workspace_id/browsers/:tab_id/annotations/:sid/commit",
		handlers.BrowserOperation("annotation-commit"),
	)
	w.DELETE(
		"/workspaces/:workspace_id/browsers/:tab_id/annotations/:sid",
		handlers.BrowserOperation("annotation-cancel"),
	)
}
