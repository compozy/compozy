package core

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/agentimport"
	"github.com/compozy/compozy/internal/nativeapps"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/firsttask"

	"github.com/compozy/compozy/internal/sessionpanel"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/sessionmove"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/cmdpalette"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/doctor"
	"github.com/compozy/compozy/internal/projectfiles"
	"github.com/compozy/compozy/internal/projectfiles/changes"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/voice/localmodel"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/workspacefiles"
)

// BaseHandlerConfig configures a shared handler set for one transport.
type BaseHandlerConfig struct {
	AgentImports                 *agentimport.Service
	FirstTasks                   *firsttask.Service
	AgentInstances               *AgentInstanceAPI
	TransportName                string
	MaskInternalErrors           bool
	IncludeSessionWorkspaceInSSE bool
	Subagents                    session.SubagentService
	SessionMonitors              SessionMonitorService
	SessionProcesses             SessionProcessService
	SessionComponents            SessionComponentService
	SessionSearchIndex           SessionSearchIndexService
	Sessions                     SessionManager
	SessionAcceptance            SessionAcceptanceManager
	DrainController              DaemonDrainController
	SessionCatalog               SessionCatalog
	Observer                     Observer
	SchemaStreams                SchemaStreamStatusReader
	Resources                    ResourceService
	Extensions                   ExtensionService
	Tools                        ToolRegistry
	ToolArtifacts                toolspkg.ToolArtifactStore
	SessionAttachments           SessionAttachmentStore
	SessionFiles                 SessionFileSearcher
	FileTree                     FileTreeReader
	FileFinder                   projectfiles.Finder
	FileSearcher                 projectfiles.Searcher
	SessionChanges               SessionChangesReader
	Toolsets                     ToolsetRegistry
	ToolApprovals                ToolApprovalIssuer
	ApprovalCoordinator          toolspkg.ApprovalCoordinator
	ApprovalGrants               ToolApprovalGrantService
	CmdPalette                   cmdpalette.Registry
	SessionPanels                *sessionpanel.Service
	Clarify                      toolspkg.ClarifyBroker
	Automation                   AutomationManager
	Loops                        LoopService
	Scheduler                    SchedulerService
	FinishedSessions             FinishedSessionSummarizer
	Profiles                     ProfileService
	SupportBundles               SupportBundleService
	Settings                     SettingsService
	SettingsRestart              SettingsRestartController
	SettingsUpdate               SettingsUpdateController
	Vault                        VaultService
	Workspaces                   WorkspaceService
	Worktrees                    WorktreeService
	WorkspaceAccess              workspaceaccess.Policy
	WindowManager                WindowManagerProvider
	// EventStreamPingInterval spaces event stream pings and heartbeats; zero keeps the default.
	EventStreamPingInterval time.Duration
	// WindowManagerPingInterval spaces stream pings and heartbeat frames; zero keeps the default.
	WindowManagerPingInterval time.Duration
	Terminal                  TerminalProvider
	Onboarding                OnboardingStore
	AgentCatalog              AgentCatalog
	AgentDefinitionSync       AgentDefinitionSync
	// AgentMCPRecoveryTimeout bounds file restoration and catalog reconciliation. Nonpositive values use ten seconds.
	AgentMCPRecoveryTimeout time.Duration
	ContextWindowResolver   ContextWindowResolver
	ModelCatalog            ModelCatalogService
	ProviderProxy           ProviderProxyService
	ProviderUsage           ProviderUsageService
	ProviderAdapters        ProviderAdapterService
	MarketplaceCatalog      MarketplaceCatalogService
	// VoiceModels is the one on-device dictation model store; every handler set must share it.
	VoiceModels                 *localmodel.Store
	OnProviderAuthSuccess       func()
	ProviderAuthVerdicts        *authproviders.AuthVerdicts
	ProviderAuthRunner          authproviders.ProviderAuthCommandRunner
	ProviderAuthCommandResolver authproviders.ProviderAuthCommandResolver
	ProviderACPProbe            func(context.Context, acp.SessionInspectionRequest) error
	AgentContextService         AgentContextService
	SoulAuthoring               SoulAuthoringService
	AgentMemory                 *agentmemory.Store
	SoulHistoryPurger           SoulHistoryPurger
	SoulRefresher               SoulRefresher
	HeartbeatAuthoring          HeartbeatAuthoringService
	HeartbeatHistoryPurger      HeartbeatHistoryPurger
	HeartbeatStatus             HeartbeatStatusService
	HeartbeatWake               HeartbeatWakeService
	SessionHealth               SessionHealthReader
	HeartbeatWakeEvents         HeartbeatWakeEventReader
	Roles                       RolesStatusProvider
	SkillsRegistry              SkillsRegistry
	SkillResources              SkillResourceSyncer
	SkillExposures              store.SkillExposureRepository
	SkillExposureEvents         store.EventSummaryStore
	ActorContextResolver        ActorContextResolver
	RuntimeMemory               doctor.RuntimeMemorySnapshotSource
	HostLoad                    doctor.HostLoadSnapshotSource
	DeadEntities                doctor.DeadEntitySource
	TelemetryStatus             TelemetryStatusSource
	HeldSources                 HeldSourceReader
	AppTokens                   AppTokenManager
	OpenAPI                     *OpenAPIDocument
	Account                     AccountService
	Remote                      RemoteHostService
	Computers                   ComputersService
	Credentials                 *credential.Engine
	CredentialSources           credential.Connections
	MoveCoordinator             *sessionmove.Coordinator
	Ingress                     IngressService
	MigrationNotices            MigrationNoticeStore
	HomePaths                   compozyconfig.HomePaths
	Config                      compozyconfig.Config
	Logger                      *slog.Logger
	StartedAt                   time.Time
	Now                         func() time.Time
	PollInterval                time.Duration
	AgentLoader                 AgentLoader
	StreamDone                  <-chan struct{}
	HTTPPort                    int
	PID                         func() int
}

