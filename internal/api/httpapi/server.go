package httpapi

import (
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/agentimport"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/firsttask"

	"github.com/compozy/compozy/internal/sessionpanel"

	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/sessionmove"

	"github.com/compozy/compozy/internal/agentmemory"

	"github.com/compozy/compozy/internal/session"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/ginutil"
	"github.com/compozy/compozy/internal/cmdpalette"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/doctor"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/voice/localmodel"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

const (
	serverLocalhostKey       = "localhost"
	defaultPollInterval      = 100 * time.Millisecond
	defaultReadHeaderTimeout = 5 * time.Second
	defaultReadTimeout       = 30 * time.Second
	defaultIdleTimeout       = 60 * time.Second
)

// Option customizes HTTP server construction.
type Option func(*Server)

// Server exposes the daemon API over TCP HTTP.
type Server struct {
	mu sync.Mutex

	homePaths             compozyconfig.HomePaths
	config                compozyconfig.Config
	configSet             bool
	host                  string
	port                  int
	portSet               bool
	logger                *slog.Logger
	startedAt             time.Time
	now                   func() time.Time
	pollInterval          time.Duration
	sessions              core.SessionManager
	drainController       core.DaemonDrainController
	subagents             session.SubagentService
	sessionMonitors       core.SessionMonitorService
	sessionProcesses      core.SessionProcessService
	sessionComponents     core.SessionComponentService
	sessionSearchIndex    core.SessionSearchIndexService
	componentImages       ComponentImageLimits
	sessionCatalog        core.SessionCatalog
	skillExposureStore    store.SkillExposureRepository
	skillExposureEvents   store.EventSummaryStore
	scheduler             core.SchedulerService
	finishedSessions      core.FinishedSessionSummarizer
	observer              core.Observer
	schemaStreams         core.SchemaStreamStatusReader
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
	agentInstances        *core.AgentInstanceAPI
	sessionHealth         core.SessionHealthReader
	wakeEvents            core.HeartbeatWakeEventReader
	skillsRegistry        core.SkillsRegistry
	skillResources        core.SkillResourceSyncer
	runtimeMemory         doctor.RuntimeMemorySnapshotSource
	hostLoad              doctor.HostLoadSnapshotSource
	telemetryStatus       core.TelemetryStatusSource
	heldSources           core.HeldSourceReader
	deadEntities          doctor.DeadEntitySource
	agentLoader           core.AgentLoader
	resourceAuth          []gin.HandlerFunc
	httpExtendedServices

	engine         *gin.Engine
	routeTemplates []string
	handlers       *Handlers
	staticSource   string
	generation     *serverGeneration
	state          serverState
	actualPort     int

	onProviderAuthSuccess func()
	providerAuthVerdicts  *authproviders.AuthVerdicts
}

// WithSupportBundleService injects the daemon-owned support bundle operation service.
func WithSupportBundleService(service core.SupportBundleService) Option {
	return func(server *Server) {
		server.supportBundles = service
	}
}

// WithToolRegistry injects the executable tool registry.
func WithToolRegistry(registry core.ToolRegistry) Option {
	return func(server *Server) {
		server.tools = registry
	}
}

// WithToolsetRegistry injects the named toolset projection registry.
func WithToolsetRegistry(registry core.ToolsetRegistry) Option {
	return func(server *Server) {
		server.toolsets = registry
	}
}

// WithSettingsService injects the daemon-owned settings service.
func WithSettingsService(service core.SettingsService) Option {
	return func(server *Server) {
		server.settings = service
	}
}

// WithSettingsRestartController injects the daemon-owned restart action surface for settings handlers.
func WithSettingsRestartController(controller core.SettingsRestartController) Option {
	return func(server *Server) {
		server.settingsRestart = controller
	}
}

// WithSettingsUpdateController injects the daemon-owned update status surface for settings handlers.
func WithSettingsUpdateController(controller core.SettingsUpdateController) Option {
	return func(server *Server) {
		server.settingsUpdate = controller
	}
}

// WithVaultService injects the daemon-owned vault control surface.
func WithVaultService(service core.VaultService) Option {
	return func(server *Server) {
		server.vault = service
	}
}

// WithWorkspaceResolver injects the runtime workspace resolver/service.
func WithWorkspaceResolver(workspaces core.WorkspaceService) Option {
	return func(server *Server) {
		server.workspaces = workspaces
	}
}

// WithWorktreeService injects the workspace-scoped worktree service.
func WithWorktreeService(worktrees core.WorktreeService) Option {
	return func(server *Server) {
		server.worktrees = worktrees
	}
}

// WithWorkspaceAccessPolicy injects the cross-workspace decision policy.
func WithWorkspaceAccessPolicy(policy workspaceaccess.Policy) Option {
	return func(server *Server) {
		server.workspaceAccess = policy
	}
}

func WithAgentImports(service *agentimport.Service) Option {
	return func(server *Server) { server.agentImports = service }
}
func WithFirstTasks(service *firsttask.Service) Option {
	return func(server *Server) { server.firstTasks = service }
}

// WithOnboardingStore injects the first-run onboarding completion store.
func WithOnboardingStore(store core.OnboardingStore) Option {
	return func(server *Server) {
		server.onboarding = store
	}
}

// WithSkillsRegistry injects the skills registry surfaced by the daemon.
func WithSkillsRegistry(registry core.SkillsRegistry) Option {
	return func(server *Server) {
		server.skillsRegistry = registry
	}
}

// WithSkillResourceSyncer injects the resource-backed skill syncer surfaced by the daemon.
func WithSkillResourceSyncer(syncer core.SkillResourceSyncer) Option {
	return func(server *Server) {
		server.skillResources = syncer
	}
}

// WithAgentContext injects the bounded agent situation context service.
func WithAgentContext(service core.AgentContextService) Option {
	return func(server *Server) {
		server.agentContext = service
	}
}

// WithFinishedSessionSummarizer injects daily finished-session summary reads.
func WithFinishedSessionSummarizer(summarizer core.FinishedSessionSummarizer) Option {
	return func(server *Server) { server.finishedSessions = summarizer }
}

// WithRolesStatusProvider injects the effective role configuration reader.
func WithRolesStatusProvider(provider core.RolesStatusProvider) Option {
	return func(server *Server) {
		server.roles = provider
	}
}

// WithSessionHealthReader injects the metadata-only session health reader.
func WithSessionHealthReader(reader core.SessionHealthReader) Option {
	return func(server *Server) {
		server.sessionHealth = reader
	}
}

// WithAgentLoader overrides agent definition loading.
func WithAgentLoader(loader core.AgentLoader) Option {
	return func(server *Server) {
		server.agentLoader = loader
	}
}

// WithResourceService injects the shared operator-facing desired-state resource service.
func WithResourceService(service core.ResourceService) Option {
	return func(server *Server) {
		server.resources = service
	}
}

// WithResourceOperatorAuth gates HTTP resource routes behind explicit operator auth middleware.
func WithResourceOperatorAuth(middleware ...gin.HandlerFunc) Option {
	return func(server *Server) {
		server.resourceAuth = append([]gin.HandlerFunc(nil), middleware...)
	}
}

// WithExtensionService injects daemon-backed extension management handlers.
func WithExtensionService(service ExtensionService) Option {
	return func(server *Server) {
		server.extensions = service
	}
}

// WithEngine overrides the Gin engine used by the server, mainly for tests.
func WithEngine(engine *gin.Engine) Option {
	return func(server *Server) {
		server.engine = engine
	}
}

// New constructs an HTTP API server.
func New(opts ...Option) (*Server, error) {
	homePaths, err := compozyconfig.ResolveHomePaths()
	if err != nil {
		return nil, fmt.Errorf("httpapi: resolve home paths: %w", err)
	}

	server := newDefaultServer(homePaths)
	applyOptions(server, opts)
	if err := server.finalize(); err != nil {
		return nil, err
	}

	staticSource, err := newStaticFS()
	if err != nil {
		return nil, fmt.Errorf("httpapi: load frontend bundle: %w", err)
	}
	server.ensureEngine()
	server.staticSource = staticSource.source
	server.handlers = newHandlers(server.handlerConfig(staticSource.fs))
	server.handlers.NativeApps = server.nativeApps
	server.handlers.Browser = server.browser
	server.handlers.BrowserLogins = server.browserLogins
	ginutil.QuietDebug(func() {
		RegisterRoutes(server.engine, server.handlers)
	})
	server.routeTemplates = ginutil.RouteTemplates(server.engine)

	return server, nil
}

// WithProviderAuthVerdicts shares the daemon's last live provider sign-in verdicts.
func WithProviderAuthVerdicts(verdicts *authproviders.AuthVerdicts) Option {
	return func(server *Server) {
		server.providerAuthVerdicts = verdicts
	}
}

// WithProviderAuthSuccess observes a successful live authentication probe.
func WithProviderAuthSuccess(callback func()) Option {
	return func(server *Server) {
		server.onProviderAuthSuccess = callback
	}
}

// WithSkillExposureStore injects the durable skill exposure projection and ledger.
func WithSkillExposureStore(repository store.SkillExposureRepository, events store.EventSummaryStore) Option {
	return func(server *Server) { server.skillExposureStore = repository; server.skillExposureEvents = events }
}

// WithSoulAuthoring injects the managed Soul authoring surface.
func WithSoulAuthoring(service core.SoulAuthoringService) Option {
	return func(server *Server) {
		server.soulAuthoring = service
	}
}

// WithSoulRefresher injects the session Soul refresh surface.
func WithSoulRefresher(service core.SoulRefresher) Option {
	return func(server *Server) {
		server.soulRefresher = service
	}
}

// WithHeartbeatAuthoring injects the managed Heartbeat authoring surface.
func WithHeartbeatAuthoring(service core.HeartbeatAuthoringService) Option {
	return func(server *Server) {
		server.heartbeatAuthor = service
	}
}

// WithHeartbeatStatus injects the Heartbeat status/read surface.
func WithHeartbeatStatus(service core.HeartbeatStatusService) Option {
	return func(server *Server) {
		server.heartbeatStatus = service
	}
}

// WithHeartbeatWake injects the manual Heartbeat wake surface.
func WithHeartbeatWake(service core.HeartbeatWakeService) Option {
	return func(server *Server) {
		server.heartbeatWake = service
	}
}

// WithHeartbeatWakeEventReader injects the retained Heartbeat wake audit reader.
func WithHeartbeatWakeEventReader(reader core.HeartbeatWakeEventReader) Option {
	return func(server *Server) {
		server.wakeEvents = reader
	}
}

func WithAgentInstances(api *core.AgentInstanceAPI) Option {
	return func(server *Server) { server.agentInstances = api }
}
