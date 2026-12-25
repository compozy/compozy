//go:build integration

package browser

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"image/jpeg"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
)

func TestBrowserProtectedFill(t *testing.T) {
	t.Parallel()
	t.Run("Should verify the actual Chromium receiver before reading the secret", func(t *testing.T) {
		t.Parallel()
		m, a, db := chromiumService(t)
		ctx := t.Context()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!doctype html><input id="redirect" onfocus="document.querySelector('#target').focus()">
 <input id="target" oninput="document.querySelector('output').textContent=this.value"><output></output>`)
		}))
		defer server.Close()
		_, fixture, _, req, _ := vaultSetup()
		fixture.policy.ProfileID = a.ProfileID
		fixture.policy.WorkspaceID = a.WorkspaceID
		fixture.policy.AllowedOrigins = []string{server.URL}
		m.cfg.Login.Policy = VaultPolicy{Store: fixture}
		m.cfg.Login.Reader = fixture
		m.cfg.Login.RestoreValue = fixture.RestoreValue
		tab, err := m.Open(ctx, a, OpenRequest{URL: server.URL})
		requireOK(t, err)
		req.Selector = "#redirect"
		_, err = m.Act(ctx, a, tab.TabID, req)
		requireCode(t, err, ErrorCodeSecretOriginMismatch)
		if fixture.reads != 0 {
			t.Fatal("The redirected input caused a Vault read.")
		}
		req.Selector = "#target"
		_, err = m.Act(ctx, a, tab.TabID, req)
		requireOK(t, err)
		if fixture.reads != 1 {
			t.Fatal("The authorized field did not receive one fill.")
		}
		_, err = m.Evaluate(
			ctx,
			a,
			tab.TabID,
			EvaluateRequest{Expression: "btoa(document.querySelector('#target').value)"},
		)
		requireCode(t, err, ErrorCodeTabTaintedEvaluateDenied)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		page, err := live.metadata(ctx)
		requireOK(t, err)
		if strings.Contains(page.VisibleText, "fixture value") || !strings.Contains(page.VisibleText, redacted) {
			t.Fatal("The reflected value was not masked.")
		}
		row, err := db.GetBrowserTab(ctx, a.ProfileID, tab.TabID)
		requireOK(t, err)
		if !row.VaultTainted {
			t.Fatal("The profile did not persist taint.")
		}
		requireOK(t, m.closeMatching(ctx, func(t *liveTab) bool { return t.id == tab.TabID }, false))
		requireOK(t, m.RestoreWorkspace(ctx, a, map[string]bool{tab.TabID: true}, nil))
		restored, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		if !restored.snapshot().VaultTainted || restored.values.Scrub("fixture value") != redacted {
			t.Fatal("The restored tab lost its protection.")
		}
	})
}

const (
	importedHost = "alpha.localhost"
	ownHost      = "beta.localhost"
)

func TestImportedLoginFile(t *testing.T) {
	t.Parallel()
	t.Run("Should keep an imported login out of the files of a real browser", func(t *testing.T) { // IT-010
		t.Parallel()
		l, root := chromiumLab(t)
		own, imported := "own-"+rand.Text(), "imported-"+rand.Text()
		site := newSignInSite(t, own, imported)
		open := func(host, path string) string {
			t.Helper()
			tab, err := l.m.Open(l.ctx, l.actor, OpenRequest{
				BrowserProfile: profileDefault, Runtime: RuntimeHeadless, URL: site.address(host, path),
			})
			requireOK(t, err)
			return tab.TabID
		}
		visit := func(step, host, path string, want siteVisit) string {
			t.Helper()
			tab := open(host, path)
			if got := site.next(t); got != want {
				t.Errorf("%s: the login of the first request is correct: %t. The local storage is correct: %t.",
					step, got.login == want.login, got.storage == want.storage)
			}
			return tab
		}
		// renew returns after the site renewed its login many times while checkpoints ran.
		renew := func() string {
			t.Helper()
			tab := open(importedHost, "/renewing")
			timeout := time.After(30 * time.Second)
			for {
				select {
				case <-site.renewed:
					l.checkpointTab(tab)
					l.requireRecord("renewal", profileDefault, importedHost, site.login())
					return tab
				case <-timeout:
					t.Fatal("The site did not renew its login.")
				default:
					l.checkpointTab(tab)
				}
			}
		}
		search := func(step string) {
			t.Helper()
			if filesHave(t, filepath.Dir(root), importedHost, imported) {
				t.Errorf("%s: a file has the imported login", step)
			}
		}

		l.importAll(profileDefault, LoginSiteCookies{
			Site: importedHost, Fingerprint: []byte("1"),
			Cookies: []Cookie{{
				Name: "sid", Value: imported, Domain: importedHost, Path: "/", Expires: loginExpiry, HTTPOnly: true,
			}},
		})
		tab := visit("start", importedHost, "/", siteVisit{login: imported})
		l.close(visit("sign-in", ownHost, "/own", siteVisit{}))
		writeCookieFile(t, l.driver(tab))
		waitForCookieFile(t, root, 0)
		if !filesHave(t, filepath.Dir(root), ownHost, own) {
			t.Fatal("The search does not find the login of the operator, so it proves nothing.")
		}
		search("open browser")

		renewing := renew()
		writeCookieFile(t, l.driver(renewing))
		waitForCookieFile(t, root, 1)
		l.close(renewing)
		l.close(tab)
		idle, ok := l.m.cfg.OpenIdleJar(headless.Profile{ProfileID: l.actor.ProfileID, BrowserProfile: profileDefault})
		if !ok {
			t.Fatal("The browser stopped with its last page.")
		}
		writeCookieFile(t, idle)
		idle.Release()
		waitForCookieFile(t, root, 0)
		visit("same browser", importedHost, "/", siteVisit{login: site.login(), storage: "kept"})

		renewing = renew()
		writeCookieFile(t, l.driver(renewing))
		waitForCookieFile(t, root, 1)
		l.stop()
		waitForCookieFile(t, root, 0)
		search("stopped browser")
		l.start()
		visit("daemon stop", importedHost, "/", siteVisit{login: site.login(), storage: "kept"})
		visit("daemon stop", ownHost, "/", siteVisit{login: own, storage: "kept"})
		if stale := site.staleRequests(); stale != 0 {
			t.Errorf("The browser sent %d requests without the newest login.", stale)
		}

		visit("sign-out", importedHost, "/sign-out", siteVisit{login: site.login(), storage: "kept"})
		l.restart()
		visit("next open", importedHost, "/", siteVisit{storage: "kept"})

		// Agents keeps its own account, so the two destinations differ. A check after a restart can then read the
		// unchanged site again, and Default must stay signed out.
		_, err := l.m.Open(l.ctx, l.actor, OpenRequest{
			BrowserProfile: profileAgents, Runtime: RuntimeHeadless, URL: site.address(importedHost, "/own"),
		})
		requireOK(t, err)
		if got := site.next(t); got != (siteVisit{}) {
			t.Fatal("Agents has a login before its sign-in.")
		}
		second := "second-" + rand.Text()
		change := LoginChange{
			Targets: []string{profileAgents, profileDefault}, Kind: LoginChangeImportAll, Import: activeImport,
			Set: []LoginSiteCookies{{
				Site: importedHost, Fingerprint: []byte("2"),
				Cookies: []Cookie{{
					Name: "sid", Value: second, Domain: importedHost, Path: "/", Expires: loginExpiry, HTTPOnly: true,
				}},
			}},
		}
		if result := l.apply(change); len(result.Failed) != 0 {
			t.Fatalf("The second import names %d failed browsers.", len(result.Failed))
		}
		if status := l.status(profileAgents, jarHeadless, importedHost); status != siteKept {
			t.Fatalf("Agents has the status %q, want %q.", status, siteKept)
		}
		visit("sign-out of the second login", importedHost, "/sign-out", siteVisit{login: second, storage: "kept"})
		l.restart()
		change.Kind, change.AddSites, change.Import = LoginChangeSync, true, nil
		if result := l.apply(change); result.Sites != 0 {
			t.Errorf("The first check after the restart changed %d sites, want none.", result.Sites)
		}
		visit("first check after a restart", importedHost, "/", siteVisit{storage: "kept"})
	})
}

// chromiumLab is a lab with the real headless browser. root has the folders of its browser profiles.
func chromiumLab(t *testing.T) (lab *loginLab, root string) {
	t.Helper()
	requireOK(t, chromiumInstaller(t).Close())
	l := newLoginLab(t)
	l.stop()
	root = t.TempDir()
	l.pool = func() *headless.Pool {
		return headless.NewPool(headless.Config{
			ProfileRoot: root, DisableSandbox: os.Getenv("GITHUB_ACTIONS") == "true",
		})
	}
	l.start()
	return l, root
}

func (l *loginLab) driver(tab string) PageDriver {
	l.t.Helper()
	live, err := l.m.lookup(l.ctx, l.actor, tab)
	requireOK(l.t, err)
	return live.driver
}

// siteVisit has the login of the first request of a page, and what the page found in its local storage.
type siteVisit struct{ login, storage string }

// signInSite has one login that it renews, and one that it never changes. No response body has a login, because
// a browser can write a body to its cache.
type signInSite struct {
	server  *httptest.Server
	visits  chan siteVisit
	renewed chan struct{}
	mu      sync.Mutex
	newest  string
	first   string
	stale   int
}

func newSignInSite(t *testing.T, own, imported string) *signInSite {
	t.Helper()
	s := &signInSite{visits: make(chan siteVisit, 8), renewed: make(chan struct{}, 8), newest: imported}
	const page = `<!doctype html><title>Site</title><script>
const storage = localStorage.login || "";
localStorage.login = "kept";
fetch("/report?storage=" + storage);
</script>`
	login := func(r *http.Request) string {
		if c, err := r.Cookie("sid"); err == nil {
			return c.Value
		}
		return ""
	}
	give := func(w http.ResponseWriter, value string, age int) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: value, Path: "/", MaxAge: age, HttpOnly: true})
	}
	first := func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.first = login(r)
		s.mu.Unlock()
		fmt.Fprint(w, page)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", first)
	mux.HandleFunc("GET /own", func(w http.ResponseWriter, r *http.Request) {
		give(w, own, 3600)
		first(w, r)
	})
	mux.HandleFunc("GET /sign-out", func(w http.ResponseWriter, r *http.Request) {
		give(w, "", -1)
		first(w, r)
	})
	mux.HandleFunc("GET /report", func(_ http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		visit := siteVisit{login: s.first, storage: r.FormValue("storage")}
		s.mu.Unlock()
		s.visits <- visit
	})
	mux.HandleFunc("GET /renewing", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Site</title><script>(async () => {
for (let i = 0; i < 40; i++) await fetch("/renew", {cache: "no-store"});
await fetch("/renewed");
})()</script>`)
	})
	mux.HandleFunc("GET /renew", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if login(r) != s.newest {
			s.stale++
		}
		s.newest = "renewed-" + rand.Text()
		give(w, s.newest, 3600)
	})
	mux.HandleFunc("GET /renewed", func(http.ResponseWriter, *http.Request) { s.renewed <- struct{}{} })
	s.server = httptest.NewServer(mux)
	t.Cleanup(s.server.Close)
	return s
}

