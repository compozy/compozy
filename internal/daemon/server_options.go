package daemon

import (
	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/api/udsapi"
)

func httpServerOptions(deps *RuntimeDeps) []httpapi.Option {
	options := []httpapi.Option{
		httpapi.WithHomePaths(deps.HomePaths),
		httpapi.WithConfig(&deps.Config),
		httpapi.WithLogger(deps.Logger),
		httpapi.WithStartedAt(deps.StartedAt),
		httpapi.WithSessionManager(deps.Sessions),
		httpapi.WithDaemonDrainController(deps.DrainController),
		httpapi.WithSessionCatalog(deps.Registry),
		httpapi.WithSchedulerService(deps.Scheduler),
		httpapi.WithFinishedSessionSummarizer(deps.FinishedSessions),
		httpapi.WithSkillExposureStore(deps.Registry, deps.Registry),
		httpapi.WithOnboardingStore(deps.Registry),
		httpapi.WithObserver(deps.Observer),
		httpapi.WithSchemaStreamStatusReader(deps.SchemaStreams),
		httpapi.WithAutomation(deps.Automation),
		httpapi.WithLoopService(deps.Loops),
		httpapi.WithProfileService(deps.Profiles),
		httpapi.WithToolRegistry(deps.ToolRegistry),
		httpapi.WithToolsetRegistry(deps.Toolsets),
		httpapi.WithToolArtifactStore(deps.ToolArtifacts),
		httpapi.WithSessionAttachmentStore(deps.SessionAttachments),
		httpapi.WithSessionFileSearcher(deps.SessionFiles),
		httpapi.WithToolApprovalIssuer(deps.ToolApprovals),
		httpapi.WithToolApprovalGrantService(deps.ApprovalGrants),
		httpapi.WithApprovalCoordinator(deps.ApprovalCoordinator),
		httpapi.WithCmdPalette(deps.CmdPalette),
		httpapi.WithClarifyBroker(deps.Clarify),
		httpapi.WithSettingsService(deps.Settings),
		httpapi.WithProviderAuthSuccess(deps.OnProviderAuthSuccess),
		httpapi.WithProviderAuthVerdicts(deps.ProviderAuthVerdicts),
		httpapi.WithSettingsRestartController(deps.SettingsRestart),
		httpapi.WithSettingsUpdateController(deps.SettingsUpdate),
		httpapi.WithSupportBundleService(deps.SupportBundles),
		httpapi.WithVaultService(extensionAwareVaultService(deps.Vault, deps.Extensions)),
		httpapi.WithResourceService(deps.Resources),
		httpapi.WithWorkspaceResolver(deps.WorkspaceService),
		httpapi.WithWorktreeService(deps.Worktrees),
		httpapi.WithWorkspaceAccessPolicy(deps.WorkspaceAccess),
		httpapi.WithWindowManagerProvider(deps.WindowManagers),
		httpapi.WithTerminalProvider(deps.Terminals),
		httpapi.WithBrowser(deps.Browser),
		httpapi.WithBrowserLogins(deps.BrowserLogins),
		httpapi.WithAgentCatalog(deps.AgentCatalog),
		httpapi.WithAgentDefinitionSync(deps.AgentDefinitionSync),
		httpapi.WithAgentHistoryPurgers(deps.SoulHistoryPurger, deps.HeartbeatPurger),
		httpapi.WithModelCatalogService(deps.ModelCatalog),
		httpapi.WithAccountService(deps.Account),
		httpapi.WithRemoteHost(deps.Remote),
		httpapi.WithComputers(deps.Computers),
		httpapi.WithSessionCreateRegistry(deps.CreateRegistry),
		httpapi.WithSessionMoveCoordinator(deps.MoveCoordinator),
		httpapi.WithProviderProxyService(deps.ProviderProxy),
		httpapi.WithProviderUsageService(deps.ProviderUsage),
		httpapi.WithProviderAdapterService(deps.ProviderAdapters),
		httpapi.WithContextWindowResolver(sessionContextWindowResolver{catalog: deps.ModelCatalog}),
		httpapi.WithMarketplaceCatalogService(deps.MarketplaceCatalog),
		httpapi.WithVoiceModelStore(deps.VoiceModels),
		httpapi.WithAgentContext(deps.AgentContext),
		httpapi.WithRolesStatusProvider(deps.Roles),
		httpapi.WithSoulAuthoring(deps.SoulAuthoring),
		httpapi.WithAgentMemory(deps.AgentMemory),
		httpapi.WithSoulRefresher(deps.SoulRefresher),
		httpapi.WithHeartbeatAuthoring(deps.HeartbeatAuthor),
		httpapi.WithHeartbeatStatus(deps.HeartbeatStatus),
		httpapi.WithHeartbeatWake(deps.HeartbeatWake),
		httpapi.WithAgentInstances(deps.AgentInstances),
		httpapi.WithSessionHealthReader(deps.SessionHealth),
		httpapi.WithHeartbeatWakeEventReader(deps.WakeEvents),
		httpapi.WithSkillsRegistry(deps.SkillsRegistry),
		httpapi.WithSkillResourceSyncer(deps.SkillResources),
	}
	options = append(options, httpSessionServiceOptions(deps)...)
	options = append(options, httpRuntimeOptions(deps)...)
	options = append(options, httpClockOptions(deps)...)
	options = append(options, httpRemoteAccessOptions(deps)...)
	return append(options, httpProjectFileOptions(deps)...)
}

