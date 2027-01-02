package httpapi

import (
	"github.com/compozy/compozy/internal/api/requestorigin"
	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/remoteproto"
)

// RegisterRoutes registers the shared Compozy API routes on the supplied Gin router.
func RegisterRoutes(router gin.IRouter, handlers *Handlers) {
	if handlers == nil {
		return
	}
	router.Use(core.RetiredTaskRoutesMiddleware())

	signIn := core.NewSignInRoutes(router, handlers.BaseHandlers)
	api := router.Group("/api")
	api.Use(handlers.WorkspaceReferenceGuard)
	signIn.RequireSignedIn(core.SignInAnonymous, func() { registerWebhookRoutes(api, handlers) })
	signIn.RequireSignedIn(core.SignInLocal, func() {
		api.GET("/mcp/oauth/callback", handlers.completeMCPAuthCallback)
	})
	api.Use(browserRequestProtectionMiddleware(handlers.boundHost), sameOriginFetchGuard)

	if !requestorigin.IsLoopbackHost(requestorigin.CanonicalHost(handlers.boundHost)) {
		api = api.Group("", loopbackAPIGuard(handlers.boundHost))
	}

	operator := operatorRouteGroups{router: api}
	signIn.RequireSignedIn(core.SignInAnonymous, func() {
		registerSignedOutOperatorRoutes(operator, handlers)
	})
	signIn.RequireSignedIn(core.SignInLocal, func() {
		registerAppSDKRoutes(api, handlers)
		core.RegisterIngressRoutes(api, handlers.BaseHandlers, handlers.privilegedMutationGuard())
		core.RegisterMigrationNoticeRoutes(api, handlers.BaseHandlers, handlers.privilegedMutationGuard())
		api.POST(
			componentImageRoute,
			handlers.privilegedMutationGuard(),
			serveComponentImage(handlers.componentImages, nil),
		)
		registerOperatorRoutes(operator, handlers)
		registerResourceRoutes(api, handlers)
		registerFilePreviewRoutes(router, handlers)
	})
	signIn.RequireSignedIn(core.SignInAccount, func() {
		api.POST("/client-performance", handlers.privilegedMutationGuard(), handlers.ClientPerformanceHandler())
		core.RegisterComputerRoutes(api, handlers.BaseHandlers, handlers.privilegedMutationGuard())
		router.Any(core.ComputerBridgeRoute,
			browserRequestProtectionMiddleware(handlers.boundHost), sameOriginFetchGuard,
			loopbackAPIGuard(handlers.boundHost), handlers.privilegedMutationGuard(), handlers.BridgeComputer)
	})
	registerAccountRoutes(api, handlers, signIn)
	registerRemoteHostRoutes(api, handlers, signIn)
	core.RegisterAgentKernelRoutes(api, handlers.BaseHandlers, signIn)
	signIn.Validate()

	if engine, ok := router.(*gin.Engine); ok {
		engine.NoRoute(handlers.serveStaticRoute)
	}
}

func registerStatusRoutes(api operatorRouteGroups, handlers *Handlers) {
	host := api.group("/host", remoteproto.ScopeSessions)
	host.GET("/resources", handlers.GetHostResources)
	host.GET("/limits", handlers.GetHostLimits)
	host.POST("/capacity", handlers.ReadHostCapacity)
	host.POST("/reservations", handlers.ReserveHostSlot)
	host.DELETE("/reservations/:id", handlers.ReleaseHostSlot)
	api.group("/host", remoteproto.ScopeSettings).
		PATCH("/limits", handlers.privilegedMutationGuard(), handlers.PatchHostLimits)
	diagnostics := api.group("", remoteproto.ScopeSettings)
	diagnostics.GET("/doctor", handlers.GetDoctor)
	privileged := handlers.privilegedMutationGuard()
	diagnostics.GET("/drain", privileged, handlers.GetDrainStatus)
	diagnostics.POST("/drain", privileged, handlers.DrainDaemon)
	diagnostics.POST("/undrain", privileged, handlers.UndrainDaemon)
}

