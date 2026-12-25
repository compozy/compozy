package browser

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

type DesktopPolicy func(profileID, workspaceID string) (revision int64, hook NavigationHook)

const desktopAttachTimeout = 10 * time.Second

// AttachCauseOpen identifies a new tab that the operator opened in the desktop app.
const AttachCauseOpen = "open"

// ErrDesktopAttachTimeout applies only while the relay waits for the guest after open_tab.
var ErrDesktopAttachTimeout = errors.New("the desktop guest did not attach in time")

// DesktopNavigationError identifies the failed Chromium loader without exposing page content.
type DesktopNavigationError struct {
	LoaderID string
	Code     string
}

func (*DesktopNavigationError) Error() string { return "Chromium could not load the page." }

type DesktopConnection struct {
	Checkpoint          func(context.Context) error
	Guard               NavGuard
	Capabilities        []string
	OperatorID          string
	Restore             func(context.Context)
	Policy              DesktopPolicy
	ProfileID, ClientID string
	ProductWCID         int64
	Replace             bool
	Hooks               []NavigationHook
	Pending             func(context.Context) ([]PartitionPurge, error)
	Acknowledge         func(context.Context, string, bool) error
}

type DesktopTab struct {
	CertificateError                      func(DesktopCertificate)
	Restores                              bool
	Activity                              func(context.Context, DesktopActivity) error
	Incarnation                           uint64
	Writer                                func() ActorKind
	ViewerSize                            func(context.Context, int, int) error
	LoadFailed                            func(string, int)
	OpeningBlocked                        func(string)
	CapturedDocument                      func(string) bool
	ProfileID, WorkspaceID, ID, Partition string
	Guard                                 func(context.Context, string, string, bool, bool) error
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
	CleanupTimeout time.Duration
	// Keep tabs whose legacy profile metadata must be retried at the next boot.
	ResetPending     func(profile, storage string) bool
	AuthorizeProfile func(context.Context, Actor) error
	Catalog          ProfileCatalog
	WorkspaceIDs     func(context.Context) ([]string, error)
	Policy           DesktopPolicy
	Remote           func(context.Context) bool
	Desktop          DesktopRuntime
	Default          RuntimeKind
	Purges           PurgeRepository
	Cipher           CookieCipher
	ProfileIDs       func(context.Context) ([]string, error)
	// Logins connects the imported logins. An empty value turns them off.
	Logins LoginImportConfig
	// LoginImport reports the coarse import state in the browser status.
	LoginImport LoginImportSummaryFunc
	state       *runtimeState
}

type runtimeState struct {
	gate     runtimeGate
	profiles ProfileManager
	leases   ProfileLeases
	store    runtimeProfiles
	cookies  CookieSync
	logins   LoginImportConfig
	mu       sync.Mutex
	tickets  map[[32]byte]relayTicket
	saved    map[ProcessKey]time.Time
	delayed  map[*ProfileLease]*time.Timer // Manager.mu protects timers and shutdown.
	opening  map[ProcessKey]chan struct{}
}

func (cfg *ServiceConfig) initRuntime() {
	r := &cfg.Runtime
	if r.CleanupTimeout <= 0 {
		r.CleanupTimeout = 30 * time.Second
	}
	db := runtimeProfiles{catalog: r.Catalog}
	r.state = &runtimeState{
		gate:     newRuntimeGate(),
		profiles: ProfileManager{Profiles: db, Purges: r.Purges},
		store:    db,
		cookies:  CookieSync{Cipher: r.Cipher, Store: db},
		logins:   r.Logins,
		tickets: make(
			map[[32]byte]relayTicket,
		),
		saved:   make(map[ProcessKey]time.Time),
		delayed: make(map[*ProfileLease]*time.Timer),
		opening: make(map[ProcessKey]chan struct{}),
	}
}

func (m *Manager) desktopConnected(profile string) bool {
	d := m.cfg.Runtime.Desktop
	return d != nil && d.Connected(profile, "")
}

