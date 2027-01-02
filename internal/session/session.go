package session

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	compozyconfig "github.com/compozy/compozy/internal/config"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

var (
	// ErrInvalidStateTransition reports that a session state transition is not allowed.
	ErrInvalidStateTransition = errors.New("session: invalid state transition")
	// ErrPromptInProgress reports that the session already has prompt setup or execution in flight.
	ErrPromptInProgress = errors.New("session: prompt already in progress")
	// ErrPromptNotInProgress reports that an operation requires an active prompt turn.
	ErrPromptNotInProgress = errors.New("session: prompt is not in progress")
	// ErrActiveTurnMismatch reports that a busy-input command targeted a different active turn.
	ErrActiveTurnMismatch = errors.New("session: active turn mismatch")
)

// State is the lifecycle state of a managed runtime session.
type State string

const (
	StateStarting State = "starting"
	StateActive   State = "active"
	StateStopping State = "stopping"
	StateStopped  State = "stopped"
)

// Type identifies why a session was created.
type Type string

const (
	SessionTypeTriage      Type = "triage"
	SessionTypeUser        Type = "user"
	SessionTypeSystem      Type = "system"
	SessionTypeCoordinator Type = "coordinator"
	SessionTypeSpawned     Type = "spawned"
)

const (
	// EventTypeSessionStopped is emitted when a session transitions to the stopped state.
	EventTypeSessionStopped = "session_stopped"
)

// Info is the external read model returned by session list/get operations.
type Info struct {
	ComputerPlacement        store.ComputerPlacement       `json:"-"`
	StartedBy                store.SessionStartedBy        `json:"-"`
	OwnedSubagentCount       int                           `json:"-"`
	DeleteFamilyRevision     string                        `json:"-"`
	SideSubagentSummary      store.SubagentSummary         `json:"-"`
	LastReplyRevision        int64                         `json:"-"`
	CatalogInstance          *store.SessionInstanceSignal  `json:"-"`
	InstanceSummary          *store.SessionInstanceSummary `json:"-"`
	ComputerMove             *store.SessionMove            `json:"-"`
	ComputerMoveRequest      *store.SessionMoveRequest     `json:"-"`
	ActiveTurnID             string
	DeletedTurn              *ExtensionSessionTurn
	Annotation               *store.SessionAnnotation
	Annotated                *store.SessionBoardCounts
	ReplacedBySessionID      string
	InstanceID               string
	InitiatorKind            string
	InitiatorID              string
	LeaderKernelToken        string `json:"-"`
	BoardColumn              BoardColumn
	linkedWork               []LinkedWorkItem
	ParentTitle              string
	TreeParentSessionID      string
	Children                 *store.SessionBoardCounts
	runtimeStrategy          acp.RuntimeApplicationStrategy
	VerdictOnly              bool `json:"-"`
	Supervision              *SupervisionState
	QuotaWait                *QuotaWaitInfo
	BusyInput                *BusyInputState
	ID                       string
	ProfileID                string
	Name                     string
	AgentName                string
	Provider                 string
	ProviderHomePolicy       compozyconfig.ProviderHomePolicy
	Model                    string
	ReasoningEffort          string
	Speed                    speedpkg.Speed
	ACPOptions               []acp.SessionConfigOptionSelection
	SpeedResolution          *speedpkg.Resolution
	RuntimeStatus            RuntimeStatus
	RuntimeTransition        RuntimeTransitionStrategy
	RuntimeFailure           string
	RuntimeGeneration        int64
	RuntimeRecovery          *store.SessionRuntimeRecovery
	SelectedRuntime          *RuntimeSelection
	RuntimeSelectionRevision int64
	EffectiveWorkspaceAccess string
	EffectivePermissions     string
	PermissionModeDegraded   bool
	EffectiveSessionApproval string
	PermissionRules          []store.SessionPermissionRule
	WorkspaceID              string
	Workspace                string
	WorktreeID               string
	Type                     Type
	Lineage                  *store.SessionLineage
	// Derivation is present only on continued or forked children.
	Derivation             *store.SessionDerivation
	FirstMessagePending    bool // unset on inventory rows
	State                  State
	Prompting              bool
	PendingPermission      bool
	StopActor              string
	StopSeq                int64
	StopReason             store.StopReason
	StopCause              StopCause
	StopEscalated          bool
	StopVerificationFailed bool
	StopDetail             string
	Failure                *store.SessionFailure
	ACPSessionID           string
	ProviderRoute          string
	ACPCaps                acp.Caps
	ACPCapsKnown           bool
	AdvertisedCommands     []store.SessionAdvertisedCommand
	Liveness               *store.SessionLivenessMeta
	SoulSnapshotID         string
	SoulDigest             string
	ParentSoulDigest       string
	AttachedTo             string
	AttachExpiresAt        *time.Time
	TranscriptEpoch        int64
	PendingCredentialCount int
	PendingPermissionCount int
	PendingClarifyCount    int
	store.BlockerState
	AttentionRevision   int64
	LastSettledRevision int64
	LastSeenRevision    int64
	LastSeenAt          *time.Time
	AttentionChangedAt  *time.Time
	// EndedEarlyTurnID names the settled turn that ended without delivering work, or marks a failed turn.
	EndedEarlyTurnID    string
	PendingInteractions []store.PendingInteraction
	ArchivedAt          *time.Time
	// PinnedAt is when the operator pinned the session above the session list; nil when unpinned.
	PinnedAt *time.Time
	// PinScope places a session a pin carries in the Pinned section; only pinned reads decorate it.
	PinScope *store.SessionPinScope
	// Later is the parked state of a stopped session; nil when it is not parked.
	Later *store.SessionLater
	// LaterReturnedAt marks a session brought back from Later until the operator sees or resumes it.
	LaterReturnedAt *time.Time
	// FailureSeenAt marks a stopped session's failure the operator marked as seen.
	FailureSeenAt *time.Time

	CreatedAt, UpdatedAt time.Time
}