// BaseHandlers contains the shared transport-independent API handler logic.
type BaseHandlers struct {
	AgentImports                 *agentimport.Service
	NativeApps                   *nativeapps.Service
	FirstTasks                   *firsttask.Service
	Browser                      BrowserService
	BrowserLogins                BrowserLoginService
	AgentInstances               *AgentInstanceAPI
	TransportName                string
	MaskInternalErrors           bool
	IncludeSessionWorkspaceInSSE bool
	Subagents                    session.SubagentService
	SessionMonitors              SessionMonitorService
	SessionProcesses             SessionProcessService
	SessionComponents            SessionComponentService
	SessionSearchIndex           SessionSearchIndexService
	Sessions                     SessionManager
	SessionAcceptance            SessionAcceptanceManager
	DrainController              DaemonDrainController
	SessionCatalog               SessionCatalog
	Observer                     Observer
	SchemaStreams                SchemaStreamStatusReader
	Resources                    ResourceService
	Extensions                   ExtensionService
	Tools                        ToolRegistry
	ToolArtifacts                toolspkg.ToolArtifactStore
	SessionAttachments           SessionAttachmentStore
	SessionFiles                 SessionFileSearcher
	FileTree                     FileTreeReader
	FileFinder                   projectfiles.Finder
	FileSearcher                 projectfiles.Searcher
	SessionChanges               SessionChangesReader
	Toolsets                     ToolsetRegistry
	ToolApprovals                ToolApprovalIssuer
	ApprovalCoordinator          toolspkg.ApprovalCoordinator
	ApprovalGrants               ToolApprovalGrantService
	CmdPalette                   cmdpalette.Registry
	SessionPanels                *sessionpanel.Service
	Clarify                      toolspkg.ClarifyBroker
	Automation                   AutomationManager
	Loops                        LoopService
	Scheduler                    SchedulerService
	FinishedSessions             FinishedSessionSummarizer
	Profiles                     ProfileService
	SupportBundles               SupportBundleService
	Settings                     SettingsService
	SettingsRestart              SettingsRestartController
	SettingsUpdate               SettingsUpdateController
	Vault                        VaultService
	Workspaces                   WorkspaceService
	Worktrees                    WorktreeService
	WorkspaceAccess              workspaceaccess.Policy
	WindowManager                WindowManagerProvider
	Terminal                     TerminalProvider
	Onboarding                   OnboardingStore
	AgentCatalog                 AgentCatalog
	AgentDefinitionSync          AgentDefinitionSync
	AgentMCPRecoveryTimeout      time.Duration
	ContextWindowResolver        ContextWindowResolver
	ModelCatalog                 ModelCatalogService
	ProviderProxy                ProviderProxyService
	ProviderProxyMaxBodyBytes    int64
	ProviderUsage                ProviderUsageService
	ProviderAdapters             ProviderAdapterService
	MarketplaceCatalog           MarketplaceCatalogService
	OnProviderAuthSuccess        func()
	ProviderAuthVerdicts         *authproviders.AuthVerdicts
	ProviderAuthRunner           authproviders.ProviderAuthCommandRunner
	ProviderAuthCommandResolver  authproviders.ProviderAuthCommandResolver
	ProviderACPProbe             func(context.Context, acp.SessionInspectionRequest) error
	AgentContextService          AgentContextService
	SoulAuthoring                SoulAuthoringService
	AgentMemory                  *agentmemory.Store
	SoulHistoryPurger            SoulHistoryPurger
	SoulRefresher                SoulRefresher
	HeartbeatAuthoring           HeartbeatAuthoringService
	HeartbeatHistoryPurger       HeartbeatHistoryPurger
	HeartbeatStatus              HeartbeatStatusService
	HeartbeatWake                HeartbeatWakeService
	SessionHealth                SessionHealthReader
	HeartbeatWakeEvents          HeartbeatWakeEventReader
	Roles                        RolesStatusProvider
	SkillsRegistry               SkillsRegistry
	SkillResources               SkillResourceSyncer
	SkillExposures               store.SkillExposureRepository
	SkillExposureEvents          store.EventSummaryStore
	ActorContextResolver         ActorContextResolver
	RuntimeMemory                doctor.RuntimeMemorySnapshotSource
	HostLoad                     doctor.HostLoadSnapshotSource
	DeadEntities                 doctor.DeadEntitySource
	TelemetryStatus              TelemetryStatusSource
	HeldSources                  HeldSourceReader
	AppTokens                    AppTokenManager
	OpenAPI                      *OpenAPIDocument
	Account                      AccountService
	Remote                       RemoteHostService
	Computers                    ComputersService
	Credentials                  *credential.Engine
	CredentialSources            credential.Connections
	MoveCoordinator              *sessionmove.Coordinator
	Ingress                      IngressService
	MigrationNotices             MigrationNoticeStore
	HomePaths                    compozyconfig.HomePaths
	Config                       compozyconfig.Config
	Logger                       *slog.Logger
	StartedAt                    time.Time
	Now                          func() time.Time
	PollInterval                 time.Duration
	AgentLoader                  AgentLoader
	PID                          func() int

	settingsMu                sync.RWMutex
	streamDone                <-chan struct{}
	httpPort                  atomic.Int64
	activeSessionStreams      atomic.Int64
	windowManagerStreams      *windowManagerStreamLifecycle
	eventStreams              *streamLifecycle
	commandEventDrains        *CommandEventDrain
	windowManagerPingInterval time.Duration
	eventStreamPingInterval   time.Duration
	terminalStreams           *terminalStreamLifecycle
	terminalCatalog           *terminalCatalog
	// voiceModels is the daemon-owned on-device dictation model store, shared by every transport.
	voiceModels  *localmodel.Store
	filePreviews *filePreviewGrants
	// sessionCreates holds the recent keyed create requests of this transport.
	sessionCreates sessionCreateReplays
}

