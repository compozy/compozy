package browser

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/ctxlock"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

type ServiceConfig struct {
	ObserveTab             func(context.Context, Actor, *TabSnapshot, CloseReason)
	Sessions               SessionDirectory
	LiveConfig             func() LiveConfig
	Runtime                RuntimeConfig
	Login                  LoginConfig
	Media                  MediaConfig
	Journal                JournalBackend
	Processes              ProcessSnapshotter
	PreNavigate            func(context.Context, NavigationRequest, bool) error
	Observe                func(context.Context, NavigationRequest, bool, string) error
	Installer              *headless.Installer
	Pool                   *headless.Pool
	OpenPage               func(context.Context, headless.Profile) (PageDriver, error)
	OpenIdleJar            func(headless.Profile) (IdleJar, bool)
	Database               func(context.Context, string) (*workspacedb.DB, error)
	Guard                  NavGuard
	Hooks                  []NavigationHook
	Authorize              func(context.Context, Actor) error
	MaxTabs, WorkspaceTabs int
	IdleTimeout            time.Duration
}

type Manager struct {
	downloads        downloadBudget
	finishSeq        uint64
	unloads          map[pageKey]*pageUnload
	nextPage         atomic.Uint64
	nextRef          atomic.Uint64
	groups           map[SessionScope]groupHistory
	pending          map[pageKey]*liveTab
	placements       ctxlock.Mutex
	catalog          catalogStream
	recentlyClosed   []closedTab
	cleanup          sync.WaitGroup
	cfg              ServiceConfig
	mu               sync.Mutex
	tabs             map[string]*liveTab
	pendingLoopOpens map[string]pendingLoopOpen
	dormant          map[string]dormantTab
	indexing         map[tabScope]*tabIndex
	removing         map[string]string
	tickets          *AttachTickets
	closed           bool
	// ending is done at the deadline of Shutdown, or when Shutdown returns. It ends each step that does not
	// follow its caller.
	ending context.Context
	end    context.CancelFunc
}

type liveTab struct {
	// Manager.mu protects calls and the creator's finish time.
	calls                   int
	pageCalls               pageCalls
	finishedAt              time.Time
	finishRead              uint64
	finishPending           bool
	creatorArchived         bool
	stopOnce, pageOnce      sync.Once
	pageErr, driverCloseErr error
	agents                  map[string]*agentActivity
	incarnation             uint64
	switchSource            uint64
	switchFromHome          *string // Manager.mu protects the original home during a runtime switch.
	anchor                  string
	homeVersion             uint64 // Manager.mu protects the pending-open fence.
	homeKnown               bool
	shelvedAt               int64
	attachingPage           uint64
	profileGeneration       int64
	createdAfter            int64
	iconVersion             uint64
	iconRequests            chan iconRequest
	pointers                chan PointerEvent
	resourceChecks          chan func() // Only the event worker uses this field.
	findMu                  sync.Mutex
	findOverlay             bool
	findViewer              findViewer // Protected by mu.
	nav                     tabNavigation
	pageContext             int
	popupResult             chan string // Protected by mu. The event worker completes each request.
	popups                  map[string]*popupPage
	watchDone               <-chan struct{}
	manager                 *Manager
	lease                   *ProfileLease
	media                   tabMedia
	vault                   *VaultFill
	loginDocs               loginDocuments
	watches                 tabWatches
	owner                   Actor
	id                      string
	profile                 headless.Profile
	requestedRuntime        RuntimeKind
	restore                 *tabRestore
	driver                  PageDriver
	control                 *SessionControl
	hub                     *StreamHub
	values                  *RedactedValues
	logs                    *LogBuffers
	cancel                  context.CancelFunc
	workers                 sync.WaitGroup
	mu                      sync.Mutex
	info                    TabSnapshot
	frames                  map[string]string
	frameParents            map[string]string
	emulation               frameEmulation
	requests                map[string]pendingRequest
	networkAt               time.Time
	blocked                 uint64
	refused                 uint64 // Counts each denied request, also a resource of a loaded page.
	status                  int
	opening, closing        bool
	slotDeferred            bool        // Manager.mu protects admission to the awake tab limit.
	loopClose               CloseReason // Manager.mu protects the terminal intent across open and switch reservations.
	closeCause              string      // Protected by Manager.mu. The failure that closed the tab, without page data.
	ready                   bool
	attaching               *TabSnapshot // Protected by Manager.mu. Only the local renderer can read this view.
	activity                time.Time

	loginEpoch uint64 // Protected by control.mu.
}