func httpSessionServiceOptions(deps *RuntimeDeps) []httpapi.Option {
	return []httpapi.Option{
		httpapi.WithSubagentService(deps.Subagents),
		httpapi.WithSessionMonitorService(deps.SessionMonitors),
		httpapi.WithSessionProcessService(deps.SessionProcesses),
		httpapi.WithSessionComponentService(deps.SessionComponents),
		httpapi.WithSessionSearchIndex(deps.SessionSearchIndex),
		httpapi.WithSessionPanels(deps.SessionPanels),
	}
}

func httpRuntimeOptions(deps *RuntimeDeps) []httpapi.Option {
	return []httpapi.Option{
		httpapi.WithRuntimeMemorySnapshotSource(deps.RuntimeMemory),
		httpapi.WithHostLoadSnapshotSource(deps.HostLoad),
		httpapi.WithCredentials(deps.Credentials),
		httpapi.WithCredentialSources(deps.CredentialSources),
		httpapi.WithTelemetryStatus(deps.TelemetryStatus),
		httpapi.WithHeldSources(deps.HeldSources),
		httpapi.WithDeadEntitySource(deps.DeadEntities),
		httpapi.WithExtensionService(deps.Extensions),
		httpapi.WithOpenAPIDocument(runtimeOpenAPIDocument),
	}
}

// httpClockOptions forwards the daemon clock so HTTP handlers read the same
// time source as the daemon, including an injected test clock.
func httpClockOptions(deps *RuntimeDeps) []httpapi.Option {
	if deps.Now == nil {
		return nil
	}
	return []httpapi.Option{httpapi.WithNow(deps.Now)}
}

