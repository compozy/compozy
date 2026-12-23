package browser

import (
	"context"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

const idleLoginTimeout = 5 * time.Second

// releaseLease ends the use of the jar by a page that has stopped.
func (t *liveTab) releaseLease(ctx context.Context) {
	l := t.lease
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.tabs[t.pageKey()]; ok && len(l.tabs) == 1 {
		l.idleLocked()
		t.manager.endIdleLogins(ctx, l)
	}
	l.releaseLocked(t.pageKey())
}

// idleLocked marks the headless jar of the lease after its last page stopped.
func (l *ProfileLease) idleLocked() {
	if j := l.logins; j.headless() && len(j.held) > 0 {
		l.idle = j
	}
}

// endIdleLogins is rule 18 of ADR-005. The caller holds the lease, and the headless browser has no page. A
// failure keeps l.idle, and the next sweep tries again before the browser can stop.
func (m *Manager) endIdleLogins(ctx context.Context, l *ProfileLease) {
	j := l.idle
	if j == nil {
		return
	}
	var jar IdleJar
	ok := m.cfg.OpenIdleJar != nil
	if ok {
		jar, ok = m.cfg.OpenIdleJar(headless.Profile{ProfileID: l.key.ProfileID, BrowserProfile: l.key.BrowserProfile})
	}
	if !ok {
		// The browser has stopped. The next lease sets the record again.
		l.idle = nil
		return
	}
	defer jar.Release()
	if jar.ProcessDone() != j.process {
		l.idle = nil
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), idleLoginTimeout)
	defer cancel()
	if err := m.cfg.Runtime.state.holdInMemory(ctx, l, jar, j); err != nil {
		slog.WarnContext(ctx, "Cannot move the imported logins of an idle browser out of its file.", "error", err)
		return
	}
	l.idle = nil
}

// holdInMemory turns each renewed cookie into a session cookie, because Chromium writes only a cookie with an
// expiry to its file. The record must have the value first. After a runtime switch, the new jar owns the record.
func (s *runtimeState) holdInMemory(ctx context.Context, l *ProfileLease, jar CookieJar, j *loginJar) error {
	cookies, err := jar.ExportCookies(ctx)
	if err != nil {
		return err
	}
	_, imported := j.divide(liveCookies(cookies, time.Now()))
	if j == l.logins {
		if err := s.saveLogins(ctx, l, jar, j, imported); err != nil {
			return err
		}
	}
	var recorded []Cookie
	for _, login := range j.held {
		recorded = append(recorded, login.cookies...)
	}
	known := cookiesByID(recorded)
	var renewed []Cookie
	for _, c := range imported {
		if c.Opaque || sessionCookie(c) {
			continue
		}
		if old, ok := known[c.ID()]; ok && old.Value == c.Value {
			renewed = append(renewed, c)
		}
	}
	if len(renewed) == 0 {
		return nil
	}
	return jar.MergeCookies(ctx, renewed, nil)
}

// sweepIdleLogins repeats the step that failed when the last page closed. It runs before the pool stops an
// idle browser. The gate keeps it out of a runtime switch.
func (m *Manager) sweepIdleLogins(ctx context.Context) error {
	s := m.cfg.Runtime.state
	if err := s.gate.RLock(ctx); err != nil {
		return err
	}
	defer s.gate.RUnlock()
	for _, l := range s.leases.all() {
		l.mu.Lock()
		m.endIdleLogins(ctx, l)
		l.mu.Unlock()
	}
	return nil
}
