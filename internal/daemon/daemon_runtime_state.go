package daemon

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/components"
	"github.com/compozy/compozy/internal/session"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	looppkg "github.com/compozy/compozy/internal/loop"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerproxy/agybridge"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/sessionsearch"

	"github.com/compozy/compozy/internal/situation"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/soul"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/voice/localmodel"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

// daemonRuntimeState is one published daemon generation. Assigning or clearing
// this value moves every runtime-owned handle through the same transition.
type daemonRuntimeState struct {
	subagents         session.SubagentService
	lock              *Lock
	harnessResolver   *HarnessContextResolver
	registry          Registry
	profiles          *profile.Manager
	runtimeWorkers    daemonRuntimeWorkers
	terminals         *terminalpkg.Service
	browser           *browserRuntime
	situationContext  *situation.Service
	standingContext   *standingContextAugmenter
	sessions          SessionManager
	sessionWakeBridge *sessionWakeBridge
	sessionMonitors   *monitorpkg.Service
	sessionProcesses  *sessionprocess.Service
	sessionSearch     *sessionsearch.Indexer
	loops             *loopRuntime
	spawnReaper       *spawnReaper
	toolRegistry      toolspkg.Registry
	clarify           *clarifyBridge
	hooks             hookRuntime
	extensions        extensionRuntime
	observer          Observer
	telemetry         *telemetrySlot
	resourceReconcile resources.ReconcileDriver
	supportBundles    supportBundleShutdowner
	backgroundUpdates *backgroundUpdateRuntime
	agentCatalog      *resourceCatalog[compozyconfig.AgentDef]
	soulCatalog       *resourceCatalog[soul.ResourceSpec]
	heartbeatCatalog  *resourceCatalog[heartbeat.ResourceSpec]
	toolCatalog       *resourceCatalog[toolspkg.Tool]
	mcpServerCatalog  *resourceCatalog[compozyconfig.MCPServer]
	loopCatalog       *resourceCatalog[looppkg.ResourceSpec]
	automation        automationRuntime
	httpServer        Server
	udsServer         Server
	workspaceRuntimeState
	worktrees *worktree.Service
	windowManagerRuntime

	skillsRegistry    *skills.Registry
	modelCatalog      *modelCatalogRuntime
	mcpStdioPool      *mcppkg.StdioSessionPool
	mcpSavedCatalogs  *mcppkg.SavedCatalogs
	mcpRemoteSessions *mcppkg.RemoteSessionPool
	providerUsage     *providerUsageRuntime
	providerAdapters  *providerAdapterService
	agyBridge         *agybridge.Bridge
	marketplace       *marketplaceRuntime
	voiceModels       *localmodel.Store
	skillsCancel      context.CancelFunc
	skillsDone        chan struct{}
	loopsCancel       context.CancelFunc
	loopsDone         chan struct{}
	goalOutboxCancel  context.CancelFunc
	goalOutboxDone    chan struct{}
	effectRelayCancel context.CancelFunc
	effectRelayDone   chan struct{}
	viewPatches       *extensionCmdPaletteProvider
	restartHistory    restartHistory
	operatorStop      bool
	startedAt         time.Time
	info              Info

	transcriptComponents *components.Service
}

type workspaceUnregisterFinalizer interface {
	DrainUnregisters(context.Context) error
}

type workspaceRuntimeState struct {
	workspaceResolver  workspacepkg.RuntimeResolver
	workspaceFinalizer workspaceUnregisterFinalizer
}
