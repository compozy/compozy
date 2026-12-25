package browser

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/browser/browserdata"
)

// joinJar gives a new page its jar. The first page of a lease and the first page of a new browser process make
// the jar ready. The page cannot load an address before this step ends.
func (s *runtimeState) joinJar(ctx context.Context, l *ProfileLease, tab pageKey, page CookieJar) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.tabs[tab]; !ok {
		return missingTab()
	}
	// An open can have no deadline, and all other users of the profile wait for this lock.
	ctx, cancel := context.WithTimeout(ctx, loginJoinTimeout)
	defer cancel()
	var err error
	if j := l.logins; j == nil || !j.prepared || j.process != processOf(page) {
		err = s.prepareJar(ctx, l, page)
	} else if j.retry {
		err = s.repairJar(ctx, l, page, j)
	}
	if errors.Is(err, &Error{Code: ErrorCodeLoginRemovalPending}) {
		// The caller gets only the code.
		slog.WarnContext(ctx, "A page cannot open, because its browser kept removed logins.", "error", err)
	}
	if err != nil {
		return err
	}
	l.joinLocked(tab, page)
	return nil
}

// prepareJar runs the steps of ADR-005 (9) in their order. A failure of the record never stops the page.
func (s *runtimeState) prepareJar(ctx context.Context, l *ProfileLease, page CookieJar) error {
	j := newLoginJar(l.runtime, page)
	l.logins = j
	if j.headless() {
		// The browser has a page again.
		l.idle = nil
	}
	records, err := s.loadLogins(ctx, l, j)
	if err != nil {
		return err
	}
	if err := s.restoreCheckpoint(ctx, l, page, j); err != nil {
		return err
	}
	if err := s.removeLogins(ctx, l, page, j, records); err != nil {
		return err
	}
	if err := s.receiveLogins(ctx, l, page, j, records); err != nil {
		slog.WarnContext(ctx, "Cannot apply the imported logins to a new browser.", "error", err)
	}
	j.prepared = true
	return ctx.Err()
}

// repairJar completes a login change that no open page took. The jar can be newer than its checkpoint and its
// record, so it does not start again: only the sites that changed get the record.
func (s *runtimeState) repairJar(ctx context.Context, l *ProfileLease, page CookieJar, j *loginJar) error {
	records, err := s.clearLogins(ctx, l, page, j)
	if err != nil {
		return err
	}
	if err := s.receiveLogins(ctx, l, page, j, records); err != nil {
		slog.WarnContext(ctx, "Cannot apply the imported logins to a new page.", "error", err)
	}
	return ctx.Err()
}

// restoreCheckpoint fills a jar that has no login of the operator. A persistent browser can have newer
// cookies than the last checkpoint, so one such cookie stops the restore.
func (s *runtimeState) restoreCheckpoint(ctx context.Context, l *ProfileLease, page CookieJar, j *loginJar) error {
	if s.cookies.Cipher == nil || s.profiles.Purges == nil {
		return nil
	}
	row, err := s.store.checkpoint(ctx, l.key)
	if err != nil || len(row.CookieSyncBlob) == 0 {
		return err
	}
	current, err := page.ExportCookies(ctx)
	if err != nil || slices.ContainsFunc(current, func(c Cookie) bool { return !j.imported(c.Site()) }) {
		return err
	}
	cookies, err := s.cookies.Open(l.key, l.generation, row.CookieSyncBlob)
	if err != nil {
		return err
	}
	own, _ := j.divide(liveCookies(cookies, time.Now()))
	if len(current) > 0 {
		return page.ReplaceCookies(ctx, own, j.importedSites())
	}
	report, err := page.ImportCookies(ctx, own)
	if err == nil && (report.SkippedCount != 0 || report.ImportedCount != len(own)) {
		return failure(ErrorCodeProfileRuntimeConflict, "The browser did not restore all cookies.")
	}
	return err
}

