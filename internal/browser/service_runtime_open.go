package browser

import (
	"context"
	"errors"
	"math"
	"time"
)

const (
	runtimeRequested    = "requested"
	runtimeRemote       = "remote"
	runtimeUnattended   = "unattended"
	runtimeVisible      = "visible_desktop"
	runtimeOffline      = "desktop_unavailable"
	runtimeAttachFailed = "attach_failed"
	runtimeLeased       = "profile_lease"
	runtimeSwitched     = "runtime_switch"
)

// System restores of saved windows act for the operator. A fresh system
// open follows the same rules as an agent, app or extension.
func operatorOpen(kind ActorKind, restore bool) bool {
	return kind == ActorHuman || restore && kind == ActorSystem
}

func (m *Manager) needsAgentProfile(a Actor, r *OpenRequest, restore bool) bool {
	return !restore && a.Kind != ActorHuman && r.BrowserProfile == "" && !r.Ephemeral && m.cfg.Runtime.Catalog != nil
}

// Resolve the profile before reuse and capacity checks. An opener or a
// sleeping tab already carries its own profile, even when it is default.
func (m *Manager) selectOpenProfile(
	ctx context.Context, a Actor, r *OpenRequest, fallback RuntimeKind, restore bool,
) error {
	operator := operatorOpen(a.Kind, restore)
	profile, err := ValidateProfile("", r.BrowserProfile, r.Ephemeral)
	if err != nil {
		return err
	}
	kind := r.Runtime
	if kind != "" && kind != RuntimeAuto && kind != RuntimeHeadless && kind != RuntimeDesktop {
		return invalidAction()
	}
	if kind == RuntimeDesktop && (!operator || profile == profileAgents) {
		return DesktopUnavailable("background_unsupported")
	}
	s := m.cfg.Runtime.state
	if m.needsAgentProfile(a, r, restore) {
		if err := s.gate.RLock(ctx); err != nil {
			return err
		}
		defer s.gate.RUnlock()
		desktop := m.desktopConnected(a.ProfileID) || s.leases.usesDesktop(ProcessKey{a.ProfileID, profileDefault})
		profile, err = s.profiles.agentProfile(ctx, a, desktop)
		if err != nil {
			return err
		}
	}
	if !operator && s.leases.usesDesktop(ProcessKey{a.ProfileID, profile}) {
		return DesktopUnavailable("background_unsupported")
	}
	r.BrowserProfile = profile
	if kind == "" {
		r.Runtime = fallback
		if fallback == RuntimeDesktop && (!operator || profile == profileAgents) {
			r.Runtime = RuntimeAuto
		}
	}
	return nil
}

var (
	errOpenDormant = errors.New("the new desktop tab has no window")
	errNeedsSlot   = errors.New("the new headless tab needs an awake slot")
)

func (m *Manager) openRuntime(ctx context.Context, t *liveTab, r OpenRequest) error {
	wait, err := m.openWithSlot(ctx, t, r)
	if wait == nil || r.Runtime == RuntimeAuto || r.Runtime == "" {
		return err
	}
	// Both gates must be free while a compatible page can still join the lease.
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-wait:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Retry once with the current profile, lease and cookie checkpoint.
	_, err = m.openWithSlot(ctx, t, r)
	return err
}

// Check a background request before evicting a page. Only a headless
// driver needs a slot. Sleeping a sibling can take the profile's open lock.
func (m *Manager) openWithSlot(ctx context.Context, t *liveTab, r OpenRequest) (<-chan struct{}, error) {
	wait, err := m.tryOpenRuntime(ctx, t, r)
	if !errors.Is(err, errNeedsSlot) {
		return wait, err
	}
	m.mu.Lock()
	if !m.canPublishLocked(t) || m.pending[t.pageKey()] != t {
		m.mu.Unlock()
		return nil, missingTab()
	}
	_, err = m.makeRoomLocked(ctx, t, false, false)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return m.tryOpenRuntime(ctx, t, r)
}