// address uses a name below localhost, because a browser resolves it without DNS and each name is one site.
func (s *signInSite) address(host, path string) string {
	return strings.Replace(s.server.URL, "127.0.0.1", host, 1) + path
}

func (s *signInSite) next(t *testing.T) siteVisit {
	t.Helper()
	select {
	case visit := <-s.visits:
		return visit
	case <-time.After(30 * time.Second):
		t.Fatal("The page did not report its visit.")
	}
	return siteVisit{}
}

func (s *signInSite) login() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.newest
}

func (s *signInSite) staleRequests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stale
}

// writeCookieFile makes Chromium write its changes now. It writes after 512 changes or after 30 seconds.
func writeCookieFile(t *testing.T, jar CookieJar) {
	t.Helper()
	value := rand.Text()
	cookies := make([]Cookie, 600)
	for i := range cookies {
		cookies[i] = Cookie{
			Name: fmt.Sprintf("filler-%d", i), Value: value, Domain: fmt.Sprintf("filler-%d.example", i%12), Path: "/",
			Expires: loginExpiry,
		}
	}
	requireOK(t, jar.ReplaceCookies(t.Context(), cookies, []string{importedHost, ownHost}))
}

// waitForCookieFile waits until the cookie file has the count of imported logins. The login of the operator is
// always there, so an empty or a wrong file does not pass.
func waitForCookieFile(t *testing.T, root string, want int) {
	t.Helper()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	timeout := time.After(45 * time.Second)
	for {
		imported, own, err := fileLogins(t, root)
		if err == nil && imported == want && own == 1 {
			return
		}
		select {
		case <-tick.C:
		case <-timeout:
			t.Fatalf(
				"The cookie file has %d imported logins, want %d, and %d logins of the operator, want 1. Error: %v",
				imported,
				want,
				own,
				err,
			)
		}
	}
}

