package core

import "github.com/gin-gonic/gin"

// RegisterExtensionAssetRoutes registers the extension asset route on an API group.
func RegisterExtensionAssetRoutes(routes gin.IRouter, handlers *BaseHandlers) {
	routes.GET("/workspaces/:workspace_id/extensions/:extension/assets/:asset", handlers.ReadExtensionAsset)
}
