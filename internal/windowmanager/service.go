package windowmanager

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/ctxlock"
)

const defaultDesktopName = "Desktop 1"

// Manager coordinates semantic commands, transient clients, and subscriptions.
type Manager struct {
	repository             Repository
	workspaces             WorkspaceResolver
	layouts                LayoutResourceRegistry
	defaults               Config
	now                    func() time.Time
	generate               idGenerator
	subscriptionBuffer     int
	eventObserver          EventObserver
	clientObserver         ClientUnregisteredObserver
	globalShortcutObserver GlobalShortcutFailureObserver
	workspaceConfig        WorkspaceConfigResolver
	appDeprecationObserver AppDeprecationObserver
	registeredApp          func(string) bool
	deprecationObserver    DeprecationObserver
	defaultsMu             sync.RWMutex

	mu               sync.Mutex
	closed           bool
	workspaceLocks   map[WorkspaceID]*workspaceLock
	clients          map[WorkspaceID]map[ClientID]ClientView
	clientTokens     map[WorkspaceID]map[ClientID][32]byte
	commandEndpoints map[WorkspaceID]map[ClientID]*clientCommandEndpoint
	hubs             map[WorkspaceID]*subscriptionHub
	coalescer        *activeCoalescer
}

type workspaceLock struct {
	ctxlock.Mutex
	references int
	retired    bool
	repairFrom Revision
	repairTo   Revision
}

