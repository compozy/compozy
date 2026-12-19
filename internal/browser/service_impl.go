package browser

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

type ServiceConfig struct {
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
	cfg      ServiceConfig
	mu       sync.Mutex
	tabs     map[string]*liveTab
	dormant  map[string]dormantTab
	removing map[string]string
	tickets  *AttachTickets
	closed   bool
}

type liveTab struct {
	watchDone <-chan struct{}
	manager   *Manager
	lease     *ProfileLease
	media     tabMedia
	vault     *VaultFill
	loginDocs loginDocuments
	watches   tabWatches
	owner     Actor
	id        string
	profile   headless.Profile
	driver    PageDriver
	control   *SessionControl
	hub       *StreamHub
	values    *RedactedValues
	logs      *LogBuffers
	cancel    context.CancelFunc
	workers   sync.WaitGroup
	mu        sync.Mutex
	info      TabSnapshot
	frames    map[string]string
	requests  map[string]LogEntry
	networkAt time.Time
	blocked   uint64
	status    int
	ready     bool
	attaching *TabSnapshot // Protected by Manager.mu. Only the local renderer can read this view.
	activity  time.Time

	loginEpoch uint64 // Protected by control.mu.
}

var _ Service = (*Manager)(nil)

func NewService(cfg ServiceConfig) *Manager {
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
		cfg:      cfg,
		tabs:     make(map[string]*liveTab),
		dormant:  make(map[string]dormantTab),
		removing: make(map[string]string),
		tickets:  NewAttachTickets(),
	}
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
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.info
	out.Control = t.control.Observe()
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
		return nil, missingTab()
	}
	t.activity = time.Now()
	return t, nil
}

func (m *Manager) Get(ctx context.Context, a Actor, id string) (TabSnapshot, error) {
	m.mu.Lock()
	dormant, found := m.dormant[id]
	if t := m.tabs[id]; t != nil && t.attaching != nil && !t.ready && t.same(a) &&
		!m.closed && m.removing[a.WorkspaceID] == "" && a.Kind == ActorHuman && a.IsOperator {
		view := *t.attaching
		m.mu.Unlock()
		if err := m.authorize(ctx, a); err != nil {
			return TabSnapshot{}, err
		}
		if remote := m.cfg.Runtime.Remote; remote != nil && remote(ctx) {
			return TabSnapshot{}, missingTab()
		}
		return view, nil
	}
	m.mu.Unlock()
	if found && dormant.workspace == a.WorkspaceID && dormant.profile == a.ProfileID {
		a.LoopRunID = dormant.loopRunID
		return m.open(ctx, a, id, dormant.request, true)
	}
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return TabSnapshot{}, err
	}
	return t.snapshot(), nil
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
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.removing[a.WorkspaceID] != "" {
		return TabPage{}, denied()
	}
	var ids []string
	for id, t := range m.tabs {
		if t.ready && t.same(a) && id > r.Cursor {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	page := TabPage{Tabs: []TabSnapshot{}}
	for _, id := range ids[:min(len(ids), r.Limit)] {
		page.Tabs = append(page.Tabs, m.tabs[id].snapshot())
	}
	if len(ids) > r.Limit {
		page.NextCursor = ids[r.Limit-1]
	}
	return page, nil
}

func (t *liveTab) stop(ctx context.Context) error {
	if t.lease != nil {
		defer t.lease.Release(t.id)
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

func (m *Manager) Close(ctx context.Context, a Actor, id string) error {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return err
	}
	if owner := t.control.Observe().Owner; owner != Unclaimed && owner != a.OwnerKey() && a.Kind != ActorHuman {
		return denied()
	}
	return m.closeTab(ctx, t, true)
}

func (m *Manager) closeTab(ctx context.Context, t *liveTab, mark bool) error {
	m.mu.Lock()
	if m.tabs[t.id] != t || !t.ready {
		m.mu.Unlock()
		return missingTab()
	}
	t.ready = false
	m.mu.Unlock()
	if mark && !t.profile.Ephemeral {
		release, err := m.prepareTabClose(ctx, t)
		if err != nil {
			m.mu.Lock()
			t.ready = true
			m.mu.Unlock()
			return err
		}
		defer release()
	}
	m.mu.Lock()
	delete(m.tabs, t.id)
	m.mu.Unlock()
	t.observe("browser_closed", "", 0)
	return errors.Join(m.closeLogin(ctx, t, mark), t.stop(ctx))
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
	if _, err := m.lookup(ctx, a, b.TabID); err != nil {
		return AttachTicket{}, err
	}
	return m.tickets.Mint(a, b)
}

func (m *Manager) CloseLoopRunTabs(ctx context.Context, id string) error {
	if id == "" {
		return invalidAction()
	}
	return errors.Join(
		m.closeDormantRun(ctx, id),
		m.closeMatching(ctx, func(t *liveTab) bool { return t.owner.LoopRunID == id }, true),
	)
}

func (m *Manager) closeMatching(ctx context.Context, match func(*liveTab) bool, mark bool) error {
	m.mu.Lock()
	var tabs []*liveTab
	for _, t := range m.tabs {
		if t.ready && match(t) {
			tabs = append(tabs, t)
		}
	}
	m.mu.Unlock()
	var err error
	for _, t := range tabs {
		err = errors.Join(err, m.closeTab(ctx, t, mark))
	}
	return err
}

func (m *Manager) PrepareWorkspaceRemoval(ctx context.Context, ws string) (RemovalHandle, error) {
	h, err := m.reserveRemoval(ws)
	if err != nil {
		return h, err
	}
	if err = m.prepareRuntimeRemoval(ctx, ws); err != nil {
		m.mu.Lock()
		delete(m.removing, ws)
		m.mu.Unlock()
		return RemovalHandle{}, err
	}
	return h, nil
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
	if err := m.finishRuntimeRemoval(ctx, h.WorkspaceID, commit); err != nil {
		return err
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
	err := m.closeMatching(ctx, func(t *liveTab) bool {
		return !t.loginPinned() && !t.watches.pinned() && idleTimeout > 0 &&
			now.Sub(t.activity) >= idleTimeout &&
			len(t.hub.Viewers()) == 0 &&
			t.control.Observe().Owner == Unclaimed
	}, true)
	if m.cfg.Pool != nil {
		err = errors.Join(err, m.cfg.Pool.ReapIdle(now))
	}
	return errors.Join(err, m.sweepLogin(ctx), m.checkpointRuntime(ctx, now), m.pruneJournal(ctx, now))
}

func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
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
