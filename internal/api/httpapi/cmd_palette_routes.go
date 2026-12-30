package httpapi

import "github.com/compozy/compozy/internal/remoteproto"

func registerCmdPaletteRoutes(api operatorRouteGroups, handlers *Handlers) {
	palette := api.group("/cmd-palette", remoteproto.ScopeSettings)
	palette.GET("/commands", handlers.ListCmdPaletteCommands)
	palette.GET("/clients", handlers.ListCmdPaletteClients)
	palette.GET("/rank-signals", handlers.GetCmdPaletteRankSignals)
	palette.GET("/personalization", handlers.GetCmdPalettePersonalization)
	palette.GET("/stream", handlers.StreamCmdPalette)
	palette.GET("/views/:id", handlers.GetCmdPaletteView)
	palette.GET("/views/:id/stream", handlers.StreamCmdPaletteView)
	palette.POST("/views/:id/open", handlers.OpenCmdPaletteViewSession)
	palette.POST("/usage", handlers.privilegedMutationGuard(), handlers.RecordCmdPaletteUsage)
	palette.PUT("/pins/:id", handlers.privilegedMutationGuard(), handlers.PinCmdPaletteCommand)
	palette.DELETE("/pins/:id", handlers.privilegedMutationGuard(), handlers.UnpinCmdPaletteCommand)
	palette.DELETE(
		"/personalization",
		handlers.privilegedMutationGuard(),
		handlers.ResetCmdPalettePersonalization,
	)
	palette.POST(
		"/commands/:id/invoke",
		handlers.privilegedMutationGuard(),
		handlers.InvokeCmdPaletteCommand,
	)

	// Session panels open under the session scope. Their view controls use the same scope, and each
	// view checks its owner and token, so a palette view still needs the settings scope to open.
	views := api.group("/cmd-palette/view-sessions", remoteproto.ScopeSessions)
	views.GET("/:session/stream", handlers.StreamCmdPaletteViewSession)
	views.POST("/:session/events", handlers.AdmitCmdPaletteViewSessionEvent)
	views.DELETE("/:session", handlers.CloseCmdPaletteViewSession)

	approvals := api.group("/tools/approvals", remoteproto.ScopeSessions)
	approvals.GET("", handlers.ListPendingToolApprovals)
	approvals.GET("/:id", handlers.GetPendingToolApproval)
	approvals.POST("/:id/resolve", handlers.privilegedMutationGuard(), handlers.ResolvePendingToolApproval)
	approvals.POST(
		"/:id/cancel",
		handlers.privilegedMutationGuard(),
		handlers.CancelPendingToolApproval,
	)
}
