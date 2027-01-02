package session

import (
	"container/list"
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/ctxlock"
	loggerpkg "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/modelcatalog"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/sessioncleanup"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript/historycache"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

// CreateOpts defines the inputs required to create a new session.
type CreateOpts struct {
	Creator Creator `json:"-"`
	// InstanceID is supplied only by the daemon's instance service.
	InstanceID       string
	Origin           workspaceaccess.Origin
	Scope            workspacepkg.ScopeKind
	DesiredSessionID string
	ProfileID        string
	AgentName        string
	Provider         string
	Model            string
	ReasoningEffort  string
	Speed            speedpkg.Speed
	ACPOptions       []acp.SessionConfigOptionSelection
	CWD              string
	Permissions      compozyconfig.PermissionMode
	Name             string
	Workspace        string
	WorkspacePath    string
	// Worktree names an existing ready worktree within the resolved parent workspace.
	Worktree        string
	PromptOverlay   string
	ContractOverlay string
	RuntimeMode     string
	Type            Type
	Lineage         *store.SessionLineage
	// ParentInferred marks a lineage parent that comes from the identity of the caller and not from the
	// request. The session drops a parent that it cannot link to, instead of refusing the creation.
	ParentInferred bool
	// ProvenanceParentSessionID links an internal system session to its informational origin.
	// It does not grant spawn governance and is unavailable on public create surfaces.
	ProvenanceParentSessionID string
	// ProvenanceInvocationID records the active tool invocation that requested an
	// internal system session, for audit only.
	ProvenanceInvocationID string
	ParentSoulDigest       string
	// AllowedToolsOverride is a concrete subset narrowing of the resolved agent tool policy.
	AllowedToolsOverride []string
	// DeniedToolsOverride adds internal deny patterns without widening the resolved agent policy.
	DeniedToolsOverride []string
	CreationProfile     *store.SessionCreationProfile
	CreationIdentity    *store.SessionCreationIdentity
	// Command is an explicit launch command for this attempt (a fallback route's
	// account). Empty keeps the provider-aware resolution and spawn inheritance.
	Command    string
	SessionEnv compozyconfig.SessionEnv
	// Derivation and ImportedContext are set only by the continue/fork derive path.
	Derivation      *store.SessionDerivation
	ImportedContext *store.SessionImportedContext
	// deriveReceipt commits the child together with its derive receipt.
	deriveReceipt *store.SessionDerivationReceipt
	// ChainOwner declares who owns the fallback chain for this launch; role-owned
	// launches pass ChainOwnerCaller so the session layer performs exactly one route.
	ChainOwner ChainOwner
	// DiscardStartFailure prevents internal retry attempts from leaving durable
	// session artifacts when provider startup fails before Create returns.
	DiscardStartFailure bool
	// DiscardStartFailureWhen selects unaccepted startup failures owned by an internal retry policy.
	DiscardStartFailureWhen func(error) bool
	// deriveSelectsRuntime records the explicit runtime fields as the child's selected runtime.
	deriveSelectsRuntime bool
}

// CreateAcceptedOpts carries one logical user-session creation request.
type CreateAcceptedOpts struct {
	ChildToolGrant   *store.ChildToolGrant
	Session          CreateOpts
	Annotation       *store.SessionAnnotation
	AnnotationIntent string
}

// StoreOpener opens the per-session events store for the exact immutable owner.
// Implementations must forward both owner fields unchanged to the storage boundary.
type StoreOpener func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error)

// QueryStoreOpener opens the read-only per-session events store for the exact
// immutable owner. Implementations must forward both owner fields unchanged.
type QueryStoreOpener func(ctx context.Context, owner store.SessionDBOwner, path string) (EventReadCloser, error)

type sessionDBFamilyLeaseAcquirer func(context.Context, string) (*sessiondb.FamilyLease, error)

type sessionMetaReader func(path string) (store.SessionMeta, error)

// IDGenerator returns a unique identifier or the entropy failure that prevented allocation.
type IDGenerator func() (string, error)

// HostedMCPLauncher mints and releases session-bound hosted MCP launch records.
type HostedMCPLauncher interface {
	Launch(ctx context.Context, req HostedMCPLaunchRequest) (compozyconfig.MCPServer, error)
	ArmLaunch(ctx context.Context, sessionID string) error
	WaitForBind(ctx context.Context, sessionID string) error
	BindRun(ctx context.Context, sessionID, runID string, generation int64) error
	ReleaseRun(sessionID, runID string, generation int64)
	CancelLaunch(ctx context.Context, sessionID string)
	ReleaseSession(ctx context.Context, sessionID string)
}

