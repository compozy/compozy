package udsapi

import (
	"github.com/compozy/compozy/internal/api/core"
	"github.com/gin-gonic/gin"
)

// RegisterRoutes registers the shared Compozy API routes on the supplied Gin router.
func RegisterRoutes(router gin.IRouter, handlers *Handlers) {
	router.Use(core.RetiredTaskRoutesMiddleware())
	signIn := core.NewSignInRoutes(router, handlers.BaseHandlers)
	api := router.Group("/api")
	api.Use(handlers.WorkspaceReferenceGuard)
	api.Use(core.ProfileLabels)
	signIn.RequireSignedIn(core.SignInAnonymous, func() {
		registerSignedOutRoutes(api, handlers)
		// Hosted MCP authenticates the agent's bound peer and admits calls in the registry.
		registerHostedMCPRoutes(api, handlers)
	})
	registerAccountRoutes(api, handlers, signIn)
	registerRemoteHostRoutes(api, handlers, signIn)
	core.RegisterAgentKernelRoutes(api, handlers.BaseHandlers, signIn)
	signIn.RequireSignedIn(core.SignInAccount, func() {
		core.RegisterComputerRoutes(api, handlers.BaseHandlers)
		router.Any(core.ComputerBridgeRoute, handlers.BridgeComputer)
	})
	signIn.RequireSignedIn(core.SignInLocal, func() {
		registerMCPHostAPIRoutes(api, handlers)
		registerDiagnosticRoutes(api, handlers)
		api.GET("/daemon/profile/:kind", handlers.CaptureDaemonProfile)

		registerAppSDKRoutes(api, handlers)
		core.RegisterIngressRoutes(api, handlers.BaseHandlers)
		core.RegisterMigrationNoticeRoutes(api, handlers.BaseHandlers)
		core.RegisterCredentialRoutes(api, handlers.BaseHandlers)
		core.RegisterCredentialSourceRoutes(api, handlers.BaseHandlers)
		core.RegisterCaseRoutes(api, handlers.BaseHandlers)
		registerOnboardingRoutes(api, handlers)
		registerFilesystemRoutes(api, handlers)
		registerNotificationRoutes(api, handlers)
		registerProfileRoutes(api, handlers)
		registerWorkspaceRoutes(api, handlers)
		registerWorktreeRoutes(api, handlers)
		registerWindowManagerRoutes(api, handlers)
		registerBrowserRoutes(api, handlers)
		registerTerminalRoutes(api, handlers)
		registerCmdPaletteRoutes(api, handlers)
		registerSessionRoutes(api, handlers)
		core.RegisterSessionMoveRoutes(api.Group(core.SessionMovesPath), handlers.BaseHandlers)
		core.RegisterSessionReleaseRoutes(api, handlers.BaseHandlers)
		registerAgentRoutes(api, handlers)
		registerRoleRoutes(api, handlers)
		registerLogsRoutes(api, handlers)
		registerSupportRoutes(api, handlers)
		registerObserveRoutes(api, handlers)
		registerHookRoutes(api, handlers)
		registerResourceRoutes(api, handlers)
		registerToolRoutes(api, handlers)
		registerAutomationRoutes(api, handlers)
		registerLoopRoutes(api, handlers)
		registerSchedulerRoutes(api, handlers)
		registerMarketplaceRoutes(api, handlers)
		registerSkillRoutes(api, handlers)
		registerExtensionRoutes(api, handlers)
		registerSettingsRoutes(api, handlers)
		registerVaultRoutes(api, handlers)
		registerProviderRoutes(api, handlers)
		registerModelCatalogRoutes(api, handlers)
		registerProviderUsageRoutes(api, handlers)
	})
	signIn.Validate()

	if engine, ok := router.(*gin.Engine); ok {
		engine.NoRoute(core.RespondRouteNotFound)
	}
}

func registerSignedOutRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/status", handlers.GetStatus)
	api.GET("/status/identity", handlers.GetRuntimeIdentity)
	settings := api.Group("/settings")
	settings.GET("/update", handlers.GetSettingsUpdate)
	settings.POST("/update/check", handlers.CheckSettingsUpdate)
	settings.POST("/update/apply", handlers.ApplySettingsUpdate)
	settings.POST("/update/cancel", handlers.CancelSettingsUpdate)
	actions := settings.Group("/actions")
	actions.POST("/restart", handlers.TriggerSettingsRestart)
	actions.GET("/restart/:operation_id", handlers.GetSettingsRestartStatus)
}

func registerDiagnosticRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/host/resources", handlers.GetHostResources)
	api.GET("/host/limits", handlers.GetHostLimits)
	api.PATCH("/host/limits", handlers.PatchHostLimits)
	api.POST("/host/capacity", handlers.ReadHostCapacity)
	api.POST("/host/reservations", handlers.ReserveHostSlot)
	api.DELETE("/host/reservations/:id", handlers.ReleaseHostSlot)
	api.GET("/doctor", handlers.GetDoctor)
	api.GET("/drain", handlers.GetDrainStatus)
	api.POST("/drain", handlers.DrainDaemon)
	api.POST("/undrain", handlers.UndrainDaemon)
}

func registerOnboardingRoutes(api gin.IRouter, handlers *Handlers) {
	onboarding := api.Group("/onboarding")
	{
		onboarding.GET("", handlers.GetOnboardingStatus)
		onboarding.POST("/complete", handlers.CompleteOnboarding)
		onboarding.DELETE("", handlers.ResetOnboarding)
	}
}

func registerFilesystemRoutes(api gin.IRouter, handlers *Handlers) {
	fsGroup := api.Group("/fs")
	{
		fsGroup.GET("/browse", handlers.BrowseDirectory)
	}
}

func registerNotificationRoutes(api gin.IRouter, handlers *Handlers) {
	notifications := api.Group("/notifications")
	notifications.GET("/attention", handlers.AttentionNotifications)
	notifications.POST("/attention/acknowledge", handlers.AcknowledgeAttentionNotifications)
}

func registerWorkspaceRoutes(api gin.IRouter, handlers *Handlers) {
	workspaces := api.Group("/workspaces")
	{
		workspaces.POST("", handlers.CreateWorkspace)
		workspaces.GET("", handlers.ListWorkspaces)
		workspaces.GET("/:workspace_id", handlers.GetWorkspace)
		workspaces.GET("/:workspace_id/files/entries", handlers.ListFileEntries)
		workspaces.GET("/:workspace_id/files/find", handlers.FindFiles)
		workspaces.GET("/:workspace_id/files/search", handlers.SearchFileContents)
		workspaces.GET("/:workspace_id/files/content", handlers.ReadFileContent)
		workspaces.GET("/:workspace_id/files/raw/*path", handlers.ReadFileBytes)
		workspaces.GET("/:workspace_id/worktrees/:worktree_id/files/raw/*path", handlers.ReadWorktreeFileBytes)
		workspaces.PATCH("/:workspace_id", handlers.UpdateWorkspace)
		workspaces.DELETE("/:workspace_id", handlers.DeleteWorkspace)
		workspaces.POST("/:workspace_id/archive", handlers.ArchiveWorkspace)
		workspaces.POST("/:workspace_id/unarchive", handlers.UnarchiveWorkspace)
		workspaces.POST("/resolve", handlers.ResolveWorkspace)
	}
}

func registerLogsRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/logs", handlers.ListLogs)
	api.GET("/logs/stream", handlers.StreamLogs)
}

func registerSupportRoutes(api gin.IRouter, handlers *Handlers) {
	support := api.Group("/support")
	{
		support.POST("/bundles", handlers.CreateSupportBundle)
		support.GET("/bundles/:operation_id", handlers.GetSupportBundle)
		support.GET("/bundles/:operation_id/download", handlers.DownloadSupportBundle)
	}
}

func registerObserveRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/permissions/rollup", handlers.PermissionRollup)
	api.GET("/permissions", handlers.PermissionEntries)
	observe := api.Group("/observe")
	observe.GET("/overview", handlers.ObserveOverview)
}

func registerHookRoutes(api gin.IRouter, handlers *Handlers) {
	hooksGroup := api.Group("/hooks")
	{
		hooksGroup.GET("/catalog", handlers.HookCatalog)
		hooksGroup.GET("/events", handlers.HookEvents)
	}
	workspaceHooksGroup := api.Group("/workspaces/:workspace_id/hooks")
	{
		workspaceHooksGroup.GET("/runs", handlers.HookRuns)
	}
}

func registerResourceRoutes(api gin.IRouter, handlers *Handlers) {
	resourcesGroup := api.Group("/resources")
	{
		resourcesGroup.GET("", handlers.ListResources)
		resourcesGroup.GET("/:kind", handlers.ListResources)
		resourcesGroup.GET("/:kind/:id", handlers.GetResource)
		resourcesGroup.PUT("/:kind/:id", handlers.PutResource)
		resourcesGroup.DELETE("/:kind/:id", handlers.DeleteResource)
	}
}

func registerToolRoutes(api gin.IRouter, handlers *Handlers) {
	tools := api.Group("/tools")
	{
		tools.GET("", handlers.ListTools)
		tools.POST("/search", handlers.SearchTools)
		tools.POST("/:id/approvals", handlers.CreateToolApproval)
		tools.POST("/:id/invoke", handlers.InvokeTool)
		tools.GET("/:id", handlers.GetTool)
	}

	workspaceSessions := api.Group("/workspaces/:workspace_id/sessions")
	{
		workspaceSessions.GET("/:session_id/tools", handlers.ListSessionTools)
		workspaceSessions.POST("/:session_id/tools/search", handlers.SearchSessionTools)
	}
	workspaceArtifacts := api.Group("/workspaces/:workspace_id/tool-artifacts")
	{
		workspaceArtifacts.GET("/:artifact_id", handlers.ReadToolArtifact)
	}

	toolsets := api.Group("/toolsets")
	{
		toolsets.GET("", handlers.ListToolsets)
		toolsets.GET("/:id", handlers.GetToolset)
	}

	approvalGrants := api.Group("/tool-approval-grants")
	{
		approvalGrants.PUT("", handlers.SetToolApprovalGrant)
		approvalGrants.GET("", handlers.ListToolApprovalGrants)
		approvalGrants.DELETE("/:id", handlers.RevokeToolApprovalGrant)
	}
}

func registerSchedulerRoutes(api gin.IRouter, handlers *Handlers) {
	scheduler := api.Group("/scheduler")
	{
		scheduler.GET("", handlers.GetScheduler)
		scheduler.POST("/pause", handlers.PauseScheduler)
		scheduler.POST("/resume", handlers.ResumeScheduler)
		scheduler.POST("/drain", handlers.DrainScheduler)
	}
}

func registerSkillRoutes(api gin.IRouter, handlers *Handlers) {
	skillsGroup := api.Group("/skills")
	{
		skillsGroup.GET("", handlers.ListSkills)
		skillsGroup.GET("/:name", handlers.GetSkill)
		skillsGroup.GET("/:name/content", handlers.GetSkillContent)
		skillsGroup.GET("/:name/shadows", handlers.GetSkillShadows)
		skillsGroup.POST("/:name/expose", handlers.ExposeSkill)
		skillsGroup.POST("/:name/unexpose", handlers.UnexposeSkill)
		skillsGroup.POST("/:name/enable", handlers.EnableSkill)
		skillsGroup.POST("/:name/disable", handlers.DisableSkill)
	}
}

