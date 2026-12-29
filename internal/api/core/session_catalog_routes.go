package core

import "github.com/gin-gonic/gin"

// RegisterSessionCatalogRoutes registers the global list and its related reads on HTTP and UDS.
func RegisterSessionCatalogRoutes(sessions gin.IRouter, handlers *BaseHandlers) {
	sessions.GET("", handlers.ListSessions)
	sessions.GET("/facets", handlers.ListSessionFacets)
	sessions.GET("/rows", handlers.ListSessionRows)
	sessions.GET("/messages", handlers.ListSessionMessages)
	sessions.GET("/catalog-stream", handlers.StreamSessionCatalog)
	sessions.GET("/attention-summary", handlers.SessionAttentionSummary)
	sessions.GET("/finished-summary", handlers.SummarizeFinishedSessions)
	sessions.GET("/agent-choices", handlers.ListSessionAgentChoices)
}
