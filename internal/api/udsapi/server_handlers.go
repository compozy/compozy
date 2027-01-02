package udsapi

import (
	core "github.com/compozy/compozy/internal/api/core"
)

func newHandlers(cfg *handlerConfig) *Handlers {
	if cfg == nil {
		cfg = &handlerConfig{}
	}

	if cfg.pollInterval <= 0 {
		cfg.pollInterval = defaultPollInterval
	}

	return &Handlers{
		BaseHandlers: core.NewBaseHandlers(udsCoreHandlerConfig(cfg)),
		Extensions:   cfg.extensions,
		HostedMCP:    cfg.hostedMCP,
		MCPHostAPI:   cfg.mcpHostAPI,
	}
}

func udsCoreHandlerConfig(cfg *handlerConfig) *core.BaseHandlerConfig {
	base := &core.BaseHandlerConfig{
		TransportName:                "udsapi",
		IncludeSessionWorkspaceInSSE: true,
		Subagents:                    cfg.subagents,
		Scheduler:                    cfg.scheduler,
		FinishedSessions:             cfg.finishedSessions,
		Observer:                     cfg.observer,
		SchemaStreams:                cfg.schemaStreams,
		Resources:                    cfg.resources,
		WindowManager:                cfg.windowManager,
		Terminal:                     cfg.terminal,
		Extensions:                   cfg.extensions,
		Automation:                   cfg.automation,
		Loops:                        cfg.loops,
		Profiles:                     cfg.profiles,
		SupportBundles:               cfg.supportBundles,
		Tools:                        cfg.tools,
		ToolArtifacts:                cfg.toolArtifacts,
		SessionAttachments:           cfg.sessionAttachments,
		SessionFiles:                 cfg.sessionFiles,
		FileTree:                     cfg.fileTree,
		Toolsets:                     cfg.toolsets,
		ToolApprovals:                cfg.toolApprovals,
		ApprovalGrants:               cfg.approvalGrants,
		ApprovalCoordinator:          cfg.approvalCoordinator,
		CmdPalette:                   cfg.cmdPalette,
		Clarify:                      cfg.clarify,
		Settings:                     cfg.settings,
		SettingsRestart:              cfg.settingsRestart,
		SettingsUpdate:               cfg.settingsUpdate,
		Vault:                        cfg.vault,
		Workspaces:                   cfg.workspaces,
		Worktrees:                    cfg.worktrees,
		WorkspaceAccess:              cfg.workspaceAccess,
		Onboarding:                   cfg.onboarding,
		AgentImports:                 cfg.agentImports,
		FirstTasks:                   cfg.firstTasks,
		AgentCatalog:                 cfg.agentCatalog,
		AgentDefinitionSync:          cfg.agentSync,
		ContextWindowResolver:        cfg.contextWindowResolver,
		ModelCatalog:                 cfg.modelCatalog,
		Account:                      cfg.account,
		Remote:                       cfg.remote,
		ProviderProxy:                cfg.providerProxy,
		ProviderUsage:                cfg.providerUsage,
		ProviderAdapters:             cfg.providerAdapters,
		MarketplaceCatalog:           cfg.marketplaceCatalog,
		VoiceModels:                  cfg.voiceModels,
		AgentContextService:          cfg.agentContext,
		SoulAuthoring:                cfg.soulAuthoring,
		AgentMemory:                  cfg.agentMemory,
		SoulHistoryPurger:            cfg.soulHistoryPurger,
		SoulRefresher:                cfg.soulRefresher,
		HeartbeatAuthoring:           cfg.heartbeatAuthor,
		HeartbeatHistoryPurger:       cfg.heartbeatPurger,
		HeartbeatStatus:              cfg.heartbeatStatus,
		AgentInstances:               cfg.agentInstances,
		HeartbeatWake:                cfg.heartbeatWake,
		SessionHealth:                cfg.sessionHealth,
		HeartbeatWakeEvents:          cfg.wakeEvents,
		Roles:                        cfg.roles,
		SkillsRegistry:               cfg.skillsRegistry,
		SkillResources:               cfg.skillResources,
		SkillExposures:               cfg.skillExposureStore,
		SkillExposureEvents:          cfg.skillExposureEvents,
		RuntimeMemory:                cfg.runtimeMemory,
		HostLoad:                     cfg.hostLoad,
		DeadEntities:                 cfg.deadEntities,
		AppTokens:                    cfg.appTokens,
		OpenAPI:                      cfg.openAPI,
		HomePaths:                    cfg.homePaths,
		Config:                       cfg.config,
		Logger:                       cfg.logger,
		StartedAt:                    cfg.startedAt,
		Now:                          cfg.now,
		PollInterval:                 cfg.pollInterval,
		AgentLoader:                  cfg.agentLoader,
	}
	configureCoreSessionHandlers(cfg, base)
	return withHandlerServices(cfg, base)
}

func configureCoreSessionHandlers(cfg *handlerConfig, base *core.BaseHandlerConfig) {
	base.Sessions = cfg.sessions
	base.SessionAcceptance = sessionAcceptanceManager(cfg.sessions)
	base.DrainController = cfg.drainController
	base.SessionMonitors = cfg.sessionMonitors
	base.SessionProcesses = cfg.sessionProcesses
	base.SessionComponents = cfg.sessionComponents
	base.SessionSearchIndex = cfg.sessionSearchIndex
	base.SessionCatalog = cfg.sessionCatalog
}

func withHandlerServices(cfg *handlerConfig, base *core.BaseHandlerConfig) *core.BaseHandlerConfig {
	base.SessionChanges = cfg.sessionChanges
	base.SessionPanels = cfg.sessionPanels
	base.TelemetryStatus = cfg.telemetryStatus
	base.HeldSources = cfg.heldSources
	base.Ingress = cfg.ingress
	base.MigrationNotices = cfg.migrationNotices
	base.Computers = cfg.computers
	base.Credentials = cfg.credentials
	base.CredentialSources = cfg.credentialSources
	base.MoveCoordinator = cfg.moveCoordinator
	base.OnProviderAuthSuccess = cfg.onProviderAuthSuccess
	base.ProviderAuthVerdicts = cfg.providerAuthVerdicts
	return base
}

func sessionAcceptanceManager(manager core.SessionManager) core.SessionAcceptanceManager {
	accepted, ok := manager.(core.SessionAcceptanceManager)
	if !ok {
		return nil
	}
	return accepted
}

func (h *Handlers) setStreamDone(done <-chan struct{}) {
	if h != nil && h.BaseHandlers != nil {
		h.SetStreamDone(done)
	}
}