var _ Service = (*Manager)(nil)

func NewService(options *ServiceConfig) *Manager {
	cfg := *options
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 30 * time.Minute
	}
	if cfg.MaxTabs <= 0 {
		cfg.MaxTabs = 32
	}
	if cfg.WorkspaceTabs <= 0 {
		cfg.WorkspaceTabs = 16
	}
	if cfg.Installer == nil {
		cfg.Installer = headless.NewInstaller("", "")
	}
	if cfg.OpenIdleJar == nil && cfg.Pool != nil {
		cfg.OpenIdleJar = openIdleJar(cfg.Pool)
	}
	cfg.initRuntime()
	m := &Manager{
		downloads:        downloadBudget{limit: maxDownloadStorageBytes},
		cfg:              cfg,
		unloads:          make(map[pageKey]*pageUnload),
		pending:          make(map[pageKey]*liveTab),
		tabs:             make(map[string]*liveTab),
		pendingLoopOpens: make(map[string]pendingLoopOpen),
		dormant:          make(map[string]dormantTab),
		indexing:         make(map[tabScope]*tabIndex),
		removing:         make(map[string]string),
		tickets:          NewAttachTickets(),
	}
	m.ending, m.end = context.WithCancel(context.Background())
	m.nextPage.Store(uint64(time.Now().UnixMilli()))
	m.initLogin()
	return m
}

func (m *Manager) EngineStatus(ctx context.Context) (EngineStatus, error) {
	cfg := m.liveConfig()
	if cfg.Disabled {
		return EngineStatus{}, browserDisabled()
	}
	s := cfg.Installer.Status()
	return EngineStatus{
		State:           s.State,
		Version:         s.Version,
		BytesDownloaded: s.BytesDownloaded,
		BytesTotal:      s.BytesTotal,
		ExecutablePath:  s.ExecutablePath,
	}, ctx.Err()
}

func (m *Manager) EnsureEngine(ctx context.Context, a Actor) (EngineStatus, error) {
	if !a.IsOperator || a.Kind != ActorHuman {
		return EngineStatus{}, failure(ErrorCodeOperatorOnly, "Only an operator can install Chromium.")
	}
	cfg := m.liveConfig()
	if cfg.Disabled {
		return EngineStatus{}, browserDisabled()
	}
	_, err := cfg.Installer.Ensure(ctx)
	status, statusErr := m.EngineStatus(ctx)
	return status, errors.Join(driverError(err), statusErr)
}

func (m *Manager) authorize(ctx context.Context, a Actor) error {
	if m.liveConfig().Disabled {
		return browserDisabled()
	}
	if !validActor(a) || a.ProfileID == "" || a.WorkspaceID == "" {
		return denied()
	}
	if m.cfg.Authorize != nil {
		return m.cfg.Authorize(ctx, a)
	}
	return ctx.Err()
}

func missingTab() error { return failure(ErrorCodeTabNotFound, "The browser tab does not exist.") }

func (t *liveTab) same(a Actor) bool {
	return t.owner.WorkspaceID == a.WorkspaceID && t.owner.ProfileID == a.ProfileID
}

func (t *liveTab) snapshot() TabSnapshot {
	return t.snapshotForViewer(false)
}

// Restore the current page, which can differ from the failed link target.
func (t *liveTab) snapshotForRestore() TabSnapshot {
	view, _ := t.restoreState()
	return view
}

// A failed link can leave the previous page active. Mark only a failure of the saved address.
func (t *liveTab) restoreState() (TabSnapshot, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.restoreStateLocked()
}

func (t *liveTab) restoreStateLocked() (TabSnapshot, bool) {
	view := t.snapshotLocked()
	return view, view.LoadError != nil && view.URL == t.values.Scrub(t.nav.retryURL)
}

