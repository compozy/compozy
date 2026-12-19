package browser

import (
	"context"
	"errors"
	"time"
)

func (m *Manager) openRuntime(ctx context.Context, t *liveTab, r OpenRequest) error {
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
	desktop := cfg.canOpenDesktop(ctx, t.owner, r.Reveal)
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
	p, err := cfg.openProfile(ctx, t, r)
	if err != nil {
		unavailable := p.BrowserProfile != "" && errors.Is(err, &Error{Code: ErrorCodeDesktopUnavailable})
		if !unavailable || (!auto && kind != RuntimeHeadless) {
			return err
		}
		desktop = false
	}
	return m.openProfilePage(ctx, t, p, kind, auto, desktop)
}

func (cfg RuntimeConfig) openProfile(ctx context.Context, t *liveTab, r OpenRequest) (ProfileRecord, error) {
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
) (openErr error) {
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
	if err := m.launchProfilePage(ctx, t, p, kind, auto && first); err != nil {
		return err
	}
	if first && !t.profile.Ephemeral {
		return m.restoreProfileCookies(ctx, t, p)
	}
	return nil
}

func (m *Manager) launchProfilePage(
	ctx context.Context,
	t *liveTab,
	p ProfileRecord,
	kind RuntimeKind,
	fallback bool,
) error {
	err := m.launchPage(ctx, t, p, kind)
	if err != nil && kind == RuntimeDesktop && fallback && ctx.Err() == nil {
		if t.lease != nil {
			t.lease.Release(t.id)
			if _, e := t.lease.Acquire(t.id, RuntimeHeadless, false); e != nil {
				return e
			}
		}
		err = m.launchPage(ctx, t, p, RuntimeHeadless)
	}
	return err
}

func (m *Manager) restoreProfileCookies(ctx context.Context, t *liveTab, p ProfileRecord) error {
	cfg := m.cfg.Runtime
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

func (cfg RuntimeConfig) canOpenDesktop(ctx context.Context, a Actor, reveal bool) bool {
	local := cfg.Remote == nil || !cfg.Remote(ctx)
	return local && cfg.Desktop != nil &&
		(reveal && cfg.Desktop.Connected(a.ProfileID, "") ||
			a.Kind == ActorHuman && cfg.Desktop.Connected(a.ProfileID, a.ID))
}
