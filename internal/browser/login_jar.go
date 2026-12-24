package browser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/browser/browserdata"
)

const (
	// loginJoinTimeout limits the time that an open waits for its jar.
	loginJoinTimeout = 30 * time.Second
	// loginApplyTimeout limits each step of an import, a sync or a removal in an open jar. It is shorter,
	// because the operator waits for the result and a step that is not complete runs again.
	loginApplyTimeout = 10 * time.Second
	loginKeyTimeout   = 5 * time.Second
)

// loginJar is what a lease knows about the imported logins of its jar. The lease lock protects it. It stays
// after the last page closes, because an idle browser still has the cookies.
type loginJar struct {
	runtime LoginRuntime
	// process identifies the browser process. A new process starts with its cookie file.
	process <-chan struct{}
	// prepared says that the steps of ADR-005 (9) are complete for this lease and this process.
	prepared bool
	// protected is the last answer for the condition of the jar.
	protected bool
	// waitsForKey and retry say why a step is not complete.
	waitsForKey, retry bool
	sites              map[string]browserdata.LoginSite
	// held has the logins of this lease. Only they can change in the record.
	held map[string]heldLogin
}

type loginRecords map[string]*browserdata.LoginRecord

func loginRuntime(kind RuntimeKind) LoginRuntime {
	if kind == RuntimeDesktop {
		return browserdata.LoginRuntimeDesktop
	}
	return browserdata.LoginRuntimeHeadless
}

func newLoginJar(kind RuntimeKind, page any) *loginJar {
	return &loginJar{runtime: loginRuntime(kind), process: processOf(page), held: make(map[string]heldLogin)}
}

func (j *loginJar) headless() bool { return j != nil && j.runtime == browserdata.LoginRuntimeHeadless }

// ready rejects a jar after a failed preparation, because nobody knows which of its cookies are imported.
func (j *loginJar) ready() error {
	if j != nil && !j.prepared {
		return failure(ErrorCodeProfileRuntimeConflict, "The browser profile is not ready.")
	}
	return nil
}

func processOf(page any) <-chan struct{} {
	if p, ok := page.(interface{ ProcessDone() <-chan struct{} }); ok {
		return p.ProcessDone()
	}
	return nil
}

func (j *loginJar) load(sites []browserdata.LoginSite) {
	j.sites = make(map[string]browserdata.LoginSite)
	for _, site := range sites {
		if site.Runtime == j.runtime {
			j.sites[site.Site] = site
		}
	}
}

func (j *loginJar) status(site string) LoginSiteStatus {
	if j == nil {
		return ""
	}
	return j.sites[site].Status
}

// imported says if CompozyOS wrote the login of the site in this jar.
func (j *loginJar) imported(site string) bool { return loginImported(j.status(site)) }

// divide separates the cookies of imported sites, which never enter a checkpoint, from all others.
func (j *loginJar) divide(cookies []Cookie) (own, imported []Cookie) {
	own = make([]Cookie, 0, len(cookies))
	for _, c := range cookies {
		if j.imported(c.Site()) {
			imported = append(imported, c)
		} else if !c.Opaque {
			own = append(own, c)
		}
	}
	return own, imported
}

func (j *loginJar) importedSites() []string {
	return j.sitesWhere(func(site browserdata.LoginSite) bool { return loginImported(site.Status) })
}

func (j *loginJar) sitesWhere(match func(browserdata.LoginSite) bool) []string {
	if j == nil {
		return nil
	}
	var sites []string
	for name, site := range j.sites {
		if match(site) {
			sites = append(sites, name)
		}
	}
	slices.Sort(sites)
	return sites
}