// Session is the in-memory runtime representation of one active or stopping session.
type Session struct {
	computerPlacement  store.ComputerPlacement
	creator            Creator
	currentCheckpoint  *turnCheckpoint
	consumedQueueIDs   []string // Immutable IDs delivered to the latest turn, even before its sent receipts commit.
	creatorSteerTurnID string
	creatorSteerInputs map[string]creatorSteerInput

	checkInToolsStatus           string
	triageRepair                 atomic.Bool
	triageCleanupPending         bool // Protected by mu.
	interactionLifecycleMu       sync.Mutex
	lifecycleNotifyMu            sync.Mutex // Orders creation and terminal callbacks across activation hooks.
	hostedMCPRequiresReload      bool
	startReportsHostedTools      bool // The start tells the reader about unavailable CompozyOS tools.
	activation                   activationState
	hostedMCPDigest              string
	directMCPDigest              string
	permissionDenials            *acp.PermissionDenials
	rotationSuperseded           bool
	InstanceID                   string
	InitiatorKind                string
	InitiatorID                  string
	supervisionInspectMu         sync.Mutex
	supervisionState             *SupervisionState
	quotaWait                    *QuotaWaitInfo
	supervisionWarningEvent      *acp.AgentEvent
	supervisionStoppedEvent      *acp.AgentEvent
	stopStartedAt                time.Time
	supervisionStopAt            time.Time
	supervisionQuietSince        time.Time
	supervisionProgressAt        time.Time
	supervisionWarningRecordedAt time.Time
	supervisionReportedSources   []SignalSourceState
	// supervisionIdleSince starts when a session with no turn in flight goes quiet.
	supervisionIdleSince time.Time
	// runtimeRelease marks a runtime the supervisor released while the session was idle.
	runtimeRelease *runtimeRelease
	// Claimed finalization owns these fields across persistence retries.
	stopFinalizationErr     error
	stopVerifiedOutcome     StopOutcome   // Protected by mu.
	stopVerifiedProcess     *AgentProcess // Protected by mu.
	stopStatePending        bool          // Protected by mu.
	stopTerminalEvent       *acp.AgentEvent
	stopTerminalRecorded    bool
	stopTurnID              string // Protected by mu.
	stopProcessExitRecorded bool
	postStopOnce            sync.Once
	followUpMode            func() string
	steerDelivery           store.SteerDeliveryMode
	steerBoundaryTimeout    time.Duration
	mu                      sync.RWMutex
	routedCalls             routedCallIdentities // Protected by mu.
	persistMu               sync.Mutex
	commandsWriteFailed     bool                    // Protected by mu. Retries command persistence after any write error.
	commandsHandler         func(*acp.AgentProcess) // Protected by mu.
	commandsView            atomic.Pointer[advertisedCommandsView]
	commandsApplyState      atomic.Uint32 // Bit 0 owns the task; bit 1 requests another snapshot.
	// runtimeApplySlot serializes live runtime reconfiguration with prompt runtime admission;
	// a channel so a canceled waiter can leave. Order: slot before persistMu and mu. Protected by mu.
	runtimeApplySlot           chan struct{}
	goalStopMu                 sync.Mutex // Orders Goal pause persistence before interrupted setup recovery.
	conversationRewindReserved bool
	replacementReserved        bool
	sideDeleteReserved         bool
	replacedBySessionID        string
	providerProxyRouteID       string
	providerRouteKnown         bool

	ID                string
	ProfileID         string
	Name              string
	AgentName         string
	Provider          string
	Model             string
	ReasoningEffort   string
	Speed             speedpkg.Speed
	ACPOptions        []acp.SessionConfigOptionSelection
	SpeedResolution   *speedpkg.Resolution
	RuntimeStatus     RuntimeStatus
	RuntimeTransition RuntimeTransitionStrategy
	RuntimeFailure    string
	// runtimeFailureFromLiveApply marks RuntimeFailure as a refused live selection apply,
	// which a newer saved selection supersedes. Protected by mu.
	runtimeFailureFromLiveApply bool
	// runtimeConfigUnverified marks a failed live rollback: the provider config may differ
	// from the effective selection until a configure or replacement succeeds. Protected by mu.
	runtimeConfigUnverified bool
	// liveTurnRuntime holds the runtime a running turn still uses after a live change its
	// provider honors only from the next turn. Protected by mu.
	liveTurnRuntime   *liveTurnRuntime
	RuntimeGeneration int64
	RuntimeRecovery   *store.SessionRuntimeRecovery
	// authRecoveryExhausted skips the provider sign-in wait after a turn exhausted it, until a
	// turn completes or its provider changes, so queued turns fail immediately. Protected by mu.
	currentPromptRecovery     *promptRecoveryState
	authRecoveryExhausted     bool
	SelectedRuntime           *RuntimeSelection
	RuntimeSelectionRevision  int64
	EffectiveWorkspaceAccess  string
	EffectivePermissions      string
	EffectiveSessionApproval  string
	PermissionRules           []store.SessionPermissionRule
	effectiveProviderAuthMode compozyconfig.ProviderAuthMode
	providerHomePolicy        compozyconfig.ProviderHomePolicy
	WorkspaceID               string
	Workspace                 string
	WorktreeID                string
	CWD                       string
	Type                      Type
	Lineage                   *store.SessionLineage
	State                     State
	stopCause                 StopCause
	// daemonShutdownExit keeps a reclassified shutdown exit interrupted across finalization retries.
	daemonShutdownExit      bool
	stopInitiated           bool
	fatalPromptFailure      bool
	quotaWaitExitReconciled bool
	quotaWaitRefreshMu      sync.Mutex
	stopEscalated           bool
	stopVerificationFailed  bool
	stopActor, stopDetail   string
	stopSeq                 int64
	pendingStopActor        string
	stopReason              store.StopReason
	failure                 *store.SessionFailure
	ACPSessionID            string
	ACPCaps                 acp.Caps
	ACPCapsKnown            bool
	AdvertisedCommands      []store.SessionAdvertisedCommand
	advertisedCommandsGen   uint64
	Liveness                *store.SessionLivenessMeta
	SoulSnapshotID          string
	SoulDigest              string
	ParentSoulDigest        string
	AttachedTo              string
	AttachExpiresAt         *time.Time
	TranscriptEpoch         int64
	PendingCredentialCount  int
	PendingPermissionCount  int
	PendingClarifyCount     int
	store.BlockerState
	AttentionRevision   int64
	LastSettledRevision int64
	LastSeenRevision    int64
	LastSeenAt          *time.Time
	AttentionChangedAt  *time.Time
	EndedEarlyTurnID    string
	FailureSeenAt       *time.Time
	PendingInteractions []store.PendingInteraction
	CreatedAt           time.Time
	UpdatedAt           time.Time
	creationProfile     *store.SessionCreationProfile
	creationOptions     *store.SessionCreationOptions
	creationIdentity    *store.SessionCreationIdentity
	providerRoute       compozyconfig.ResolvedAgent
	acceptedRoute       *store.SessionAcceptedRoute
	restartBoundary     *store.SessionRestartCheckpoint
	earlyStopRetry      store.SessionEarlyStopRetry
	earlyStopRetryDirty bool
	quotaWaitTTL        *store.SessionQuotaWaitTTL
	// Promotion preserves the original derivation and imported context.
	sidePromotion       *store.SessionSidePromotion
	derivation          *store.SessionDerivation
	importedContext     *store.SessionImportedContext
	pendingResumeReplay string
	// pendingDeriveReceipt is taken by the first catalog registration of a derived child.
	pendingDeriveReceipt *store.SessionDerivationReceipt
	// deriveCommitted marks the irreversible commit of a derived child's registration
	// transaction; from then on a failed start retains the child instead of sweeping it.
	deriveCommitted bool
	// acceptedCommand is the explicit route command of the accepted attempt ("" when the
	// route inherited its command); in-memory only, so automatic recovery keeps the seat.
	acceptedCommand                   string
	acceptedSessionEnv                compozyconfig.SessionEnv
	agentDef                          compozyconfig.AgentDef
	startupManifest                   acp.StartupManifest
	nativeToolsUnavailable            bool
	sessionDir                        string
	metaPath, dbPath                  string
	recorder                          EventRecorder
	contextHistory                    *contextHistory // belongs to recorder
	process                           *AgentProcess
	worktreeForkReserved              bool
	worktreeBindingReserved           bool
	agentStart                        agentStart // Protected by mu.
	worktreeBindingAdmissionMu        sync.RWMutex
	worktreeTransition                *store.SessionWorktreeTransition
	promptSetupCount                  int
	promptSetupDone                   chan struct{}
	repeat                            repeatGuard
	waitRegistry                      *sessionWaitRegistry
	currentTurnID, lastReleasedTurnID string
	openToolCalls                     map[string]bool
	remoteSpawnDecisions              map[string]remoteSpawnDecision
	toolEventsObserved                bool
	hasBoundarySteer                  bool
	currentTurnSource                 TurnSource
	currentPromptMessage              string
	currentPromptDelivery             PromptDelivery
	currentPromptMeta                 acp.PromptMeta
	currentTurnHop                    turnHopState
	currentSkillInvocations           []commandpkg.Invocation
	currentPromptCancel               context.CancelFunc
	currentPromptCancelTurn           string
	promptCancelRequested             bool
	turnStop                          *turnStopRun
	turnStopPending                   bool
	currentPromptDone                 chan struct{}
	providerRedactions                []func()
	// inputPromotionActive keeps at most one long-turn queue promotion pass running per session.
	inputPromotionActive atomic.Bool
	// inputPromotionRerun records a promotion request made while a pass runs, so that pass repeats.
	inputPromotionRerun atomic.Bool
	// promotedSteers holds long-turn promotions whose injection is still pending, so an asynchronous
	// fallback returns the message to after-turn delivery instead of leaving it as a queued steer.
	promotedSteers sync.Map
	// promotionDeclined maps a queued entry whose promotion input.pre_submit refused to the turn it was
	// refused in, so later passes of that turn leave it for ordinary after-turn dispatch.
	promotionDeclined sync.Map
}