// NewBaseHandlers builds a shared handler set with transport-specific defaults applied.
func NewBaseHandlers(cfg *BaseHandlerConfig) *BaseHandlers {
	if cfg == nil {
		cfg = &BaseHandlerConfig{}
	}
	defaults := normalizeBaseHandlerConfig(cfg)
	handlers := baseHandlersFromConfig(cfg, defaults)
	handlers.applySessionServices(cfg)
	handlers.TelemetryStatus = cfg.TelemetryStatus
	handlers.HeldSources = cfg.HeldSources
	handlers.Account = cfg.Account
	handlers.Remote = cfg.Remote
	handlers.Computers = cfg.Computers
	handlers.Credentials = cfg.Credentials
	handlers.CredentialSources = cfg.CredentialSources
	handlers.MoveCoordinator = cfg.MoveCoordinator
	handlers.Ingress = cfg.Ingress
	handlers.MigrationNotices = cfg.MigrationNotices
	handlers.voiceModels = cfg.VoiceModels
	handlers.filePreviews = newFilePreviewGrants(defaults.now)
	handlers.applyAuthoredContextConfig(cfg)
	handlers.streamDone = cfg.StreamDone
	handlers.windowManagerStreams = newWindowManagerStreamLifecycle()
	handlers.eventStreams = newStreamLifecycle("event")
	handlers.commandEventDrains = NewCommandEventDrain()
	handlers.windowManagerPingInterval = cfg.WindowManagerPingInterval
	handlers.eventStreamPingInterval = cfg.EventStreamPingInterval
	handlers.terminalStreams = newTerminalStreamLifecycle()
	if cfg.Terminal != nil {
		handlers.terminalCatalog = newTerminalCatalog(cfg.Terminal)
	}
	handlers.FileFinder, handlers.FileSearcher = cfg.FileFinder, cfg.FileSearcher
	handlers.httpPort.Store(int64(cfg.HTTPPort))
	return handlers
}