func (t *liveTab) snapshotLocked() TabSnapshot {
	out := t.info
	out.CanGoBack = t.canGoBackLocked()
	if out.LoadError != nil {
		out.URL = t.values.Scrub(out.URL)
	}
	if t.control != nil {
		out.Control = t.control.Observe()
	} else {
		out.Control = ControlState{Owner: Unclaimed}
	}
	if out.VaultTainted || out.Control.LoginReqID != "" {
		out.FaviconURL = ""
	}
	out.PendingFileChoosers = slices.Clone(out.PendingFileChoosers)
	return out
}

func (m *Manager) lookup(ctx context.Context, a Actor, id string) (*liveTab, error) {
	if err := m.authorize(ctx, a); err != nil {
		return nil, err
	}
	if err := m.lockPage(ctx, a, id); err != nil {
		return nil, err
	}
	defer m.mu.Unlock()
	t := m.tabs[id]
	if t == nil || !t.ready || !t.same(a) || m.removing[a.WorkspaceID] != "" {
		return nil, m.missingLocked(a, id)
	}
	t.activity = time.Now()
	return t, nil
}

func (t *liveTab) stop(ctx context.Context) error {
	return errors.Join(t.stopPage(ctx), t.stopLeasedDriver(ctx))
}

// Runtime switches transfer the lease before they stop the old driver.
func (t *liveTab) stopDriver(ctx context.Context) error {
	return errors.Join(t.stopPage(ctx), t.closeDriver(ctx))
}

func (t *liveTab) closeDriver(ctx context.Context) error {
	if t.driver == nil {
		return nil
	}
	return t.driver.Close(ctx)
}

// Stop producers before revoking private media. Close and sleep can race
// with each other, but neither may return with a live download reader.
func (t *liveTab) stopPage(ctx context.Context) error {
	t.pageOnce.Do(func() {
		t.stopActivity()
		t.mu.Lock()
		t.endServerWaitLocked("closed")
		t.nav.certificates = tabCertificates{}
		t.mu.Unlock()
		if t.cancel != nil {
			// Serialize the final late-reply notification with worker shutdown.
			t.media.viewport.replay.mu.Lock()
			t.cancel()
			t.media.viewport.replay.mu.Unlock()
			t.workers.Wait()
		}
		if t.hub != nil {
			t.pageErr = t.hub.Close(ctx)
		}
		if t.control != nil {
			t.control.Close()
		}
		t.pageErr = errors.Join(t.pageErr, t.closeMedia())
	})
	return t.pageErr
}

func (m *Manager) SetControl(ctx context.Context, a Actor, id string, action ControlAction) (ControlState, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return ControlState{}, err
	}
	if a.Kind == ActorApp || a.Kind == ActorExtension {
		return ControlState{}, denied()
	}
	switch action {
	case ControlTake:
		if err := t.prepareTakeover(a); err != nil {
			return ControlState{}, err
		}
		err = t.control.Take(ctx, a)
		if err == nil {
			t.observe(opControl, "", 0)
		}
	case ControlRelease:
		if err := t.releaseMedia(a); err != nil {
			return ControlState{}, err
		}
		err = t.control.Release(ctx, a)
	default:
		return ControlState{}, invalidAction()
	}
	return t.control.Observe(), errors.Join(err, t.hub.BroadcastControl())
}

func (m *Manager) MintAttachTicket(ctx context.Context, a Actor, b AttachBinding) (AttachTicket, error) {
	return m.mintAttachTicket(ctx, a, b, false)
}

func (m *Manager) mintAttachTicket(ctx context.Context, a Actor, b AttachBinding, takeover bool) (AttachTicket, error) {
	if err := m.authorize(ctx, a); err != nil {
		return AttachTicket{}, err
	}
	if err := m.restoreForViewer(ctx, a, b); err != nil {
		return AttachTicket{}, err
	}
	if err := m.lockPage(ctx, a, b.TabID); err != nil {
		return AttachTicket{}, err
	}
	defer m.mu.Unlock()
	t := m.tabs[b.TabID]
	if t == nil || !t.ready || !t.same(a) || m.removing[a.WorkspaceID] != "" || m.closed {
		return AttachTicket{}, m.missingLocked(a, b.TabID)
	}
	t.activity = time.Now()
	return t.hub.mintTicket(a, b, takeover)
}