func registerMarketplaceRoutes(api gin.IRouter, handlers *Handlers) {
	marketplace := api.Group("/marketplace")
	{
		marketplace.GET("", handlers.ListMarketplace)
		marketplace.GET("/sections", handlers.ListMarketplaceSections)
		marketplace.GET("/entries/:entry_id", handlers.GetMarketplaceCatalogEntry)
		marketplace.POST("/refresh", handlers.RefreshMarketplaceCatalog)
		marketplace.GET("/sources", handlers.ListMarketplaceSources)
		marketplace.POST("/sources", handlers.AddMarketplaceSource)
		marketplace.PATCH("/sources/:name", handlers.UpdateMarketplaceSource)
		marketplace.DELETE("/sources/:name", handlers.RemoveMarketplaceSource)
		marketplace.POST("/sources/:name/refresh", handlers.RefreshMarketplaceSource)
	}
}

func registerSettingsRoutes(api gin.IRouter, handlers *Handlers) {
	settings := api.Group("/settings")

	settings.GET("/apply", handlers.ListSettingsApplyRecords)
	settings.POST("/reload", handlers.ReloadSettings)
	settings.GET("/general", handlers.GetSettingsGeneral)
	settings.GET("/persona", handlers.GetSettingsPersona)
	settings.PATCH("/general", handlers.UpdateSettingsGeneral)
	settings.PATCH("/persona", handlers.UpdateSettingsPersona)
	settings.GET("/roles", handlers.GetSettingsRoles)
	settings.PATCH("/roles", handlers.UpdateSettingsRoles)
	settings.GET("/skills", handlers.GetSettingsSkills)
	settings.PATCH("/skills", handlers.UpdateSettingsSkills)
	settings.GET("/always-on", handlers.GetSettingsAlwaysOn)
	settings.GET("/automation", handlers.GetSettingsAutomation)
	settings.PATCH("/always-on", handlers.UpdateSettingsAlwaysOn)
	settings.PATCH("/automation", handlers.UpdateSettingsAutomation)
	settings.GET("/window-manager", handlers.GetSettingsWindowManager)
	settings.PATCH("/window-manager", handlers.UpdateSettingsWindowManager)
	settings.GET("/cmd-palette", handlers.GetSettingsCmdPalette)
	settings.PATCH("/cmd-palette", handlers.UpdateSettingsCmdPalette)
	settings.GET("/attention", handlers.GetSettingsAttention)
	settings.PATCH("/attention", handlers.UpdateSettingsAttention)
	settings.GET("/provider-usage", handlers.GetSettingsProviderUsage)
	settings.PATCH("/provider-usage", handlers.UpdateSettingsProviderUsage)
	settings.GET("/provider-adapters", handlers.GetSettingsProviderAdapters)
	settings.PATCH("/provider-adapters", handlers.UpdateSettingsProviderAdapters)
	settings.GET("/shell", handlers.GetSettingsShell)
	settings.PATCH("/shell", handlers.UpdateSettingsShell)

	observability := settings.Group("/observability")
	observability.GET("", handlers.GetSettingsObservability)
	observability.PATCH("", handlers.UpdateSettingsObservability)
	observability.GET("/log-tail", handlers.StreamSettingsObservabilityLogTail)

	settings.GET("/hooks-extensions", handlers.GetSettingsHooksExtensions)
	settings.GET("/marketplace", handlers.GetSettingsMarketplace)
	settings.PATCH("/marketplace", handlers.UpdateSettingsMarketplace)
	settings.PATCH("/hooks-extensions", handlers.UpdateSettingsHooksExtensions)

	settings.GET("/providers", handlers.ListSettingsProviders)
	settings.GET("/providers/:name", handlers.GetSettingsProvider)
	settings.PUT("/providers/:name", handlers.PutSettingsProvider)
	settings.DELETE("/providers/:name", handlers.DeleteSettingsProvider)
	settings.PATCH("/providers/:name/enabled", handlers.SetSettingsProviderEnabled)

	settings.GET("/runtime-mcp-servers", handlers.ListRuntimeMCPServers)
	settings.POST("/runtime-mcp-servers/:runtime/:name/import", handlers.ImportRuntimeMCPServer)
	settings.GET("/mcp-servers", handlers.ListSettingsMCPServers)
	settings.GET("/mcp-servers/:name", handlers.GetSettingsMCPServer)
	settings.GET("/mcp-servers/:name/auth/status", handlers.GetSettingsMCPAuthStatus)
	settings.GET("/project-declarations", handlers.ListProjectDeclarations)
	settings.PUT("/project-declarations/:id/approval", handlers.ChangeProjectDeclarationApproval)
	settings.DELETE("/project-declarations/:id/approval", handlers.ChangeProjectDeclarationApproval)
	settings.PUT("/mcp-servers/:name/approval", handlers.PutSettingsMCPApproval)
	settings.DELETE("/mcp-servers/:name/approval", handlers.DeleteSettingsMCPApproval)
	settings.POST("/mcp-servers/:name/auth/begin", handlers.BeginSettingsMCPAuth)
	settings.POST("/mcp-servers/:name/auth/exchange", handlers.ExchangeSettingsMCPAuth)
	settings.POST("/mcp-servers/:name/auth/logout", handlers.LogoutSettingsMCPAuth)
	settings.POST("/mcp-servers/:name/check", handlers.CheckSettingsMCPServer)
	settings.PUT("/mcp-servers/:name/enabled", handlers.SetSettingsMCPServerEnabled)
	settings.PUT("/mcp-servers/:name", handlers.PutSettingsMCPServer)
	settings.DELETE("/mcp-servers/:name", handlers.DeleteSettingsMCPServer)

	settings.GET("/hooks", handlers.ListSettingsHooks)
	settings.PUT("/hooks/:name", handlers.PutSettingsHook)
	settings.DELETE("/hooks/:name", handlers.DeleteSettingsHook)
}

