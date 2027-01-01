package daemon

import (
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/agentimport"
	"github.com/compozy/compozy/internal/nativeapps"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/firsttask"

	"github.com/compozy/compozy/internal/sessionpanel"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/ingress"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/sessionmove"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/udsapi"
	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/cmdpalette"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/doctor"
	"github.com/compozy/compozy/internal/loop/execution"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/situation"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/voice/localmodel"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

// RuntimeDeps captures the composition-root dependencies available to server factories.
type RuntimeDeps struct {
	AgentImports        *agentimport.Service
	FirstTasks          *firsttask.Service
	AgentInstances      *core.AgentInstanceAPI
	Subagents           session.SubagentService
	SessionMonitors     core.SessionMonitorService
	Credentials         *credential.Engine
	CredentialSources   credential.Connections
	MoveCoordinator     *sessionmove.Coordinator
	SessionProcesses    core.SessionProcessService
	SessionComponents   core.SessionComponentService
	SessionSearchIndex  core.SessionSearchIndexService
	Config              compozyconfig.Config
	AgentProbeConfig    *agentProbeConfigState
	HomePaths           compozyconfig.HomePaths
	Logger              *slog.Logger
	Sessions            SessionManager
	DrainController     core.DaemonDrainController
	Executions          *execution.Service
	Scheduler           core.SchedulerService
	FinishedSessions    core.FinishedSessionSummarizer
	TaskArchive         TaskArchiveExporter
	ToolRegistry        toolspkg.Registry
	Toolsets            core.ToolsetRegistry
	ToolArtifacts       toolspkg.ToolArtifactStore
	SessionAttachments  attachmentspkg.Store
	SessionFiles        core.SessionFileSearcher
	FileTree            core.FileTreeReader
	SessionChanges      core.SessionChangesReader
	ToolApprovals       toolspkg.ApprovalTokenIssuer
	ApprovalCoordinator toolspkg.ApprovalCoordinator
	CmdPalette          cmdpalette.Registry
	SessionPanels       *sessionpanel.Service
	ApprovalGrants      toolspkg.ApprovalGrantStore
	Clarify             toolspkg.ClarifyBroker
	HostedMCP           *mcppkg.HostedService
	MCPHostAPI          mcppkg.HostAPIInvoker
	Observer            Observer
	SchemaStreams       core.SchemaStreamStatusReader
	Automation          core.AutomationManager
	Loops               core.LoopService
	Registry            Registry
	Profiles            *profile.Manager
	RuntimeMemory       doctor.RuntimeMemorySnapshotSource
	HostLoad            doctor.HostLoadSnapshotSource
	TelemetryStatus     core.TelemetryStatusSource
	HeldSources         core.HeldSourceReader
	DeadEntities        doctor.DeadEntitySource
	WorkspaceResolver   workspacepkg.RuntimeResolver
	WorkspaceService    core.WorkspaceService
	Worktrees           core.WorktreeService
	WorkspaceAccess     workspaceaccess.Policy
	AgentCatalog        core.AgentCatalog
	AgentResolver       session.AgentResolver
	AgentDefinitionSync core.AgentDefinitionSync
	ModelCatalog        core.ModelCatalogService
	Account             core.AccountService
	Remote              core.RemoteHostService
	Computers           core.ComputersService
	ProviderProxy       core.ProviderProxyService
	ProviderUsage       core.ProviderUsageService
	ProviderAdapters    core.ProviderAdapterService
	MarketplaceCatalog  core.MarketplaceCatalogService
	VoiceModels         *localmodel.Store
	AgentContext        *situation.Service
	SoulAuthoring       core.SoulAuthoringService
	AgentMemory         *agentmemory.Store
	SoulHistoryPurger   core.SoulHistoryPurger
	SoulRefresher       core.SoulRefresher
	HeartbeatAuthor     core.HeartbeatAuthoringService
	HeartbeatPurger     core.HeartbeatHistoryPurger
	HeartbeatStatus     core.HeartbeatStatusService
	HeartbeatWake       core.HeartbeatWakeService
	SessionHealth       core.SessionHealthReader
	WakeEvents          core.HeartbeatWakeEventReader
	Roles               core.RolesStatusProvider
	SkillsRegistry      core.SkillsRegistry
	SkillResources      core.SkillResourceSyncer
	Settings            core.SettingsService
	SettingsRestart     core.SettingsRestartController
	SettingsUpdate      core.SettingsUpdateController
	SupportBundles      core.SupportBundleService
	Vault               core.VaultService
	Extensions          udsapi.ExtensionService
	Resources           core.ResourceService
	WindowManagers      *windowManagerRegistry
	Terminals           *terminalpkg.Service
	NativeApps          *nativeapps.Service
	Browser             core.BrowserService
	BrowserLogins       core.BrowserLoginService
	AppTokens           *apptoken.Service
	Ingress             *ingress.Manager
	MigrationNotices    core.MigrationNoticeStore
	StartedAt           time.Time
	Now                 func() time.Time

	OnProviderAuthSuccess func()
	ProviderAuthVerdicts  *providers.AuthVerdicts
}
