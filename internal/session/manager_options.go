package session

import (
	"context"
	"log/slog"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
)

// WithDriver injects the runtime driver used for session lifecycle operations.
func WithDriver(driver AgentDriver) Option {
	return func(manager *Manager) {
		manager.driver = driver
	}
}

// WithStore injects the opener used to create per-session event recorders.
func WithStore(opener StoreOpener) Option {
	return func(manager *Manager) {
		manager.openStore = opener
		if !manager.queryStoreExplicit {
			manager.openQueryStore = func(
				ctx context.Context,
				owner store.SessionDBOwner,
				path string,
			) (EventReadCloser, error) {
				return opener(ctx, owner, path)
			}
		}
	}
}

// WithQueryStore injects the opener used for stopped-session transcript/event
// reads. Production uses a read-only no-create opener so stale viewers cannot
// recreate events.db during clear/delete races.
func WithQueryStore(opener QueryStoreOpener) Option {
	return func(manager *Manager) {
		manager.openQueryStore = opener
		manager.queryStoreExplicit = true
	}
}

// WithQueryQuiesceTimeout bounds waiting for stored readers; non-positive values use the five-second default.
func WithQueryQuiesceTimeout(timeout time.Duration) Option {
	return func(manager *Manager) {
		manager.queryQuiesceTimeout = timeout
	}
}

// WithPromptAssembler injects prompt assembly for session startup.
func WithPromptAssembler(assembler PromptAssembler) Option {
	return func(manager *Manager) {
		manager.assembler = assembler
	}
}

// WithLifecycleContext injects the daemon-owned lifecycle context used by background goroutines.
func WithLifecycleContext(ctx context.Context) Option {
	return func(manager *Manager) {
		manager.lifecycleCtx = ctx
	}
}

// WithNotifier injects the async notification fan-out implementation.
func WithNotifier(notifier Notifier) Option {
	return func(manager *Manager) {
		manager.notifier = notifier
	}
}

// WithSpawnWakeNotifier injects creator wake delivery for spawned sessions.
func WithSpawnWakeNotifier(notifier SpawnWakeNotifier) Option {
	return func(manager *Manager) {
		manager.spawnWakeNotifier = notifier
	}
}

// WithHookSet injects the grouped hook dispatch surface used by the session
// manager for lifecycle and runtime hook points.
func WithHookSet(hooks HookSet) Option {
	return func(manager *Manager) {
		manager.hooks = hooks
	}
}

// WithSkillRegistry injects the active-skill registry used during session start.
func WithSkillRegistry(registry SkillRegistry) Option {
	return func(manager *Manager) {
		manager.skillRegistry = registry
	}
}

// WithAgentResolver injects the daemon-authoritative agent definition resolver.
func WithAgentResolver(resolver AgentResolver) Option {
	return func(manager *Manager) {
		manager.agentResolver = resolver
	}
}

// WithProviderSecretResolver injects the launch-time provider secret resolver.
func WithProviderSecretResolver(resolver ProviderSecretResolver) Option {
	return func(manager *Manager) {
		manager.providerSecrets = resolver
	}
}

// WithProviderTelemetryEnv injects the OTLP export variables forwarded to provider processes; it returns nil while
// forwarding is off or export is inactive.
func WithProviderTelemetryEnv(source func() []string) Option {
	return func(manager *Manager) {
		manager.providerTelemetryEnv = source
	}
}

// WithProfileNameResolver injects stable-id to current-name resolution for profile-owned resources.
func WithProfileNameResolver(resolver ProfileNameResolver) Option {
	return func(manager *Manager) {
		manager.profileNames = resolver
	}
}

// WithModelCatalog injects the live model catalog used to validate explicit runtime models.
func WithModelCatalog(catalog modelcatalog.Service) Option {
	return func(manager *Manager) {
		manager.modelCatalog = catalog
	}
}

// WithMCPResolver injects the skill MCP resolver used during session start.
func WithMCPResolver(resolver MCPResolver) Option {
	return func(manager *Manager) {
		manager.mcpResolver = resolver
	}
}

