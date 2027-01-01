package httpapi

import (
	"io/fs"

	"github.com/gin-gonic/gin"
)

func (s *Server) handlerConfig(staticFS fs.FS) *handlerConfig {
	config := s.handlerDependencies()
	config.sessionChanges = s.sessionChanges
	config.componentImages = s.componentImages
	config.telemetryStatus = s.telemetryStatus
	config.heldSources = s.heldSources
	config.ingress = s.ingress
	config.migrationNotices = s.migrationNotices
	config.staticFS = staticFS
	config.boundHost = s.host
	config.httpPort = s.port
	config.resourceAuth = append([]gin.HandlerFunc(nil), s.resourceAuth...)
	return &config
}

func (s *Server) handlerDependencies() handlerConfig {
	config := handlerConfig{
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
		sessionPanels:         s.sessionPanels,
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
		remote:                s.remote,
		computers:             s.computers,
		moveCoordinator:       s.moveCoordinator,
		voiceModels:           s.voiceModels,
		agentContext:          s.agentContext,
		roles:                 s.roles,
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
		skillsRegistry:        s.skillsRegistry,
		skillResources:        s.skillResources,
		runtimeMemory:         s.runtimeMemory,
		hostLoad:              s.hostLoad,
		deadEntities:          s.deadEntities,
		appTokens:             s.appTokens,
		openAPI:               s.openAPI,
		ingressLimiter:        s.ingressLimiter,
		homePaths:             s.homePaths,
		config:                s.config,
		logger:                s.logger,
		startedAt:             s.startedAt,
		now:                   s.now,
		pollInterval:          s.pollInterval,
		agentLoader:           s.agentLoader,
		extensions:            s.extensions,
	}
	s.applyProviderHandlerDependencies(&config)
	s.applySessionHandlerDependencies(&config)
	return config
}

func (s *Server) applyProviderHandlerDependencies(config *handlerConfig) {
	config.account = s.account
	config.credentials = s.credentials
	config.credentialSources = s.credentialSources
	config.providerProxy = s.providerProxy
	config.providerUsage = s.providerUsage
	config.providerAdapters = s.providerAdapters
	config.marketplaceCatalog = s.marketplaceCatalog
	config.onProviderAuthSuccess = s.onProviderAuthSuccess
	config.providerAuthVerdicts = s.providerAuthVerdicts
}

func (s *Server) applySessionHandlerDependencies(config *handlerConfig) {
	config.sessions = s.sessions
	config.drainController = s.drainController
	config.subagents = s.subagents
	config.sessionMonitors = s.sessionMonitors
	config.sessionProcesses = s.sessionProcesses
	config.sessionComponents = s.sessionComponents
	config.sessionSearchIndex = s.sessionSearchIndex
	config.sessionCatalog = s.sessionCatalog
}
