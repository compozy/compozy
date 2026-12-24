package udsapi

import (
	"github.com/compozy/compozy/internal/api/core"
	"github.com/gin-gonic/gin"
)

func WithBrowserLogins(service core.BrowserLoginService) Option {
	return func(s *Server) { s.browserLogins = service }
}

func registerBrowserLoginRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/browser/logins", handlers.BrowserLoginStatus())
	api.POST("/browser/logins/source-profiles", handlers.BrowserLoginSourceProfiles())
	api.GET("/browser/logins/sites", handlers.BrowserLoginSites())
	api.POST("/browser/logins/import", handlers.StartBrowserLoginImport())
	api.GET("/browser/logins/operations/:operation_id", handlers.BrowserLoginOperation())
	api.PATCH("/browser/logins", handlers.UpdateBrowserLogins())
	api.DELETE("/browser/logins", handlers.RemoveBrowserLogins())

	// The minor release after the browser login import deletes the routes below.
	api.GET("/browser/import-sources", handlers.RetiredBrowserImport())
	api.POST("/browser-profiles/:id/cookies/import", handlers.RetiredBrowserImport())
	api.POST("/browser-profiles/:id/cookies/import-batch", handlers.RetiredBrowserImport())
	api.POST("/workspaces/:workspace_id/browser-profiles/:id/import", handlers.RetiredBrowserImport())
	api.POST(
		"/workspaces/:workspace_id/browser-profiles/:id/cookies/import-batch",
		handlers.RetiredBrowserImport(),
	)
}