// loadLogins reads the rows of the jar. It asks for the record key only if the jar can use a record. A lost key
// deletes the records, so the rows change and need a second read.
func (s *runtimeState) loadLogins(ctx context.Context, l *ProfileLease, j *loginJar) (loginRecords, error) {
	if !s.logins.enabled() {
		return nil, nil
	}
	for lost := false; ; lost = true {
		rows, err := s.logins.Store.Logins(ctx, l.key.ProfileID, l.key.BrowserProfile)
		if err != nil {
			return nil, runtimeProfileError(err)
		}
		if !l.current(rows) {
			return nil, runtimeProfileError(browserdata.ErrBrowserProfileConflict)
		}
		j.load(rows.Sites)
		records := make(loginRecords, len(rows.Records))
		for i := range rows.Records {
			records[rows.Records[i].Site] = &rows.Records[i]
		}
		j.waitsForKey, j.retry = false, false
		if len(j.sites) == 0 {
			return records, nil
		}
		j.protected = s.logins.protected(ctx, j.runtime)
		usesRecord := len(j.sitesWhere(func(site browserdata.LoginSite) bool {
			return records[site.Site] != nil && loginReceives(site.Status)
		})) > 0
		if !j.protected || !usesRecord {
			return records, nil
		}
		state := s.logins.keyState(ctx)
		if state == LoginKeyLost && !lost {
			continue
		}
		j.waitsForKey = state != LoginKeyReady
		return records, nil
	}
}

// current says if the rows belong to the generation of the lease. A cleared browser profile has another one.
func (l *ProfileLease) current(rows browserdata.LoginRows) bool {
	return rows.Generation > 0 && uint64(rows.Generation) == l.generation
}

// loginReceives says if a site with a record takes it in this lease. A removed site that the operator imported
// again waits for the record after its deletion.
func loginReceives(status LoginSiteStatus) bool {
	switch status {
	case browserdata.LoginSiteWaiting, browserdata.LoginSiteApplying, browserdata.LoginSiteImported,
		browserdata.LoginSiteRemoving:
		return true
	}
	return false
}

// removeLogins is step 2 of ADR-005 (9). It needs no record key. The first page cannot load after a failure,
// because the jar can still have a login that the operator removed.
func (s *runtimeState) removeLogins(
	ctx context.Context, l *ProfileLease, jar CookieJar, j *loginJar, records loginRecords,
) error {
	remove := j.sitesWhere(func(site browserdata.LoginSite) bool {
		// A headless jar cannot keep an imported login without its record or its condition (rule 19).
		return site.Status == browserdata.LoginSiteRemoving || j.headless() && loginImported(site.Status) &&
			(!j.protected || records[site.Site] == nil)
	})
	if len(remove) > 0 {
		// The browser can refuse the deletion, and the operator can retry only a removal that the rows name.
		if err := s.moveLogins(ctx, l, j, func(site browserdata.LoginSite) []loginEvent {
			if site.Status == browserdata.LoginSiteRemoving || !slices.Contains(remove, site.Site) {
				return nil
			}
			return []loginEvent{loginUnsupported}
		}); err != nil {
			return err
		}
		if err := jar.MergeCookies(ctx, nil, remove); err != nil {
			if ctx.Err() != nil {
				return err
			}
			return loginRemovalPending(err)
		}
	}
	changed := make(map[string][]loginEvent, len(remove))
	for _, site := range j.sitesWhere(func(site browserdata.LoginSite) bool {
		return records[site.Site] == nil && (site.Status == browserdata.LoginSiteWaiting ||
			site.Status == browserdata.LoginSiteApplying)
	}) {
		changed[site] = []loginEvent{loginUnsupported}
	}
	for _, site := range remove {
		changed[site] = []loginEvent{loginUnsupported, loginDeleted}
		delete(j.held, site)
	}
	return s.moveLogins(ctx, l, j, func(site browserdata.LoginSite) []loginEvent { return changed[site.Site] })
}

// loginRemovalPending answers the operator and agents, because both can open a page. Settings reaches the browser
// only through an open page, so the first page of a browser profile is its own retry.
func loginRemovalPending(cause error) error {
	return fmt.Errorf("%w: %w", failure(
		ErrorCodeLoginRemovalPending,
		"The browser did not remove the imported logins, so its pages cannot open. "+
			"The operator can open the page again, or try the removal again in Settings > Browser. "+
			"If you are an agent, ask the operator.",
	), cause)
}

