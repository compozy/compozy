package browser

import (
	"context"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/importer"
)

type DesktopPolicy func(profileID, workspaceID string) (revision int64, hook NavigationHook)

type DesktopConnection struct {
	Policy              DesktopPolicy
	ProfileID, ClientID string
	ProductWCID         int64
	Replace             bool
	Hooks               []NavigationHook
	Pending             func(context.Context) ([]PartitionPurge, error)
	Acknowledge         func(context.Context, string, bool) error
}

type DesktopTab struct {
	ProfileID, WorkspaceID, ID, Partition string
	Guard                                 func(context.Context, string, string, bool) error
	Notify                                func(context.Context, string, bool, uint64, string) error
}

type DesktopRuntime interface {
	Serve(context.Context, DesktopConnection, io.ReadWriteCloser) error
	Connected(profile, client string) bool
	Open(context.Context, DesktopTab) (PageDriver, error)
	Purge(context.Context, []PartitionPurge) error
	RefreshPolicy(context.Context) error
	Close() error
}

type RuntimeConfig struct {
	Policy     DesktopPolicy
	Remote     func(context.Context) bool
	Desktop    DesktopRuntime
	Default    RuntimeKind
	Purges     PurgeRepository
	Cipher     CookieCipher
	ProfileIDs func(context.Context) ([]string, error)
	Importer   *importer.CookieImporter
	state      *runtimeState
}

type runtimeState struct {
	gate     sync.RWMutex
	profiles ProfileManager
	leases   ProfileLeases
	store    runtimeProfiles
	cookies  CookieSync
	mu       sync.Mutex
	tickets  map[[32]byte]relayTicket
	saved    map[ProcessKey]time.Time
	staged   map[string][]ProfileRecord
	opening  map[ProcessKey]chan struct{}
}

func (cfg *ServiceConfig) initRuntime() {
	r := &cfg.Runtime
	db := runtimeProfiles{open: cfg.Database}
	r.state = &runtimeState{
		profiles: ProfileManager{Profiles: db, Purges: r.Purges},
		store:    db,
		cookies:  CookieSync{Cipher: r.Cipher, Store: db},
		tickets: make(
			map[[32]byte]relayTicket,
		),
		saved:   make(map[ProcessKey]time.Time),
		staged:  make(map[string][]ProfileRecord),
		opening: make(map[ProcessKey]chan struct{}),
	}
}

func (m *Manager) desktopConnected(profile string) bool {
	d := m.cfg.Runtime.Desktop
	return d != nil && d.Connected(profile, "")
}

func (m *Manager) runtimeAccess(ctx context.Context, a Actor) error {
	if err := m.authorize(ctx, a); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.removing[a.WorkspaceID] != "" {
		return denied()
	}
	return nil
}