// WithHostedMCPLauncher injects the session-bound Compozy-hosted MCP launcher.
func WithHostedMCPLauncher(launcher HostedMCPLauncher) Option {
	return func(manager *Manager) {
		manager.hostedMCP = launcher
	}
}

// WithHostedMCPToolListThreshold sets the experimental provider-side listing budget.
func WithHostedMCPToolListThreshold(threshold int) Option {
	return func(manager *Manager) {
		manager.hostedMCPToolListThreshold = threshold
	}
}

// WithSoulSnapshotStore injects durable Soul snapshot/session provenance storage.
func WithSoulSnapshotStore(store SoulSnapshotStore) Option {
	return func(manager *Manager) {
		manager.soulStore = store
	}
}

// WithSoulRunActivityChecker injects the active-run predicate used by Soul refresh.
func WithSoulRunActivityChecker(checker SoulRunActivityChecker) Option {
	return func(manager *Manager) {
		manager.soulRunChecker = checker
	}
}

// WithSessionHealthStore injects durable metadata-only session health storage.
func WithSessionHealthStore(store HealthStore) Option {
	return func(manager *Manager) {
		manager.sessionHealthStore = store
	}
}

// WithSessionCatalog injects the global session catalog updated by lifecycle transitions.
func WithSessionCatalog(catalog store.SessionCatalog) Option {
	return func(manager *Manager) {
		manager.sessionCatalog = catalog
		if epochStore, ok := catalog.(store.SessionTranscriptEpochStore); ok {
			manager.transcriptEpochStore = epochStore
		}
		if attentionStore, ok := catalog.(store.SessionAttentionStore); ok {
			manager.attentionStore = attentionStore
		}
		if creationStore, ok := catalog.(store.SessionCreationStore); ok {
			manager.creationStore = creationStore
		}
	}
}

// WithEventLedger injects the daemon ledger that records session.fallback.used before
// each fallback attempt (readable through GET /api/logs).
func WithEventLedger(ledger store.EventSummaryStore) Option {
	return func(manager *Manager) {
		manager.eventLedger = ledger
	}
}

// WithWindowReconciler injects the daemon-owned window cleanup invoked
// after a session catalog deletion succeeds.
func WithWindowReconciler(reconciler WindowReconciler) Option {
	return func(manager *Manager) {
		manager.sessionWindowReconciler = reconciler
	}
}

// WithManagedInputLifecycle injects the daemon-owned managed prompt callbacks.
func WithManagedInputLifecycle(lifecycle ManagedInputLifecycle) Option {
	return func(manager *Manager) {
		manager.managedInputLifecycle = lifecycle
	}
}

// WithGoalCommandHandler injects the daemon-owned authenticated `/goal` dispatcher.
func WithGoalCommandHandler(handler GoalCommandHandler) Option {
	return func(manager *Manager) {
		manager.goalCommandHandler = handler
	}
}

// WithSessionCreationStore injects the immutable session creation catalog.
func WithSessionCreationStore(creationStore store.SessionCreationStore) Option {
	return func(manager *Manager) {
		manager.creationStore = creationStore
	}
}

// WithSessionHealthConfig injects Agent Heartbeat bounds used by session health.
func WithSessionHealthConfig(config compozyconfig.HeartbeatConfig) Option {
	return func(manager *Manager) {
		manager.sessionHealthStaleAfter = config.SessionHealthStaleAfter
		manager.sessionHealthHookMinInterval = config.SessionHealthHookMinInterval
	}
}

// WithAttentionConfig injects the live operator notification policy.
func WithAttentionConfig(config compozyconfig.AttentionConfig) Option {
	return func(manager *Manager) {
		manager.notifyConfig = config
	}
}

// WithAttentionWorkspaceMuteReader injects the per-profile workspace mute catalog.
func WithAttentionWorkspaceMuteReader(reader AttentionWorkspaceMuteReader) Option {
	return func(manager *Manager) {
		manager.attentionWorkspaceMutes = reader
	}
}

// WithLogger injects the logger used by the session manager.
func WithLogger(logger *slog.Logger) Option {
	return func(manager *Manager) {
		manager.logger = logger
	}
}

