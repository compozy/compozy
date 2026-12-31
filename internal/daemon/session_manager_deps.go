package daemon

import (
	"context"
	"log/slog"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolruntime"
)

// SessionManagerDeps captures the composition-root dependencies needed to create a session manager.
type SessionManagerDeps struct {
	ActionGate              acp.ProviderActionGate
	ContentObserver         acp.ToolContentObserver
	OperatorMessage         func(context.Context, string)
	Checkpoints             session.CheckpointDependencies
	PermissionWaitResolver  acp.PermissionWaitResolver
	HomePaths               compozyconfig.HomePaths
	ComponentLifetimeID     string
	Logger                  *slog.Logger
	Notifier                session.Notifier
	SpawnWakeNotifier       session.SpawnWakeNotifier
	Hooks                   session.HookSet
	PromptAssembler         session.PromptAssembler
	StartupPromptOverlay    session.StartupPromptOverlay
	PromptInputAugmenter    session.PromptInputAugmenter
	CommandService          session.CommandService
	WorkAdmission           admission.Checker
	LocalExecution          func() error
	AgentResolver           session.AgentResolver
	SkillRegistry           session.SkillRegistry
	MCPResolver             session.MCPResolver
	MCPConsentFilter        session.MCPConsentFilter
	WorkspaceResolver       session.WorkspaceResolver
	WorktreeResolver        session.WorktreeResolver
	WindowReconciler        session.WindowReconciler
	SessionSupervision      compozyconfig.SessionSupervisionConfig
	SessionStop             compozyconfig.SessionStopConfig
	SessionAuthRecovery     compozyconfig.SessionAuthRecoveryConfig
	SessionBusyInput        compozyconfig.SessionBusyInputConfig
	SessionMessaging        compozyconfig.SessionMessagingConfig
	SessionDerive           compozyconfig.SessionDeriveConfig
	SpawnMaxChildren        int
	MaxConcurrentAgents     int
	SessionInputQueue       store.SessionInputQueueStore
	SessionPromptAdmission  store.SessionPromptAdmissionStore
	SessionAttachments      session.AttachmentOpener
	SessionHealthConfig     compozyconfig.HeartbeatConfig
	CheckInTools            bool
	AttentionConfig         compozyconfig.AttentionConfig
	AttentionWorkspaceMutes session.AttentionWorkspaceMuteReader
	OperatorNoticeOutbox    session.OperatorNoticeOutbox
	SessionCatalog          store.SessionCatalog
	EventLedger             store.EventSummaryStore
	ProcessRegistry         *toolruntime.Registry
	Terminals               acp.TerminalHost
	HostedMCP               session.HostedMCPLauncher
	HostedMCPListThreshold  int
	RuntimeMCPInventory     session.RuntimeMCPInventory
	ProviderSecrets         session.ProviderSecretResolver
	ProviderProxy           session.ProviderProxyRouter
	ProfileNames            session.ProfileNameResolver
	ModelCatalog            modelcatalog.Service
	SoulStore               session.SoulSnapshotStore
	SoulRunChecker          session.SoulRunActivityChecker
	SessionHealthStore      session.HealthStore
	MentionReferences       session.MentionReferenceRenderer
	AgentNiceness           int
	ProviderTelemetryEnv    func() []string
}