// HostedMCPLaunchRequest describes the session identity for a hosted MCP entry.
type HostedMCPLaunchRequest struct {
	Codex       bool
	EagerTools  bool
	Automation  bool
	SessionID   string
	ProfileID   string
	WorkspaceID string
	WorktreeID  string
	AgentName   string
}

// ProviderSecretResolver resolves provider-bound secret refs at launch time.
type ProviderSecretResolver interface {
	ResolveRef(ctx context.Context, ref string) (string, error)
}

// ProfileNameResolver maps stable profile ids to the current vault/resource name.
type ProfileNameResolver interface {
	ProfileName(ctx context.Context, profileID string) (string, error)
}

// Option customizes the session manager.
type Option func(*Manager)

type sessionReservation struct {
	workspaceID string
}

type sessionResumeRun struct {
	done    chan struct{}
	session *Session
	err     error
}

// Manager owns active session lifecycle and runtime orchestration.
type Manager struct {
	operatorMessageObserver       func(context.Context, string)
	followUpReads                 sync.Map
	databaseUpgrades              sessionDatabaseUpgrades
	pendingSidePromotions         sync.Map
	checkpoints                   *checkpointServices
	childWakePending              sync.Map
	deferredSpawnWakes            sync.Map
	checkInToolsDisabled          bool
	automaticProviderResolver     func(context.Context, *compozyconfig.Config) string
	automaticProviderProbeTimeout time.Duration
	providerAuthVerdicts          *authproviders.AuthVerdicts
	providerProxy                 ProviderProxyRouter
	providerPools                 ProviderPools
	quotaGate                     quotaGate
	quotaBootScan                 quotaBootScan
	quotaWaitTrack                quotaWaitTracker
	repeatPolicy                  atomic.Pointer[repeatPolicy]
	mcpAuthority                  atomic.Pointer[MCPAuthorityResolver]
	instanceCeiling               InstanceCeilingReader
	instancePaused                func(context.Context, store.InstancePauseTrip) error
	metadataCacheMu               sync.Mutex
	metadataCache                 map[string]cachedSessionMetadata
	metadataCacheOrder            *list.List
	metadataCacheGeneration       uint64
	metadataCacheMaxEntries       int
	statusMetaCacheMu             sync.RWMutex
	statusMetaCache               map[string]cachedStatusMeta
	statusMetaCacheGen            uint64
	statusMetaCacheMaxEntries     int
	statusSummaryGen              atomic.Uint64
	statusSummaryMu               sync.RWMutex
	statusSummaryCache            cachedStatusSummary
	extensionTurnCacheMu          sync.Mutex
	extensionTurnCache            map[string]cachedExtensionTurn
	extensionTurnCacheOrder       *list.List
	extensionTurnCacheGen         uint64
	deferredActInputs             sync.Map // Queue entry ID to session ID until maintenance retries Act.
	automationActAdmission        atomic.Pointer[func(context.Context, string, string) error]
	actRestartFilter              atomic.Pointer[CheckpointResumeFilter]
	restartBoot                   restartBootPolicy
	restartMaxAge                 time.Duration
	restartInputsHeld             sync.Map
	refusedRestartInputs          sync.Map // Queue entry IDs awaiting cancellation after a final refusal.
	restartInputTimeout           time.Duration
	daemonShutdown                atomic.Pointer[daemonShutdownStop]
	daemonShutdownTurnGrace       time.Duration
	pullRequestReader             PullRequestReader
	branchSnapshots               BranchSnapshotReader
	branchSnapshotSaver           BranchSnapshotSaver
	replyWatches                  ReplyWatchService
	searchIndex                   SearchIndexNotifier
	laterMu                       sync.Mutex
	laterOpMu                     sync.Mutex
	laterProcesses                LaterProcessReleaser
	subagents                     SubagentService
	reapBoundChild                func(context.Context, *Info, *Info) error
	cancelStopWaits               func(context.Context, string) error
	metadataWarnings              loggerpkg.FailureWarnings
	heldRecoveries                recoveryFailureRecord
	missingAncestorWarned         sync.Map
	supervisionMu                 sync.Mutex
	replacementStopSweepMu        sync.Mutex
	replacementStopRetries        map[store.SessionReplacementEdge]replacementStopRetry
	replacementStopInitialDelay   time.Duration
	replacementStopMaximumDelay   time.Duration
	workSignals                   *WorkSignalRegistry
	mu                            sync.RWMutex
	lifecycleMu                   ctxlock.Mutex
	worktreeDeliveryFences        map[string]bool
	worktreeBindingUses           map[string]int
	worktreeBindingNotifiers      []WorktreeBindingNotifier
	providerAuthRecovery          providerAuthRecoveryLifecycle
	sessions                      map[string]*Session
	pending                       map[string]sessionReservation
	finalizing                    map[string]*sessionFinalization
	settlingStoppedChildren       map[string]*stoppedChildSettlement
	stopRuns                      map[string]*sessionStopRun
	turnStopRuns                  map[string]*turnStopRun
	conversationFinalizing        map[string]*conversationFinalization
	conversationOperationMu       sync.Mutex
	conversationOperationLocks    map[string]*conversationOperationLock
	moveAdmissionMu               sync.Mutex
	moveAdmissionGates            map[string]*moveAdmissionGate
	promptDrains                  map[chan struct{}]struct{}
	activePromptRuns              map[string]PromptRunIdentity
	promptActivity                chan struct{}
	// asyncResumePublishBarrier is a test-only seam invoked inside the atomic
	// async-resume publication while session.mu RLock is held, between the
	// generation check and the active-run insertion. Production leaves it nil.
	asyncResumePublishBarrier func()
	// asyncResumeWaitEntered is a test-only seam invoked immediately before the
	// async-resume admission blocks on the originating turn's teardown. Production
	// leaves it nil; tests use it to synchronize without fixed sleeps.
	asyncResumeWaitEntered  func()
	pendingPromptAdmissions map[string]int
	queuedInputSelectors    map[string]bool
	quotaReopen             quotaReopenTracker
	providerLimits          providerLimits
	spawnMu                 ctxlock.Mutex
	managedInputMu          sync.Mutex
	managedInputLeases      map[string]managedInputLease
	goalCommandMu           sync.RWMutex
	supervisedRecoveryMu    sync.RWMutex
	supervisedWorkRecovery  SupervisedWorkRecovery
	promptAdmissionMu       sync.Mutex
	promptAdmissionLocks    map[string]*promptAdmissionLock
	resumeReplayMu          sync.Mutex
	resumeReplays           map[string]string
	startLifecycle          sessionStartLifecycle
	deriveFirstPrompts      map[string]*deriveFirstPromptRun
	resumeLifecycle         sessionResumeLifecycle
	processWatchLifecycle   sessionProcessWatchLifecycle

	soulLocksMu           sync.Mutex
	soulLocks             map[string]chan struct{}
	sessionHealthHookMu   sync.Mutex
	sessionHealthHookLast map[string]time.Time
	streamEventsMu        sync.Mutex
	streamEvents          *sessionEventBroadcaster

	catalogObservers []catalogObserver

	catalogEventsMu         sync.Mutex
	catalogEvents           *sessionCatalogBroadcaster
	historyCleanupMu        sync.Mutex
	historyCleanup          *sessioncleanup.Service
	historyCleanupClosed    bool
	attentionPublished      map[string]store.SessionAttention
	attentionCommitMu       sync.Mutex
	attentionCommitLocks    map[string]*attentionCommitLock
	attentionReconciliation attentionReconciliationLifecycle
	presenceMu              sync.Mutex
	presenceLeases          map[sessionPresenceKey]sessionPresenceLease
	notifyMu                sync.Mutex
	notifyConfig            compozyconfig.AttentionConfig
	attentionWorkspaceMutes AttentionWorkspaceMuteReader
	operatorNoticeOutbox    OperatorNoticeOutbox
	notifyLastBySession     map[string]time.Time
	waitRegistry            *sessionWaitRegistry
	clarifyMu               sync.RWMutex
	clarify                 toolspkg.ClarifyBroker
	spawnWakeMu             sync.Mutex
	spawnWakeEventIDs       map[string]struct{}
	spawnWakeEventOrder     []string

	logger                   *slog.Logger
	subagentFailureLogBytes  int
	driver                   AgentDriver
	notifier                 Notifier
	sessionWindowReconciler  WindowReconciler
	deletedSessions          *deletedSessionWorker
	deliveryChecks           *deliveryChecks
	approvalWakes            approvalWakeWork
	turnEndNotifier          TurnEndNotifier
	turnExtraction           func(context.Context, string, PromptRunIdentity)
	actTurnSettled           ActTurnNotifier
	spawnWakeNotifier        SpawnWakeNotifier
	spawnWakeCoverage        func(string, *Info, Badge) bool
	inputAugmenter           PromptInputAugmenter
	commandService           CommandService
	inputQueue               *inputqueue.Service
	queueFailureSummaryBytes int
	queuedTurnLinks          queuedTurnLinks
	inputQueueStore          store.SessionInputQueueStore
	promptAdmissionStore     store.SessionPromptAdmissionStore
	attachmentOpener         AttachmentOpener
	attachmentScopeLease     attachmentScopeLease
	managedInputLifecycle    ManagedInputLifecycle
	workAdmission            admission.Checker
	agentLimit               *agentLimit
	localExecution           func() error
	transportsListening      chan struct{}
	transportsListeningOnce  sync.Once
	moveService              *MoveService
	moveDecisionSigner       MoveDecisionSigner
	moveDecisionVerifier     MoveDecisionVerifier
	pendingMoveStop          func(context.Context, store.SessionMove) error
	goalCommandHandler       GoalCommandHandler
	startupOverlay           StartupPromptOverlay
	hooks                    HookSet
	agentResolver            AgentResolver
	providerSecrets          ProviderSecretResolver
	providerTelemetryEnv     func() []string
	profileNames             ProfileNameResolver
	modelCatalog             modelcatalog.Service
	skillRegistry            SkillRegistry
	mentionRenderer          MentionReferenceRenderer
	// mentionPathProbe replaces probeMentionPath at admission when set; tests count filesystem probes with it.
	mentionPathProbe             func(workingDir string, relative string) (mention.Kind, bool)
	toolsetCatalog               toolspkg.ToolsetCatalog
	toolUniverse                 []toolspkg.ToolID
	mcpResolver                  MCPResolver
	mcpConsentFilter             MCPConsentFilter
	hostedMCP                    HostedMCPLauncher
	hostedHTTPRefusals           hostedHTTPRefusals
	hostedMCPToolListThreshold   int
	runtimeMCPInventory          RuntimeMCPInventory
	mcpReader                    MCPReader
	soulStore                    SoulSnapshotStore
	soulRunChecker               SoulRunActivityChecker
	sessionHealthStore           HealthStore
	catalogWorker                catalogWorker
	catalogReads                 CatalogReads
	sessionCatalog               store.SessionCatalog
	eventLedger                  store.EventSummaryStore
	attentionStore               store.SessionAttentionStore
	creationStore                store.SessionCreationStore
	historyCache                 historycache.Cache
	transcriptEpochStore         store.SessionTranscriptEpochStore
	homePaths                    compozyconfig.HomePaths
	workspace                    WorkspaceResolver
	worktreeResolver             WorktreeResolver
	workspaceAccess              workspaceaccess.Policy
	readSessionMeta              sessionMetaReader
	settledStatus                settledStoredStatus
	openStore                    StoreOpener
	componentLifetimeID          string
	openQueryStore               QueryStoreOpener
	queryStoreExplicit           bool
	queryStoreRuntime            *queryStoreRuntime
	queryQuiesceTimeout          time.Duration
	assembler                    PromptAssembler
	supervision                  compozyconfig.SessionSupervisionConfig
	stopConfig                   compozyconfig.SessionStopConfig
	scanForExit                  processScanner // nil uses procutil.ScanProcessesForExit
	treeStopLimit                int
	busyInput                    compozyconfig.SessionBusyInputConfig
	busyInputMu                  sync.RWMutex
	messaging                    compozyconfig.SessionMessagingConfig
	deriveConfig                 compozyconfig.SessionDeriveConfig
	spawnMaxChildren             int
	sessionHealthStaleAfter      time.Duration
	restartMaintenanceCancel     context.CancelFunc
	restartMaintenanceDone       chan struct{}
	deferredRestartUpgrades      map[string]*restartJob
	restartQuestionChanged       chan struct{}
	lifecycleCtx                 context.Context
	now                          func() time.Time
	newSessionID                 IDGenerator
	newTurnID                    IDGenerator
	newRunID                     IDGenerator
	newRepairEventID             IDGenerator
	newInteractionID             IDGenerator
	newPresenceLeaseID           IDGenerator
	newNotificationID            IDGenerator
	newWaitID                    IDGenerator
	newWaitTimer                 waitTimerFactory
	newWaitAfterFunc             waitAfterFunc
	acquireSessionDBFamilyLease  sessionDBFamilyLeaseAcquirer
	removeAllPath                func(path string) error
	promptBufSize                int
	promptRecoveryDelays         []time.Duration
	authRecoveryDelays           []time.Duration
	authRecoveryWindow           time.Duration
	soulRefreshTimeout           time.Duration
	sessionHealthHookMinInterval time.Duration
}