// WithSubagentFailureLogBytes sets the byte limit for a redacted subagent error.
// A non-positive value selects the default of 2048 bytes.
func WithSubagentFailureLogBytes(limit int) Option {
	return func(manager *Manager) {
		manager.subagentFailureLogBytes = limit
	}
}

// WithHomePaths overrides the resolved Compozy home directory layout.
func WithHomePaths(homePaths compozyconfig.HomePaths) Option {
	return func(manager *Manager) {
		manager.homePaths = homePaths
	}
}

// WithWorkspaceResolver injects workspace resolution for create/resume flows.
func WithWorkspaceResolver(resolver WorkspaceResolver) Option {
	return func(manager *Manager) {
		manager.workspace = resolver
	}
}

// WithWorktreeResolver injects ready-worktree resolution for bound sessions.
func WithWorktreeResolver(resolver WorktreeResolver) Option {
	return func(manager *Manager) {
		manager.worktreeResolver = resolver
	}
}

// WithPromptInputAugmenter injects a bounded pre-dispatch message augmenter.
func WithPromptInputAugmenter(augmenter PromptInputAugmenter) Option {
	return func(manager *Manager) {
		manager.inputAugmenter = augmenter
	}
}

// WithCommandService injects the daemon-owned slash command authority.
func WithCommandService(service CommandService) Option {
	return func(manager *Manager) {
		manager.commandService = service
	}
}

// WithQueueFailureSummaryBytes limits each persisted dispatch error after redaction.
// A non-positive value selects the default of 2048 bytes.
func WithQueueFailureSummaryBytes(limit int) Option {
	return func(manager *Manager) {
		manager.queueFailureSummaryBytes = limit
	}
}

// WithSessionInputQueueStore injects durable busy-input queue storage.
func WithSessionInputQueueStore(queueStore store.SessionInputQueueStore) Option {
	return func(manager *Manager) {
		manager.inputQueueStore = queueStore
		if manager.promptAdmissionStore == nil {
			if admissionStore, ok := queueStore.(store.SessionPromptAdmissionStore); ok {
				manager.promptAdmissionStore = admissionStore
			}
		}
	}
}

// WithSessionPromptAdmissionStore injects durable at-most-once prompt command storage.
func WithSessionPromptAdmissionStore(admissionStore store.SessionPromptAdmissionStore) Option {
	return func(manager *Manager) {
		manager.promptAdmissionStore = admissionStore
		// A combined store owns the queue transaction as well as the admission receipt.
		if manager.inputQueueStore == nil {
			if queue, ok := admissionStore.(store.SessionInputQueueStore); ok {
				manager.inputQueueStore = queue
			}
		}
	}
}

// WithAttachmentOpener injects session-scoped attachment reads at prompt dispatch.
func WithAttachmentOpener(opener AttachmentOpener) Option {
	return func(manager *Manager) {
		manager.attachmentOpener = opener
		if scopeLease, ok := opener.(attachmentScopeLease); ok {
			manager.attachmentScopeLease = scopeLease
		}
	}
}

// WithTranscriptEpochStore injects durable transcript reset epoch storage.
func WithTranscriptEpochStore(epochStore store.SessionTranscriptEpochStore) Option {
	return func(manager *Manager) {
		manager.transcriptEpochStore = epochStore
	}
}

// WithStartupPromptOverlay injects a daemon-owned startup prompt overlay.
func WithStartupPromptOverlay(overlay StartupPromptOverlay) Option {
	return func(manager *Manager) {
		manager.startupOverlay = overlay
	}
}

// WithNow overrides the manager clock, mainly for tests.
func WithNow(now func() time.Time) Option {
	return func(manager *Manager) {
		manager.now = now
	}
}

// WithSessionIDGenerator overrides session id allocation.
func WithSessionIDGenerator(generator IDGenerator) Option {
	return func(manager *Manager) {
		manager.newSessionID = generator
	}
}