func (m *Manager) CloseLoopRunTabs(ctx context.Context, id string, reason CloseReason) error {
	if id == "" || (reason != CloseLoopCanceled && reason != CloseLoopEnded) {
		return invalidAction()
	}
	m.mu.Lock()
	for tabID, pending := range m.pendingLoopOpens {
		if pending.runID == id && pending.reason == "" {
			pending.reason = reason
			m.pendingLoopOpens[tabID] = pending
		}
	}
	// A reserved tab cannot retire until its current driver and lease are known.
	for _, t := range m.tabs {
		if t.owner.LoopRunID == id && t.loopClose == "" {
			t.loopClose = reason
		}
	}
	m.mu.Unlock()
	return errors.Join(
		m.closeDormantRun(ctx, id, reason),
		m.retireMatching(ctx, func(t *liveTab) bool { return t.owner.LoopRunID == id }, reason),
	)
}

func (m *Manager) closeMatching(ctx context.Context, match func(*liveTab) bool, mark bool) error {
	var reason CloseReason
	if mark {
		reason = CloseProfileCleared
	}
	return m.retireMatching(ctx, match, reason)
}

func (m *Manager) PrepareWorkspaceRemoval(ctx context.Context, ws string) (RemovalHandle, error) {
	gate := &m.cfg.Runtime.state.gate
	if err := gate.Lock(ctx); err != nil {
		return RemovalHandle{}, err
	}
	defer gate.Unlock()
	if err := ctx.Err(); err != nil {
		return RemovalHandle{}, err
	}
	return m.reserveRemoval(ws)
}

func (m *Manager) reserveRemoval(ws string) (RemovalHandle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ws == "" || m.removing[ws] != "" {
		return RemovalHandle{}, denied()
	}
	for _, t := range m.tabs {
		if t.owner.WorkspaceID == ws && !t.ready {
			return RemovalHandle{}, denied()
		}
	}
	h := RemovalHandle{ID: rand.Text(), WorkspaceID: ws}
	m.removing[ws] = h.ID
	return h, nil
}

func (m *Manager) RollbackWorkspaceRemoval(ctx context.Context, h RemovalHandle) error {
	return m.finishRemoval(ctx, h, false)
}

func (m *Manager) CommitWorkspaceRemoval(ctx context.Context, h RemovalHandle) error {
	return m.finishRemoval(ctx, h, true)
}

func (m *Manager) finishRemoval(ctx context.Context, h RemovalHandle, commit bool) error {
	m.mu.Lock()
	valid := h.ID != "" && m.removing[h.WorkspaceID] == h.ID
	m.mu.Unlock()
	if !valid {
		return denied()
	}
	if commit {
		if err := m.closeMatching(
			ctx,
			func(t *liveTab) bool { return t.owner.WorkspaceID == h.WorkspaceID },
			false,
		); err != nil {
			return err
		}
	}
	if commit && m.cfg.Journal != nil {
		m.cfg.Journal.ForgetWorkspace(h.WorkspaceID)
	}
	m.mu.Lock()
	for id, d := range m.dormant {
		if commit && d.workspace == h.WorkspaceID {
			delete(m.dormant, id)
		}
	}
	delete(m.removing, h.WorkspaceID)
	m.mu.Unlock()
	return nil
}

func (m *Manager) Sweep(ctx context.Context, now time.Time) error {
	err := errors.Join(m.sweepPages(ctx, now, nil), m.sweepIdleLogins(ctx))
	// The end of the daemon stops the sweep of the logins early, and Shutdown repeats it with the same browsers.
	if m.cfg.Pool != nil && ctx.Err() == nil {
		err = errors.Join(err, m.cfg.Pool.ReapIdle(now))
	}
	return errors.Join(
		err,
		m.sweepLogin(ctx),
		m.checkpointRuntime(ctx, now),
		m.pruneJournal(ctx, now),
	)
}
