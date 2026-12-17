package core

import "github.com/gin-gonic/gin"

// RegisterSessionLabelRoutes registers the label definition and session root label routes.
func RegisterSessionLabelRoutes(api gin.IRouter, h *BaseHandlers) {
	api.GET("/session-labels", h.sessionLabelDefinitions)
	api.POST("/session-labels/edits", h.sessionLabelDefinitions)
	api.GET("/workspaces/:workspace_id/sessions/:session_id/labels", h.sessionRootLabels)
	api.PATCH("/workspaces/:workspace_id/sessions/:session_id/labels", h.sessionRootLabels)
}