// The caller holds the profile lease until the checkpoint commits.
func (s *runtimeState) saveCookies(ctx context.Context, t *liveTab) error {
	l := t.lease
	if err := l.logins.ready(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cookies, err := t.driver.ExportCookies(ctx)
	if err != nil {
		return err
	}
	own, imported := l.logins.divide(liveCookies(cookies, time.Now()))
	if err := s.saveCheckpoint(ctx, l, own); err != nil {
		return err
	}
	s.mu.Lock()
	s.saved[l.key] = time.Now()
	s.mu.Unlock()
	// A record that cannot change must not stop a checkpoint, a sleep or a switch.
	if err := s.saveLogins(ctx, l, t.driver, l.logins, imported); err != nil {
		slog.WarnContext(ctx, "Cannot save the imported logins of a browser.", "error", err)
	}
	return nil
}

func (s *runtimeState) saveCheckpoint(ctx context.Context, l *ProfileLease, cookies []Cookie) error {
	raw, err := json.Marshal(cookies)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(raw)
	clear(raw)
	if l.savedGeneration == l.generation && l.digest == digest {
		return nil
	}
	if err := s.cookies.Save(ctx, l.key, l.generation, l.generation, cookies); err != nil {
		return err
	}
	l.savedGeneration, l.digest = l.generation, digest
	return nil
}

// saveLogins copies the state of the jar to the record. Only a site with the current revision changes: the
// comparison and the write are one transaction. Another revision means that a newer login waits for this jar.
func (s *runtimeState) saveLogins(
	ctx context.Context, l *ProfileLease, jar CookieJar, j *loginJar, imported []Cookie,
) error {
	if j == nil || len(j.held) == 0 {
		return nil
	}
	now := time.Now()
	bySite := make(map[string][]Cookie)
	for _, c := range imported {
		bySite[c.Site()] = append(bySite[c.Site()], c)
	}
	var expired []Cookie
	changed := make(map[string]heldLogin)
	for site, held := range j.held {
		if !j.imported(site) {
			continue
		}
		cookies, dead := updateLogin(held.cookies, bySite[site], j.runtime, now)
		expired = append(expired, dead...)
		if !slices.Equal(cookies, held.cookies) {
			changed[site] = heldLogin{revision: newLoginRevision(), cookies: cookies}
		}
	}
	// The browser comes first. A cookie that stays there would return to the record without its expiry.
	if len(expired) > 0 {
		if err := jar.RemoveCookies(ctx, expired); err != nil {
			return err
		}
	}
	if len(changed) == 0 {
		return nil
	}
	sealed := make(map[string][]byte, len(changed))
	for site, login := range changed {
		value, err := sealLogin(s.logins.Cipher, l.key, site, login.revision, login.cookies)
		if err != nil {
			return err
		}
		sealed[site] = value
	}
	var saved []string
	err := s.updateLease(ctx, l, func(rows browserdata.LoginRows, writes *browserdata.LoginWrites) {
		saved = nil
		for _, record := range rows.Records {
			login, ok := changed[record.Site]
			if !ok || record.Revision != j.held[record.Site].revision {
				continue
			}
			writes.PutRecords = append(writes.PutRecords, browserdata.LoginRecordWrite{
				Site: record.Site, Expected: record.Revision, Revision: login.revision, Sealed: sealed[record.Site],
			})
			saved = append(saved, record.Site)
		}
	})
	if err != nil {
		return err
	}
	for _, site := range saved {
		j.held[site] = changed[site]
	}
	j.retry = j.retry || len(saved) < len(changed)
	return nil
}

// Workspace removal can retire the last driver after the workspace store has gone.
func (m *Manager) holdLastCheckpoint(ctx context.Context, t *liveTab) (func(), error) {
	s := m.cfg.Runtime.state
	l := t.lease
	if l == nil || s.cookies.Cipher == nil || m.cfg.Runtime.Purges == nil {
		return func() {}, nil
	}
	// Serialize the final snapshot and lease release with the next first tab.
	release, err := s.beginOpen(ctx, l.key)
	if err != nil {
		return nil, err
	}
	if !l.mu.LockUntil(ctx.Done()) {
		release()
		return nil, ctx.Err()
	}
	// A driver that is still stopping cannot export the latest cookies.
	guest, native := t.driver.(closeGuest)
	if len(l.tabs)-len(l.closing) == 1 && (!native || !guest.PageClosed()) {
		err = s.saveCookies(ctx, t)
		if err != nil && t.driverStopped() {
			// A crashed driver cannot export cookies. Keep the last committed checkpoint.
			err = nil
		}
	}
	l.mu.Unlock()
	if err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// The sweep clock can precede the last export by a few milliseconds. Keep one
// deadline per lease even when a later sweep visits another tab of the same jar.
func (m *Manager) delayCheckpoint(l *ProfileLease, due time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	timers := m.cfg.Runtime.state.delayed
	if m.closed || timers[l] != nil {
		return
	}
	timers[l] = time.AfterFunc(time.Until(due), func() {
		m.mu.Lock()
		delete(timers, l)
		defer m.mu.Unlock()
		if m.closed {
			return
		}
		var tabs []*liveTab
		for _, t := range m.tabs {
			if t.ready && t.lease == l && m.removing[t.owner.WorkspaceID] == "" {
				tabs = append(tabs, t)
			}
		}
		if len(tabs) == 0 {
			return
		}
		m.cleanup.Go(func() {
			ctx, cancel := context.WithTimeout(m.ending, 5*time.Second)
			defer cancel()
			if err := m.checkpointLease(ctx, tabs, time.Now()); err != nil {
				slog.WarnContext(
					ctx,
					"Cannot save the browser checkpoint.",
					fieldTabID,
					tabs[0].id,
					"cause",
					diagnostics.FailureReason(err),
				)
			}
		})
	})
}

// Only the profile of this relay can request a final desktop checkpoint.
func (m *Manager) checkpointDesktop(ctx context.Context, profile string) error {
	m.mu.Lock()
	pages := make(map[*ProfileLease][]*liveTab)
	for _, t := range m.tabs {
		if t.ready && t.lease != nil && t.owner.ProfileID == profile &&
			t.driver.Runtime() == RuntimeDesktop && m.removing[t.owner.WorkspaceID] == "" {
			pages[t.lease] = append(pages[t.lease], t)
		}
	}
	m.mu.Unlock()
	var workers sync.WaitGroup
	var failed atomic.Bool
	for _, tabs := range pages {
		workers.Go(func() {
			if err := m.checkpointLease(ctx, tabs, time.Time{}); err != nil {
				slog.WarnContext(ctx, "Cannot save the desktop browser checkpoint.", "error", err)
				failed.Store(true)
			}
		})
	}
	workers.Wait()
	if failed.Load() {
		return errors.New("cannot save the desktop browser checkpoint")
	}
	return ctx.Err()
}

// All tabs of a lease share one jar, so one save is sufficient. A tab can close or crash after the list was made.
// A zero time is the last save before the app closes. Only that save can take the debugger back from DevTools.
func (m *Manager) checkpointLease(ctx context.Context, tabs []*liveTab, now time.Time) error {
	slices.SortStableFunc(tabs, func(a, b *liveTab) int { return a.debuggerRank() - b.debuggerRank() })
	var failed error
	for _, t := range tabs {
		if now.IsZero() {
			if err := t.returnDebugger(ctx); err != nil {
				failed = err
				continue
			}
		}
		saved, err := m.trySaveRuntime(ctx, t, now)
		if saved {
			return nil
		}
		if err != nil {
			failed = err
		}
	}
	return failed
}

// A page with open DevTools is the last choice, because its save must close them.
func (t *liveTab) debuggerRank() int {
	if t.control.Observe().DevTools {
		return 1
	}
	return 0
}

// The driver cannot export cookies while DevTools has the debugger. The driver knows that before the control state.
func (t *liveTab) returnDebugger(ctx context.Context) error {
	guest, ok := t.driver.(closeGuest)
	if !ok || !guest.Supports(pageDialogsCapability) {
		return nil
	}
	wait, cancel := context.WithTimeout(ctx, pageCloseTimeout)
	defer cancel()
	return guest.CloseDevTools(wait)
}