// moveLogins runs events of the status table for sites of this jar in one transaction.
func (s *runtimeState) moveLogins(
	ctx context.Context, l *ProfileLease, j *loginJar, events func(browserdata.LoginSite) []loginEvent,
) error {
	idle := true
	for _, site := range j.sites {
		idle = idle && len(events(site)) == 0
	}
	if idle {
		return nil
	}
	var next []browserdata.LoginSite
	err := s.updateLease(ctx, l, func(rows browserdata.LoginRows, writes *browserdata.LoginWrites) {
		recorded := make(map[string]bool, len(rows.Records))
		for _, record := range rows.Records {
			recorded[record.Site] = true
		}
		next = nil
		for _, site := range rows.Sites {
			if site.Runtime != j.runtime {
				continue
			}
			moved := site
			for _, event := range events(site) {
				moved = nextLoginSite(moved, event, recorded[site.Site])
			}
			if moved.Status == "" {
				writes.DropSites = append(writes.DropSites, site)
				continue
			}
			if moved != site {
				writes.PutSites = append(writes.PutSites, moved)
			}
			next = append(next, moved)
		}
	})
	if err != nil {
		return err
	}
	j.load(next)
	return nil
}

// updateLease changes the rows of one browser profile. A profile that was cleared rejects the change.
func (s *runtimeState) updateLease(
	ctx context.Context, l *ProfileLease, change func(browserdata.LoginRows, *browserdata.LoginWrites),
) error {
	id := l.key.BrowserProfile
	err := s.logins.Store.UpdateLogins(ctx, l.key.ProfileID, []string{id},
		func(state browserdata.LoginState) (browserdata.LoginUpdate, error) {
			rows := state.Profiles[id]
			if !l.current(rows) {
				return browserdata.LoginUpdate{}, browserdata.ErrBrowserProfileConflict
			}
			writes := browserdata.LoginWrites{Generation: rows.Generation}
			change(rows, &writes)
			return browserdata.LoginUpdate{Profiles: map[string]browserdata.LoginWrites{id: writes}}, nil
		})
	return runtimeProfileError(err)
}

// receiveLogins is steps 3 and 4 of ADR-005 (9). A failure never stops a page. The lease holds no revision of
// a site that it did not receive, so it cannot change the record of that site.
func (s *runtimeState) receiveLogins(
	ctx context.Context, l *ProfileLease, jar CookieJar, j *loginJar, records loginRecords,
) error {
	if len(records) == 0 || !j.protected || j.waitsForKey {
		return nil
	}
	err := s.decideLogins(ctx, l, jar, j, records)
	if err == nil {
		err = s.setLogins(ctx, l, jar, j, records)
	}
	// An unreadable record cannot get better. All other failures can.
	j.retry = err != nil && !errors.Is(err, errLoginUnreadable)
	return err
}

// decideLogins stores the decision for each waiting site before the first write to the jar. After a stop, no
// decision runs on a login that CompozyOS wrote.
func (s *runtimeState) decideLogins(
	ctx context.Context, l *ProfileLease, jar CookieJar, j *loginJar, records loginRecords,
) error {
	waits := func(site browserdata.LoginSite) bool {
		return site.Status == browserdata.LoginSiteWaiting && records[site.Site] != nil
	}
	if len(j.sitesWhere(waits)) == 0 {
		return nil
	}
	cookies, err := jar.ExportCookies(ctx)
	if err != nil {
		return err
	}
	account := accountSites(cookies)
	return s.moveLogins(ctx, l, j, func(site browserdata.LoginSite) []loginEvent {
		switch {
		case !waits(site):
			return nil
		case account[site.Site] && !site.Replace:
			return []loginEvent{loginKept}
		}
		return []loginEvent{loginAccepted}
	})
}

// accountSites names the sites with a live HttpOnly cookie. Such a site counts as signed in.
func accountSites(cookies []Cookie) map[string]bool {
	sites := make(map[string]bool)
	for _, c := range liveCookies(cookies, time.Now()) {
		if c.HTTPOnly {
			sites[c.Site()] = true
		}
	}
	return sites
}

