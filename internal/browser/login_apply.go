package browser

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/browser/browserdata"
)

// loginTarget is one browser profile of a login change. The change holds its lease from the first read of the
// record to the last write in the jar, so no checkpoint, switch or open can run in between.
type loginTarget struct {
	lease   *ProfileLease
	records []browserdata.LoginRecordWrite
	// edit is the result of the transaction.
	edit *loginEdit
}

func (t *loginTarget) id() string { return t.lease.key.BrowserProfile }

// ApplyLogins stores one import, one sync step or one removal for all targets in one transaction. Then it
// applies the change to the open jars. A jar that is not open gets it before its first page load.
func (m *Manager) ApplyLogins(ctx context.Context, profileID string, c LoginChange) (LoginApplyResult, error) {
	var result LoginApplyResult
	s := m.cfg.Runtime.state
	if !s.logins.enabled() || s.profiles.Purges == nil {
		return result, failure(ErrorCodeImportUnavailable, "The login import is not available.")
	}
	if err := s.gate.RLock(ctx); err != nil {
		return result, err
	}
	defer s.gate.RUnlock()
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return result, denied()
	}
	if len(c.Set) > 0 {
		if err := s.logins.keyError(ctx); err != nil {
			return result, err
		}
	}
	targets, release, err := s.holdTargets(ctx, profileID, c.Targets)
	if err != nil {
		return result, err
	}
	defer release()
	for _, t := range targets {
		if err := s.sealTarget(ctx, t, &c); err != nil {
			return result, err
		}
	}
	if err := s.commitLogins(ctx, profileID, targets, &c); err != nil {
		return result, err
	}
	m.markLoginImport(c.SignIn)
	changed := make(map[string]bool)
	for _, t := range targets {
		s.applyTarget(ctx, t, &c, &result)
		maps.Copy(changed, t.edit.changed)
	}
	result.Sites = len(changed)
	return result, nil
}

// keyState asks for the record key with a short limit. If the Keychain does not answer, a page must still open.
func (c *LoginImportConfig) keyState(ctx context.Context) LoginKeyState {
	ctx, cancel := context.WithTimeout(ctx, loginKeyTimeout)
	defer cancel()
	return c.Cipher.State(ctx)
}

func (c *LoginImportConfig) keyError(ctx context.Context) error {
	switch c.keyState(ctx) {
	case LoginKeyReady:
		return nil
	case LoginKeyLost:
		return ErrLoginKeyLost
	default:
		return ErrLoginKeyLocked
	}
}

// holdTargets locks the leases in the order of their names, so two changes cannot wait for each other.
func (s *runtimeState) holdTargets(
	ctx context.Context, profileID string, ids []string,
) (targets []*loginTarget, release func(), err error) {
	profiles, err := s.profiles.loginTargets(ctx, profileID, ids)
	if err != nil {
		return nil, nil, err
	}
	release = func() {
		for _, t := range targets {
			t.lease.mu.Unlock()
		}
	}
	for _, p := range profiles {
		l, err := s.leases.For(p.ProcessKey, p.Generation)
		if err != nil {
			release()
			return nil, nil, err
		}
		l.mu.Lock()
		targets = append(targets, &loginTarget{lease: l})
	}
	return targets, release, nil
}

// sealTarget prepares the new records before the transaction, because the store has no key. The transaction
// rejects them if a record changed after this read.
func (s *runtimeState) sealTarget(ctx context.Context, t *loginTarget, c *LoginChange) error {
	if len(c.Set) == 0 {
		return nil
	}
	if c.Kind == LoginChangeSync {
		s.saveOpenLogins(ctx, t.lease)
	}
	rows, err := s.logins.Store.Logins(ctx, t.lease.key.ProfileID, t.id())
	if err != nil {
		return runtimeProfileError(err)
	}
	records := make(loginRecords, len(rows.Records))
	for i := range rows.Records {
		records[rows.Records[i].Site] = &rows.Records[i]
	}
	seen := make(map[string]bool, len(rows.Sites))
	for _, site := range rows.Sites {
		seen[site.Site] = true
	}
	now := time.Now()
	for _, login := range c.Set {
		old := records[login.Site]
		cookies := recordCookies(login.Cookies, now)
		if c.Kind == LoginChangeSync {
			if !c.updates(t.id(), old, seen[login.Site], login) {
				continue
			}
			// A record of another Chrome profile can have another account. The new cookies replace it.
			if old != nil && old.SourceProfile == c.SourceProfile {
				if cookies, err = s.mergeRecord(t.lease.key, old, cookies, now); err != nil {
					return err
				}
			}
		}
		if len(cookies) == 0 {
			continue
		}
		write := browserdata.LoginRecordWrite{
			Site: login.Site, Revision: newLoginRevision(),
			Fingerprint: login.Fingerprint, SourceProfile: c.SourceProfile,
		}
		if old != nil {
			write.Expected = old.Revision
		}
		write.Sealed, err = sealLogin(s.logins.Cipher, t.lease.key, login.Site, write.Revision, cookies)
		if err != nil {
			return err
		}
		t.records = append(t.records, write)
	}
	return nil
}

