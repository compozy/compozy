package udsapi

import (
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/agentimport"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/firsttask"

	"github.com/compozy/compozy/internal/sessionpanel"

	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/sessionmove"

	"github.com/compozy/compozy/internal/agentmemory"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/cmdpalette"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/doctor"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/voice/localmodel"
	"github.com/compozy/compozy/internal/workspaceaccess"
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
	soulAuthoring         core.SoulAuthoringService
	agentMemory           *agentmemory.Store
	soulHistoryPurger     core.SoulHistoryPurger
	soulRefresher         core.SoulRefresher
	heartbeatAuthor       core.HeartbeatAuthoringService
	heartbeatPurger       core.HeartbeatHistoryPurger
	heartbeatStatus       core.HeartbeatStatusService
	heartbeatWake         core.HeartbeatWakeService
	wakeEvents            core.HeartbeatWakeEventReader
	sessionHealth         core.SessionHealthReader
	roles                 core.RolesStatusProvider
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
	homePaths             compozyconfig.HomePaths
	config                compozyconfig.Config
	logger                *slog.Logger
	startedAt             time.Time
	now                   func() time.Time
	pollInterval          time.Duration
	agentLoader           core.AgentLoader
	extensions            ExtensionService
	hostedMCP             *mcppkg.HostedService
	mcpHostAPI            mcppkg.HostAPIInvoker

	onProviderAuthSuccess func()
	providerAuthVerdicts  *authproviders.AuthVerdicts
}
