package daemon

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessionrows"
	"github.com/compozy/compozy/internal/toolmeta"
	toolspkg "github.com/compozy/compozy/internal/tools"
	builtintools "github.com/compozy/compozy/internal/tools/builtin"
)

func (d *Daemon) applySessionManagerFactoryDefault() {
	if d.newSessionManager != nil {
		return
	}
	d.newSessionManager = func(ctx context.Context, deps SessionManagerDeps) (SessionManager, error) {
		toolsets, err := builtintools.ToolsetCatalog()
		if err != nil {
			return nil, fmt.Errorf("daemon: build session toolset catalog: %w", err)
		}
		return session.NewManager(
			session.WithHomePaths(deps.HomePaths),
			session.WithOperatorMessageObserver(deps.OperatorMessage),
			session.WithSessionCheckpoints(deps.Checkpoints),
			session.WithNow(d.now),
			session.WithLifecycleContext(ctx),
			session.WithComponentLifetimeID(deps.ComponentLifetimeID),
			session.WithLogger(deps.Logger),
			session.WithNotifier(deps.Notifier),
			session.WithSpawnWakeNotifier(deps.SpawnWakeNotifier),
			session.WithHookSet(deps.Hooks),
			session.WithPromptAssembler(deps.PromptAssembler),
			session.WithStartupPromptOverlay(deps.StartupPromptOverlay),
			session.WithPromptInputAugmenter(deps.PromptInputAugmenter),
			session.WithCommandService(deps.CommandService),
			session.WithWorkAdmissionChecker(deps.WorkAdmission),
			session.WithLocalExecutionChecker(deps.LocalExecution),
			session.WithTransportReadinessGate(),
			session.WithAgentResolver(deps.AgentResolver),
			session.WithSkillRegistry(deps.SkillRegistry),
			session.WithToolsetCatalog(toolsets),
			session.WithToolUniverse(sessionToolUniverse()),
			session.WithMCPResolver(deps.MCPResolver),
			session.WithMCPConsentFilter(deps.MCPConsentFilter),
			session.WithWorkspaceResolver(deps.WorkspaceResolver),
			session.WithWorktreeResolver(deps.WorktreeResolver),
			session.WithWindowReconciler(deps.WindowReconciler),
			session.WithSessionSupervision(deps.SessionSupervision),
			session.WithSessionStopConfig(deps.SessionStop),
			session.WithSessionAuthRecoveryConfig(deps.SessionAuthRecovery),
			session.WithSessionBusyInputConfig(deps.SessionBusyInput),
			session.WithSessionMessagingConfig(deps.SessionMessaging),
			session.WithSessionDeriveConfig(deps.SessionDerive),
			session.WithSpawnMaxChildren(deps.SpawnMaxChildren),
			session.WithAgentLimit(deps.MaxConcurrentAgents),
			session.WithSessionInputQueueStore(deps.SessionInputQueue),
			session.WithSessionPromptAdmissionStore(deps.SessionPromptAdmission),
			session.WithAttachmentOpener(deps.SessionAttachments),
			session.WithSessionHealthConfig(deps.SessionHealthConfig),
			session.WithCheckInTools(deps.CheckInTools),
			session.WithAttentionConfig(deps.AttentionConfig),
			session.WithAttentionWorkspaceMuteReader(deps.AttentionWorkspaceMutes),
			session.WithOperatorNoticeOutbox(deps.OperatorNoticeOutbox),
			session.WithSessionHealthStore(deps.SessionHealthStore),
			session.WithSessionCatalog(deps.SessionCatalog),
			session.WithCatalogReads(d.sessionCatalogReads(&deps)),
			session.WithEventLedger(deps.EventLedger),
			session.WithHostedMCPLauncher(deps.HostedMCP),
			session.WithHostedMCPToolListThreshold(deps.HostedMCPListThreshold),
			session.WithRuntimeMCPInventory(deps.RuntimeMCPInventory),
			session.WithProviderSecretResolver(deps.ProviderSecrets),
			session.WithProviderProxy(deps.ProviderProxy),
			session.WithProviderAuthVerdicts(d.providerAuthVerdicts),
			session.WithProviderTelemetryEnv(deps.ProviderTelemetryEnv),
			session.WithProfileNameResolver(deps.ProfileNames),
			session.WithModelCatalog(deps.ModelCatalog),
			session.WithSoulSnapshotStore(deps.SoulStore),
			session.WithSoulRunActivityChecker(deps.SoulRunChecker),
			session.WithMentionReferenceRenderer(deps.MentionReferences),
			session.WithDriver(session.NewACPDriverAdapter(acp.New(
				acp.WithLogger(deps.Logger),
				acp.WithPermissionWaitResolver(deps.PermissionWaitResolver),
				acp.WithProviderActionGate(deps.ActionGate),
				acp.WithToolContentObserver(deps.ContentObserver),
				acp.WithProcessRegistry(deps.ProcessRegistry),
				acp.WithTerminalManager(deps.Terminals),
				acp.WithProviderPreStarter(d.providerPreStarter),
				acp.WithAgentNiceness(deps.AgentNiceness),
			))),
		)
	}
}

func (d *Daemon) sessionCatalogReads(deps *SessionManagerDeps) session.CatalogReads {
	db, ok := deps.SessionCatalog.(*globaldb.GlobalDB)
	if !ok || db == nil || db.SessionRepo == nil || db.SessionRowsTracker() == nil {
		return nil
	}
	return sessionrows.New(db.SessionRowsTracker(), db, db, d.now)
}

func sessionToolUniverse() []toolspkg.ToolID {
	descriptors := builtintools.NativeDescriptors()
	ids := make([]toolspkg.ToolID, 0, len(descriptors))
	for _, descriptor := range descriptors {
		ids = append(ids, descriptor.ID)
	}
	return ids
}

// LookupToolMetadata reads the workspace index without starting MCP discovery.
func (r *sessionMCPReadModel) LookupToolMetadata(workspaceID, toolID string) (toolmeta.DescriptorMetadata, bool) {
	return r.registry.LookupToolMetadata(workspaceID, toolID)
}
