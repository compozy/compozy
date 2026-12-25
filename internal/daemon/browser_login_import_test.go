package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/importer"
	"github.com/compozy/compozy/internal/browser/importer/chrome/chrometest"
	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/macsec/macsectest"
	"github.com/compozy/compozy/internal/observe/attention"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const loginImportAgents = "compozy_agents"

var (
	loginImportOperator = browser.Actor{
		Kind:        browser.ActorHuman,
		ID:          "operator",
		ProfileID:   store.DefaultProfileID,
		WorkspaceID: workspaceaccess.UserSelector,
		IsOperator:  true,
	}
	loginImportAgent = browser.Actor{
		Kind: browser.ActorAgent, ID: "session-1", RunID: "run-1", RunGeneration: 1,
		ProfileID: store.DefaultProfileID, WorkspaceID: workspaceaccess.UserSelector,
	}
	loginImportWindow = importer.Caller{
		Kind: importer.CallerOperator, ProfileID: store.DefaultProfileID, AppWindow: true, ID: "window-1",
	}

	loginImportDesktopJar  = loginImportDestination(importer.DefaultDestination, browserdata.LoginRuntimeDesktop)
	loginImportHeadlessJar = loginImportDestination(importer.DefaultDestination, browserdata.LoginRuntimeHeadless)
	loginImportAgentsJar   = loginImportDestination(loginImportAgents, browserdata.LoginRuntimeHeadless)
)

