package httpapi

import (
	"io/fs"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/agentimport"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/firsttask"

	"github.com/compozy/compozy/internal/sessionpanel"

	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/ingress"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/sessionmove"

	"github.com/compozy/compozy/internal/agentmemory"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/cmdpalette"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/doctor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/voice/localmodel"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

const (
	handlersLocalhostKey        = "localhost"
	defaultIngressRequestLimit  = 60
	defaultIngressRequestWindow = time.Minute
)

type handlerConfig struct {
	agentInstances        *core.AgentInstanceAPI
	sessions              core.SessionManager
	drainController       core.DaemonDrainController
	subagents             session.SubagentService
	sessionMonitors       core.SessionMonitorService
	sessionProcesses      core.SessionProcessService
	sessionComponents     core.SessionComponentService
	sessionSearchIndex    core.SessionSearchIndexService
	sessionCatalog        core.SessionCatalog
	skillExposureStore    store.SkillExposureRepository
	skillExposureEvents   store.EventSummaryStore
	scheduler             core.SchedulerService
	finishedSessions      core.FinishedSessionSummarizer
	observer              core.Observer
	schemaStreams         core.SchemaStreamStatusReader
	resources             core.ResourceService
	windowManager         core.WindowManagerProvider
	terminal              core.TerminalProvider
	automation            core.AutomationManager
	loops                 core.LoopService
	profiles              core.ProfileService
	supportBundles        core.SupportBundleService
	tools                 core.ToolRegistry
	toolArtifacts         toolspkg.ToolArtifactStore
	sessionAttachments    core.SessionAttachmentStore
	sessionFiles          core.SessionFileSearcher
	fileTree              core.FileTreeReader
	sessionChanges        core.SessionChangesReader
	toolsets              core.ToolsetRegistry
	toolApprovals         core.ToolApprovalIssuer
	approvalGrants        core.ToolApprovalGrantService
	approvalCoordinator   toolspkg.ApprovalCoordinator
	sessionPanels         *sessionpanel.Service
	cmdPalette            cmdpalette.Registry
	clarify               toolspkg.ClarifyBroker
	settings              core.SettingsService
	settingsRestart       core.SettingsRestartController
	settingsUpdate        core.SettingsUpdateController
	vault                 core.VaultService
	workspaces            core.WorkspaceService
	worktrees             core.WorktreeService
	workspaceAccess       workspaceaccess.Policy
	onboarding            core.OnboardingStore
	agentImports          *agentimport.Service
	firstTasks            *firsttask.Service
	agentCatalog          core.AgentCatalog
	agentSync             core.AgentDefinitionSync
	contextWindowResolver core.ContextWindowResolver
	modelCatalog          core.ModelCatalogService
	account               core.AccountService
	remote                core.RemoteHostService
	computers             core.ComputersService
	credentials           *credential.Engine
	credentialSources     credential.Connections
	moveCoordinator       *sessionmove.Coordinator
	providerProxy         core.ProviderProxyService
	providerUsage         core.ProviderUsageService
	providerAdapters      core.ProviderAdapterService
	marketplaceCatalog    core.MarketplaceCatalogService
	voiceModels           *localmodel.Store
	agentContext          core.AgentContextService
	roles                 core.RolesStatusProvider
	soulAuthoring         core.SoulAuthoringService
	agentMemory           *agentmemory.Store
	soulHistoryPurger     core.SoulHistoryPurger
	soulRefresher         core.SoulRefresher
	heartbeatAuthor       core.HeartbeatAuthoringService
	heartbeatPurger       core.HeartbeatHistoryPurger
	heartbeatStatus       core.HeartbeatStatusService
	heartbeatWake         core.HeartbeatWakeService
	sessionHealth         core.SessionHealthReader
	wakeEvents            core.HeartbeatWakeEventReader
	skillsRegistry        core.SkillsRegistry
	skillResources        core.SkillResourceSyncer
	runtimeMemory         doctor.RuntimeMemorySnapshotSource
	hostLoad              doctor.HostLoadSnapshotSource
	telemetryStatus       core.TelemetryStatusSource
	heldSources           core.HeldSourceReader
	deadEntities          doctor.DeadEntitySource
	appTokens             core.AppTokenManager
	openAPI               *core.OpenAPIDocument
	ingress               core.IngressService
	migrationNotices      core.MigrationNoticeStore
	ingressLimiter        *ingress.DeliveryLimiter
	componentImages       ComponentImageLimits
	staticFS              fs.FS
	homePaths             compozyconfig.HomePaths
	config                compozyconfig.Config
	boundHost             string
	logger                *slog.Logger
	startedAt             time.Time
	now                   func() time.Time
	pollInterval          time.Duration
	agentLoader           core.AgentLoader
	httpPort              int
	resourceAuth          []gin.HandlerFunc
	extensions            ExtensionService

	onProviderAuthSuccess func()
	providerAuthVerdicts  *authproviders.AuthVerdicts
}

// Handlers expose request/response and SSE endpoints for the Compozy API.
type Handlers struct {
	*core.BaseHandlers
	staticFS        fs.FS
	hostedCloudMeta []byte
	hostedAssets    *compressedAssets
	resourceAuth    []gin.HandlerFunc
	Extensions      ExtensionService
	boundHost       string
	ingressLimiter  *ingress.DeliveryLimiter
	componentImages ComponentImageLimits
}

func newHandlers(cfg *handlerConfig) *Handlers {
	if cfg == nil {
		cfg = &handlerConfig{}
	}

	if cfg.pollInterval <= 0 {
		cfg.pollInterval = defaultPollInterval
	}
	if cfg.httpPort <= 0 {
		cfg.httpPort = cfg.config.HTTP.Port
	}
	boundHost := handlerBoundHost(cfg)
	ingressLimiter := cfg.ingressLimiter
	if ingressLimiter == nil {
		ingressLimiter = ingress.NewDeliveryLimiter(
			defaultIngressRequestLimit,
			defaultIngressRequestWindow,
			func() time.Time { return time.Now().UTC() },
		)
	}
	return &Handlers{
		BaseHandlers:    core.NewBaseHandlers(coreHandlerConfig(cfg, boundHost)),
		staticFS:        cfg.staticFS,
		resourceAuth:    append([]gin.HandlerFunc(nil), cfg.resourceAuth...),
		Extensions:      cfg.extensions,
		boundHost:       boundHost,
		ingressLimiter:  ingressLimiter,
		componentImages: cfg.componentImages,
	}
}

func coreHandlerConfig(cfg *handlerConfig, boundHost string) *core.BaseHandlerConfig {
	config := coreHandlerDependencies(cfg)
	applySessionServices(config, cfg)

	coreConfig := cfg.config
	coreConfig.HTTP.Host = boundHost
	config.TransportName = "httpapi"
	config.MaskInternalErrors = true
	config.IncludeSessionWorkspaceInSSE = true
	config.SkillExposures = cfg.skillExposureStore
	config.SkillExposureEvents = cfg.skillExposureEvents
	config.TelemetryStatus = cfg.telemetryStatus
	config.HeldSources = cfg.heldSources
	config.ProviderAdapters = cfg.providerAdapters
	config.Config = coreConfig
	config.Logger = cfg.logger
	config.StartedAt = cfg.startedAt
	config.Now = cfg.now
	config.PollInterval = cfg.pollInterval
	config.HTTPPort = cfg.httpPort
	return config
}

func coreHandlerDependencies(cfg *handlerConfig) *core.BaseHandlerConfig {
	return &core.BaseHandlerConfig{
		SoulAuthoring:          cfg.soulAuthoring,
		AgentMemory:            cfg.agentMemory,
		SoulHistoryPurger:      cfg.soulHistoryPurger,
		SoulRefresher:          cfg.soulRefresher,
		HeartbeatAuthoring:     cfg.heartbeatAuthor,
		HeartbeatHistoryPurger: cfg.heartbeatPurger,
		HeartbeatStatus:        cfg.heartbeatStatus,
		AgentInstances:         cfg.agentInstances,
		HeartbeatWake:          cfg.heartbeatWake,
		HeartbeatWakeEvents:    cfg.wakeEvents,
		Sessions:               cfg.sessions,
		SessionAcceptance:      sessionAcceptanceManager(cfg.sessions),
		DrainController:        cfg.drainController,
		SessionCatalog:         cfg.sessionCatalog,
		Scheduler:              cfg.scheduler,
		FinishedSessions:       cfg.finishedSessions,
		Observer:               cfg.observer,
		SchemaStreams:          cfg.schemaStreams,
		Resources:              cfg.resources,
		WindowManager:          cfg.windowManager,
		Terminal:               cfg.terminal,
		Extensions:             cfg.extensions,
		Automation:             cfg.automation,
		Loops:                  cfg.loops,
		Profiles:               cfg.profiles,
		SupportBundles:         cfg.supportBundles,
		Tools:                  cfg.tools,
		ToolArtifacts:          cfg.toolArtifacts,
		SessionAttachments:     cfg.sessionAttachments,
		SessionFiles:           cfg.sessionFiles,
		FileTree:               cfg.fileTree,
		Toolsets:               cfg.toolsets,
		ToolApprovals:          cfg.toolApprovals,
		ApprovalGrants:         cfg.approvalGrants,
		ApprovalCoordinator:    cfg.approvalCoordinator,
		CmdPalette:             cfg.cmdPalette,
		Clarify:                cfg.clarify,
		OnProviderAuthSuccess:  cfg.onProviderAuthSuccess,
		ProviderAuthVerdicts:   cfg.providerAuthVerdicts,
		Settings:               cfg.settings,
		SettingsRestart:        cfg.settingsRestart,
		SettingsUpdate:         cfg.settingsUpdate,
		Vault:                  cfg.vault,
		Workspaces:             cfg.workspaces,
		Worktrees:              cfg.worktrees,
		WorkspaceAccess:        cfg.workspaceAccess,
		Onboarding:             cfg.onboarding,
		AgentImports:           cfg.agentImports,
		FirstTasks:             cfg.firstTasks,
		AgentCatalog:           cfg.agentCatalog,
		AgentDefinitionSync:    cfg.agentSync,
		ContextWindowResolver:  cfg.contextWindowResolver,
		ModelCatalog:           cfg.modelCatalog,
		Account:                cfg.account,
		Remote:                 cfg.remote,
		Computers:              cfg.computers,
		Credentials:            cfg.credentials,
		CredentialSources:      cfg.credentialSources,
		MoveCoordinator:        cfg.moveCoordinator,
		ProviderProxy:          cfg.providerProxy,
		ProviderUsage:          cfg.providerUsage,
		MarketplaceCatalog:     cfg.marketplaceCatalog,
		VoiceModels:            cfg.voiceModels,
		AgentContextService:    cfg.agentContext,
		Roles:                  cfg.roles,
		SessionHealth:          cfg.sessionHealth,
		SkillsRegistry:         cfg.skillsRegistry,
		SkillResources:         cfg.skillResources,
		RuntimeMemory:          cfg.runtimeMemory,
		HostLoad:               cfg.hostLoad,
		DeadEntities:           cfg.deadEntities,
		AppTokens:              cfg.appTokens,
		OpenAPI:                cfg.openAPI,
		Ingress:                cfg.ingress,
		MigrationNotices:       cfg.migrationNotices,
		HomePaths:              cfg.homePaths,
		AgentLoader:            cfg.agentLoader,
	}
}

// applySessionServices connects the services that read or control sessions beside the session manager.
func applySessionServices(config *core.BaseHandlerConfig, cfg *handlerConfig) {
	config.Subagents = cfg.subagents
	config.SessionMonitors = cfg.sessionMonitors
	config.SessionProcesses = cfg.sessionProcesses
	config.SessionComponents = cfg.sessionComponents
	config.SessionSearchIndex = cfg.sessionSearchIndex
	config.SessionPanels = cfg.sessionPanels
	config.SessionChanges = cfg.sessionChanges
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

func (h *Handlers) setHTTPPort(port int) {
	if h != nil && h.BaseHandlers != nil {
		h.SetHTTPPort(port)
	}
}

func (h *Handlers) resourceAuthMiddleware() []gin.HandlerFunc {
	if h == nil || len(h.resourceAuth) == 0 {
		return nil
	}
	return append([]gin.HandlerFunc(nil), h.resourceAuth...)
}

func (h *Handlers) privilegedMutationGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetString(appTokenOriginKey) != "" {
			core.RespondAppTokenError(c, apptoken.ErrRouteForbidden, true)
			return
		}
		c.Next()
	}
}