// fileLogins counts the live rows of the two sites. It reads a copy, because Chromium locks its file.
func fileLogins(t *testing.T, root string) (imported, own int, err error) {
	t.Helper()
	dir, err := os.MkdirTemp("", "compozy-cookies-")
	if err != nil {
		return 0, 0, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	if err := walkFiles(root, func(path string, data []byte) error {
		name := filepath.Base(path)
		if !slices.Contains([]string{"Cookies", "Cookies-journal", "Cookies-wal"}, name) {
			return nil
		}
		return os.WriteFile(filepath.Join(dir, name), data, 0o600)
	}); err != nil {
		return 0, 0, err
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "Cookies"))
	if err != nil {
		return 0, 0, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	err = db.QueryRowContext(t.Context(),
		"SELECT count(CASE host_key WHEN ? THEN 1 END), count(CASE host_key WHEN ? THEN 1 END) FROM cookies",
		importedHost, ownHost,
	).Scan(&imported, &own)
	return imported, own, err
}

// walkFiles reads each regular file. A running browser can delete a file during the walk.
func walkFiles(root string, use func(path string, data []byte) error) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return use(path, data)
	})
}

// filesHave says if a file below root has the login as text, or in the form of the cookie file of Chromium.
func filesHave(t *testing.T, root, host, login string) bool {
	t.Helper()
	sealed := sealAsChromium(t, host, login)
	found := false
	requireOK(t, walkFiles(root, func(_ string, data []byte) error {
		found = found || bytes.Contains(data, []byte(login)) || bytes.Contains(data, sealed)
		return nil
	}))
	return found
}