// TestBrowserLoginImport runs the import service with the composition of the daemon, a real browser Manager and a
// real database. Chrome, the Keychain and the cookie stores of Chromium are synthetic.
func TestBrowserLoginImport(t *testing.T) {
	t.Parallel()

	t.Run("Should give one import to the operator and the agents and keep a current account", func(t *testing.T) {
		t.Parallel() // IT-001
		h := newLoginImportHome(t, macsectest.AlwaysAllow)
		h.jar(loginImportAgents).put(loginImportAccount("alpha.example", "agent"))
		h.open(t, loginImportOperator)
		h.open(t, loginImportAgent)
		h.importFrom(t, "Default")
		h.requireJar(t, importer.DefaultDestination, map[string]string{
			"login@alpha.example": "chrome", "extra@alpha.example": "chrome", "login@beta.example": "chrome",
		})
		h.requireJar(t, loginImportAgents, map[string]string{
			"login@alpha.example": "agent", "login@beta.example": "chrome",
		})
		status := h.status(t)
		if status.State != importer.StateActive || status.SiteCount != 2 || status.KeptCount != 1 ||
			status.NeedsMacOSPrompt || len(status.FailedDestinations) != 0 ||
			!slices.Equal(status.WaitingDestinations, []importer.LoginImportDestination{loginImportDesktopJar}) {
			t.Fatalf("status = %+v, want an active import of 2 sites with 1 kept", status.LoginImportDetails)
		}
		h.requireJournal(t, browserLoginImportKind)
		h.requireNotices(t, browserLoginImported)
		h.folder.WriteProfiles(t, "Default", map[string]string{"Default": "Person 1", "Profile 2": "Person 2"})
		h.folder.WriteCookies(t, "Profile 2", loginImportCookie("beta.example", "login", "second"))
		h.importFrom(t, "Profile 2")
		h.requireNotices(t, browserLoginImported, browserLoginSourceChanged)
	})

	t.Run("Should keep an import for closed browsers and finish it after a restart", func(t *testing.T) {
		t.Parallel() // IT-003
		h := newLoginImportHome(t, macsectest.Allow)
		agents := h.jar(loginImportAgents)
		tab := h.open(t, loginImportAgent)
		agents.put(loginImportAccount("alpha.example", "agent"))
		h.close(t, loginImportAgent, tab)
		h.importFrom(t, "Default")
		h.requireJar(t, importer.DefaultDestination, map[string]string{})
		h.requireJar(t, loginImportAgents, map[string]string{"login@alpha.example": "agent"})
		waiting := h.status(t).WaitingDestinations
		if len(waiting) != 3 || !slices.Contains(waiting, loginImportDesktopJar) ||
			!slices.Contains(waiting, loginImportHeadlessJar) || !slices.Contains(waiting, loginImportAgentsJar) {
			t.Fatalf("waiting destinations = %v, want each jar", waiting)
		}
		h.restart(t)
		h.open(t, loginImportOperator)
		h.open(t, loginImportAgent)
		h.requireJar(t, importer.DefaultDestination, map[string]string{
			"login@alpha.example": "chrome", "extra@alpha.example": "chrome", "login@beta.example": "chrome",
		})
		h.requireJar(t, loginImportAgents, map[string]string{
			"login@alpha.example": "agent", "login@beta.example": "chrome",
		})
		status := h.status(t)
		if status.State != importer.StatePaused || status.PausedReason != browserdata.LoginPausedKeyAccess ||
			status.SiteCount != 2 || status.KeptCount != 1 ||
			!slices.Equal(status.WaitingDestinations, []importer.LoginImportDestination{loginImportDesktopJar}) {
			t.Fatalf("status after the restart = %+v, want 2 sites with 1 kept", status.LoginImportDetails)
		}
	})

	t.Run("Should report a browser that keeps the logins and finish the removal on a repeat", func(t *testing.T) {
		t.Parallel() // IT-007
		h := newLoginImportHome(t, macsectest.Allow)
		agents := h.jar(loginImportAgents)
		for _, jar := range h.jars {
			jar.put(loginImportAccount("gamma.example", "own"))
		}
		h.open(t, loginImportOperator)
		h.open(t, loginImportAgent)
		h.importFrom(t, "Default")
		agents.setBroken(true)
		removal := h.remove(t)
		failed := []importer.LoginImportDestination{loginImportAgentsJar}
		if removal.RemovedSites != 2 || len(removal.WaitingDestinations) != 0 ||
			!slices.Equal(removal.FailedDestinations, failed) {
			t.Fatalf("removal = %+v, want 2 sites and the failed browser of the agents", removal)
		}
		h.requireJar(t, importer.DefaultDestination, map[string]string{"login@gamma.example": "own"})
		if status := h.status(
			t,
		); status.State != importer.StateNone ||
			!slices.Equal(status.FailedDestinations, failed) ||
			!slices.Equal(status.RemovingDestinations, failed) {
			t.Fatalf("status after the failure = %+v, want no import and the failed browser", status.LoginImportDetails)
		}
		agents.setBroken(false)
		removal = h.remove(t)
		if len(removal.WaitingDestinations) != 0 || len(removal.FailedDestinations) != 0 {
			t.Fatalf("repeated removal = %+v, want a complete removal", removal)
		}
		h.requireJar(t, loginImportAgents, map[string]string{"login@gamma.example": "own"})
		_, err := h.runtime.logins.Remove(t.Context(), loginImportWindow)
		if got, ok := errors.AsType[*browser.Error](err); !ok || got.Code != browser.ErrorCodeLoginImportMissing {
			t.Fatalf("removal without an import = %v, want %s", err, browser.ErrorCodeLoginImportMissing)
		}
		h.requireJournal(t, browserLoginRemovalKind, browserLoginImportKind)
	})

	t.Run("Should replace the logins of a closed browser after a removal and a new source", func(t *testing.T) {
		t.Parallel() // IT-007
		h := newLoginImportHome(t, macsectest.Allow)
		h.folder.WriteProfiles(t, "Default", map[string]string{"Default": "Person 1", "Profile 2": "Person 2"})
		h.folder.WriteCookies(t, "Profile 2", loginImportCookie("alpha.example", "login", "second"))
		h.jar(loginImportAgents).put(loginImportAccount("gamma.example", "own"))
		tab := h.open(t, loginImportAgent)
		h.importFrom(t, "Default")
		h.close(t, loginImportAgent, tab)
		removal := h.remove(t)
		if !slices.Equal(removal.WaitingDestinations, []importer.LoginImportDestination{loginImportAgentsJar}) ||
			len(removal.FailedDestinations) != 0 {
			t.Fatalf("removal = %+v, want only the closed browser of the agents to wait", removal)
		}
		h.importFrom(t, "Profile 2")
		h.open(t, loginImportAgent)
		h.requireJar(t, loginImportAgents, map[string]string{
			"login@alpha.example": "second", "login@gamma.example": "own",
		})
	})

	t.Run("Should save the logins of an open page while a macOS prompt is open", func(t *testing.T) {
		t.Parallel() // UT-017
		h := newLoginImportHome(t, macsectest.AlwaysAllow)
		tab := h.open(t, loginImportOperator)
		h.importFrom(t, "Default")
		before := h.revision(t, "alpha.example")
		h.keychain.Revoke(chrometest.Item)
		opened, answered := make(chan struct{}, 1), make(chan struct{})
		h.keychain.SetAnswer(func(macsec.Item) macsectest.Answer {
			opened <- struct{}{}
			<-answered
			return macsectest.AlwaysAllow
		})
		answer := sync.OnceFunc(func() { close(answered) })
		t.Cleanup(answer)
		operationID := h.startImport(t, "Default")
		testutil.Receive(t, "the macOS prompt", 10*time.Second, opened)
		h.jar(importer.DefaultDestination).put(loginImportAccount("alpha.example", "renewed"))
		if err := h.runtime.CheckpointTab(t.Context(), loginImportOperator, tab); err != nil {
			t.Fatal(err)
		}
		if h.revision(t, "alpha.example") == before {
			t.Error("the checkpoint did not store the renewed login")
		}
		if state := h.status(t).State; state != importer.StateImporting {
			t.Errorf("state = %s, want importing", state)
		}
		answer()
		h.finishImport(t, operationID)
		if prompts := h.keychain.Prompts(); prompts != 2 {
			t.Errorf("prompts = %d, want one for each import", prompts)
		}
	})
}