func baseHandlersFromConfig(cfg *BaseHandlerConfig, defaults baseHandlerDefaults) *BaseHandlers {
	return &BaseHandlers{
		AgentInstances:               cfg.AgentInstances,
		TransportName:                strings.TrimSpace(cfg.TransportName),
		MaskInternalErrors:           cfg.MaskInternalErrors,
		IncludeSessionWorkspaceInSSE: cfg.IncludeSessionWorkspaceInSSE,
		Sessions:                     cfg.Sessions,
		SessionAcceptance:            cfg.SessionAcceptance,
		DrainController:              cfg.DrainController,
		SessionCatalog:               cfg.SessionCatalog,
		Observer:                     cfg.Observer,
		SchemaStreams:                cfg.SchemaStreams,
		Resources:                    cfg.Resources,
		Extensions:                   cfg.Extensions,
		Tools:                        cfg.Tools,
		ToolArtifacts:                cfg.ToolArtifacts,
		SessionAttachments:           cfg.SessionAttachments,
		SessionFiles:                 cfg.SessionFiles,
		FileTree:                     cfg.FileTree,
		Toolsets:                     cfg.Toolsets,
		ToolApprovals:                cfg.ToolApprovals,
		ApprovalCoordinator:          cfg.ApprovalCoordinator,
		ApprovalGrants:               cfg.ApprovalGrants,
		CmdPalette:                   cfg.CmdPalette,
		Clarify:                      cfg.Clarify,
		Automation:                   cfg.Automation,
		Loops:                        cfg.Loops,
		Scheduler:                    cfg.Scheduler,
		FinishedSessions:             cfg.FinishedSessions,
		Profiles:                     cfg.Profiles,
		SupportBundles:               cfg.SupportBundles,
		Settings:                     cfg.Settings,
		SettingsRestart:              cfg.SettingsRestart,
		SettingsUpdate:               cfg.SettingsUpdate,
		Vault:                        cfg.Vault,
		Workspaces:                   cfg.Workspaces,
		Worktrees:                    cfg.Worktrees,
		WorkspaceAccess:              cfg.WorkspaceAccess,
		WindowManager:                cfg.WindowManager,
		Terminal:                     cfg.Terminal,
		Onboarding:                   cfg.Onboarding,
		AgentImports:                 cfg.AgentImports,
		FirstTasks:                   cfg.FirstTasks,
		AgentCatalog:                 cfg.AgentCatalog,
		AgentDefinitionSync:          cfg.AgentDefinitionSync,
		AgentMCPRecoveryTimeout:      cfg.AgentMCPRecoveryTimeout,
		ContextWindowResolver:        cfg.ContextWindowResolver,
		ModelCatalog:                 cfg.ModelCatalog,
		ProviderProxy:                cfg.ProviderProxy,
		ProviderUsage:                cfg.ProviderUsage,
		ProviderAdapters:             cfg.ProviderAdapters,
		MarketplaceCatalog:           cfg.MarketplaceCatalog,
		OnProviderAuthSuccess:        cfg.OnProviderAuthSuccess,
		ProviderAuthVerdicts:         cfg.ProviderAuthVerdicts,
		ProviderAuthRunner:           defaults.providerAuthRunner,
		ProviderAuthCommandResolver:  defaults.providerAuthCommandResolver,
		ProviderACPProbe:             defaults.providerACPProbe,
		AgentContextService:          cfg.AgentContextService,
		SoulHistoryPurger:            cfg.SoulHistoryPurger,
		HeartbeatHistoryPurger:       cfg.HeartbeatHistoryPurger,
		Roles:                        cfg.Roles,
		SkillsRegistry:               cfg.SkillsRegistry,
		SkillResources:               cfg.SkillResources,
		SkillExposures:               cfg.SkillExposures,
		SkillExposureEvents:          cfg.SkillExposureEvents,
		ActorContextResolver:         cfg.ActorContextResolver,
		RuntimeMemory:                cfg.RuntimeMemory,
		HostLoad:                     cfg.HostLoad,
		DeadEntities:                 cfg.DeadEntities,
		AppTokens:                    cfg.AppTokens,
		OpenAPI:                      cfg.OpenAPI,
		HomePaths:                    cfg.HomePaths,
		Config:                       cfg.Config,
		Logger:                       defaults.logger,
		StartedAt:                    cfg.StartedAt,
		Now:                          defaults.now,
		PollInterval:                 cfg.PollInterval,
		AgentLoader:                  defaults.agentLoader,
		PID:                          defaults.pid,
	}
}

