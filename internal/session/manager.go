package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/toolmeta"
)

const (
	defaultLifecycleTimeout = 5 * time.Second
	defaultPromptBufferSize = 128
)

var defaultPromptRecoveryDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}

var (
	// ErrSessionNotFound reports that the requested active session does not exist.
	ErrSessionNotFound = errors.New("session: session not found")
	// errSessionMetaIdentityMismatch marks metadata whose stored id differs from its
	// directory. It travels with ErrSessionNotFound so callers that only need "not
	// usable" keep working, while ancestry walks can tell it apart from absence.
	errSessionMetaIdentityMismatch = errors.New("metadata identity mismatch")
	// ErrSessionNotActive reports that a known session cannot accept live approvals or prompts.
	ErrSessionNotActive = errors.New("session: session is not active")
	// ErrPendingPermissionNotFound reports that no waiting permission matched the approval request.
	ErrPendingPermissionNotFound = errors.New("session: pending permission not found")
	ErrPendingPermissionExpired  = fmt.Errorf("%w: permission request expired", ErrPendingPermissionNotFound)
	ErrPendingPermissionCanceled = fmt.Errorf("%w: permission request canceled", ErrPendingPermissionNotFound)
	// ErrPendingPermissionConflict reports that the approval request matched multiple pending permissions.
	ErrPendingPermissionConflict = errors.New("session: pending permission lookup is ambiguous")
	// ErrInvalidPermissionDecision reports an approval decision unsupported by the pending provider request.
	ErrInvalidPermissionDecision = errors.New("session: invalid permission decision")
	// ErrInvalidRuntimeOverride reports that a session runtime override is invalid.
	ErrInvalidRuntimeOverride = errors.New("session: invalid runtime override")
	// ErrRuntimeOverrideProviderRequired reports a runtime override that needs a provider. It matches
	// ErrInvalidRuntimeOverride.
	ErrRuntimeOverrideProviderRequired = fmt.Errorf("%w: provider is required", ErrInvalidRuntimeOverride)
	// ErrValidation reports structurally invalid session creation input.
	ErrValidation = errors.New("session: validation failed")
	// ErrHostedMCPUnavailable reports that a session requiring Compozy tools cannot host them.
	ErrHostedMCPUnavailable = errors.New("session: required hosted MCP is unavailable")
	// ErrConversationRewindBusy reports that live session work prevents a safe rewind.
	ErrConversationRewindBusy = errors.New("session: conversation rewind requires an idle session")
	// ErrConversationRewindManaged reports that daemon-managed sessions cannot be rewound.
	ErrConversationRewindManaged = errors.New("session: managed sessions cannot be rewound")
	// ErrConversationRewindFenceConflict reports that the visible transcript changed before rewind.
	ErrConversationRewindFenceConflict = errors.New("session: conversation rewind transcript changed")
)