func loginImportDestination(profile string, runtime browserdata.LoginRuntime) importer.LoginImportDestination {
	return importer.LoginImportDestination{BrowserProfile: profile, Runtime: runtime}
}

func loginImportCookie(host, name, value string) chrometest.Cookie {
	return chrometest.Cookie{
		Host: host, Name: name, Value: value, Secure: true, HTTPOnly: true, Expires: time.Now().Add(time.Hour),
	}
}

// loginImportAccount is a sign-in that somebody did in CompozyOS.
func loginImportAccount(host, value string) browser.Cookie {
	return browser.Cookie{
		Name: "login", Value: value, Domain: host, Path: "/", Secure: true, HTTPOnly: true,
		Expires: float64(time.Now().Add(time.Hour).Unix()),
	}
}

// loginImportHome is one CompozyOS home. A restart opens a new browser and a new import service on its data.
type loginImportHome struct {
	dir      string
	db       *globaldb.GlobalDB
	pool     *workspacedb.Pool
	journal  *browserJournal
	source   *browserLoginSource
	folder   chrometest.Folder
	keychain *macsectest.Backend
	jars     map[string]*loginImportJar
	runtime  *browserRuntime
}

// newLoginImportHome has logins for two sites in the only Chrome profile. Each macOS prompt gets the answer.
func newLoginImportHome(t *testing.T, answer macsectest.Answer) *loginImportHome {
	t.Helper()
	h := &loginImportHome{
		dir:  t.TempDir(),
		jars: map[string]*loginImportJar{importer.DefaultDestination: {}, loginImportAgents: {}},
	}
	h.source, h.folder, h.keychain = newBrowserLoginSourceForTest(t, answer)
	h.folder.WriteCookies(t, "Default",
		loginImportCookie("alpha.example", "login", "chrome"),
		loginImportCookie("alpha.example", "extra", "chrome"),
		loginImportCookie("beta.example", "login", "chrome"),
	)
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(h.dir, store.GlobalDatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	pool, err := workspacedb.NewPool(h.dir, func(context.Context, string) (workspacedb.ResolvedRoot, error) {
		return workspacedb.ResolvedRoot{}, errors.New("this home has only the User scope")
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pool.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	h.db, h.pool = db, pool
	h.journal = &browserJournal{pool: pool, days: func() int { return 30 }}
	h.start(t)
	t.Cleanup(func() { h.stop(t) })
	// A change with no login creates Agents. Before that, an agent opens its pages in Default.
	if _, err := h.runtime.ApplyLogins(t.Context(), store.DefaultProfileID, browser.LoginChange{
		Targets: []string{loginImportAgents},
	}); err != nil {
		t.Fatal(err)
	}
	return h
}

// start connects the parts like bootBrowser does.
func (h *loginImportHome) start(t *testing.T) {
	t.Helper()
	state := &bootState{registry: h.db, logger: discardLogger()}
	state.cfg.Browser.Enabled, state.cfg.Browser.CookieImportEnabled = true, true
	// The key file of this home. The checkpoints never use a keychain here.
	noEnv := func(string) (string, bool) { return "", false }
	app := new(desktoprelay.Hub)
	app.ReportApp([]string{desktoprelay.CapabilityCookieEncryption})
	parts := newBrowserLogins(
		t.Context(), h.db, macsec.New(h.keychain), app, func() string { return "" }, state.logger,
	)
	manager := browser.NewService(&browser.ServiceConfig{
		Database: h.pool.Open,
		Runtime: browser.RuntimeConfig{
			Catalog: &globaldb.BrowserCatalog{DB: h.db.DB()},
			Purges:  browserPurges{db: h.db.DB()},
			Cipher:  browserCookieCipher{keys: vault.NewFileKeyProvider(h.dir, noEnv)},
			Logins:  parts.config(),
		},
		OpenPage: func(_ context.Context, profile headless.Profile) (browser.PageDriver, error) {
			return loginImportPage{loginImportJar: h.jars[profile.BrowserProfile]}, nil
		},
	})
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	h.runtime = &browserRuntime{Manager: manager, db: h.pool, cancel: cancel, stopped: make(chan struct{})}
	close(h.runtime.stopped)
	state.browser = h.runtime
	state.startBrowserLogins(
		ctx, h.runtime, parts, map[string]importer.Source{importer.SourceChrome: h.source}, h.journal,
	)
}

func (h *loginImportHome) stop(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 10*time.Second)
	defer cancel()
	if err := h.runtime.shutdown(ctx); err != nil {
		t.Errorf("stop the browser: %v", err)
	}
}

func (h *loginImportHome) restart(t *testing.T) {
	t.Helper()
	h.stop(t)
	for _, jar := range h.jars {
		jar.endProcess()
	}
	h.start(t)
}

func (h *loginImportHome) jar(browserProfile string) *loginImportJar { return h.jars[browserProfile] }

func (h *loginImportHome) open(t *testing.T, a browser.Actor) string {
	t.Helper()
	tab, err := h.runtime.Open(t.Context(), a, browser.OpenRequest{})
	if err != nil {
		t.Fatal(err)
	}
	want := importer.DefaultDestination
	if a.Kind == browser.ActorAgent {
		want = loginImportAgents
	}
	if tab.BrowserProfile != want || tab.Runtime != browser.RuntimeHeadless {
		t.Fatalf("tab = %s in %s, want %s in the headless browser", tab.BrowserProfile, tab.Runtime, want)
	}
	return tab.TabID
}

func (h *loginImportHome) close(t *testing.T, a browser.Actor, tabID string) {
	t.Helper()
	if err := h.runtime.Close(t.Context(), a, tabID); err != nil {
		t.Fatal(err)
	}
}

// importFrom imports every site from an app window and waits for the result.
func (h *loginImportHome) importFrom(t *testing.T, sourceProfile string) {
	t.Helper()
	h.finishImport(t, h.startImport(t, sourceProfile))
}

func (h *loginImportHome) startImport(t *testing.T, sourceProfile string) (operationID string) {
	t.Helper()
	started, err := h.runtime.logins.Import(t.Context(), loginImportWindow, importer.LoginImportRequest{
		SourceProfile: sourceProfile, PromptAnnounced: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return started.OperationID
}

func (h *loginImportHome) finishImport(t *testing.T, operationID string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		operation, err := h.runtime.logins.Operation(ctx, loginImportWindow, operationID)
		if err != nil {
			t.Fatal(err)
		}
		switch operation.Result {
		case importer.OperationDone:
			return
		case importer.OperationRunning:
		default:
			t.Fatalf("import = %s, error = %+v, want done", operation.Result, operation.Error)
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("the import did not end")
		}
	}
}

// revision names the stored login of a site in Default. Each new value of the login changes it.
func (h *loginImportHome) revision(t *testing.T, site string) string {
	t.Helper()
	logins := globaldb.BrowserLogins{DB: h.db.DB(), ReadDB: h.db.ReadDB()}
	rows, err := logins.Logins(t.Context(), store.DefaultProfileID, importer.DefaultDestination)
	if err != nil {
		t.Fatal(err)
	}
	for i := range rows.Records {
		if rows.Records[i].Site == site {
			return rows.Records[i].Revision
		}
	}
	t.Fatal("Default has no stored login for the site")
	return ""
}

func (h *loginImportHome) remove(t *testing.T) importer.LoginImportRemoval {
	t.Helper()
	removal, err := h.runtime.logins.Remove(t.Context(), loginImportWindow)
	if err != nil {
		t.Fatal(err)
	}
	return removal
}

func (h *loginImportHome) status(t *testing.T) importer.LoginImportStatus {
	t.Helper()
	status, err := h.runtime.logins.Status(t.Context(), loginImportWindow)
	if err != nil {
		t.Fatal(err)
	}
	return status
}

// requireJar compares all cookies of a jar. The keys have the form name@host.
func (h *loginImportHome) requireJar(t *testing.T, browserProfile string, want map[string]string) {
	t.Helper()
	if got := h.jar(browserProfile).values(); !maps.Equal(got, want) {
		t.Fatalf("the jar of %s has %d cookies, and they differ from the %d expected cookies",
			browserProfile, len(got), len(want))
	}
}

// requireJournal checks the kinds of all entries, the newest first. No entry names a site or a source profile.
func (h *loginImportHome) requireJournal(t *testing.T, kinds ...string) {
	t.Helper()
	page, err := h.journal.List(t.Context(), browser.Actor{
		Kind: browser.ActorHuman, ID: loginImportWindow.ID, ProfileID: store.DefaultProfileID,
		WorkspaceID: workspaceaccess.UserSelector,
	}, browser.JournalListRequest{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(page.Entries))
	for i := range page.Entries {
		got[i] = page.Entries[i].Kind
	}
	slices.Sort(got)
	if want := slices.Sorted(slices.Values(kinds)); !slices.Equal(got, want) {
		t.Fatalf("Journal kinds = %v, want %v", got, want)
	}
	requireNoLoginNames(t, page.Entries)
}

// requireNotices checks the actions of all notices of the operator.
func (h *loginImportHome) requireNotices(t *testing.T, actions ...string) {
	t.Helper()
	notices, err := h.db.ListUnreadOperatorNotices(t.Context(), attention.Scope{
		ProfileID: store.DefaultProfileID, ActorKind: "operator", ActorID: "operator", Population: "bell",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(notices))
	for i := range notices {
		got[i] = notices[i].Action
		if notices[i].Resource != browserLoginResource {
			t.Errorf("notice resource = %q, want %q", notices[i].Resource, browserLoginResource)
		}
	}
	slices.Sort(got)
	if want := slices.Sorted(slices.Values(actions)); !slices.Equal(got, want) {
		t.Fatalf("notice actions = %v, want %v", got, want)
	}
	requireNoLoginNames(t, notices)
}

func requireNoLoginNames(t *testing.T, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"alpha.example", "beta.example", "Person", "Profile 2"} {
		if strings.Contains(string(data), name) {
			t.Fatal("the text for the operator names a site or a source profile")
		}
	}
}

// loginImportPage is a page of a headless browser. All pages of a browser profile have the same jar.
type loginImportPage struct {
	loginTestPage
	*loginImportJar
}

var _ browser.PageDriver = loginImportPage{}

// loginImportJar is the cookie store of a headless browser. It keeps the rules of the driver: a merge gives no
// expiry to a cookie, and only a cookie with an expiry stays after the process.
type loginImportJar struct {
	mu      sync.Mutex
	cookies []browser.Cookie
	broken  bool
}

func (j *loginImportJar) put(cookies ...browser.Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.set(cookies)
}

// set needs the lock.
func (j *loginImportJar) set(cookies []browser.Cookie) {
	for _, cookie := range cookies {
		j.cookies = slices.DeleteFunc(j.cookies, func(c browser.Cookie) bool { return c.ID() == cookie.ID() })
		j.cookies = append(j.cookies, cookie)
	}
}

// setBroken makes each merge fail.
func (j *loginImportJar) setBroken(broken bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.broken = broken
}

func (j *loginImportJar) endProcess() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cookies = slices.DeleteFunc(j.cookies, func(c browser.Cookie) bool { return c.Session })
}

func (j *loginImportJar) values() map[string]string {
	j.mu.Lock()
	defer j.mu.Unlock()
	values := make(map[string]string, len(j.cookies))
	for _, cookie := range j.cookies {
		values[cookie.Name+"@"+cookie.Domain] = cookie.Value
	}
	return values
}

func (j *loginImportJar) ExportCookies(context.Context) ([]browser.Cookie, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.cookies), nil
}

func (j *loginImportJar) ImportCookies(
	_ context.Context, cookies []browser.Cookie,
) (browser.CookieImportReport, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cookies = slices.Clone(cookies)
	return browser.CookieImportReport{ImportedCount: len(cookies)}, nil
}

func (j *loginImportJar) MergeCookies(_ context.Context, set []browser.Cookie, removeSites []string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.broken {
		return errors.New("the browser does not answer")
	}
	j.cookies = slices.DeleteFunc(
		j.cookies,
		func(c browser.Cookie) bool { return slices.Contains(removeSites, c.Site()) },
	)
	set = slices.Clone(set)
	for i := range set {
		set[i].Session, set[i].Expires = true, 0
	}
	j.set(set)
	return nil
}

func (j *loginImportJar) ReplaceCookies(_ context.Context, cookies []browser.Cookie, keepSites []string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cookies = slices.DeleteFunc(
		j.cookies,
		func(c browser.Cookie) bool { return !slices.Contains(keepSites, c.Site()) },
	)
	j.set(cookies)
	return nil
}

func (j *loginImportJar) RemoveCookies(_ context.Context, cookies []browser.Cookie) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cookies = slices.DeleteFunc(j.cookies, func(c browser.Cookie) bool {
		return slices.ContainsFunc(cookies, func(dead browser.Cookie) bool {
			return c.ID() == dead.ID() && c.Value == dead.Value
		})
	})
	return nil
}
