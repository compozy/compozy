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

func (m *Manager) openRuntime(ctx context.Context, t *liveTab, r OpenRequest) error {
	wait, err := m.tryOpenRuntime(ctx, t, r)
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
	_, err = m.tryOpenRuntime(ctx, t, r)
	return err
}

func (m *Manager) tryOpenRuntime(ctx context.Context, t *liveTab, r OpenRequest) (<-chan struct{}, error) {
	cfg := &m.cfg.Runtime
	s := cfg.state
	s.gate.RLock()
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
	return m.openProfilePage(ctx, t, p, kind, auto, desktop)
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

func (m *Manager) openProfilePage(
	ctx context.Context, t *liveTab, p ProfileRecord, kind RuntimeKind, auto, desktop bool,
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
		// Only a restore can carry a saved runtime that predates the active lease.
		if t.restore != nil {
			if active, _, _ := l.State(); active != "" && kind != active {
				kind = RuntimeAuto
				auto = true
			}
		}
		kind, wait, err = l.tryAcquire(t.pageKey(), kind, desktop)
		if err != nil {
			return wait, err
		}
		t.lease = l
		defer func() {
			if openErr != nil {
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
	if err := m.launchPage(ctx, t, p, kind); err != nil {
		return nil, err
	}
	if first && !t.profile.Ephemeral {
		return nil, m.restoreProfileCookies(ctx, t, p)
	}
	return nil, nil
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
	if !reveal && a.Kind != ActorHuman {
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