func registerOnboardingRoutes(api gin.IRouter, handlers *Handlers) {
	privileged := handlers.privilegedMutationGuard()
	onboarding := api.Group("/onboarding")
	onboarding.GET("", handlers.GetOnboardingStatus)
	onboarding.POST("/complete", privileged, handlers.CompleteOnboarding)
	onboarding.DELETE("", privileged, handlers.ResetOnboarding)
}

func registerFilesystemRoutes(api gin.IRouter, handlers *Handlers) {
	fsGroup := api.Group("/fs")
	fsGroup.GET("/browse", handlers.BrowseDirectory)
}

func registerWorkspaceRoutes(api operatorRouteGroups, handlers *Handlers) {
	workspaces := api.group("/workspaces", remoteproto.ScopeSessions)
	workspaces.GET("", handlers.ListWorkspaces)
	workspaces.GET("/:workspace_id", handlers.GetWorkspace)

	files := api.group("/workspaces", remoteproto.ScopeFilesR)
	files.GET("/:workspace_id/files/entries", handlers.ListFileEntries)
	files.GET("/:workspace_id/files/find", handlers.FindFiles)
	files.GET("/:workspace_id/files/search", handlers.SearchFileContents)
	files.GET("/:workspace_id/files/content", handlers.ReadFileContent)
	files.GET("/:workspace_id/files/raw/*path", handlers.ReadFileBytes)
	files.GET("/:workspace_id/worktrees/:worktree_id/files/raw/*path", handlers.ReadWorktreeFileBytes)
	if !api.remote {
		// A preview URL has no device sign-in behind it, so a remote client never gets one.
		files.POST("/:workspace_id/files/previews", handlers.CreateFilePreview)
		files.POST("/:workspace_id/worktrees/:worktree_id/files/previews", handlers.CreateWorktreeFilePreview)
	}

	projectSettings := api.group("/workspaces", remoteproto.ScopeSettings)
	projectSettings.POST("", handlers.CreateWorkspace)
	projectSettings.PATCH("/:workspace_id", handlers.UpdateWorkspace)
	projectSettings.DELETE("/:workspace_id", handlers.DeleteWorkspace)
	projectSettings.POST("/:workspace_id/archive", handlers.ArchiveWorkspace)
	projectSettings.POST("/:workspace_id/unarchive", handlers.UnarchiveWorkspace)
	projectSettings.POST("/resolve", handlers.ResolveWorkspace)
}

func registerLogsRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/logs", handlers.ListLogs)
	api.GET("/logs/stream", handlers.StreamLogs)
}

func registerSupportRoutes(api gin.IRouter, handlers *Handlers) {
	support := api.Group("/support")
	support.POST("/bundles", handlers.CreateSupportBundle)
	support.GET("/bundles/:operation_id", handlers.GetSupportBundle)
	support.GET("/bundles/:operation_id/download", handlers.DownloadSupportBundle)
}

func registerObserveRoutes(api operatorRouteGroups, handlers *Handlers) {
	permissions := api.group("/permissions", remoteproto.ScopeSettings)
	permissions.GET("/rollup", handlers.PermissionRollup)
	permissions.GET("", handlers.PermissionEntries)
	observeGroup := api.group("/observe", remoteproto.ScopeSessions)
	observeGroup.GET("/overview", handlers.ObserveOverview)
}

func registerHookRoutes(api gin.IRouter, handlers *Handlers) {
	hooksGroup := api.Group("/hooks")
	hooksGroup.GET("/catalog", handlers.HookCatalog)
	hooksGroup.GET("/events", handlers.HookEvents)

	workspaceHooksGroup := api.Group("/workspaces/:workspace_id/hooks")
	workspaceHooksGroup.GET("/runs", handlers.HookRuns)
}