func (m *Manager) tryOpenRuntime(ctx context.Context, t *liveTab, r OpenRequest) (<-chan struct{}, error) {
	cfg := &m.cfg.Runtime
	s := cfg.state
	if err := s.gate.RLock(ctx); err != nil {
		return nil, err
	}
	defer s.gate.RUnlock()
	if err := m.authorize(ctx, t.owner); err != nil {
		return nil, err
	}
	m.mu.Lock()
	current := m.canPublishLocked(t)
	m.mu.Unlock()
	if !current {
		return nil, missingTab()
	}
	if !t.profile.Ephemeral {
		key := ProcessKey{
			ProfileID:      t.owner.ProfileID,
			BrowserProfile: r.BrowserProfile,
		}
		release, err := s.beginOpen(ctx, key)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	kind, desktop, err := m.requestedRuntime(ctx, t, r)
	if err != nil {
		return nil, err
	}
	auto := kind == RuntimeAuto
	p, err := cfg.openProfile(ctx, t, r)
	if err != nil {
		unavailable := p.BrowserProfile != "" && errors.Is(err, &Error{Code: ErrorCodeDesktopUnavailable})
		if !unavailable || (!auto && kind != RuntimeHeadless) {
			return nil, err
		}
		if desktop && auto {
			t.info.RuntimeReason = runtimeAttachFailed
		}
		desktop = false
	}
	if p.Generation > math.MaxInt64 {
		return nil, denied()
	}
	t.profileGeneration = int64(p.Generation)
	t.createdAfter = p.lastDecision
	return m.openProfilePage(ctx, t, p, kind, auto, desktop, r.Background)
}

func (m *Manager) requestedRuntime(ctx context.Context, t *liveTab, r OpenRequest) (RuntimeKind, bool, error) {
	cfg := &m.cfg.Runtime
	kind := r.Runtime
	if kind == "" {
		kind = cfg.Default
	}
	if kind == "" {
		kind = RuntimeAuto
	}
	if kind != RuntimeAuto && kind != RuntimeHeadless && kind != RuntimeDesktop {
		return "", false, invalidAction()
	}
	intent := m.desktopRestoreIntent(t)
	if !operatorOpen(t.owner.Kind, t.restore != nil) || r.BrowserProfile == profileAgents {
		if intent.relayLost {
			return "", false, DesktopUnavailable("background_unsupported")
		}
		t.info.RuntimeReason = runtimeUnattended
		if kind == RuntimeHeadless {
			t.info.RuntimeReason = runtimeRequested
		}
		return RuntimeHeadless, false, nil
	}
	if intent.relayLost {
		if cfg.Remote != nil && cfg.Remote(ctx) {
			return "", false, denied()
		}
		if kind == RuntimeHeadless {
			return "", false, failure(
				ErrorCodeProfileRuntimeConflict,
				"Reconnect the desktop before you switch this profile.",
			)
		}
		kind = RuntimeDesktop
	}
	desktop, reason := cfg.desktopChoice(ctx, t, r.Reveal, intent.restored)
	if intent.restored && kind == RuntimeAuto && intent.headlessSibling {
		desktop, reason = false, runtimeLeased
	}
	if kind != RuntimeAuto {
		reason = runtimeRequested
	}
	t.info.RuntimeReason = reason
	return kind, desktop, nil
}

func (cfg *RuntimeConfig) openProfile(ctx context.Context, t *liveTab, r OpenRequest) (ProfileRecord, error) {
	if cfg.Purges == nil && !t.profile.Ephemeral {
		// Standalone headless services have no desktop partitions.
		if cfg.Desktop != nil || r.BrowserProfile != profileDefault {
			return ProfileRecord{}, denied()
		}
		return newProfile(t.owner, profileDefault, "Default"), nil
	}
	return cfg.state.profiles.OpenProfile(ctx, t.owner, r)
}

// Only a restore can carry a saved runtime that predates the active lease.
func (t *liveTab) shouldAdoptRuntime(l *ProfileLease, kind RuntimeKind) bool {
	if t.restore == nil || !operatorOpen(t.owner.Kind, true) || l.key.BrowserProfile == profileAgents {
		return false
	}
	active, _, _ := l.State()
	return active != "" && kind != active
}

func (m *Manager) openProfilePage(
	ctx context.Context, t *liveTab, p ProfileRecord, kind RuntimeKind, auto, desktop, background bool,
) (wait <-chan struct{}, openErr error) {
	s := m.cfg.Runtime.state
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
			return nil, err
		}
		if t.shouldAdoptRuntime(l, kind) {
			kind = RuntimeAuto
			auto = true
		}
		kind, wait, err = l.tryAcquire(t.pageKey(), kind, desktop)
		if err != nil {
			if conflict, ok := errors.AsType[*Error](err); ok && conflict.ActiveRuntime == RuntimeDesktop &&
				!operatorOpen(t.owner.Kind, t.restore != nil) {
				return nil, DesktopUnavailable("background_unsupported")
			}
			return wait, err
		}
		t.lease = l
		defer func() {
			// Once a driver exists, discardOpening must stop it before the lease can end.
			if openErr != nil && t.driver == nil {
				l.Release(t.pageKey())
				t.lease = nil
			}
		}()
		_, _, ids := l.State()
		first = len(ids) == 1
	}
	if err := m.reconcileRuntimeChoice(ctx, t, kind, auto && !first); err != nil {
		return nil, err
	}
	if err := m.launchProfilePage(ctx, t, p, kind, background); err != nil {
		return nil, err
	}
	if first && !t.profile.Ephemeral {
		return nil, m.restoreProfileCookies(ctx, t, p)
	}
	return nil, nil
}