func (m *Manager) openRuntime(ctx context.Context, t *liveTab, r OpenRequest) (openErr error) {
	cfg := m.cfg.Runtime
	s := cfg.state
	s.gate.RLock()
	defer s.gate.RUnlock()
	if err := m.runtimeAccess(ctx, t.owner); err != nil {
		return err
	}
	kind := r.Runtime
	if kind == "" {
		kind = cfg.Default
	}
	auto := kind == "" || kind == RuntimeAuto
	if !auto && kind != RuntimeHeadless && kind != RuntimeDesktop {
		return invalidAction()
	}
	local := cfg.Remote == nil || !cfg.Remote(ctx)
	desktop := local && cfg.Desktop != nil &&
		(r.Reveal && cfg.Desktop.Connected(t.owner.ProfileID, "") || t.owner.Kind == ActorHuman && cfg.Desktop.Connected(t.owner.ProfileID, t.owner.ID))
	if !t.profile.Ephemeral {
		key := ProcessKey{
			ProfileID:      t.owner.ProfileID,
			WorkspaceID:    WorkspaceStorageID(t.owner.ProfileID, t.owner.WorkspaceID),
			BrowserProfile: r.BrowserProfile,
		}
		release, err := s.beginOpen(ctx, key)
		if err != nil {
			return err
		}
		defer release()
	}
	var p ProfileRecord
	var err error
	if cfg.Purges == nil && !t.profile.Ephemeral {
		// Standalone headless services have no desktop partitions.
		if cfg.Desktop != nil || r.BrowserProfile != "default" {
			return denied()
		}
		p = newProfile(t.owner, "default", "Default")
	} else {
		p, err = s.profiles.OpenProfile(ctx, t.owner, r)
		if err != nil &&
			!(p.BrowserProfile != "" && errors.Is(err, &Error{Code: ErrorCodeDesktopUnavailable}) && (auto || kind == RuntimeHeadless)) {
			return err
		}
		if err != nil {
			desktop = false
		}
	}
	first := true
	if t.profile.Ephemeral {
		if auto {
			kind = RuntimeHeadless
			if desktop {
				kind = RuntimeDesktop
			}
		}
	} else {
		l, err := s.leases.For(p.ProcessKey, p.Generation)
		if err != nil {
			return err
		}
		kind, err = l.Acquire(t.id, kind, desktop)
		if err != nil {
			return err
		}
		t.lease = l
		defer func() {
			if openErr != nil {
				l.Release(t.id)
				t.lease = nil
			}
		}()
		_, _, ids := l.State()
		first = len(ids) == 1
	}
	err = m.launchPage(ctx, t, p, kind)
	if err != nil && kind == RuntimeDesktop && auto && first && ctx.Err() == nil {
		if t.lease != nil {
			t.lease.Release(t.id)
			if _, e := t.lease.Acquire(t.id, RuntimeHeadless, false); e != nil {
				return e
			}
		}
		err = m.launchPage(ctx, t, p, RuntimeHeadless)
	}
	if err != nil {
		return err
	}
	if first && !t.profile.Ephemeral && cfg.Cipher != nil && cfg.Purges != nil {
		row, err := s.store.checkpoint(ctx, p.ProcessKey)
		if err != nil {
			return err
		}
		if len(row.CookieSyncBlob) > 0 {
			cookies, err := s.cookies.Open(p.ProcessKey, p.Generation, row.CookieSyncBlob)
			if err != nil {
				return err
			}
			cookies = liveCookies(cookies, time.Now())
			report, err := t.driver.ImportCookies(ctx, cookies)
			if err == nil && (report.SkippedCount != 0 || report.ImportedCount != len(cookies)) {
				return failure(ErrorCodeProfileRuntimeConflict, "The browser did not restore all cookies.")
			}
			return err
		}
	}
	return nil
}