func registerResourceRoutes(api gin.IRouter, handlers *Handlers) {
	if handlers == nil {
		return
	}

	auth := handlers.resourceAuthMiddleware()
	if len(auth) == 0 {
		return
	}

	registerResourceEndpoints(api.Group("", auth...), handlers, true)
}

func registerResourceEndpoints(api gin.IRouter, handlers *Handlers, writable bool) {
	resourcesGroup := api.Group("/resources")
	resourcesGroup.GET("", handlers.ListResources)
	resourcesGroup.GET("/:kind", handlers.ListResources)
	resourcesGroup.GET("/:kind/:id", handlers.GetResource)
	if writable {
		resourcesGroup.PUT("/:kind/:id", handlers.PutResource)
		resourcesGroup.DELETE("/:kind/:id", handlers.DeleteResource)
	}
}

func registerToolRoutes(api operatorRouteGroups, handlers *Handlers) {
	privileged := handlers.privilegedMutationGuard()
	tools := api.group("/tools", remoteproto.ScopeSettings)
	tools.GET("", handlers.ListTools)
	tools.POST("/search", handlers.SearchTools)
	tools.POST("/:id/approvals", privileged, handlers.CreateToolApproval)
	api.toolInvoke(privileged, handlers.InvokeTool)
	tools.GET("/:id", handlers.GetTool)

	workspaceSessions := api.group("/workspaces/:workspace_id/sessions", remoteproto.ScopeSessions)
	workspaceSessions.GET("/:session_id/tools", handlers.ListSessionTools)
	workspaceSessions.POST("/:session_id/tools/search", handlers.SearchSessionTools)
	workspaceArtifacts := api.group("/workspaces/:workspace_id/tool-artifacts", remoteproto.ScopeSessions)
	workspaceArtifacts.GET("/:artifact_id", handlers.ReadToolArtifact)

	toolsets := api.group("/toolsets", remoteproto.ScopeSettings)
	toolsets.GET("", handlers.ListToolsets)
	toolsets.GET("/:id", handlers.GetToolset)

	approvalGrants := api.group("/tool-approval-grants", remoteproto.ScopeSettings)
	approvalGrants.PUT("", handlers.privilegedMutationGuard(), handlers.SetToolApprovalGrant)
	approvalGrants.GET("", handlers.ListToolApprovalGrants)
	approvalGrants.DELETE("/:id", handlers.privilegedMutationGuard(), handlers.RevokeToolApprovalGrant)
}

func registerSchedulerRoutes(api gin.IRouter, handlers *Handlers) {
	scheduler := api.Group("/scheduler")
	scheduler.GET("", handlers.GetScheduler)
	scheduler.POST("/pause", handlers.PauseScheduler)
	scheduler.POST("/resume", handlers.ResumeScheduler)
	scheduler.POST("/drain", handlers.DrainScheduler)
}

func registerSkillRoutes(api gin.IRouter, handlers *Handlers) {
	skillsGroup := api.Group("/skills")
	skillsGroup.GET("", handlers.ListSkills)
	skillsGroup.GET("/:name", handlers.GetSkill)
	skillsGroup.GET("/:name/content", handlers.GetSkillContent)
	skillsGroup.GET("/:name/shadows", handlers.GetSkillShadows)
	skillsGroup.POST("/:name/expose", handlers.ExposeSkill)
	skillsGroup.POST("/:name/unexpose", handlers.UnexposeSkill)
	skillsGroup.POST("/:name/enable", handlers.EnableSkill)
	skillsGroup.POST("/:name/disable", handlers.DisableSkill)
}

