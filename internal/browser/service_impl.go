package browser

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

type ServiceConfig struct {
	ObserveTab             func(context.Context, Actor, TabSnapshot, CloseReason)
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
	Database               func(context.Context, string) (*workspacedb.DB, error)
	Guard                  NavGuard
	Hooks                  []NavigationHook
	Authorize              func(context.Context, Actor) error
	MaxTabs, WorkspaceTabs int
	IdleTimeout            time.Duration
}

type Manager struct {
	nextPage         atomic.Uint64
	groups           map[SessionScope]groupHistory
	pending          map[pageKey]*liveTab
	placements       sync.Mutex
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
}

type liveTab struct {
	incarnation       uint64
	anchor            string
	homeVersion       uint64 // Manager.mu protects the pending-open fence.
	homeKnown         bool
	shelvedAt         int64
	attachingPage     uint64
	profileGeneration int64
	createdAfter      int64
	iconVersion       uint64
	iconRequests      chan iconRequest
	findMu            sync.Mutex
	findOverlay       bool
	nav               tabNavigation
	pageContext       int
	popupResult       chan string // Protected by mu. The event worker completes each request.
	popups            map[string]*popupPage
	watchDone         <-chan struct{}
	manager           *Manager
	lease             *ProfileLease
	media             tabMedia
	vault             *VaultFill
	loginDocs         loginDocuments
	watches           tabWatches
	owner             Actor
	id                string
	profile           headless.Profile
	requestedRuntime  RuntimeKind
	restore           *tabRestore
	driver            PageDriver
	control           *SessionControl
	hub               *StreamHub
	values            *RedactedValues
	logs              *LogBuffers
	cancel            context.CancelFunc
	workers           sync.WaitGroup
	mu                sync.Mutex
	info              TabSnapshot
	frames            map[string]string
	requests          map[string]LogEntry
	networkAt         time.Time
	blocked           uint64
	status            int
	opening, closing  bool
	loopClose         CloseReason // Manager.mu protects the terminal intent across open and switch reservations.
	ready             bool
	attaching         *TabSnapshot // Protected by Manager.mu. Only the local renderer can read this view.
	activity          time.Time

	loginEpoch uint64 // Protected by control.mu.
}

var _ Service = (*Manager)(nil)

func NewService(options *ServiceConfig) *Manager {
	cfg := *options
	if cfg.MaxTabs <= 0 {
		cfg.MaxTabs = 32
	}
	if cfg.WorkspaceTabs <= 0 {
		cfg.WorkspaceTabs = 16
	}
	if cfg.Installer == nil {
		cfg.Installer = headless.NewInstaller("", "")
	}
	cfg.initRuntime()
	m := &Manager{
		cfg:              cfg,
		pending:          make(map[pageKey]*liveTab),
		tabs:             make(map[string]*liveTab),
		pendingLoopOpens: make(map[string]pendingLoopOpen),
		dormant:          make(map[string]dormantTab),
		indexing:         make(map[tabScope]*tabIndex),
		removing:         make(map[string]string),
		tickets:          NewAttachTickets(),
	}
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
	if out.LoadError != nil {
		out.URL = t.values.Scrub(out.URL)
	}
	out.Control = t.control.Observe()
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
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.tabs[id]
	if t == nil || !t.ready || !t.same(a) || m.removing[a.WorkspaceID] != "" {
		return nil, m.missingLocked(a, id)
	}
	t.activity = time.Now()
	return t, nil
}

func (m *Manager) List(ctx context.Context, a Actor, r ListRequest) (TabPage, error) {
	if err := m.authorize(ctx, a); err != nil {
		return TabPage{}, err
	}
	if r.Limit < 0 || r.Limit > 100 {
		return TabPage{}, invalidAction()
	}
	if r.Limit == 0 {
		r.Limit = 50
	}
	if err := m.lockIndexed(ctx, a); err != nil {
		return TabPage{}, err
	}
	defer m.mu.Unlock()
	if m.removing[a.WorkspaceID] != "" {
		return TabPage{}, denied()
	}
	ids, logins := m.listedTabsLocked(a)
	page := TabPage{Tabs: []TabSnapshot{}, Total: len(ids), PendingLogins: logins}
	if r.Cursor != "" {
		ids = ids[sort.Search(len(ids), func(i int) bool { return ids[i] > r.Cursor }):]
	}
	for _, id := range ids[:min(len(ids), r.Limit)] {
		if t := m.tabs[id]; t != nil && t.ready {
			page.Tabs = append(page.Tabs, t.viewLocked(ctx, a))
		} else {
			page.Tabs = append(page.Tabs, m.dormant[id].snapshot(id, m.isLocalOperator(ctx, a)))
		}
	}
	for i := range page.Tabs {
		page.Tabs[i].WorkspaceID = a.WorkspaceID
	}
	if len(ids) > r.Limit {
		page.NextCursor = ids[r.Limit-1]
	}
	return page, nil
}

func (m *Manager) listedTabsLocked(a Actor) ([]string, int) {
	var ids []string
	for id, t := range m.tabs {
		if t.ready && t.same(a) {
			ids = append(ids, id)
		}
	}
	for id, d := range m.dormant {
		if t := m.tabs[id]; (t == nil || t.opening) && d.listed(a) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	var logins int
	for _, id := range ids {
		if t := m.tabs[id]; t != nil && t.ready && t.control.Observe().LoginReqID != "" {
			logins++
		}
	}
	return ids, logins
}

func (t *liveTab) stop(ctx context.Context) error {
	if t.lease != nil {
		defer t.lease.Release(t.pageKey())
	}
	return t.stopDriver(ctx)
}

func (t *liveTab) stopDriver(ctx context.Context) error {
	if t.cancel != nil {
		t.cancel()
		t.workers.Wait()
	}
	var err error
	if t.hub != nil {
		err = t.hub.Close(ctx)
	}
	if t.control != nil {
		t.control.Close()
	}
	err = errors.Join(err, t.closeMedia())
	if t.driver != nil {
		err = errors.Join(err, t.driver.Close(ctx))
	}

	return err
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
	m.mu.Lock()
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
	if err := ctx.Err(); err != nil {
		return RemovalHandle{}, err
	}
	gate := &m.cfg.Runtime.state.gate
	gate.Lock()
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
	idleTimeout := m.liveConfig().IdleTimeout
	err := m.retireMatching(ctx, func(t *liveTab) bool {
		return !t.loginPinned() && !t.watches.pinned() && idleTimeout > 0 &&
			now.Sub(t.activity) >= idleTimeout &&
			!t.hub.hasViewerOrTicket(now) &&
			t.control.Observe().Owner == Unclaimed
	}, CloseIdle)
	if m.cfg.Pool != nil {
		err = errors.Join(err, m.cfg.Pool.ReapIdle(now))
	}
	return errors.Join(
		err,
		m.sweepDormant(ctx, now, idleTimeout),
		m.sweepLogin(ctx),
		m.checkpointRuntime(ctx, now),
		m.pruneJournal(ctx, now),
	)
}

func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.cleanup.Wait()
	err := errors.Join(
		m.checkpointRuntime(ctx, time.Now().Add(10*time.Second)),
		m.closeRuntime(),
		m.closeMatching(ctx, func(*liveTab) bool { return true }, false),
	)
	if m.cfg.Pool != nil {
		err = errors.Join(err, m.cfg.Pool.Close())
	}
	return errors.Join(err, m.cfg.Installer.Close())
}