func (m *Manager) launchPage(ctx context.Context, t *liveTab, p ProfileRecord, kind RuntimeKind) error {
	t.info.Runtime = kind
	if kind == RuntimeDesktop {
		if m.cfg.Runtime.Purges != nil {
			if err := m.cfg.Runtime.state.profiles.CanAttach(ctx, p.Partition()); err != nil {
				return err
			}
		}
		if !m.desktopConnected(p.ProfileID) {
			return failure(ErrorCodeDesktopUnavailable, "Connect the desktop before you open this tab.")
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		driver, err := m.cfg.Runtime.Desktop.Open(ctx, m.desktopTab(t, p))
		if err != nil {
			return err
		}
		t.driver = driver
		return nil
	}
	if m.cfg.OpenPage != nil {
		var err error
		t.driver, err = m.cfg.OpenPage(ctx, t.profile)
		return err
	}
	if m.cfg.Pool == nil {
		return failure(ErrorCodeDisabled, "The browser runtime is unavailable.")
	}
	profile := t.profile
	profile.WorkspaceID = p.WorkspaceID
	page, err := m.cfg.Pool.Open(ctx, profile)
	if err != nil {
		return err
	}
	t.driver = &headlessPage{Driver: page, viewers: func() []*Viewer { return t.hub.Viewers() }}
	return nil
}

func (m *Manager) ListProfiles(ctx context.Context, a Actor) ([]BrowserProfileSummary, error) {
	s := m.cfg.Runtime.state
	s.gate.RLock()
	defer s.gate.RUnlock()
	if err := m.runtimeAccess(ctx, a); err != nil {
		return nil, err
	}
	return s.profiles.ListProfiles(ctx, a)
}

func (m *Manager) CreateProfile(ctx context.Context, a Actor, r CreateProfileRequest) (BrowserProfileSummary, error) {
	s := m.cfg.Runtime.state
	s.gate.RLock()
	defer s.gate.RUnlock()
	if err := m.runtimeAccess(ctx, a); err != nil {
		return BrowserProfileSummary{}, err
	}
	if s.profiles.Purges == nil {
		return BrowserProfileSummary{}, denied()
	}
	return s.profiles.CreateProfile(ctx, a, r)
}

func (m *Manager) ClearProfile(ctx context.Context, a Actor, id string) error {
	return m.clearRuntimeProfile(ctx, a, id, false)
}

func (m *Manager) DeleteProfile(ctx context.Context, a Actor, id string) error {
	return m.clearRuntimeProfile(ctx, a, id, true)
}

func (m *Manager) clearRuntimeProfile(ctx context.Context, a Actor, id string, remove bool) error {
	if err := profileOperator(a); err != nil {
		return err
	}
	if id == "" || id == "incognito" || remove && id == "default" {
		return invalidAction()
	}
	s := m.cfg.Runtime.state
	s.gate.Lock()
	defer s.gate.Unlock()
	if err := m.runtimeAccess(ctx, a); err != nil {
		return err
	}
	if s.profiles.Purges == nil {
		return denied()
	}
	p, err := s.profiles.OpenProfile(ctx, a, OpenRequest{BrowserProfile: id})
	if err != nil {
		return err
	}
	if err = m.closeMatching(
		ctx,
		func(t *liveTab) bool { return t.same(a) && t.profile.BrowserProfile == id },
		true,
	); err != nil {
		return err
	}
	if err = m.removeRuntimeData(p); err != nil {
		return err
	}
	if err = s.profiles.clear(ctx, a, id, remove); err != nil {
		return err
	}
	m.mu.Lock()
	for tab, d := range m.dormant {
		if d.workspace == a.WorkspaceID && d.profile == a.ProfileID && d.request.BrowserProfile == id {
			delete(m.dormant, tab)
		}
	}
	m.mu.Unlock()
	return m.dispatchPurges(ctx)
}

func (m *Manager) removeRuntimeData(p ProfileRecord) error {
	s := m.cfg.Runtime.state
	s.leases.mu.Lock()
	defer s.leases.mu.Unlock()
	if l := s.leases.profiles[p.ProcessKey]; l != nil {
		if _, _, tabs := l.State(); len(tabs) > 0 {
			return failure(ErrorCodeProfileRuntimeConflict, "Close the active tabs before you clear this profile.")
		}
		delete(s.leases.profiles, p.ProcessKey)
	}
	delete(s.saved, p.ProcessKey)
	pool := m.cfg.Pool
	if pool == nil {
		return nil
	}
	ws := p.WorkspaceID
	profile := headless.Profile{ProfileID: p.ProfileID, WorkspaceID: ws, BrowserProfile: p.BrowserProfile}
	if err := pool.CloseIdleProcess(profile); err != nil {
		return err
	}
	return os.RemoveAll(pool.ProfileDir(profile))
}

func (m *Manager) prepareRuntimeRemoval(ctx context.Context, ws string) error {
	cfg := m.cfg.Runtime
	if cfg.Purges == nil {
		return nil
	}
	s := cfg.state
	s.gate.Lock()
	defer s.gate.Unlock()
	if cfg.ProfileIDs == nil {
		return denied()
	}
	ids, err := cfg.ProfileIDs(ctx)
	if err != nil {
		return err
	}
	var rows []ProfileRecord
	for _, id := range ids {
		profiles, err := s.store.Profiles(ctx, id, ws)
		if err != nil {
			return err
		}
		rows = append(rows, profiles...)
	}
	if err = s.profiles.PrepareWorkspaceRemoval(ctx, ws, rows); err != nil {
		return err
	}
	s.staged[ws] = rows
	return nil
}

func (m *Manager) finishRuntimeRemoval(ctx context.Context, ws string, commit bool) error {
	cfg := m.cfg.Runtime
	if cfg.Purges == nil {
		return nil
	}
	s := cfg.state
	s.gate.Lock()
	defer s.gate.Unlock()
	if !commit {
		if err := s.profiles.RollbackWorkspaceRemoval(ctx, ws); err != nil {
			return err
		}
		delete(s.staged, ws)
		return nil
	}
	if err := s.profiles.CommitWorkspaceRemoval(ctx, ws); err != nil {
		return err
	}
	var err error
	for _, p := range s.staged[ws] {
		err = errors.Join(err, m.removeRuntimeData(p))
	}
	if err == nil {
		delete(s.staged, ws)
	}
	return errors.Join(err, m.dispatchPurges(ctx))
}

func (m *Manager) dispatchPurges(ctx context.Context) error {
	cfg := m.cfg.Runtime
	if cfg.Desktop == nil {
		return nil
	}
	rows, err := cfg.Purges.Pending(ctx)
	if err != nil {
		return err
	}
	return cfg.Desktop.Purge(ctx, rows)
}

func (m *Manager) closeRuntime() error {
	cfg := m.cfg.Runtime
	cfg.state.gate.Lock()
	cfg.state.gate.Unlock()
	if cfg.Desktop == nil {
		return nil
	}
	return cfg.Desktop.Close()
}

func (m *Manager) CheckpointTab(ctx context.Context, a Actor, id string) error {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return err
	}
	return m.saveRuntime(ctx, t, time.Time{})
}

