package httpapi

import (
	"github.com/compozy/compozy/internal/api/core"
	"github.com/gin-gonic/gin"
)

func WithBrowserLogins(service core.BrowserLoginService) Option {
	return func(s *Server) { s.browserLogins = service }
}

// A remote client reaches the login handlers with any browser scope. They refuse it with a specific code.
func registerBrowserLoginRoutes(r, admin gin.IRouter, handlers *Handlers) {
	r.GET("/browser/logins", handlers.BrowserLoginStatus())
	r.POST("/browser/logins/source-profiles", handlers.BrowserLoginSourceProfiles())
	r.GET("/browser/logins/sites", handlers.BrowserLoginSites())
	r.POST("/browser/logins/import", handlers.StartBrowserLoginImport())
	r.GET("/browser/logins/operations/:operation_id", handlers.BrowserLoginOperation())
	r.PATCH("/browser/logins", handlers.UpdateBrowserLogins())
	r.DELETE("/browser/logins", handlers.RemoveBrowserLogins())

	// The minor release after the browser login import deletes the routes below.
	admin.GET("/browser/import-sources", handlers.RetiredBrowserImport())
	admin.POST("/browser-profiles/:id/cookies/import", handlers.RetiredBrowserImport())
	admin.POST("/browser-profiles/:id/cookies/import-batch", handlers.RetiredBrowserImport())
	admin.POST("/workspaces/:workspace_id/browser-profiles/:id/import", handlers.RetiredBrowserImport())
	admin.POST(
		"/workspaces/:workspace_id/browser-profiles/:id/cookies/import-batch",
		handlers.RetiredBrowserImport(),
	)
}
