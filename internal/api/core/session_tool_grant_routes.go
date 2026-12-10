package core

import "github.com/gin-gonic/gin"

// RegisterSessionToolGrantRoutes registers the operator tool-grant routes on a workspace sessions group.
func RegisterSessionToolGrantRoutes(sessions gin.IRouter, handlers *BaseHandlers) {
	sessions.GET("/:session_id/tool-grants", handlers.listSessionToolGrants)
	sessions.DELETE("/:session_id/tool-grants/:grant", handlers.revokeSessionToolGrant)
}
