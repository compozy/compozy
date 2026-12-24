package browser

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

const idleLoginTimeout = 5 * time.Second

// releaseLease ends the use of the jar by a page that has stopped. A driver that did not close keeps its
// reservation until the end of its process. A lost release blocks the browser profile, so only the end of the
// daemon stops the wait for the lease.
func (t *liveTab) releaseLease(ctx context.Context, process <-chan struct{}) {
	l := t.lease
	if !l.mu.LockUntil(t.manager.ending.Done()) {
		return
	}
	defer l.mu.Unlock()
	if process != nil {
		l.markClosingLocked(t.pageKey(), process)
		return
	}
	if _, ok := l.tabs[t.pageKey()]; ok && len(l.tabs) == 1 {
		l.idleLocked()
		// The driver can use all the time of the close.
		t.manager.endIdleLogins(context.WithoutCancel(ctx), l)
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
	ctx, cancel := context.WithTimeout(ctx, idleLoginTimeout)
	defer cancel()
	defer context.AfterFunc(m.ending, cancel)()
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
		if !l.mu.LockUntil(ctx.Done()) {
			return ctx.Err()
		}
		m.endIdleLogins(ctx, l)
		l.mu.Unlock()
	}
	return nil
}

// openLogins counts the headless jars whose file can still have a renewed login. A jar that a step holds counts.
// It never waits, so it does not know the count while another step holds the list of the leases.
func (p *ProfileLeases) openLogins() (open int, known bool) {
	if !p.mu.TryLock() {
		return 0, false
	}
	leases := slices.Collect(maps.Values(p.profiles))
	p.mu.Unlock()
	for _, l := range leases {
		if !l.mu.TryLock() {
			open++
			continue
		}
		if j := l.logins; l.idle != nil || len(l.tabs) > 0 && j.headless() && len(j.held) > 0 {
			open++
		}
		l.mu.Unlock()
	}
	return open, true
}