// NewManager constructs a session manager with sensible defaults.
func NewManager(opts ...Option) (*Manager, error) {
	homePaths, err := compozyconfig.ResolveHomePaths()
	if err != nil {
		return nil, fmt.Errorf("session: resolve home paths: %w", err)
	}

	manager := &Manager{
		sessions:                   make(map[string]*Session),
		pending:                    make(map[string]sessionReservation),
		finalizing:                 make(map[string]*sessionFinalization),
		conversationFinalizing:     make(map[string]*conversationFinalization),
		conversationOperationLocks: make(map[string]*conversationOperationLock),
		promptDrains:               make(map[chan struct{}]struct{}),
		managedInputLeases:         make(map[string]managedInputLease),
		promptAdmissionLocks:       make(map[string]*promptAdmissionLock),
		startLifecycle: sessionStartLifecycle{
			runs: make(map[string]*sessionStartRun),
		},
		resumeLifecycle: sessionResumeLifecycle{
			runs: make(map[string]*sessionResumeRun),
		},
		soulLocks:             make(map[string]chan struct{}),
		sessionHealthHookLast: make(map[string]time.Time),
		streamEvents:          newSessionEventBroadcaster(),
		catalogEvents:         newSessionCatalogBroadcaster(),
		presenceLeases:        make(map[sessionPresenceKey]sessionPresenceLease),
		notifyConfig:          compozyconfig.DefaultAttentionConfig(),
		notifyLastBySession:   make(map[string]time.Time),
		spawnWakeEventIDs:     make(map[string]struct{}),
		logger:                slog.Default(),
		driver:                NewACPDriverAdapter(acp.New()),
		homePaths:             homePaths,
		readSessionMeta:       store.ReadSessionMeta,
		openStore: func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			return sessiondb.OpenSessionDB(ctx, owner, path)
		},
		supervision:                  compozyconfig.DefaultSessionSupervisionConfig(),
		busyInput:                    compozyconfig.DefaultSessionBusyInputConfig(),
		messaging:                    compozyconfig.DefaultSessionMessagingConfig(),
		sessionHealthStaleAfter:      compozyconfig.DefaultHeartbeatConfig().SessionHealthStaleAfter,
		sessionHealthHookMinInterval: compozyconfig.DefaultHeartbeatConfig().SessionHealthHookMinInterval,
		now: func() time.Time {
			return time.Now().UTC()
		},
		newSessionID:                newIDGenerator("sess"),
		newTurnID:                   newIDGenerator("turn"),
		newRunID:                    newIDGenerator("run"),
		newRepairEventID:            newIDGenerator("ev"),
		newInteractionID:            newULIDGenerator("int"),
		newPresenceLeaseID:          newULIDGenerator("prl"),
		newNotificationID:           newULIDGenerator("ntf"),
		newWaitID:                   newULIDGenerator("wait"),
		acquireSessionDBFamilyLease: sessiondb.AcquireFamilyLease,
		promptBufSize:               defaultPromptBufferSize,
		promptRecoveryDelays:        append([]time.Duration(nil), defaultPromptRecoveryDelays...),
		authRecoveryDelays:          compozyconfig.DefaultSessionAuthRecoveryConfig().Delays(),
		authRecoveryWindow:          compozyconfig.DefaultSessionAuthRecoveryConfig().Window,
		soulRefreshTimeout:          defaultLifecycleTimeout,
		replacementStopInitialDelay: replacementStopRetryInitial,
		replacementStopMaximumDelay: replacementStopRetryMaximum,
	}

	for _, opt := range opts {
		if opt != nil {
			opt(manager)
		}
	}

	if err := manager.applyRuntimeDefaults(); err != nil {
		return nil, err
	}
	if err := manager.startRuntime(manager.lifecycleCtx); err != nil {
		return nil, err
	}

	manager.bindMessageReceipts(manager.publishMessageReceipt)
	return manager, nil
}

func (m *Manager) startRuntime(ctx context.Context) error {
	m.installDeletedSessionWorker(ctx)
	m.attentionReconciliation.ctx, m.attentionReconciliation.cancel = context.WithCancel(ctx)
	if err := m.initializeRuntime(); err != nil {
		m.stopAttentionReconciliation()
		m.deletedSessions.stop()
		cleanup, cancel := m.lifecycleCleanupContext()
		defer cancel()
		return errors.Join(err, m.shutdownProcessWatchers(cleanup), m.shutdownQueryStoreRuntime(cleanup))
	}

	return nil
}

func (m *Manager) initializeRuntime() error {
	m.workSignals = NewWorkSignalRegistry(WorkSignalSource{
		Kind: WorkSignalAgentProgress, Source: SignalSourceFunc(m.progressSignals),
	}, WorkSignalSource{Kind: WorkSignalHeldPermission, Source: SignalSourceFunc(m.heldPermissionSignals)})
	m.waitRegistry = newSessionWaitRegistry(m.newWaitID, m.now, m.newWaitAfterFunc)
	if err := compozyconfig.EnsureHomeLayout(m.homePaths); err != nil {
		return fmt.Errorf("session: ensure home layout: %w", err)
	}
	if err := m.startRuntimeOwners(); err != nil {
		return err
	}
	m.cleanupDeleteTombstones()
	m.cleanupWorkspaceAttachmentDeleteTombstones()
	return m.reconcilePromotedSide(m.lifecycleCtx, "")
}