func (m *Manager) authorizeProfile(ctx context.Context, a Actor) error {
	if m.liveConfig().Disabled {
		return browserDisabled()
	}
	if !validActor(a) || a.ProfileID == "" {
		return denied()
	}
	if m.cfg.Runtime.AuthorizeProfile != nil {
		return m.cfg.Runtime.AuthorizeProfile(ctx, a)
	}
	if m.cfg.Authorize != nil {
		return m.cfg.Authorize(ctx, a)
	}
	return ctx.Err()
}

func (m *Manager) runtimeAccess(ctx context.Context, a Actor) error {
	if err := m.authorizeProfile(ctx, a); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return denied()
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
			return DesktopUnavailable("not_connected")
		}
		ctx, cancel := context.WithTimeoutCause(ctx, desktopAttachTimeout, ErrDesktopAttachTimeout)
		defer cancel()
		m.prepareDesktopAttach(t)
		driver, err := m.cfg.Runtime.Desktop.Open(ctx, m.desktopTab(t, p))
		if err != nil {
			m.mu.Lock()
			if source := m.tabs[t.id]; source != nil && source.attachingPage == t.incarnation {
				source.attaching = nil
			}
			m.mu.Unlock()
			return err
		}
		t.driver = driver
		return nil
	}
	if catalog := m.cfg.Runtime.Catalog; catalog != nil && !t.profile.Ephemeral {
		pending, err := catalog.HasHeadlessPurge(ctx, p.ProfileID, p.BrowserProfile)
		if err != nil {
			return err
		}
		if pending {
			return failure(ErrorCodeProfileRuntimeConflict, "The browser has not cleared the Chromium data yet.")
		}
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
	page, err := m.cfg.Pool.Open(ctx, profile)
	if err != nil {
		return err
	}
	t.driver = &headlessPage{
		Driver:  page,
		open:    page.Jar,
		viewers: func() []*Viewer { return t.hub.Viewers() },
	}
	return nil
}

// Electron needs the tab ID and dimensions to mount the guest that Desktop.Open
// waits for. Keep lookup and List restricted to ready tabs until startup commits.
func (m *Manager) prepareDesktopAttach(t *liveTab) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// During a runtime switch the source still holds the reservation.
	if source := m.tabs[t.id]; source != nil && !source.ready && (source == t || source.incarnation == t.switchSource) {
		source.attachingPage = t.incarnation
		source.attaching = &TabSnapshot{
			Life:                t.info.Life,
			OpenerTabID:         t.info.OpenerTabID,
			HomeSessionID:       t.info.HomeSessionID,
			Group:               t.info.Group,
			Position:            t.info.Position,
			Origin:              t.info.Origin,
			TabID:               t.id,
			BrowserProfile:      t.profile.BrowserProfile,
			Runtime:             RuntimeDesktop,
			State:               "attaching",
			RuntimeReason:       t.info.RuntimeReason,
			URL:                 blankURL,
			Viewport:            t.info.Viewport,
			Zoom:                t.info.Zoom,
			ColorScheme:         t.info.ColorScheme,
			Control:             ControlState{Owner: Unclaimed, Draining: true},
			PendingFileChoosers: []FileChooser{},
		}
		if source == t && t.restore == nil && t.owner.Kind == ActorHuman {
			source.attaching.AttachCause = AttachCauseOpen
		}
	}
}

func (m *Manager) ListProfiles(ctx context.Context, a Actor) ([]ProfileSummary, error) {
	s := m.cfg.Runtime.state
	if err := s.gate.RLock(ctx); err != nil {
		return nil, err
	}
	defer s.gate.RUnlock()
	if err := m.runtimeAccess(ctx, a); err != nil {
		return nil, err
	}
	return s.profiles.ListProfiles(ctx, a)
}