func (d *Daemon) sessionManagerDeps(state *bootState) SessionManagerDeps {
	if state.actions == nil {
		state.actions = newDaemonActionGate(state)
	}
	return SessionManagerDeps{
		ActionGate:             state.actions.provider,
		ContentObserver:        state.actions.observer.observe,
		OperatorMessage:        state.actions.observer.clear,
		Checkpoints:            sessionCheckpointDependencies(state),
		HomePaths:              d.homePaths,
		ComponentLifetimeID:    state.componentLifetimeID,
		PermissionWaitResolver: instancePermissionWaitResolver(state),
		Logger:                 state.logger,
		Notifier:               d.sessionNotifier(state),
		SpawnWakeNotifier:      state.sessionWakeBridge,
		Hooks: session.HookSet{
			Session:         state.notifier,
			RuntimeRecovery: state.notifier,
			Prompt:          state.notifier,
			Events:          state.notifier,
			Agent:           state.notifier,
			Conversation:    state.notifier,
			Tools:           state.notifier,
			Compaction:      state.notifier,
			Spawn:           state.notifier,
			AuthoredContext: state.notifier,
			Attention:       state.notifier,
		},
		PromptAssembler:      state.promptAssembler,
		StartupPromptOverlay: state.startupOverlay,
		PromptInputAugmenter: state.promptAugmenter,
		CommandService:       state.commandService,
		WorkAdmission:        &d.admission,
		LocalExecution:       d.checkLocalExecution,
		AgentResolver: agentCatalogDependency(state.agentCatalog, agentSidecarCatalogs{
			soul:      state.soulCatalog,
			heartbeat: state.heartbeatCatalog,
		}),
		SkillRegistry:           skillRegistryDependency(state.skillsRegistry),
		MCPResolver:             mcpResolverDependency(state.mcpResolver),
		MCPConsentFilter:        sessionMCPConsentFilter(state),
		WorkspaceResolver:       state.workspaceResolver,
		WorktreeResolver:        daemonSessionWorktreeResolver{state: state},
		WindowReconciler:        windowManagerSessionReconcilerDependency(state.windowManagers),
		SessionSupervision:      state.cfg.Session.Supervision,
		SessionStop:             state.cfg.Session.Stop,
		SessionAuthRecovery:     state.cfg.Session.AuthRecovery,
		SessionBusyInput:        state.cfg.Session.BusyInput,
		SessionMessaging:        state.cfg.Session.Messaging,
		SessionDerive:           state.cfg.Session.Derive,
		SpawnMaxChildren:        state.cfg.Session.Spawn.MaxChildren,
		MaxConcurrentAgents:     state.cfg.Limits.MaxConcurrentAgents,
		SessionInputQueue:       sessionInputQueueStoreDependency(state.registry),
		SessionPromptAdmission:  sessionPromptAdmissionStoreDependency(state.registry),
		SessionAttachments:      state.sessionAttachments,
		SessionHealthConfig:     state.cfg.Agents.Heartbeat,
		CheckInTools:            state.cfg.Agents.AlwaysOn.CheckInTools != hookActionDisabled,
		AttentionConfig:         state.cfg.Attention,
		AttentionWorkspaceMutes: state.registry,
		OperatorNoticeOutbox:    sessionOperatorNoticeOutboxDependency(state.registry),
		SessionCatalog:          state.registry,
		EventLedger:             sessionEventLedgerDependency(state.registry),
		ProcessRegistry:         state.processRegistry,
		Terminals:               state.terminals,
		HostedMCP:               hostedMCPLauncher(state.hostedMCP),
		HostedMCPListThreshold:  state.cfg.Tools.HostedMCP.ToolListThreshold,
		RuntimeMCPInventory:     state.runtimeMCPInventory,
		ProviderSecrets:         sessionProviderVaultDependency(state.providerVault),
		ProviderProxy:           daemonSessionProviderProxy(state.providerProxy, state.agyBridge),
		ProfileNames:            state.profiles,
		ModelCatalog:            state.modelCatalog,
		SoulStore:               soulSnapshotStoreDependency(state.registry),
		SoulRunChecker:          soulRunActivityCheckerDependency(state.registry),
		SessionHealthStore:      sessionHealthStoreDependency(state.registry),
		MentionReferences:       newMentionReferenceRendererForBoot(state),
		AgentNiceness:           state.cfg.Daemon.Load.AgentNiceness,
		ProviderTelemetryEnv:    state.ensureTelemetry().ProviderEnv,
	}
}

func sessionCheckpointDependencies(state *bootState) session.CheckpointDependencies {
	deps := session.CheckpointDependencies{
		Config:        state.cfg.Session.Checkpoints,
		Reservations:  state.checkoutReservations,
		LiveProcesses: checkpointLiveProcesses(state),
	}
	if history, ok := state.registry.(store.CheckoutHistory); ok {
		deps.History = history
	}
	if recovery, ok := state.registry.(store.CheckoutRecoveryRepository); ok {
		deps.Recovery = recovery
	}
	return deps
}

func sessionOperatorNoticeOutboxDependency(value any) session.OperatorNoticeOutbox {
	outbox, ok := value.(session.OperatorNoticeOutbox)
	if !ok {
		return nil
	}
	return outbox
}

// sessionEventLedgerDependency exposes the daemon ledger that records
// session.fallback.used before each session-owned fallback attempt.
func sessionEventLedgerDependency(value any) store.EventSummaryStore {
	ledger, ok := value.(store.EventSummaryStore)
	if !ok {
		return nil
	}
	return ledger
}
