package udsapi

func (s *Server) handlerConfig() *handlerConfig {
	config := s.handlerDependencies()
	s.configureSessionHandlers(config)
	config.sessionChanges = s.sessionChanges
	config.sessionPanels = s.sessionPanels
	config.telemetryStatus = s.telemetryStatus
	config.heldSources = s.heldSources
	config.ingress = s.ingress
	config.credentials = s.credentials
	config.credentialSources = s.credentialSources
	config.moveCoordinator = s.moveCoordinator
	config.migrationNotices = s.migrationNotices
	return config
}

func (s *Server) configureSessionHandlers(config *handlerConfig) {
	config.sessions = s.sessions
	config.drainController = s.drainController
	config.sessionMonitors = s.sessionMonitors
	config.sessionProcesses = s.sessionProcesses
	config.sessionComponents = s.sessionComponents
	config.sessionSearchIndex = s.sessionSearchIndex
	config.sessionCatalog = s.sessionCatalog
}

func (s *Server) handlerDependencies() *handlerConfig {
	return &handlerConfig{
		subagents:             s.subagents,
		skillExposureStore:    s.skillExposureStore,
		skillExposureEvents:   s.skillExposureEvents,
		scheduler:             s.scheduler,
		finishedSessions:      s.finishedSessions,
		observer:              s.observer,
		schemaStreams:         s.schemaStreams,
		resources:             s.resources,
		windowManager:         s.windowManager,
		terminal:              s.terminal,
		automation:            s.automation,
		loops:                 s.loops,
		profiles:              s.profiles,
		supportBundles:        s.supportBundles,
		tools:                 s.tools,
		toolArtifacts:         s.toolArtifacts,
		sessionAttachments:    s.sessionAttachments,
		sessionFiles:          s.sessionFiles,
		fileTree:              s.fileTree,
		toolsets:              s.toolsets,
		toolApprovals:         s.toolApprovals,
		approvalGrants:        s.approvalGrants,
		approvalCoordinator:   s.approvalCoordinator,
		cmdPalette:            s.cmdPalette,
		clarify:               s.clarify,
		settings:              s.settings,
		settingsRestart:       s.settingsRestart,
		settingsUpdate:        s.settingsUpdate,
		vault:                 s.vault,
		workspaces:            s.workspaces,
		worktrees:             s.worktrees,
		workspaceAccess:       s.workspaceAccess,
		onboarding:            s.onboarding,
		agentImports:          s.agentImports,
		firstTasks:            s.firstTasks,
		agentCatalog:          s.agentCatalog,
		agentSync:             s.agentSync,
		contextWindowResolver: s.contextWindowResolver,
		modelCatalog:          s.modelCatalog,
		account:               s.account, remote: s.remote, computers: s.computers,
		providerProxy:         s.providerProxy,
		providerUsage:         s.providerUsage,
		providerAdapters:      s.providerAdapters,
		marketplaceCatalog:    s.marketplaceCatalog,
		voiceModels:           s.voiceModels,
		agentContext:          s.agentContext,
		soulAuthoring:         s.soulAuthoring,
		agentMemory:           s.agentMemory,
		soulHistoryPurger:     s.soulHistoryPurger,
		soulRefresher:         s.soulRefresher,
		heartbeatAuthor:       s.heartbeatAuthor,
		heartbeatPurger:       s.heartbeatPurger,
		heartbeatStatus:       s.heartbeatStatus,
		heartbeatWake:         s.heartbeatWake,
		agentInstances:        s.agentInstances,
		sessionHealth:         s.sessionHealth,
		wakeEvents:            s.wakeEvents,
		roles:                 s.roles,
		skillsRegistry:        s.skillsRegistry,
		skillResources:        s.skillResources,
		runtimeMemory:         s.runtimeMemory,
		hostLoad:              s.hostLoad,
		deadEntities:          s.deadEntities,
		appTokens:             s.appTokens,
		openAPI:               s.openAPI,
		homePaths:             s.homePaths,
		config:                s.config,
		logger:                s.logger,
		startedAt:             s.startedAt,
		now:                   s.now,
		pollInterval:          s.pollInterval,
		agentLoader:           s.agentLoader,
		extensions:            s.extensions,
		hostedMCP:             s.hostedMCP,
		mcpHostAPI:            s.mcpHostAPI,
		onProviderAuthSuccess: s.onProviderAuthSuccess,
		providerAuthVerdicts:  s.providerAuthVerdicts,
	}
}