// saveOpenLogins gives the record the newest cookies of an open jar, because a sync merges into the record and
// the jar then takes the result.
func (s *runtimeState) saveOpenLogins(ctx context.Context, l *ProfileLease) {
	j := l.logins
	if j == nil || !j.prepared || len(j.held) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, loginApplyTimeout)
	defer cancel()
	if _, err := l.withPageLocked(func(page CookieJar) error {
		cookies, err := page.ExportCookies(ctx)
		if err != nil {
			return err
		}
		_, imported := j.divide(liveCookies(cookies, time.Now()))
		return s.saveLogins(ctx, l, page, j, imported)
	}); err != nil {
		slog.WarnContext(ctx, "Cannot save the imported logins before a sync.", "error", err)
	}
}

// updates says if a sync writes a site in one destination. With an equal fingerprint, the source did not change
// after the last write. The operator can have ended this login in CompozyOS since then, so it must not return.
//
// A named browser profile has only the logins that the operator asked for there. So a sync adds no site to it, and
// changes no login of another Chrome profile.
func (c *LoginChange) updates(
	browserProfile string, old *browserdata.LoginRecord, seen bool, login LoginSiteCookies,
) bool {
	named := browserProfile != profileDefault && browserProfile != profileAgents
	switch {
	case old == nil:
		return c.AddSites && !seen && !named
	case named && old.SourceProfile != c.SourceProfile:
		return false
	}
	return !bytes.Equal(old.Fingerprint, login.Fingerprint)
}

// mergeRecord adds the cookies of a sync to a stored record.
func (s *runtimeState) mergeRecord(
	key ProcessKey, old *browserdata.LoginRecord, cookies []Cookie, now time.Time,
) ([]Cookie, error) {
	stored, err := openLogin(s.logins.Cipher, key, old)
	if loginKeyMissing(err) {
		return nil, err
	}
	if err != nil {
		// The new cookies replace a record that nobody can read.
		return cookies, nil
	}
	return mergeLogin(stored, cookies, now), nil
}

func (s *runtimeState) commitLogins(
	ctx context.Context, profileID string, targets []*loginTarget, c *LoginChange,
) error {
	ids := make([]string, len(targets))
	for i, t := range targets {
		ids[i] = t.id()
	}
	return runtimeProfileError(s.logins.Store.UpdateLogins(ctx, profileID, ids,
		func(state browserdata.LoginState) (browserdata.LoginUpdate, error) {
			update := browserdata.LoginUpdate{Profiles: make(map[string]browserdata.LoginWrites, len(targets))}
			if c.Import != nil {
				row, err := c.Import(state.Import)
				if err != nil {
					return browserdata.LoginUpdate{}, err
				}
				update.Import = row
			}
			for _, t := range targets {
				rows := state.Profiles[t.id()]
				if !t.lease.current(rows) {
					return browserdata.LoginUpdate{}, browserdata.ErrBrowserProfileConflict
				}
				t.edit = planLogins(t.id(), rows, c, t.records)
				update.Profiles[t.id()] = t.edit.writes
			}
			return update, nil
		}))
}

// planLogins moves each site of a change through the status table.
func planLogins(
	browserProfile string, rows browserdata.LoginRows, c *LoginChange, records []browserdata.LoginRecordWrite,
) *loginEdit {
	e := newLoginEdit(browserProfile, rows)
	event := loginSynced
	switch c.Kind {
	case LoginChangeImportAll:
		event = loginImportedAll
	case LoginChangeImportNamed:
		event = loginImportedNamed
	}
	for _, record := range records {
		e.writes.PutRecords = append(e.writes.PutRecords, record)
		e.changed[record.Site] = true
		for _, runtime := range loginRuntimes(browserProfile) {
			e.move(runtime, record.Site, event, true)
		}
	}
	removes := func(site string) bool { return c.RemoveAll || slices.Contains(c.Remove, site) }
	for _, record := range rows.Records {
		if removes(record.Site) {
			e.writes.DropRecords = append(e.writes.DropRecords, record.Site)
			e.changed[record.Site] = true
		}
	}
	for _, site := range rows.Sites {
		if removes(site.Site) {
			e.move(site.Runtime, site.Site, loginRemoved, false)
		}
	}
	return e
}

// loginRuntimes names the jars that can exist. Agents never opens in the desktop app.
func loginRuntimes(browserProfile string) []LoginRuntime {
	if browserProfile == profileAgents {
		return []LoginRuntime{browserdata.LoginRuntimeHeadless}
	}
	return []LoginRuntime{browserdata.LoginRuntimeDesktop, browserdata.LoginRuntimeHeadless}
}

type loginRow struct {
	runtime LoginRuntime
	site    string
}