func registerMarketplaceRoutes(api gin.IRouter, handlers *Handlers) {
	marketplace := api.Group("/marketplace")
	marketplace.GET("", handlers.ListMarketplace)
	marketplace.GET("/sections", handlers.ListMarketplaceSections)
	marketplace.GET("/entries/:entry_id", handlers.GetMarketplaceCatalogEntry)
	marketplace.POST("/refresh", handlers.privilegedMutationGuard(), handlers.RefreshMarketplaceCatalog)
	marketplace.GET("/sources", handlers.ListMarketplaceSources)
	marketplace.POST("/sources", handlers.privilegedMutationGuard(), handlers.AddMarketplaceSource)
	marketplace.PATCH("/sources/:name", handlers.privilegedMutationGuard(), handlers.UpdateMarketplaceSource)
	marketplace.DELETE("/sources/:name", handlers.privilegedMutationGuard(), handlers.RemoveMarketplaceSource)
	marketplace.POST("/sources/:name/refresh", handlers.privilegedMutationGuard(), handlers.RefreshMarketplaceSource)
}

func registerExtensionRoutes(api gin.IRouter, handlers *Handlers) {
	privileged := handlers.privilegedMutationGuard()
	extensions := api.Group("/extensions")
	extensions.GET("", handlers.ListExtensions)
	extensions.GET("/search", handlers.SearchExtensions)
	extensions.GET("/removed-builtins", handlers.ListRemovedBuiltinExtensions)
	extensions.GET("/commands", handlers.ExtensionCommands)
	extensions.GET("/components", handlers.ListExtensionComponents)
	extensions.POST("/components/render", privileged, handlers.RenderExtensionComponent)
	extensions.POST("/preview-install", privileged, handlers.PreviewExtensionInstall)
	extensions.POST("", privileged, handlers.InstallExtension)
	extensions.POST("/dev", privileged, handlers.DevExtension)
	extensions.POST("/update", privileged, handlers.UpdateExtensions)
	extensions.PUT("/:name", privileged, handlers.UpdateExtension)
	extensions.DELETE("/:name", privileged, handlers.RemoveExtension)
	extensions.GET("/:name/provenance", handlers.ExtensionProvenance)
	extensions.GET("/:name/secrets", handlers.ListExtensionSecrets)
	extensions.PUT("/:name/secrets", privileged, handlers.SetExtensionSecrets)
	extensions.DELETE("/:name/secrets/:env_name", privileged, handlers.DeleteExtensionSecret)
	extensions.GET("/:name/inputs", handlers.GetExtensionInputs)
	extensions.PUT("/:name/inputs", privileged, handlers.SetExtensionInputs)
	extensions.GET("/:name/inventory", handlers.ExtensionInventory)
	extensions.GET("/:name", handlers.ExtensionStatus)
	extensions.POST("/:name/reload", privileged, handlers.ReloadDevExtension)
	extensions.POST("/:name/restore", privileged, handlers.RestoreExtension)
	extensions.GET("/:name/logs", handlers.ExtensionLogs)
	extensions.GET("/:name/enablement", handlers.ListExtensionEnablement)
	extensions.PUT("/:name/enablement", privileged, handlers.SetExtensionEnablement)
	extensions.GET("/:name/preview", handlers.PreviewExtensionEnable)
}