func (m *Manager) RefreshDesktopPolicy(ctx context.Context) error {
	if m.cfg.Runtime.Desktop == nil {
		return nil
	}
	return m.cfg.Runtime.Desktop.RefreshPolicy(ctx)
}

func (m *Manager) checkpointRuntime(ctx context.Context, now time.Time) error {
	m.mu.Lock()
	var tabs []*liveTab
	for _, t := range m.tabs {
		if t.ready && t.lease != nil && m.removing[t.owner.WorkspaceID] == "" {
			tabs = append(tabs, t)
		}
	}
	m.mu.Unlock()
	err := m.RefreshDesktopPolicy(ctx)
	for _, t := range tabs {
		err = errors.Join(err, m.saveRuntime(ctx, t, now))
	}
	return err
}

func (m *Manager) saveRuntime(ctx context.Context, t *liveTab, now time.Time) error {
	s := m.cfg.Runtime.state
	l := t.lease
	if l == nil || s.cookies.Cipher == nil {
		return nil
	}
	s.gate.RLock()
	defer s.gate.RUnlock()
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.tabs[t.id]; !ok {
		return nil
	}
	s.mu.Lock()
	due := now.IsZero() || now.Sub(s.saved[l.key]) >= 10*time.Second
	s.mu.Unlock()
	if !due {
		return nil
	}
	m.mu.Lock()
	live := m.tabs[t.id] == t && t.ready && m.removing[t.owner.WorkspaceID] == ""
	m.mu.Unlock()
	if !live {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cookies, err := t.driver.ExportCookies(ctx)
	if err != nil {
		return err
	}
	if err = s.cookies.Save(ctx, l.key, l.generation, l.generation, liveCookies(cookies, time.Now())); err != nil {
		return err
	}
	s.mu.Lock()
	s.saved[l.key] = time.Now()
	s.mu.Unlock()
	return nil
}