// UpdateDefaults atomically replaces validated runtime defaults for future commands.
func (m *Manager) UpdateDefaults(defaults Config) error {
	canonical, err := canonicalConfig(defaults)
	if err != nil {
		return fmt.Errorf("validate window manager defaults: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	m.defaultsMu.Lock()
	m.defaults = canonical
	m.defaultsMu.Unlock()
	return nil
}

func (m *Manager) defaultConfig() Config {
	m.defaultsMu.RLock()
	defer m.defaultsMu.RUnlock()
	return cloneConfig(m.defaults)
}

var _ Service = (*Manager)(nil)

// NewService constructs the daemon-authoritative window manager.
func NewService(
	repository Repository,
	workspaces WorkspaceResolver,
	layouts LayoutResourceRegistry,
	defaults Config,
	options ...Option,
) (*Manager, error) {
	if repository == nil {
		return nil, errors.New("window manager repository is required")
	}
	if workspaces == nil {
		return nil, errors.New("window manager workspace resolver is required")
	}
	if layouts == nil {
		layouts = emptyLayoutRegistry{}
	}
	canonical, err := canonicalConfig(defaults)
	if err != nil {
		return nil, fmt.Errorf("validate window manager defaults: %w", err)
	}
	resolved, err := resolveOptions(options)
	if err != nil {
		return nil, err
	}
	manager := &Manager{
		repository:             repository,
		workspaces:             workspaces,
		layouts:                layouts,
		defaults:               canonical,
		now:                    resolved.now,
		generate:               resolved.generate,
		subscriptionBuffer:     resolved.subscriptionBuffer,
		globalShortcutObserver: resolved.globalShortcutObserver,
		eventObserver:          resolved.eventObserver,
		clientObserver:         resolved.clientObserver,
		workspaceConfig:        resolved.workspaceConfig,
		appDeprecationObserver: resolved.appDeprecationObserver,
		registeredApp:          resolved.registeredApp,
		deprecationObserver:    resolved.deprecationObserver,
		workspaceLocks:         make(map[WorkspaceID]*workspaceLock),
		clients:                make(map[WorkspaceID]map[ClientID]ClientView),
		clientTokens:           make(map[WorkspaceID]map[ClientID][32]byte),
		commandEndpoints:       make(map[WorkspaceID]map[ClientID]*clientCommandEndpoint),
		hubs:                   make(map[WorkspaceID]*subscriptionHub),
	}
	manager.coalescer = newActiveCoalescer(resolved.lifecycleContext, manager)
	return manager, nil
}

// Snapshot returns a validated workspace aggregate.
func (m *Manager) Snapshot(ctx context.Context, workspaceID WorkspaceID) (Snapshot, error) {
	if err := m.resolveWorkspace(ctx, workspaceID); err != nil {
		return Snapshot{}, err
	}
	lock, err := m.acquireWorkspaceLock(ctx, workspaceID)
	if err != nil {
		return Snapshot{}, err
	}
	defer m.releaseWorkspaceLock(workspaceID, lock)
	return m.loadSnapshot(ctx, workspaceID)
}

// Execute applies one semantic command through one compare-and-swap commit.
func (m *Manager) Execute(ctx context.Context, request CommandRequest) (Result, error) {
	if err := m.resolveWorkspace(ctx, request.WorkspaceID); err != nil {
		return Result{}, err
	}
	request = m.canonicalCommandApps(ctx, request)
	commandID, err := validateCommandRequest(request)
	if err != nil {
		return Result{}, err
	}
	request, deprecations := canonicalCommandSurfaces(request)
	if err := m.validateOpenApp(request.Payload); err != nil {
		return Result{}, err
	}
	if m.deprecationObserver != nil {
		m.deprecationObserver(ctx, request, deprecations)
	}
	commandID = request.CommandID
	lock, err := m.acquireWorkspaceLock(ctx, request.WorkspaceID)
	if err != nil {
		return Result{}, err
	}
	result, executeErr := func() (Result, error) {
		hadPending := commandID != CommandDesktopSwitch && commandID != CommandWindowFocus &&
			m.coalescer.hasPending(request.WorkspaceID)
		flush := tabActiveFlushResult{}
		if hadPending {
			var flushErr error
			flush, flushErr = m.flushTabActiveLocked(ctx, request.WorkspaceID)
			if flushErr != nil {
				return Result{}, fmt.Errorf("flush tab activation before %q: %w", commandID, flushErr)
			}
		}
		if flush.Applied && (request.ExpectedRevision == flush.From ||
			lock.onlyRepairsSince(request, flush.From)) {
			request.ExpectedRevision = flush.To
		}
		snapshot, loadErr := m.loadSnapshot(ctx, request.WorkspaceID)
		if loadErr != nil {
			return Result{}, loadErr
		}
		rebasedFrom, revisionErr := lock.resolveExpectedRevision(&snapshot, request)
		if revisionErr != nil {
			return Result{}, revisionErr
		}
		if commandID == CommandDesktopSwitch || commandID == CommandWindowFocus {
			return m.executePresentation(snapshot, request, rebasedFrom)
		}
		return m.executeDurable(ctx, snapshot, request, commandID, rebasedFrom)
	}()
	m.releaseWorkspaceLock(request.WorkspaceID, lock)
	if executeErr != nil {
		return Result{}, executeErr
	}
	if result.Applied {
		m.observeCommittedEvent(
			ctx,
			newCommandEvent(result.Snapshot, request, commandID, result.Changes),
		)
	}
	result.Deprecations = deprecations
	return result, nil
}

// Preview reduces and validates without persisting, publishing, or advancing history.
func (m *Manager) Preview(ctx context.Context, request CommandRequest) (Preview, error) {
	if err := m.resolveWorkspace(ctx, request.WorkspaceID); err != nil {
		return Preview{}, err
	}
	request = m.canonicalCommandApps(ctx, request)
	if _, err := validateCommandRequest(request); err != nil {
		return Preview{}, err
	}
	request, deprecations := canonicalCommandSurfaces(request)
	if err := m.validateOpenApp(request.Payload); err != nil {
		return Preview{}, err
	}
	if m.deprecationObserver != nil {
		m.deprecationObserver(ctx, request, deprecations)
	}
	commandID := request.CommandID
	lock, err := m.acquireWorkspaceLock(ctx, request.WorkspaceID)
	if err != nil {
		return Preview{}, err
	}
	defer m.releaseWorkspaceLock(request.WorkspaceID, lock)
	preview, err := m.previewLocked(ctx, lock, request, commandID)
	preview.Deprecations = deprecations
	return preview, err
}

func (m *Manager) previewLocked(
	ctx context.Context,
	lock *workspaceLock,
	request CommandRequest,
	commandID CommandID,
) (Preview, error) {
	snapshot, err := m.loadSnapshot(ctx, request.WorkspaceID)
	if err != nil {
		return Preview{}, err
	}
	if _, err := lock.resolveExpectedRevision(&snapshot, request); err != nil {
		return Preview{}, err
	}
	if commandID == CommandDesktopSwitch || commandID == CommandWindowFocus {
		return m.previewPresentation(snapshot, request)
	}
	client, err := m.prepareDurableRequest(ctx, &snapshot, &request)
	if err != nil {
		return Preview{}, err
	}
	workspaceDefaults, err := m.resolveWorkspaceDefaults(ctx, request.WorkspaceID)
	if err != nil {
		return Preview{}, err
	}
	payload, err := m.resolveLayoutResourceCommand(
		ctx,
		request.WorkspaceID,
		request.Payload,
		workspaceDefaults,
	)
	if err != nil {
		return Preview{}, err
	}
	config, err := effectiveConfig(workspaceDefaults, snapshot.Overrides)
	if err != nil {
		return Preview{}, err
	}
	working := cloneSnapshot(snapshot)
	var focused *WindowID
	var activeDesktop *DesktopID
	if client != nil {
		focused = clonePointer(client.FocusedWindowID)
		activeDesktop = new(client.ActiveDesktopID)
	}
	previewGenerate, err := newPreviewIDGenerator(snapshot, commandID, payload)
	if err != nil {
		return Preview{}, err
	}
	reduced, err := reduceCommandSurfaces(&working, payload, &reducer{
		generate: previewGenerate, config: config, focusedWindow: focused,
		activeDesktop: activeDesktop, activeTabs: clientActiveTabs(client), now: m.now,
	})
	if err != nil {
		return Preview{}, err
	}
	if err := m.validateCommandBindings(ctx, working, payload, reduced.changes); err != nil {
		return Preview{}, err
	}
	var projectedClient *ClientView
	if reduced.changed {
		nextRevision, revisionErr := NextTopologyRevision(snapshot.Revision)
		if revisionErr != nil {
			return Preview{}, revisionErr
		}
		working = NormalizeSnapshot(working)
		if err := ValidateSnapshot(working); err != nil {
			return Preview{}, err
		}
		working.Revision = nextRevision
		projectedClient, err = m.previewDurableClient(working, resolvedProjectionRequest(snapshot, working, request))
		if err != nil {
			return Preview{}, err
		}
	}
	return Preview{
		Snapshot: cloneSnapshot(working), Changed: reduced.changed, Changes: reduced.changes,
		Client: projectedClient,
	}, nil
}

func (m *Manager) loadSnapshot(ctx context.Context, workspaceID WorkspaceID) (Snapshot, error) {
	snapshot, err := m.readRepository(ctx, workspaceID)
	if errors.Is(err, ErrSnapshotNotFound) {
		return initialSnapshot(workspaceID), nil
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("load window snapshot: %w", err)
	}
	if snapshot.WorkspaceID != workspaceID {
		return Snapshot{}, fmt.Errorf("snapshot workspace mismatch: %w", ErrInvalidTopology)
	}
	if err := ValidateSnapshot(snapshot); err != nil {
		return Snapshot{}, err
	}
	return cloneSnapshot(snapshot), nil
}

func initialSnapshot(workspaceID WorkspaceID) Snapshot { return DefaultSnapshot(workspaceID) }