func (m *Manager) CreateProfile(ctx context.Context, a Actor, r CreateProfileRequest) (ProfileSummary, error) {
	s := m.cfg.Runtime.state
	if err := s.gate.RLock(ctx); err != nil {
		return ProfileSummary{}, err
	}
	defer s.gate.RUnlock()
	if err := m.runtimeAccess(ctx, a); err != nil {
		return ProfileSummary{}, err
	}
	if s.profiles.Purges == nil {
		return ProfileSummary{}, denied()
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
	if id == "" || id == profileIncognito || remove && id == profileDefault {
		return invalidAction()
	}
	s := m.cfg.Runtime.state
	if err := s.gate.Lock(ctx); err != nil {
		return err
	}
	defer s.gate.Unlock()
	if err := m.runtimeAccess(ctx, a); err != nil {
		return err
	}
	if s.profiles.Purges == nil {
		return denied()
	}
	p, err := s.profiles.profileRecord(ctx, a, OpenRequest{BrowserProfile: id})
	if err != nil {
		return err
	}
	if err := m.prepareProfileClear(ctx, a, p.ProcessKey); err != nil {
		return err
	}
	// The global transaction retires the generation before any workspace drops a tab.
	if err := s.profiles.clear(ctx, a, id, remove); err != nil {
		return err
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.cfg.Runtime.CleanupTimeout)
	defer cancel()
	liveErr := m.closeMatching(cleanup, func(t *liveTab) bool {
		return t.owner.ProfileID == a.ProfileID && t.profile.BrowserProfile == id
	}, true)
	dormantErr := m.retireDormant(cleanup, CloseProfileCleared, func(_ string, d dormantTab) bool {
		return d.profile == a.ProfileID && d.request.BrowserProfile == id
	})
	err = errors.Join(liveErr, dormantErr, m.removeRuntimeData(cleanup, p), m.dispatchPurges(cleanup))
	if err != nil {
		return &profileCleanupError{err}
	}
	return nil
}

func (m *Manager) removeRuntimeData(ctx context.Context, p ProfileRecord) error {
	s := m.cfg.Runtime.state
	if l := s.leases.lookup(p.ProcessKey); l != nil {
		if _, _, tabs := l.State(); len(tabs) > 0 {
			return failure(ErrorCodeProfileRuntimeConflict, "Close the active tabs before you clear this profile.")
		}
		s.leases.forget(p.ProcessKey)
	}
	s.mu.Lock()
	delete(s.saved, p.ProcessKey)
	s.mu.Unlock()
	return m.cfg.finishHeadlessPurge(ctx, p.ProfileID, p.BrowserProfile)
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

func (m *Manager) closeRuntime(ctx context.Context) error {
	gate := &m.cfg.Runtime.state.gate
	// Wait for active runtime operations, then release the gate before closing the relay. The relay also closes
	// after the deadline, and that stops an operation that still uses it.
	err := gate.Lock(ctx)
	if err == nil {
		gate.Unlock()
	}
	if desktop := m.cfg.Runtime.Desktop; desktop != nil {
		err = errors.Join(err, desktop.Close())
	}
	return err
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
	_, err := m.trySaveRuntime(ctx, t, now)
	return err
}

// trySaveRuntime reports false if this tab cannot save its jar any more. Another tab of the lease can.
func (m *Manager) trySaveRuntime(ctx context.Context, t *liveTab, now time.Time) (bool, error) {
	s := m.cfg.Runtime.state
	l := t.lease
	if l == nil || s.cookies.Cipher == nil {
		return true, nil
	}
	if err := s.gate.RLock(ctx); err != nil {
		return false, err
	}
	defer s.gate.RUnlock()
	if !l.mu.LockUntil(ctx.Done()) {
		return false, ctx.Err()
	}
	defer l.mu.Unlock()
	if _, ok := l.tabs[t.pageKey()]; !ok {
		return false, nil
	}
	s.mu.Lock()
	due := s.saved[l.key].Add(10 * time.Second)
	s.mu.Unlock()
	if !now.IsZero() && now.Before(due) {
		m.delayCheckpoint(l, due)
		return true, nil
	}
	m.mu.Lock()
	live := m.tabs[t.id] == t && t.ready && m.removing[t.owner.WorkspaceID] == ""
	m.mu.Unlock()
	if !live {
		return false, nil
	}
	s.refreshLogins(ctx, l, t.driver)
	err := s.saveCookies(ctx, t)
	return err == nil, err
}

// driverStopped reports whether the driver event stream ended before the close.
func (t *liveTab) driverStopped() bool {
	select {
	case <-t.watchDone:
		return true
	default:
		return false
	}
}