func udsServerOptions(deps *RuntimeDeps) []udsapi.Option {
	options := []udsapi.Option{
		udsapi.WithHomePaths(deps.HomePaths),
		udsapi.WithConfig(&deps.Config),
		udsapi.WithLogger(deps.Logger),
		udsapi.WithStartedAt(deps.StartedAt),
		udsapi.WithSessionManager(deps.Sessions),
		udsapi.WithDaemonDrainController(deps.DrainController),
		udsapi.WithSessionCatalog(deps.Registry),
		udsapi.WithSchedulerService(deps.Scheduler),
		udsapi.WithFinishedSessionSummarizer(deps.FinishedSessions),
		udsapi.WithSkillExposureStore(deps.Registry, deps.Registry),
		udsapi.WithOnboardingStore(deps.Registry),
		udsapi.WithObserver(deps.Observer),
		udsapi.WithSchemaStreamStatusReader(deps.SchemaStreams),
		udsapi.WithAutomation(deps.Automation),
		udsapi.WithLoopService(deps.Loops),
		udsapi.WithProfileService(deps.Profiles),
		udsapi.WithToolRegistry(deps.ToolRegistry),
		udsapi.WithToolsetRegistry(deps.Toolsets),
		udsapi.WithToolArtifactStore(deps.ToolArtifacts),
		udsapi.WithSessionAttachmentStore(deps.SessionAttachments),
		udsapi.WithSessionFileSearcher(deps.SessionFiles),
		udsapi.WithFileTreeReader(deps.FileTree),
		udsapi.WithToolApprovalIssuer(deps.ToolApprovals),
		udsapi.WithToolApprovalGrantService(deps.ApprovalGrants),
		udsapi.WithApprovalCoordinator(deps.ApprovalCoordinator),
		udsapi.WithCmdPalette(deps.CmdPalette),
		udsapi.WithClarifyBroker(deps.Clarify),
		udsapi.WithSettingsService(deps.Settings),
		udsapi.WithProviderAuthSuccess(deps.OnProviderAuthSuccess),
		udsapi.WithProviderAuthVerdicts(deps.ProviderAuthVerdicts),
		udsapi.WithSettingsRestartController(deps.SettingsRestart),
		udsapi.WithSettingsUpdateController(deps.SettingsUpdate),
		udsapi.WithSupportBundleService(deps.SupportBundles),
		udsapi.WithVaultService(extensionAwareVaultService(deps.Vault, deps.Extensions)),
		udsapi.WithResourceService(deps.Resources),
		udsapi.WithWorkspaceResolver(deps.WorkspaceService),
		udsapi.WithWorktreeService(deps.Worktrees),
		udsapi.WithWorkspaceAccessPolicy(deps.WorkspaceAccess),
		udsapi.WithWindowManagerProvider(deps.WindowManagers),
		udsapi.WithTerminalProvider(deps.Terminals),
		udsapi.WithAgentCatalog(deps.AgentCatalog),
		udsapi.WithAgentDefinitionSync(deps.AgentDefinitionSync),
		udsapi.WithAgentHistoryPurgers(deps.SoulHistoryPurger, deps.HeartbeatPurger),
		udsapi.WithModelCatalogService(deps.ModelCatalog),
		udsapi.WithAccountService(deps.Account),
		udsapi.WithRemoteHost(deps.Remote),
		udsapi.WithComputers(deps.Computers),
		udsapi.WithSessionCreateRegistry(deps.CreateRegistry),
		udsapi.WithCredentials(deps.Credentials),
		udsapi.WithCredentialSources(deps.CredentialSources),
		udsapi.WithSessionMoveCoordinator(deps.MoveCoordinator),
		udsapi.WithProviderProxyService(deps.ProviderProxy),
		udsapi.WithProviderUsageService(deps.ProviderUsage),
		udsapi.WithProviderAdapterService(deps.ProviderAdapters),
		udsapi.WithContextWindowResolver(sessionContextWindowResolver{catalog: deps.ModelCatalog}),
		udsapi.WithMarketplaceCatalogService(deps.MarketplaceCatalog),
		udsapi.WithVoiceModelStore(deps.VoiceModels),
		udsapi.WithAgentContext(deps.AgentContext),
		udsapi.WithSoulAuthoring(deps.SoulAuthoring),
		udsapi.WithAgentMemory(deps.AgentMemory),
		udsapi.WithSoulRefresher(deps.SoulRefresher),
		udsapi.WithHeartbeatAuthoring(deps.HeartbeatAuthor),
		udsapi.WithHeartbeatStatus(deps.HeartbeatStatus),
		udsapi.WithHeartbeatWake(deps.HeartbeatWake),
		udsapi.WithAgentInstances(deps.AgentInstances),
		udsapi.WithSessionHealthReader(deps.SessionHealth),
		udsapi.WithHeartbeatWakeEventReader(deps.WakeEvents),
		udsapi.WithRolesStatusProvider(deps.Roles),
		udsapi.WithSkillsRegistry(deps.SkillsRegistry),
		udsapi.WithSkillResourceSyncer(deps.SkillResources),
	}
	if deps.Now != nil {
		options = append(options, udsapi.WithNow(deps.Now))
	}
	options = append(options, udsSessionServiceOptions(deps)...)
	options = append(options, udsRuntimeOptions(deps)...)
	return append(options, udsRemoteAccessOptions(deps)...)
}

