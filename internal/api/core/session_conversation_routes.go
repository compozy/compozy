package core

import "github.com/gin-gonic/gin"

// RegisterSessionConversationRoutes keeps the same conversation mutations and previews on HTTP and UDS.
func RegisterSessionConversationRoutes(sessions gin.IRouter, handlers *BaseHandlers) {
	sessions.POST("/:session_id/compact", handlers.CompactSession)
	sessions.POST("/:session_id/clear", handlers.ClearSessionConversation)
	sessions.GET("/:session_id/checkpoints", handlers.ListSessionCheckpoints)
	sessions.POST("/:session_id/rewind/preview", handlers.PreviewSessionRewind)
	sessions.POST("/:session_id/rewind", handlers.RewindSessionConversation)
}