func (m *Manager) launchProfilePage(
	ctx context.Context, t *liveTab, p ProfileRecord, kind RuntimeKind, background bool,
) error {
	newOperatorTab := t.restore == nil && t.owner.Kind == ActorHuman
	if kind == RuntimeDesktop && background && newOperatorTab {
		return errOpenDormant
	}
	if t.slotDeferred {
		return errNeedsSlot
	}
	err := m.launchPage(ctx, t, p, kind)
	if errors.Is(err, ErrDesktopAttachTimeout) && ctx.Err() == nil && newOperatorTab &&
		m.desktopConnected(p.ProfileID) {
		return errOpenDormant
	}
	return err
}

func (m *Manager) reconcileRuntimeChoice(ctx context.Context, t *liveTab, kind RuntimeKind, leased bool) error {
	// An auto restore can inherit a desktop lease even when the viewer requested no desktop.
	if remote := m.cfg.Runtime.Remote; kind == RuntimeDesktop && t.restore != nil && remote != nil && remote(ctx) {
		return denied()
	}
	if leased {
		t.info.RuntimeReason = runtimeLeased
		if t.restore != nil && t.requestedRuntime != RuntimeAuto && t.requestedRuntime != kind {
			if err := m.storeTabRuntime(
				ctx,
				t.owner,
				t.id,
				t.profile.BrowserProfile,
				string(kind),
				t.info.Life,
			); err != nil {
				return err
			}
			t.requestedRuntime = kind
		}
	}
	return nil
}

func (m *Manager) restoreProfileCookies(ctx context.Context, t *liveTab, p ProfileRecord) error {
	cfg := &m.cfg.Runtime
	s := cfg.state
	if cfg.Cipher != nil && cfg.Purges != nil {
		row, err := s.store.checkpoint(ctx, p.ProcessKey)
		if err != nil {
			return err
		}
		if len(row.CookieSyncBlob) > 0 {
			// A persistent driver can retain a newer jar than the last checkpoint.
			current, err := t.driver.ExportCookies(ctx)
			if err != nil || len(current) > 0 {
				return err
			}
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

func (cfg *RuntimeConfig) desktopChoice(ctx context.Context, t *liveTab, reveal, restored bool) (bool, string) {
	if cfg.Remote != nil && cfg.Remote(ctx) {
		return false, runtimeRemote
	}
	a := t.owner
	if restored && !reveal && t.info.Origin != nil && t.info.Origin.Background {
		return false, runtimeUnattended
	}
	if cfg.Desktop == nil || !cfg.Desktop.Connected(a.ProfileID, "") {
		return false, runtimeOffline
	}
	if reveal || (restored && a.IsOperator) || cfg.desktopOperator(a) {
		return true, runtimeVisible
	}
	return false, runtimeUnattended
}

// The relay authenticates the operator and keeps its transport ID separate.
// Only local viewer requests can use this binding.
func (cfg *RuntimeConfig) desktopOperator(a Actor) bool {
	return a.Kind == ActorHuman && a.IsOperator && a.ID != "" && cfg.Desktop != nil &&
		cfg.Desktop.Connected(a.ProfileID, a.ID)
}

type restoreIntent struct {
	restored        bool
	relayLost       bool
	headlessSibling bool
}

func (m *Manager) desktopRestoreIntent(t *liveTab) restoreIntent {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, restored := m.dormant[t.id]
	intent := restoreIntent{restored: restored}
	if t.profile.Ephemeral {
		return intent
	}
	for id, other := range m.dormant {
		if other.closing || other.request.Ephemeral || other.profile != t.owner.ProfileID ||
			other.request.BrowserProfile != t.profile.BrowserProfile {
			continue
		}
		if other.relayLost {
			intent.relayLost = true
		}
		// An auto window can restore before the explicit tab that selected its lease.
		if id != t.id && other.request.Runtime == RuntimeHeadless {
			intent.headlessSibling = true
		}
	}
	return intent
}