func (s *Session) addProviderSecretRedactions(cleanups []func()) {
	if s == nil || len(cleanups) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.providerRedactions = append(s.providerRedactions, cleanups...)
}

func (s *Session) hasProviderSecretRedactions() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.providerRedactions) != 0
}

func (s *Session) clearProviderSecretRedactions() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cleanups := append([]func(){}, s.providerRedactions...)
	s.providerRedactions = nil
	s.mu.Unlock()
	runProviderSecretRedactions(cleanups)
}

// ApprovePermission resolves one pending permission request for an active session.
func (s *Session) ApprovePermission(ctx context.Context, req acp.ApproveRequest) error {
	if s == nil {
		return errors.New("session: session is required")
	}
	if ctx == nil {
		return errors.New("session: approval context is required")
	}

	s.mu.RLock()
	state := s.State
	process := s.process
	s.mu.RUnlock()

	if state != StateActive {
		return fmt.Errorf("%w: %s", ErrSessionNotActive, s.ID)
	}
	if process == nil {
		return errors.New("session: agent process is not available")
	}
	return process.ApprovePermission(ctx, req)
}

// RequestPermission asks the active session process for a permission decision.
func (s *Session) RequestPermission(
	ctx context.Context,
	req acp.RequestPermissionRequest,
) (acp.RequestPermissionResponse, error) {
	if s == nil {
		return acp.RequestPermissionResponse{}, errors.New("session: session is required")
	}
	if ctx == nil {
		return acp.RequestPermissionResponse{}, errors.New("session: permission context is required")
	}

	s.mu.RLock()
	state := s.State
	process := s.process
	s.mu.RUnlock()

	if state != StateActive {
		return acp.RequestPermissionResponse{}, fmt.Errorf("%w: %s", ErrSessionNotActive, s.ID)
	}
	if process == nil {
		return acp.RequestPermissionResponse{}, errors.New("session: agent process is not available")
	}
	return process.RequestPermission(ctx, req)
}

func (s *Session) clearProcess(now time.Time) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.captureProcessCapabilitiesLocked()
	s.process = nil
	if !now.IsZero() {
		s.UpdatedAt = now
	}
}

func (s *Session) rollbackActivation(now time.Time) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.process = nil
	s.ACPSessionID = ""
	s.acceptedRoute = nil
	s.acceptedCommand = ""
	s.acceptedSessionEnv = nil
	s.ACPCaps = acp.Caps{}
	s.ACPCapsKnown = false
	s.Liveness = nil
	s.State = StateStarting
	if !now.IsZero() {
		s.UpdatedAt = now
	}
}