// loginEdit changes the rows of one browser profile inside a transaction.
type loginEdit struct {
	browserProfile string
	rows           map[loginRow]browserdata.LoginSite
	writes         browserdata.LoginWrites
	changed        map[string]bool
}

func newLoginEdit(browserProfile string, rows browserdata.LoginRows) *loginEdit {
	e := &loginEdit{
		browserProfile: browserProfile,
		rows:           make(map[loginRow]browserdata.LoginSite, len(rows.Sites)),
		writes:         browserdata.LoginWrites{Generation: rows.Generation},
		changed:        make(map[string]bool),
	}
	for _, site := range rows.Sites {
		e.rows[loginRow{site.Runtime, site.Site}] = site
	}
	return e
}

func (e *loginEdit) move(runtime LoginRuntime, site string, event loginEvent, hasRecord bool) {
	key := loginRow{runtime, site}
	from, ok := e.rows[key]
	if !ok {
		from = browserdata.LoginSite{BrowserProfile: e.browserProfile, Runtime: runtime, Site: site}
	}
	next := nextLoginSite(from, event, hasRecord)
	if next == from {
		return
	}
	e.changed[site] = true
	if next.Status == loginNoRow {
		delete(e.rows, key)
		e.writes.DropSites = append(e.writes.DropSites, from)
		return
	}
	e.rows[key] = next
	e.writes.PutSites = append(e.writes.PutSites, next)
}

// applyTarget makes an open jar equal to its rows, and names each jar that is not complete. The change is
// already durable, so a failure only delays it.
func (s *runtimeState) applyTarget(ctx context.Context, t *loginTarget, c *LoginChange, result *LoginApplyResult) {
	l, j := t.lease, t.lease.logins
	var open, cleared bool
	var err error
	if j != nil && j.prepared {
		step, cancel := context.WithTimeout(ctx, loginApplyTimeout)
		defer cancel()
		open, err = l.withPageLocked(func(page CookieJar) error {
			records, err := s.clearLogins(step, l, page, j)
			if err != nil {
				return err
			}
			cleared = true
			return s.receiveLogins(step, l, page, j, records)
		})
		if !open {
			// Each page is closing, or a new page does not have its jar yet. The new page completes the change.
			j.retry = true
		}
	}
	if err != nil {
		slog.WarnContext(ctx, "Cannot apply the imported logins to an open browser.", "error", err)
	}
	if c.Outstanding {
		t.finishRemovals(open, cleared, result)
		return
	}
	for _, runtime := range loginRuntimes(t.id()) {
		jar := LoginJar{BrowserProfile: t.id(), Runtime: runtime}
		current := open && runtime == j.runtime
		switch {
		case current && (err != nil || !t.holds(j)):
			result.Failed = append(result.Failed, jar)
		case current && len(j.sitesWhere(loginPendingInJar)) > 0, !current && t.edit.waits(runtime):
			result.Waiting = append(result.Waiting, jar)
		}
	}
}

// finishRemovals names the jars that still have a removed login. A newer import that the open jar did not take is
// not a failure of the removal.
func (t *loginTarget) finishRemovals(open, cleared bool, result *LoginApplyResult) {
	j := t.lease.logins
	left := make(map[LoginRuntime]bool)
	for key, site := range t.edit.rows {
		switch {
		case site.Status != browserdata.LoginSiteRemoving:
		case cleared && key.runtime == j.runtime:
			t.edit.changed[key.site] = true
		default:
			left[key.runtime] = true
		}
	}
	// A headless jar that lost its condition adds a removal in this same step (rule 19), so its own rows are newer.
	if open && len(j.sitesWhere(func(site browserdata.LoginSite) bool {
		return site.Status == browserdata.LoginSiteRemoving
	})) > 0 {
		left[j.runtime] = true
	}
	for _, runtime := range loginRuntimes(t.id()) {
		jar := LoginJar{BrowserProfile: t.id(), Runtime: runtime}
		switch {
		case !left[runtime]:
		case open && runtime == j.runtime:
			result.Failed = append(result.Failed, jar)
		default:
			result.Waiting = append(result.Waiting, jar)
		}
	}
}

// holds is false if an imported site of an open jar still has the login from before the change.
func (t *loginTarget) holds(j *loginJar) bool {
	return !slices.ContainsFunc(t.records, func(record browserdata.LoginRecordWrite) bool {
		return j.status(record.Site) == browserdata.LoginSiteImported && j.held[record.Site].revision != record.Revision
	})
}

func loginPendingInJar(site browserdata.LoginSite) bool {
	switch site.Status {
	case browserdata.LoginSiteWaiting, browserdata.LoginSiteApplying, browserdata.LoginSiteRemoving:
		return true
	}
	return false
}

func (e *loginEdit) waits(runtime LoginRuntime) bool {
	for _, site := range e.rows {
		if site.Runtime == runtime && loginPendingInJar(site) {
			return true
		}
	}
	return false
}