// WithInteractionIDGenerator overrides pending-interaction id allocation.
func WithInteractionIDGenerator(generator IDGenerator) Option {
	return func(manager *Manager) {
		manager.newInteractionID = generator
	}
}

// WithPresenceLeaseIDGenerator overrides operator-presence lease id allocation.
func WithPresenceLeaseIDGenerator(generator IDGenerator) Option {
	return func(manager *Manager) {
		manager.newPresenceLeaseID = generator
	}
}

// WithTurnIDGenerator overrides prompt turn id allocation.
func WithTurnIDGenerator(generator IDGenerator) Option {
	return func(manager *Manager) {
		manager.newTurnID = generator
	}
}

// WithPromptBufferSize overrides the size of the returned prompt event buffer.
func WithPromptBufferSize(size int) Option {
	return func(manager *Manager) {
		manager.promptBufSize = size
	}
}

// WithPromptRecoveryDelays overrides the bounded automatic recovery schedule.
func WithPromptRecoveryDelays(delays ...time.Duration) Option {
	return func(manager *Manager) {
		manager.promptRecoveryDelays = append([]time.Duration(nil), delays...)
	}
}

// WithDaemonShutdownTurnGrace overrides how long a daemon shutdown stop keeps a session's recorder
// open for the terminal event of the turn it interrupted.
func WithDaemonShutdownTurnGrace(grace time.Duration) Option {
	return func(manager *Manager) {
		manager.daemonShutdownTurnGrace = grace
	}
}

// WithSessionAuthRecoveryConfig sets how long a turn waits for a lost provider sign-in.
func WithSessionAuthRecoveryConfig(config compozyconfig.SessionAuthRecoveryConfig) Option {
	return func(manager *Manager) {
		manager.authRecoveryDelays = config.Delays()
		manager.authRecoveryWindow = config.Window
	}
}

// WithSessionSupervision overrides runtime activity supervision settings.
func WithSessionSupervision(config compozyconfig.SessionSupervisionConfig) Option {
	return func(manager *Manager) {
		manager.supervision = config
	}
}

// WithSessionStopConfig sets the cooperative grace used before escalation.
func WithSessionStopConfig(config compozyconfig.SessionStopConfig) Option {
	return func(manager *Manager) {
		manager.stopConfig = config
	}
}

// WithTreeStopConcurrency limits simultaneous sibling stops during archive and delete.
// A non-positive limit uses the default of four.
func WithTreeStopConcurrency(limit int) Option {
	return func(manager *Manager) {
		manager.treeStopLimit = limit
	}
}

// WithSessionBusyInputConfig overrides busy-input queue behavior.
func WithSessionBusyInputConfig(config compozyconfig.SessionBusyInputConfig) Option {
	return func(manager *Manager) {
		manager.busyInput = config.Normalize()
	}
}

// WithSessionMessagingConfig sets the forwarding, rate, reply watch and queue policies.
func WithSessionMessagingConfig(config compozyconfig.SessionMessagingConfig) Option {
	return func(manager *Manager) {
		manager.messaging = config.Normalize()
	}
}

// WithSessionDeriveConfig sets the carried-context bounds for continue and fork.
func WithSessionDeriveConfig(cfg compozyconfig.SessionDeriveConfig) Option {
	return func(manager *Manager) {
		manager.deriveConfig = cfg
	}
}

func WithCheckInTools(enabled bool) Option {
	return func(m *Manager) { m.checkInToolsDisabled = !enabled }
}

// WithProviderAuthVerdicts injects the daemon-scoped live native-CLI auth verdict cache
// so automatic provider selection respects verified sign-in and needs_login outcomes.
func WithProviderAuthVerdicts(verdicts *authproviders.AuthVerdicts) Option {
	return func(manager *Manager) {
		manager.providerAuthVerdicts = verdicts
	}
}

// WithAutomaticProviderProbeTimeout bounds per-candidate readiness probing during
// automatic provider selection; non-positive values use the default timeout.
func WithAutomaticProviderProbeTimeout(timeout time.Duration) Option {
	return func(manager *Manager) {
		manager.automaticProviderProbeTimeout = timeout
	}
}