// Get returns the active in-memory session by id.
func (m *Manager) Get(id string) (*Session, bool) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	session, ok := m.sessions[target]
	return session, ok
}

func (m *Manager) isPending(id string) bool {
	target := strings.TrimSpace(id)
	if target == "" {
		return false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if _, ok := m.pending[target]; ok {
		return true
	}
	_, ok := m.conversationFinalizing[target]
	return ok
}

type conversationFinalization struct {
	done       chan struct{}
	allowReads bool
}

func (m *Manager) beginConversationFinalization(id string) error {
	return m.beginConversationBarrier(id, false)
}

func (m *Manager) beginConversationBarrier(id string, allowReads bool) error {
	target := strings.TrimSpace(id)
	if target == "" {
		return errors.New("session: conversation finalization session id is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conversationFinalizing == nil {
		m.conversationFinalizing = make(map[string]*conversationFinalization)
	}
	if _, exists := m.conversationFinalizing[target]; exists {
		return fmt.Errorf("%w: %s", ErrSessionNotActive, target)
	}
	m.conversationFinalizing[target] = &conversationFinalization{done: make(chan struct{}), allowReads: allowReads}
	return nil
}

func (m *Manager) blockConversationReads(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.conversationFinalizing[id].allowReads = false
}

func (m *Manager) endConversationFinalization(id string) {
	target := strings.TrimSpace(id)
	m.mu.Lock()
	finalization, exists := m.conversationFinalizing[target]
	if exists {
		delete(m.conversationFinalizing, target)
		close(finalization.done)
	}
	m.mu.Unlock()
}

func (m *Manager) waitForConversationFinalization(ctx context.Context, id string) error {
	return m.waitForConversationBarrier(ctx, id, false)
}

func (m *Manager) waitForConversationBarrier(ctx context.Context, id string, stopping bool) error {
	target := strings.TrimSpace(id)
	if ownsConversationOperation(ctx, target) {
		return nil
	}
	m.mu.RLock()
	finalization := m.conversationFinalizing[target]
	blocked := finalization != nil && (stopping || !finalization.allowReads)
	m.mu.RUnlock()
	if !blocked {
		return nil
	}
	select {
	case <-finalization.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("session: wait for conversation finalization for %q: %w", target, ctx.Err())
	}
}

// SetTurnEndNotifier installs a post-construction callback invoked after each
// prompt turn finishes.
func (m *Manager) SetTurnEndNotifier(fn TurnEndNotifier) {
	if m == nil {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.turnEndNotifier = fn
}

// AddTurnEndNotifier appends a post-construction callback without replacing
// callbacks already installed by other daemon subsystems.
func (m *Manager) AddTurnEndNotifier(fn TurnEndNotifier) {
	if m == nil || fn == nil {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	previous := m.turnEndNotifier
	if previous == nil {
		m.turnEndNotifier = fn
		return
	}
	m.turnEndNotifier = func(ctx context.Context, identity PromptRunIdentity) {
		previous(ctx, identity)
		fn(ctx, identity)
	}
}

// IsPrompting reports whether the target session currently has an in-flight
// prompt setup or active turn.
func (m *Manager) IsPrompting(id string) bool {
	session, ok := m.Get(id)
	if !ok {
		return false
	}
	return session.IsPrompting()
}

func (m *Manager) currentTurnEndNotifier() TurnEndNotifier {
	if m == nil {
		return nil
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.turnEndNotifier
}

// List returns active in-memory sessions in stable order.
func (m *Manager) List() []*Info {
	ctx := m.fallbackLifecycleContext()
	if ctx == nil {
		ctx = context.Background()
	}
	visible, err := m.projectSessionMoves(ctx, m.activeSessionInfos(), true)
	if err != nil {
		m.logger.Warn("session: read active session move visibility", "error", err)
		return nil
	}
	return visible
}

func (m *Manager) activeSessionInfos() []*Info {
	sessions := m.activeSessions()

	infos := make([]*Info, 0, len(sessions))
	for _, session := range sessions {
		infos = append(infos, m.sessionInfoForRead(session))
	}

	slices.SortFunc(infos, func(a, b *Info) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})

	return infos
}

func (m *Manager) activeSessions() []*Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, session := range m.sessions {
		sessions = append(sessions, session)
	}
	return sessions
}

// ProcessActivity reports sampling demand without hydrating session read models.
func (m *Manager) ProcessActivity() (live bool, toolBusy bool) {
	for _, target := range m.activeSessions() {
		target.mu.RLock()
		active := target.State != StateStopped
		busy := active && target.Liveness != nil && target.Liveness.Activity != nil &&
			target.Liveness.Activity.CurrentTool != ""
		target.mu.RUnlock()
		live = live || active
		if busy {
			return true, true
		}
	}
	return live, false
}

func (m *Manager) lookup(id string) (*Session, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, errors.New("session: session id is required")
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	session, ok := m.sessions[target]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrSessionNotFound, target)
	}
	return session, nil
}

func (m *Manager) activate(session *Session) error {
	if session == nil {
		return errors.New("session: session is required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if current, ok := m.sessions[session.ID]; ok {
		if current == session {
			return nil
		}
		return fmt.Errorf("session: session %q is already active", session.ID)
	}

	reservation, reserved := m.pending[session.ID]
	if !reserved {
		return fmt.Errorf("session: session %q has no start reservation", session.ID)
	}
	if reservation.workspaceID != strings.TrimSpace(session.WorkspaceID) {
		return fmt.Errorf(
			"session: session %q workspace %q does not match reserved workspace %q",
			session.ID,
			strings.TrimSpace(session.WorkspaceID),
			reservation.workspaceID,
		)
	}
	delete(m.pending, session.ID)
	m.sessions[session.ID] = session
	return nil
}

func (m *Manager) registerStarting(session *Session) error {
	if session == nil {
		return errors.New("session: starting session is required")
	}
	if session.Info().State != StateStarting {
		return fmt.Errorf("session: register starting %q: %w", session.ID, ErrInvalidStateTransition)
	}
	if err := m.activate(session); err != nil {
		return err
	}
	m.startLifecycle.notifyStopWaiters(session.ID)
	return nil
}

func (m *Manager) pendingSessionForWorkspace(workspaceID string) (string, bool) {
	targetWorkspace := strings.TrimSpace(workspaceID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	for sessionID, reservation := range m.pending {
		if reservation.workspaceID == targetWorkspace {
			return sessionID, true
		}
	}
	return "", false
}

func (m *Manager) releaseReservation(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pending, id)
}

// remove retires runtime bookkeeping and invalidates reserved publication baselines.
func (m *Manager) remove(id string) {
	target := strings.TrimSpace(id)
	m.mu.Lock()
	if finalization, ok := m.finalizing[target]; ok {
		close(finalization.done)
	}
	delete(m.sessions, target)
	delete(m.pending, target)
	delete(m.finalizing, target)
	delete(m.settlingStoppedChildren, target)
	m.mu.Unlock()

	m.soulLocksMu.Lock()
	delete(m.soulLocks, target)
	m.soulLocksMu.Unlock()

	m.forgetSpawnWakeEvents(target)
	m.attentionCommitMu.Lock()
	delete(m.attentionPublished, target)
	m.attentionCommitMu.Unlock()
}

func (m *Manager) removeActive(id string) {
	target := strings.TrimSpace(id)

	m.mu.Lock()
	delete(m.sessions, target)
	delete(m.pending, target)
	m.mu.Unlock()

	m.soulLocksMu.Lock()
	delete(m.soulLocks, target)
	m.soulLocksMu.Unlock()
	m.forgetSpawnWakeEvents(target)
}

// The daemon binds the session MCP reader after it creates the runtime registry.
func (m *Manager) lookupToolMetadata(workspaceID, toolID string) (toolmeta.DescriptorMetadata, bool) {
	lookup, ok := m.mcpReader.(toolmeta.DescriptorLookup)
	if !ok {
		return toolmeta.DescriptorMetadata{}, false
	}
	return lookup.LookupToolMetadata(workspaceID, toolID)
}