func registerVaultRoutes(api gin.IRouter, handlers *Handlers) {
	vaultGroup := api.Group("/vault")
	{
		vaultGroup.GET("/secrets", handlers.ListVaultSecrets)
		vaultGroup.GET("/secrets/metadata", handlers.GetVaultSecretMetadata)
		vaultGroup.PUT("/secrets", handlers.PutVaultSecret)
		vaultGroup.DELETE("/secrets", handlers.DeleteVaultSecret)
	}
}

func registerProviderRoutes(api gin.IRouter, handlers *Handlers) {
	providers := api.Group("/providers")
	{
		providers.GET("", handlers.ListProviders)
		providers.GET("/:provider_id", handlers.GetProvider)
		providers.POST("/:provider_id/auth/probe", handlers.ProbeProviderAuth)
		providers.POST("/:provider_id/adapter/check", handlers.CheckProviderAdapter)
		providers.POST("/:provider_id/adapter/update", handlers.UpdateProviderAdapter)
		providers.POST("/:provider_id/adapter/rollback", handlers.RollbackProviderAdapter)
	}
}

func registerModelCatalogRoutes(api gin.IRouter, handlers *Handlers) {
	modelCatalog := api.Group("/model-catalog")
	modelCatalog.GET("/*catalog_path", handlers.ModelCatalogRoute)
	modelCatalog.POST("/*catalog_path", handlers.ModelCatalogRoute)
}

func registerProviderUsageRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/provider-proxy", handlers.ProviderProxyRequest)
	api.PUT("/provider-proxy", handlers.ProviderProxyRequest)
	api.PATCH("/provider-proxy", handlers.ProviderProxyRequest)
	api.DELETE("/provider-proxy", handlers.ProviderProxyRequest)
	api.POST("/provider-proxy/check", handlers.ProviderProxyRequest)
	api.POST("/provider-proxy/accounts/:account_id/recheck", handlers.RecheckProviderProxyAccount)
	api.GET("/provider-usage", handlers.ListProviderUsage)
	api.GET("/provider-usage/providers/:provider_id", handlers.ListProviderUsage)
	api.POST("/provider-usage/refresh", handlers.RefreshProviderUsage)
	api.GET("/provider-usage/stream", handlers.StreamProviderUsage)
}