// sealAsChromium uses the public key of a headless Chromium. Linux has it if no keyring is available. macOS has
// it because the headless Chromium never uses the Keychain.
func sealAsChromium(t *testing.T, host, value string) []byte {
	t.Helper()
	phrase, iterations := "peanuts", 1
	if runtime.GOOS == "darwin" {
		phrase, iterations = "mock_password", 1003
	}
	key, err := pbkdf2.Key(sha1.New, phrase, []byte("saltysalt"), iterations, aes.BlockSize)
	requireOK(t, err)
	block, err := aes.NewCipher(key)
	requireOK(t, err)
	site := sha256.Sum256([]byte(host))
	data := append(site[:], value...)
	padding := aes.BlockSize - len(data)%aes.BlockSize
	data = append(data, bytes.Repeat([]byte{byte(padding)}, padding)...)
	cipher.NewCBCEncrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(data, data)
	return append([]byte("v10"), data...)
}

func TestStreamDuringProtectedFill(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	m, a, _ := chromiumService(t)
	release := make(chan struct{})
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		fmt.Fprint(w, `<!doctype html><style>body{background:white}</style><input id="target"><img src="/slow">`)
	}))
	defer site.Close()
	defer close(release)
	_, fixture, _, req, _ := vaultSetup()
	fixture.policy.ProfileID = a.ProfileID
	fixture.policy.WorkspaceID = a.WorkspaceID
	fixture.policy.AllowedOrigins = []string{site.URL}
	m.cfg.Login.Policy = VaultPolicy{Store: fixture}
	m.cfg.Login.Reader = fixture
	m.cfg.Login.RestoreValue = fixture.RestoreValue
	v, err := m.Open(ctx, a, OpenRequest{})
	requireOK(t, err)
	human := Actor{
		Kind:        ActorHuman,
		ID:          "operator",
		IsOperator:  true,
		ProfileID:   a.ProfileID,
		WorkspaceID: a.WorkspaceID,
	}
	ticket, err := m.MintAttachTicket(ctx, human, AttachBinding{a.ProfileID, a.WorkspaceID, v.TabID, AttachOperate})
	requireOK(t, err)
	s, err := m.Attach(ctx, human, v.TabID, ticket.Token, wire.NewFrameWindow(nil))
	requireOK(t, err)
	defer func() { requireOK(t, s.Close(ctx)) }()
	_, _, err = s.CaptureDelay(ctx)
	requireOK(t, err)
	_, err = m.Navigate(ctx, a, v.TabID, NavigateRequest{URL: site.URL, Readiness: "domcontentloaded"})
	requireOK(t, err)
	req.Selector = "#target"
	_, err = m.Act(ctx, a, v.TabID, req)
	requireOK(t, err)
	if !s.tab.snapshot().Loading || !s.tab.snapshot().VaultTainted {
		t.Fatal("missing taint during load")
	}
	requireOK(t, s.tab.until(ctx, func() (bool, error) {
		_, active, err := s.CaptureDelay(ctx)
		if err != nil || !active {
			return false, err
		}
		messages, err := s.Next(ctx, time.Now())
		for _, message := range messages {
			if !message.Binary || len(message.Data) == 0 {
				continue
			}
			img, err := jpeg.Decode(bytes.NewReader(message.Data))
			if err != nil {
				return false, err
			}
			for y := 0; y < img.Bounds().Dy(); y++ {
				for x := 0; x < img.Bounds().Dx(); x++ {
					r, g, b, _ := img.At(x, y).RGBA()
					if r|g|b != 0 {
						t.Fatalf("page pixel at %d,%d", x, y)
					}
				}
			}
			return true, nil
		}
		return false, err
	}))
}