func registerSettingsRoutes(api gin.IRouter, handlers *Handlers) {
	privileged := handlers.privilegedMutationGuard()
	settings := api.Group("/settings")

	settings.GET("/apply", handlers.ListSettingsApplyRecords)
	settings.POST("/reload", privileged, handlers.ReloadSettings)
	settings.GET("/general", handlers.GetSettingsGeneral)
	settings.GET("/persona", handlers.GetSettingsPersona)
	settings.PATCH("/general", privileged, handlers.UpdateSettingsGeneral)
	settings.PATCH("/persona", privileged, handlers.UpdateSettingsPersona)
	settings.GET("/roles", handlers.GetSettingsRoles)
	settings.PATCH("/roles", privileged, handlers.UpdateSettingsRoles)
	settings.GET("/skills", handlers.GetSettingsSkills)
	settings.PATCH("/skills", privileged, handlers.UpdateSettingsSkills)
	settings.GET("/always-on", handlers.GetSettingsAlwaysOn)
	settings.GET("/automation", handlers.GetSettingsAutomation)
	settings.PATCH("/always-on", privileged, handlers.UpdateSettingsAlwaysOn)
	settings.PATCH("/automation", privileged, handlers.UpdateSettingsAutomation)
	settings.GET("/window-manager", handlers.GetSettingsWindowManager)
	settings.PATCH("/window-manager", privileged, handlers.UpdateSettingsWindowManager)
	settings.GET("/cmd-palette", handlers.GetSettingsCmdPalette)
	settings.PATCH("/cmd-palette", privileged, handlers.UpdateSettingsCmdPalette)
	settings.GET("/attention", handlers.GetSettingsAttention)
	settings.PATCH("/attention", privileged, handlers.UpdateSettingsAttention)
	settings.GET("/provider-usage", handlers.GetSettingsProviderUsage)
	settings.PATCH("/provider-usage", privileged, handlers.UpdateSettingsProviderUsage)
	settings.GET("/provider-adapters", handlers.GetSettingsProviderAdapters)
	settings.PATCH("/provider-adapters", privileged, handlers.UpdateSettingsProviderAdapters)
	settings.GET("/shell", handlers.GetSettingsShell)
	settings.PATCH("/shell", privileged, handlers.UpdateSettingsShell)

	observability := settings.Group("/observability")
	observability.GET("", handlers.GetSettingsObservability)
	observability.PATCH("", privileged, handlers.UpdateSettingsObservability)
	observability.GET("/log-tail", privileged, handlers.StreamSettingsObservabilityLogTail)

	settings.GET("/hooks-extensions", handlers.GetSettingsHooksExtensions)
	settings.GET("/marketplace", handlers.GetSettingsMarketplace)
	settings.PATCH("/marketplace", privileged, handlers.UpdateSettingsMarketplace)
	settings.PATCH("/hooks-extensions", privileged, handlers.UpdateSettingsHooksExtensions)

	settings.GET("/providers", handlers.ListSettingsProviders)
	settings.GET("/providers/:name", handlers.GetSettingsProvider)
	settings.PUT("/providers/:name", privileged, handlers.PutSettingsProvider)
	settings.DELETE("/providers/:name", privileged, handlers.DeleteSettingsProvider)
	settings.PATCH("/providers/:name/enabled", privileged, handlers.SetSettingsProviderEnabled)
	registerSettingsMCPRoutes(settings, handlers, privileged)

	settings.GET("/hooks", handlers.ListSettingsHooks)
	settings.PUT("/hooks/:name", privileged, handlers.PutSettingsHook)
	settings.DELETE("/hooks/:name", privileged, handlers.DeleteSettingsHook)
}

func registerSettingsMCPRoutes(settings gin.IRouter, handlers *Handlers, privileged gin.HandlerFunc) {
	settings.GET("/runtime-mcp-servers", handlers.ListRuntimeMCPServers)
	settings.POST("/runtime-mcp-servers/:runtime/:name/import", privileged, handlers.ImportRuntimeMCPServer)
	settings.GET("/mcp-servers", handlers.ListSettingsMCPServers)
	settings.GET("/mcp-servers/:name", handlers.GetSettingsMCPServer)
	settings.GET("/mcp-servers/:name/auth/status", handlers.GetSettingsMCPAuthStatus)
	settings.GET("/project-declarations", privileged, handlers.ListProjectDeclarations)
	settings.PUT("/project-declarations/:id/approval", privileged, handlers.ChangeProjectDeclarationApproval)
	settings.DELETE("/project-declarations/:id/approval", privileged, handlers.ChangeProjectDeclarationApproval)
	settings.PUT("/mcp-servers/:name/approval", privileged, handlers.PutSettingsMCPApproval)
	settings.DELETE("/mcp-servers/:name/approval", privileged, handlers.DeleteSettingsMCPApproval)
	settings.POST("/mcp-servers/:name/auth/begin", privileged, handlers.BeginSettingsMCPAuth)
	settings.POST("/mcp-servers/:name/auth/exchange", privileged, handlers.ExchangeSettingsMCPAuth)
	settings.POST("/mcp-servers/:name/auth/logout", privileged, handlers.LogoutSettingsMCPAuth)
	settings.POST("/mcp-servers/:name/check", privileged, handlers.CheckSettingsMCPServer)
	settings.PUT("/mcp-servers/:name/enabled", privileged, handlers.SetSettingsMCPServerEnabled)
	settings.PUT("/mcp-servers/:name", privileged, handlers.PutSettingsMCPServer)
	settings.DELETE("/mcp-servers/:name", privileged, handlers.DeleteSettingsMCPServer)
}