type baseHandlerDefaults struct {
	logger                      *slog.Logger
	now                         func() time.Time
	agentLoader                 AgentLoader
	pid                         func() int
	providerAuthRunner          authproviders.ProviderAuthCommandRunner
	providerAuthCommandResolver authproviders.ProviderAuthCommandResolver
	providerACPProbe            func(context.Context, acp.SessionInspectionRequest) error
}

func normalizeBaseHandlerConfig(cfg *BaseHandlerConfig) baseHandlerDefaults {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	now := cfg.Now
	if now == nil {
		now = func() time.Time {
			return time.Now().UTC()
		}
	}
	agentLoader := cfg.AgentLoader
	if agentLoader == nil {
		agentLoader = compozyconfig.LoadAgentDef
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = defaultPollInterval
	}
	if cfg.StartedAt.IsZero() {
		cfg.StartedAt = now()
	}
	pid := cfg.PID
	if pid == nil {
		pid = os.Getpid
	}
	providerAuthRunner := cfg.ProviderAuthRunner
	if providerAuthRunner == nil {
		providerAuthRunner = authproviders.DefaultProviderAuthCommandRunner
	}
	providerAuthCommandResolver := cfg.ProviderAuthCommandResolver
	if providerAuthCommandResolver == nil {
		providerAuthCommandResolver = authproviders.DefaultProviderAuthCommandResolver
	}
	providerACPProbe := cfg.ProviderACPProbe
	if providerACPProbe == nil {
		providerACPProbe = acp.ProbeAuthentication
	}
	if cfg.StreamDone == nil {
		cfg.StreamDone = make(chan struct{})
	}
	if cfg.FileFinder == nil || cfg.FileSearcher == nil {
		search := projectfiles.NewSearch(nil)
		if cfg.FileFinder == nil {
			cfg.FileFinder = search
		}
		if cfg.FileSearcher == nil {
			cfg.FileSearcher = search
		}
	}
	if cfg.SessionChanges == nil {
		cfg.SessionChanges = changes.NewEngine()
	}
	if cfg.FileTree == nil {
		cfg.FileTree = projectfiles.NewReader()
	}
	if cfg.SessionFiles == nil {
		// Without an injected runner the index serves the bounded directory walk only.
		cfg.SessionFiles = workspacefiles.New(nil, workspacefiles.WithLogger(logger))
	}
	return baseHandlerDefaults{
		logger:                      logger,
		now:                         now,
		agentLoader:                 agentLoader,
		pid:                         pid,
		providerAuthRunner:          providerAuthRunner,
		providerAuthCommandResolver: providerAuthCommandResolver,
		providerACPProbe:            providerACPProbe,
	}
}

func (h *BaseHandlers) applyAuthoredContextConfig(cfg *BaseHandlerConfig) {
	if h == nil || cfg == nil {
		return
	}
	h.SoulAuthoring = cfg.SoulAuthoring
	h.AgentMemory = cfg.AgentMemory
	h.SoulRefresher = cfg.SoulRefresher
	h.HeartbeatAuthoring = cfg.HeartbeatAuthoring
	h.HeartbeatStatus = cfg.HeartbeatStatus
	h.HeartbeatWake = cfg.HeartbeatWake
	h.SessionHealth = cfg.SessionHealth
	h.HeartbeatWakeEvents = cfg.HeartbeatWakeEvents
}