// udsSessionServiceOptions connects the services that read or control sessions beside the manager.
func udsSessionServiceOptions(deps *RuntimeDeps) []udsapi.Option {
	return []udsapi.Option{
		udsapi.WithSubagentService(deps.Subagents),
		udsapi.WithSessionMonitorService(deps.SessionMonitors),
		udsapi.WithSessionProcessService(deps.SessionProcesses),
		udsapi.WithSessionComponentService(deps.SessionComponents),
		udsapi.WithSessionSearchIndex(deps.SessionSearchIndex),
		udsapi.WithSessionPanels(deps.SessionPanels),
		udsapi.WithSessionChangesReader(deps.SessionChanges),
	}
}

func udsRuntimeOptions(deps *RuntimeDeps) []udsapi.Option {
	return []udsapi.Option{
		udsapi.WithBrowser(deps.Browser),
		udsapi.WithBrowserLogins(deps.BrowserLogins),
		udsapi.WithRuntimeMemorySnapshotSource(deps.RuntimeMemory),
		udsapi.WithHostLoadSnapshotSource(deps.HostLoad),
		udsapi.WithTelemetryStatus(deps.TelemetryStatus),
		udsapi.WithHeldSources(deps.HeldSources),
		udsapi.WithDeadEntitySource(deps.DeadEntities),
		udsapi.WithExtensionService(deps.Extensions),
		udsapi.WithHostedMCP(deps.HostedMCP),
		udsapi.WithMCPHostAPI(deps.MCPHostAPI),
		udsapi.WithOpenAPIDocument(runtimeOpenAPIDocument),
	}
}

func httpRemoteAccessOptions(deps *RuntimeDeps) []httpapi.Option {
	options := []httpapi.Option{httpapi.WithDelegationPeer(deps.DelegationPeer)}
	options = append(options, httpapi.WithMigrationNoticeStore(deps.MigrationNotices))
	if deps.Ingress != nil {
		options = append(options, httpapi.WithIngressService(deps.Ingress))
	}
	if deps.AppTokens != nil {
		options = append(options,
			httpapi.WithAppTokenManager(deps.AppTokens),
			httpapi.WithAppTokenAuth(deps.AppTokens, appAccessPolicy()),
		)
	}
	return options
}

func udsRemoteAccessOptions(deps *RuntimeDeps) []udsapi.Option {
	options := []udsapi.Option{}
	options = append(options, udsapi.WithMigrationNoticeStore(deps.MigrationNotices))
	if deps.Ingress != nil {
		options = append(options, udsapi.WithIngressService(deps.Ingress))
	}
	if deps.AppTokens != nil {
		options = append(options, udsapi.WithAppTokenManager(deps.AppTokens))
	}
	return options
}

func httpProjectFileOptions(deps *RuntimeDeps) []httpapi.Option {
	return []httpapi.Option{
		httpapi.WithFileTreeReader(deps.FileTree),
		httpapi.WithSessionChangesReader(deps.SessionChanges),
	}
}