func loginKeyMissing(err error) bool {
	return errors.Is(err, ErrLoginKeyLocked) || errors.Is(err, ErrLoginKeyLost)
}

var errLoginUnreadable = errors.New("the record of an imported login is not readable")

func (s *runtimeState) setLogins(
	ctx context.Context, l *ProfileLease, jar CookieJar, j *loginJar, records loginRecords,
) error {
	now := time.Now()
	incoming := make(map[string]heldLogin)
	var unreadable error
	for _, site := range j.sitesWhere(func(site browserdata.LoginSite) bool {
		record := records[site.Site]
		return record != nil && j.held[site.Site].revision != record.Revision &&
			(site.Status == browserdata.LoginSiteApplying || site.Status == browserdata.LoginSiteImported)
	}) {
		cookies, err := openLogin(s.logins.Cipher, l.key, records[site])
		if loginKeyMissing(err) {
			return err
		}
		if err != nil {
			unreadable = errLoginUnreadable
			continue
		}
		incoming[site] = heldLogin{revision: records[site].Revision, cookies: recordCookies(cookies, now)}
	}
	err := j.write(ctx, jar, incoming)
	// Commit the sites that are complete, also after a failure of another site.
	commit := s.moveLogins(ctx, l, j, func(site browserdata.LoginSite) []loginEvent {
		if _, ok := j.held[site.Site]; ok && site.Status == browserdata.LoginSiteApplying {
			return []loginEvent{loginWritten}
		}
		return nil
	})
	if err := errors.Join(err, commit); err != nil {
		return err
	}
	return unreadable
}

// write sets all sites with one command. A browser rejects the entire command for one invalid cookie, so a
// failure repeats it site by site.
func (j *loginJar) write(ctx context.Context, jar CookieJar, incoming map[string]heldLogin) error {
	if len(incoming) == 0 {
		return nil
	}
	sites := slices.Sorted(maps.Keys(incoming))
	var cookies []Cookie
	for _, site := range sites {
		cookies = append(cookies, incoming[site].cookies...)
	}
	err := jar.MergeCookies(ctx, cookies, sites)
	if err == nil {
		maps.Copy(j.held, incoming)
		return nil
	}
	if len(sites) == 1 {
		return err
	}
	var failed error
	for _, site := range sites {
		if ctx.Err() != nil {
			return errors.Join(failed, ctx.Err())
		}
		if err := jar.MergeCookies(ctx, incoming[site].cookies, []string{site}); err != nil {
			failed = err
			continue
		}
		j.held[site] = incoming[site]
	}
	return failed
}

// settleLogins makes an open jar equal to its rows. It can run again with the same result.
func (s *runtimeState) settleLogins(ctx context.Context, l *ProfileLease, jar CookieJar, j *loginJar) error {
	records, err := s.clearLogins(ctx, l, jar, j)
	if err != nil {
		return err
	}
	return s.receiveLogins(ctx, l, jar, j, records)
}

// clearLogins reads the rows again and deletes the removed logins of an open jar.
func (s *runtimeState) clearLogins(
	ctx context.Context, l *ProfileLease, jar CookieJar, j *loginJar,
) (loginRecords, error) {
	records, err := s.loadLogins(ctx, l, j)
	if err == nil {
		err = s.removeLogins(ctx, l, jar, j, records)
	}
	if err != nil {
		j.retry = true
		return nil, err
	}
	return records, nil
}

// refreshLogins continues the steps that waited for the key, for the condition of the jar or for a retry.
func (s *runtimeState) refreshLogins(ctx context.Context, l *ProfileLease, jar CookieJar) {
	j := l.logins
	if j == nil || !j.prepared || len(j.sites) == 0 {
		return
	}
	due := j.retry || s.logins.protected(ctx, j.runtime) != j.protected ||
		j.waitsForKey && s.logins.keyState(ctx) != LoginKeyLocked
	if !due {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, loginApplyTimeout)
	defer cancel()
	if err := s.settleLogins(ctx, l, jar, j); err != nil {
		slog.WarnContext(ctx, "Cannot apply the imported logins to an open browser.", "error", err)
	}
}