func registerVaultRoutes(api operatorRouteGroups, handlers *Handlers) {
	privileged := handlers.privilegedMutationGuard()
	names := api.group("/vault", remoteproto.ScopeSessions)
	names.GET("/secrets", privileged, handlers.ListVaultSecrets)
	names.GET("/secrets/metadata", privileged, handlers.GetVaultSecretMetadata)
	values := api.group("/vault", remoteproto.ScopeSettings)
	values.PUT("/secrets", privileged, handlers.PutVaultSecret)
	values.DELETE("/secrets", privileged, handlers.DeleteVaultSecret)
}

func registerProviderRoutes(api operatorRouteGroups, handlers *Handlers) {
	providers := api.group("/providers", remoteproto.ScopeSessions)
	providers.GET("", handlers.ListProviders)
	providers.GET("/:provider_id", handlers.GetProvider)
	providers.POST("/:provider_id/auth/probe", handlers.ProbeProviderAuth)

	privileged := handlers.privilegedMutationGuard()
	adapters := api.group("/providers/:provider_id/adapter", remoteproto.ScopeSettings)
	adapters.POST("/check", privileged, handlers.CheckProviderAdapter)
	adapters.POST("/update", privileged, handlers.UpdateProviderAdapter)
	adapters.POST("/rollback", privileged, handlers.RollbackProviderAdapter)
}

func registerModelCatalogRoutes(api operatorRouteGroups, handlers *Handlers) {
	api.group("/model-catalog", remoteproto.ScopeSessions).GET("/*catalog_path", handlers.ModelCatalogRoute)
	api.group("/model-catalog", remoteproto.ScopeSettings).POST("/*catalog_path", handlers.ModelCatalogRoute)
}

func registerOpenAIModelRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/openai/v1/models", handlers.OpenAIModels)
}

func registerWebhookRoutes(api gin.IRouter, handlers *Handlers) {
	registerWebhookEndpoints(api, handlers.BaseHandlers, core.WebhookIngressPolicy{Limiter: handlers.ingressLimiter})
}

func registerProviderUsageRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/provider-proxy", handlers.ProviderProxyRequest)
	api.PUT("/provider-proxy", handlers.privilegedMutationGuard(), handlers.ProviderProxyRequest)
	api.PATCH("/provider-proxy", handlers.privilegedMutationGuard(), handlers.ProviderProxyRequest)
	api.DELETE("/provider-proxy", handlers.privilegedMutationGuard(), handlers.ProviderProxyRequest)
	api.POST("/provider-proxy/check", handlers.privilegedMutationGuard(), handlers.ProviderProxyRequest)
	api.POST(
		"/provider-proxy/accounts/:account_id/recheck",
		handlers.privilegedMutationGuard(),
		handlers.RecheckProviderProxyAccount,
	)
	api.GET("/provider-usage", handlers.ListProviderUsage)
	api.GET("/provider-usage/providers/:provider_id", handlers.ListProviderUsage)
	api.POST("/provider-usage/refresh", handlers.RefreshProviderUsage)
	api.GET("/provider-usage/stream", handlers.StreamProviderUsage)
}
