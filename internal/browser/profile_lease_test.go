package browser

import (
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/browser/driver"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/store/globaldb"
)

type testCipher struct{ cipher.AEAD }

func (c testCipher) Seal(plain, aad []byte) ([]byte, error) {
	return c.AEAD.Seal(nil, nil, plain, aad), nil
}
func (c testCipher) Open(sealed, aad []byte) ([]byte, error) {
	return c.AEAD.Open(nil, nil, sealed, aad)
}

type switchFixture struct {
	checkpoints         []CookieCheckpoint
	target              []Cookie
	failed              string
	committed, finished bool
}

func (f *switchFixture) SaveCheckpoint(_ context.Context, expected uint64, v CookieCheckpoint) error {
	if expected != 7 || v.Generation > expected && f.failed == "save" {
		return context.Canceled
	}
	f.checkpoints = append(f.checkpoints, v)
	return nil
}
func (f *switchFixture) Quiesce(context.Context, []string) error { return nil }
func (f *switchFixture) Source() CookieJar                       { return switchSource{} }
func (f *switchFixture) Target() CookieJar                       { return switchTarget{op: f} }
func (f *switchFixture) Navigate(context.Context) error          { return nil }
func (f *switchFixture) Launch(context.Context, RuntimeKind, []string) error {
	if f.failed == "launch" {
		return context.Canceled
	}
	f.target = []Cookie{{Name: "deleted"}}
	return nil
}
func (f *switchFixture) Finish(_ context.Context, commit bool) error {
	f.finished = true
	f.committed = commit
	return nil
}

type switchSource struct{ CookieJar }

func (switchSource) ExportCookies(context.Context) ([]Cookie, error) {
	return []Cookie{{Name: "session", Value: "x", Session: true}, {Name: "expired", Expires: 1}}, nil
}

type switchTarget struct {
	CookieJar
	op *switchFixture
}

func (j switchTarget) ReplaceCookies(_ context.Context, v []Cookie, _ []string) error {
	if j.op.failed == "import" {
		return context.Canceled
	}
	j.op.target = slices.Clone(v)
	return nil
}

func TestProfileLease(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the new page lease after a late release", func(t *testing.T) {
		t.Parallel()
		var registry ProfileLeases
		l, err := registry.For(ProcessKey{"p", "default"}, 1)
		requireOK(t, err)
		first, next := pageKey{"tab", 1}, pageKey{"tab", 2}
		_, err = l.Acquire(first, RuntimeHeadless, false)
		requireOK(t, err)
		_, err = l.Acquire(next, RuntimeHeadless, false)
		requireOK(t, err)
		l.Release(first)
		l.Release(first)
		_, err = l.Acquire(pageKey{"other", 3}, RuntimeDesktop, true)
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		l.Release(next)
		_, err = l.Acquire(pageKey{"other", 3}, RuntimeDesktop, true)
		requireOK(t, err)
	})
	t.Run("Should adopt a live sibling but wait for a closing desktop driver on restore", func(t *testing.T) {
		t.Parallel()
		var registry ProfileLeases
		lease, err := registry.For(ProcessKey{"p", profileDefault}, 1)
		requireOK(t, err)
		old, sibling, saved := pageKey{"old", 1}, pageKey{"sibling", 1}, pageKey{"saved", 1}
		_, err = lease.Acquire(old, RuntimeDesktop, true)
		requireOK(t, err)
		lease.markClosing(old, nil)
		_, _, wait, err := lease.tryAcquire(saved, RuntimeHeadless, true, true)
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		if wait == nil {
			t.Fatal("The restore did not wait for the last driver.")
		}
		current, err := lease.Acquire(sibling, RuntimeAuto, true)
		requireOK(t, err)
		select {
		case <-wait:
		default:
			t.Fatal("The new sibling did not wake the restore.")
		}
		kind, adopted, _, err := lease.tryAcquire(saved, RuntimeHeadless, true, true)
		requireOK(t, err)
		if current != RuntimeDesktop || !adopted || kind != RuntimeDesktop {
			t.Fatalf("Sibling %s and restore %s did not share the active desktop lease.", current, kind)
		}
		lease.Release(saved)
		lease.Release(sibling)
		exited := make(chan struct{})
		lease.markClosing(old, exited)
		_, _, wait, err = lease.tryAcquire(saved, RuntimeHeadless, true, true)
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		if wait != nil {
			t.Fatal("A failed close must report a conflict until process exit.")
		}
		close(exited)
		kind, adopted, _, err = lease.tryAcquire(saved, RuntimeHeadless, true, true)
		requireOK(t, err)
		if adopted || kind != RuntimeHeadless {
			t.Fatalf("The restore inherited %s after process exit.", kind)
		}
	})
	t.Run("Should join the active lease and isolate CompozyOS profiles", func(t *testing.T) {
		t.Parallel()
		var registry ProfileLeases
		key := ProcessKey{"p", "default"}
		l, err := registry.For(key, 7)
		requireOK(t, err)
		_, err = l.Acquire(pageKey{"a", 1}, RuntimeDesktop, true)
		requireOK(t, err)
		same, err := registry.For(key, 7)
		requireOK(t, err)
		rt, err := same.Acquire(pageKey{"b", 1}, RuntimeAuto, false)
		requireOK(t, err)
		if rt != RuntimeDesktop {
			t.Fatal(rt)
		}
		_, err = l.Acquire(pageKey{"c", 1}, RuntimeHeadless, false)
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		key.ProfileID = "other"
		other, err := registry.For(key, 1)
		requireOK(t, err)
		_, err = other.Acquire(pageKey{"c", 1}, RuntimeHeadless, false)
		requireOK(t, err)
	})
	t.Run("Should replace cookies and advance the generation only after durable success", func(t *testing.T) {
		t.Parallel()
		block, err := aes.NewCipher(make([]byte, 32))
		requireOK(t, err)
		aead, err := cipher.NewGCMWithRandomNonce(block)
		requireOK(t, err)
		for _, fail := range []string{"launch", "import", "save", ""} {
			var registry ProfileLeases
			key := ProcessKey{"p", "default"}
			l, err := registry.For(key, 7)
			requireOK(t, err)
			for _, tab := range []string{"a", "b"} {
				_, err = l.Acquire(pageKey{tab, 1}, RuntimeHeadless, false)
				requireOK(t, err)
			}
			op := &switchFixture{failed: fail}
			state := &runtimeState{cookies: CookieSync{testCipher{aead}, op}}
			req := SwitchRuntimeRequest{Runtime: RuntimeDesktop}
			_, err = l.SwitchRuntime(t.Context(), pageKey{"a", 1}, req, state, op)
			requireCode(t, err, ErrorCodeProfileRuntimeConflict)
			req.Scope = "profile"
			l.savedGeneration = 7
			result, err := l.SwitchRuntime(t.Context(), pageKey{"a", 1}, req, state, op)
			if l.savedGeneration != 0 {
				t.Fatal("switch retained a stale checkpoint digest")
			}
			runtime, gen, tabs := l.State()
			if !op.finished || !slices.Equal(tabs, []string{"a", "b"}) || len(op.checkpoints) == 0 {
				t.Fatal("missing cleanup or backup")
			}
			if fail != "" {
				if !errors.Is(err, context.Canceled) || gen != 7 || runtime != RuntimeHeadless || op.committed ||
					len(op.checkpoints) != 1 {
					t.Fatal(fail, gen, err)
				}
				continue
			}
			requireOK(t, err)
			if gen != 8 || !op.committed || runtime != RuntimeDesktop || len(result.Warnings) == 0 ||
				len(op.target) != 1 ||
				op.target[0].Name != "session" {
				t.Fatal(gen, result)
			}
			for i, cp := range op.checkpoints {
				saved, err := state.cookies.Open(key, 7+uint64(i), cp.Ciphertext)
				requireOK(t, err)
				if !slices.Equal(saved, op.target) {
					t.Fatal("cookie drift")
				}
				other := ProcessKey{ProfileID: "other", BrowserProfile: key.BrowserProfile}
				if _, err = state.cookies.Open(other, cp.Generation, cp.Ciphertext); err == nil {
					t.Fatal("accepted cookies from another CompozyOS profile")
				}
				if _, err = state.cookies.Open(key, 9, cp.Ciphertext); err == nil {
					t.Fatal("accepted stale generation")
				}
			}
		}
	})
}

const (
	alphaSite = "alpha.example"
	betaSite  = "beta.example"
	gammaSite = "gamma.example"

	ownOne     = "own-1"
	ownTwo     = "own-2"
	visitorOne = "visitor-1"
	chromeOne  = "chrome-1"
	chromeTwo  = "chrome-2"

	jarDesktop  = browserdata.LoginRuntimeDesktop
	jarHeadless = browserdata.LoginRuntimeHeadless

	siteWaiting  = browserdata.LoginSiteWaiting
	siteApplying = browserdata.LoginSiteApplying
	siteImported = browserdata.LoginSiteImported
	siteKept     = browserdata.LoginSiteKept
	siteExcluded = browserdata.LoginSiteExcluded
	siteRemoving = browserdata.LoginSiteRemoving

	loginExpiry   float64 = 4102444800
	renewedExpiry float64 = 4102531200
	inMemory      float64 = -1
)

// testLogin is the session cookie of an account. The cookie of a visitor is not HttpOnly, so it is no account.
func testLogin(site, value string) Cookie {
	return Cookie{
		Name: "sid", Value: value, Domain: "." + site, Path: "/", SameSite: "Lax", Expires: loginExpiry,
		HTTPOnly: value != visitorOne, Secure: true,
	}
}

func chromeLogin(site, value string, more ...Cookie) LoginSiteCookies {
	return LoginSiteCookies{
		Site: site, Cookies: append([]Cookie{testLogin(site, value)}, more...), Fingerprint: []byte(value),
	}
}

// testJar is the cookie store of one browser profile in one runtime. Its file outlives the browser process.
type testJar struct {
	runtime LoginRuntime
	mu      sync.Mutex
	cookies []Cookie
	process chan struct{}
	// accept is the count of cookies that each write sets before it fails. A negative count never fails.
	accept int
	// onWrite runs one time, before the next write of the browser.
	onWrite func()
	// deaf pages do not see the end of their browser process.
	deaf bool
	// hold keeps the driver of each new page in its close until the test closes the channel.
	hold chan struct{}
}

func (j *testJar) connect() testJarClient {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.process == nil {
		j.process = make(chan struct{})
	}
	return testJarClient{jar: j, process: j.process}
}

// end stops the browser process. A browser keeps a session cookie in memory only.
func (j *testJar) end() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.process != nil {
		close(j.process)
		j.process = nil
	}
	j.cookies = slices.DeleteFunc(j.cookies, sessionCookie)
}

func (j *testJar) refuse(accept int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.accept = accept
}

func (j *testJar) duringWrite(run func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.onWrite = run
}

func (j *testJar) put(cookies ...Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, c := range cookies {
		j.putLocked(c)
	}
}

func (j *testJar) putLocked(c Cookie) {
	j.cookies = slices.DeleteFunc(j.cookies, func(old Cookie) bool { return old.ID() == c.ID() })
	if sessionCookie(c) {
		c.Session, c.Expires = true, inMemory
	}
	if c.Session || c.Expires > float64(time.Now().Unix()) {
		j.cookies = append(j.cookies, c)
	}
}

// drop is a sign-out: the site deletes its login.
func (j *testJar) drop(site string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cookies = slices.DeleteFunc(j.cookies, func(c Cookie) bool { return c.Site() == site })
}

func (j *testJar) cookie(site, name string) Cookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, c := range j.cookies {
		if c.Site() == site && c.Name == name {
			return c
		}
	}
	return Cookie{}
}

func (j *testJar) logins() map[string]string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return loginValues(j.cookies)
}

func loginValues(cookies []Cookie) map[string]string {
	logins := make(map[string]string)
	for _, c := range cookies {
		if c.Name == "sid" {
			logins[c.Site()] = c.Value
		}
	}
	return logins
}

// testJarClient reaches a jar through one browser process. The cookie rules are the rules of the real drivers.
type testJarClient struct {
	jar     *testJar
	process chan struct{}
}

func (c testJarClient) store() driver.CookieStore {
	return driver.CookieStore{
		Read: c.read, Set: c.set, Clear: c.clear, SessionOnly: c.jar.runtime == jarHeadless,
	}
}

func (c testJarClient) alive() error {
	select {
	case <-c.process:
		return os.ErrClosed
	default:
		return nil
	}
}

func (c testJarClient) read(_ context.Context, list *driver.CookieList) error {
	if err := c.alive(); err != nil {
		return err
	}
	c.jar.mu.Lock()
	defer c.jar.mu.Unlock()
	list.Cookies = slices.Grow(list.Cookies, len(c.jar.cookies))[:len(c.jar.cookies)]
	for i, cookie := range c.jar.cookies {
		w := &list.Cookies[i]
		w.Name, w.Value, w.Domain, w.Path = cookie.Name, cookie.Value, cookie.Domain, cookie.Path
		w.SameSite, w.Expires, w.Session = cookie.SameSite, cookie.Expires, cookie.Session
		w.HTTPOnly, w.Secure = cookie.HTTPOnly, cookie.Secure
	}
	return nil
}

func (c testJarClient) set(_ context.Context, params []driver.CookieParam) error {
	if err := c.alive(); err != nil {
		return err
	}
	c.jar.mu.Lock()
	onWrite := c.jar.onWrite
	c.jar.onWrite = nil
	c.jar.mu.Unlock()
	if onWrite != nil {
		onWrite()
	}
	c.jar.mu.Lock()
	defer c.jar.mu.Unlock()
	for i, p := range params {
		if i == c.jar.accept {
			return errors.New("the browser refused a cookie")
		}
		c.jar.putLocked(Cookie{
			Name: p.Name, Value: p.Value, Domain: p.Domain, Path: p.Path, SameSite: p.SameSite,
			Expires: p.Expires, HTTPOnly: p.HTTPOnly, Secure: p.Secure,
		})
	}
	return nil
}

func (c testJarClient) clear(context.Context) error {
	if err := c.alive(); err != nil {
		return err
	}
	c.jar.mu.Lock()
	defer c.jar.mu.Unlock()
	c.jar.cookies = nil
	return nil
}

func (c testJarClient) ExportCookies(ctx context.Context) ([]Cookie, error) {
	return c.store().Export(ctx)
}

func (c testJarClient) ImportCookies(ctx context.Context, cookies []Cookie) (CookieImportReport, error) {
	return CookieImportReport{ImportedCount: len(cookies)}, c.store().Import(ctx, cookies)
}

func (c testJarClient) MergeCookies(ctx context.Context, set []Cookie, removeSites []string) error {
	return c.store().Merge(ctx, set, removeSites)
}

func (c testJarClient) ReplaceCookies(ctx context.Context, cookies []Cookie, keepSites []string) error {
	return c.store().Replace(ctx, cookies, keepSites)
}

func (c testJarClient) RemoveCookies(ctx context.Context, cookies []Cookie) error {
	return c.store().Remove(ctx, cookies)
}

func (c testJarClient) ProcessDone() <-chan struct{} { return c.process }

func (c testJarClient) Release() {}

// loginTestPage is a page on a jar of the lab.
type loginTestPage struct {
	servicePage
	testJarClient
	deaf    bool
	hold    chan struct{}
	address string
	// loaded has the logins of the jar at the first request of the page, and at each new address.
	loaded map[string]string
	ended  <-chan struct{}
}

func (p *loginTestPage) Runtime() RuntimeKind { return RuntimeKind(p.jar.runtime) }

func (p *loginTestPage) Close(ctx context.Context) error {
	if p.hold != nil {
		select {
		case <-p.hold:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return p.servicePage.Close(ctx)
}

func (p *loginTestPage) Call(
	ctx context.Context, sid string, epoch uint64, method string, params, out any,
) error {
	p.mu.Lock()
	if target, ok := params.(map[string]string); ok && method == "Page.navigate" {
		p.address, p.loaded = target[fieldURL], nil
	}
	if p.loaded == nil {
		p.loaded = p.jar.logins()
	}
	address := p.address
	p.mu.Unlock()
	reply, ok := out.(*evaluateReply)
	if !ok || method != cdpEvaluate {
		return p.servicePage.Call(ctx, sid, epoch, method, params, out)
	}
	var err error
	reply.Result.Value, err = json.Marshal(map[string]string{"url": address})
	return err
}

func (p *loginTestPage) SubscribeEvents(ctx context.Context) (<-chan CDPEvent, error) {
	p.mu.Lock()
	p.ended = ctx.Done()
	p.mu.Unlock()
	crash := p.process
	if p.deaf {
		crash = nil
	}
	events := make(chan CDPEvent)
	go func() {
		defer close(events)
		select {
		case <-crash:
		case <-ctx.Done():
		}
	}()
	return events, nil
}

func (p *loginTestPage) loadedLogins() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return maps.Clone(p.loaded)
}

// testLoginKey is the record key. A second value of it reads the records while this one is locked or lost.
type testLoginKey struct {
	testCipher
	lose  func(context.Context) ([]string, error)
	mu    sync.Mutex
	state LoginKeyState
}

func (k *testLoginKey) set(state LoginKeyState) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.state = state
}

func (k *testLoginKey) current() LoginKeyState {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.state
}

func (k *testLoginKey) State(ctx context.Context) LoginKeyState {
	state := k.current()
	if state == LoginKeyLost {
		if _, err := k.lose(ctx); err != nil {
			return LoginKeyLocked
		}
	}
	return state
}

func (k *testLoginKey) missing() error {
	switch k.current() {
	case LoginKeyLocked:
		return ErrLoginKeyLocked
	case LoginKeyLost:
		return ErrLoginKeyLost
	}
	return nil
}

func (k *testLoginKey) Seal(plain, aad []byte) ([]byte, error) {
	if err := k.missing(); err != nil {
		return nil, err
	}
	return k.testCipher.Seal(plain, aad)
}

func (k *testLoginKey) Open(sealed, aad []byte) ([]byte, error) {
	if err := k.missing(); err != nil {
		return nil, err
	}
	return k.testCipher.Open(sealed, aad)
}

// testLoginStore is the real store. It fails after a count of transactions. A negative count never fails.
type testLoginStore struct {
	*globaldb.BrowserLogins
	left atomic.Int64
}

func (s *testLoginStore) UpdateLogins(
	ctx context.Context, profile string, browserProfiles []string,
	change func(browserdata.LoginState) (browserdata.LoginUpdate, error),
) error {
	switch left := s.left.Load(); {
	case left == 0:
		return errors.New("the database is not available")
	case left > 0:
		s.left.Add(-1)
	}
	return s.BrowserLogins.UpdateLogins(ctx, profile, browserProfiles, change)
}

// checkpointCipher finds an imported login in a checkpoint. No step can put one there.
type checkpointCipher struct {
	CookieCipher
	leaked *atomic.Bool
}

func (c checkpointCipher) Seal(plain, aad []byte) ([]byte, error) {
	if bytes.Contains(plain, []byte("chrome-")) {
		c.leaked.Store(true)
	}
	return c.CookieCipher.Seal(plain, aad)
}

type labDesktop struct {
	*runtimeTestDesktop
	open func(partition string) (PageDriver, error)
}

func (d labDesktop) Open(_ context.Context, tab DesktopTab) (PageDriver, error) {
	return d.open(tab.Partition)
}

// jarState is what one jar has for one site.
type jarState struct {
	status LoginSiteStatus
	login  string
}

// loginLab runs the real Manager on real stores. Only the browsers and the record key are fakes. A test with a
// real headless browser sets the pool.
type loginLab struct {
	t       *testing.T
	ctx     context.Context
	actor   Actor
	base, m *Manager
	desktop *runtimeTestDesktop
	store   *testLoginStore
	key     *testLoginKey
	reader  *testLoginKey
	leaked  atomic.Bool
	mu      sync.Mutex
	exposed map[LoginRuntime]bool
	jars    map[LoginJar]*testJar
	pages   []*loginTestPage
	// pool replaces the fake headless browsers with real ones.
	pool func() *headless.Pool
}

func newLoginLab(t *testing.T) *loginLab {
	t.Helper()
	base, actor, desktop, _ := runtimeService(t)
	catalog, ok := base.cfg.Runtime.Catalog.(*globaldb.BrowserCatalog)
	if !ok {
		t.Fatal("The runtime fixture has no browser catalog.")
	}
	seal, ok := base.cfg.Runtime.Cipher.(testCipher)
	if !ok {
		t.Fatal("The runtime fixture has no cipher.")
	}
	logins := &globaldb.BrowserLogins{DB: catalog.DB, ReadDB: catalog.DB}
	l := &loginLab{
		t: t, ctx: context.WithoutCancel(t.Context()), actor: actor, base: base, desktop: desktop,
		store:   &testLoginStore{BrowserLogins: logins},
		key:     &testLoginKey{testCipher: seal, lose: logins.LoseLoginRecords, state: LoginKeyReady},
		reader:  &testLoginKey{testCipher: seal, state: LoginKeyReady},
		exposed: make(map[LoginRuntime]bool),
		jars:    make(map[LoginJar]*testJar),
	}
	l.store.left.Store(-1)
	l.start()
	t.Cleanup(func() {
		l.stop()
		if l.leaked.Load() {
			t.Error("A checkpoint has an imported login.")
		}
	})
	// Default and Agents exist before the first import.
	_, err := l.m.cfg.Runtime.state.profiles.loginTargets(l.ctx, actor.ProfileID, []string{profileAgents})
	requireOK(t, err)
	return l
}

func (l *loginLab) start() {
	r := l.base.cfg.Runtime
	cfg := ServiceConfig{
		Runtime: RuntimeConfig{
			Catalog: r.Catalog, Purges: r.Purges, ProfileIDs: r.ProfileIDs,
			Cipher:  checkpointCipher{r.Cipher, &l.leaked},
			Desktop: labDesktop{l.desktop, l.openDesktop},
			Logins: LoginImportConfig{
				Store: l.store, Cipher: l.key,
				Protected: func(_ context.Context, runtime LoginRuntime) bool {
					l.mu.Lock()
					defer l.mu.Unlock()
					return !l.exposed[runtime]
				},
			},
		},
		Database: l.base.cfg.Database,
		OpenPage: func(_ context.Context, p headless.Profile) (PageDriver, error) {
			return l.newPage(l.jar(p.BrowserProfile, jarHeadless)), nil
		},
		OpenIdleJar: func(p headless.Profile) (IdleJar, bool) {
			jar := l.jar(p.BrowserProfile, jarHeadless)
			jar.mu.Lock()
			defer jar.mu.Unlock()
			return testJarClient{jar: jar, process: jar.process}, jar.process != nil
		},
	}
	if l.pool != nil {
		cfg.Pool, cfg.OpenPage, cfg.OpenIdleJar = l.pool(), nil, nil
	}
	l.m = NewService(&cfg)
}

func (l *loginLab) stop() {
	l.t.Helper()
	if err := l.m.Shutdown(l.ctx); err != nil {
		l.t.Error("The daemon did not stop:", err)
	}
}

// restart stops the daemon in the correct order, and then each browser.
func (l *loginLab) restart() {
	l.t.Helper()
	l.stop()
	l.endAll()
	l.start()
}

// kill stops each browser first, so no step after that can reach a jar.
func (l *loginLab) kill() {
	l.t.Helper()
	l.endAll()
	l.mu.Lock()
	pages := slices.Clone(l.pages)
	l.mu.Unlock()
	for _, page := range pages {
		page.mu.Lock()
		ended := page.ended
		page.mu.Unlock()
		if ended == nil {
			continue
		}
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			l.t.Fatal("A page did not see the end of its browser.")
		}
	}
	l.m.cleanup.Wait()
	l.stop()
	l.start()
}

func (l *loginLab) endAll() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, jar := range l.jars {
		jar.end()
	}
}

func (l *loginLab) expose(runtime LoginRuntime, exposed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.exposed[runtime] = exposed
}

func (l *loginLab) jar(profile string, runtime LoginRuntime) *testJar {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := LoginJar{BrowserProfile: profile, Runtime: runtime}
	if l.jars[key] == nil {
		l.jars[key] = &testJar{runtime: runtime, accept: -1}
	}
	return l.jars[key]
}

func (l *loginLab) newPage(jar *testJar) *loginTestPage {
	page := &loginTestPage{testJarClient: jar.connect(), deaf: jar.deaf, hold: jar.hold}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pages = append(l.pages, page)
	return page
}

func (l *loginLab) openDesktop(partition string) (PageDriver, error) {
	rows, err := l.m.cfg.Runtime.state.store.Profiles(l.ctx, l.actor.ProfileID)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.Partition() == partition {
			return l.newPage(l.jar(row.BrowserProfile, jarDesktop)), nil
		}
	}
	return nil, errors.New("the partition has no browser profile")
}

// run is one case on a shared lab. The cases run one after the other.
func (l *loginLab) run(name string, test func()) {
	parent := l.t
	parent.Run(name, func(t *testing.T) {
		l.t = t
		defer func() { l.t = parent }()
		test()
	})
}

func (l *loginLab) createProfile(id string) {
	l.t.Helper()
	_, err := l.m.CreateProfile(l.ctx, l.actor, CreateProfileRequest{ID: id, Name: id})
	requireOK(l.t, err)
}

func (l *loginLab) open(profile string, runtime LoginRuntime) string {
	l.t.Helper()
	tab, err := l.m.Open(l.ctx, l.actor, OpenRequest{BrowserProfile: profile, Runtime: RuntimeKind(runtime)})
	requireOK(l.t, err)
	return tab.TabID
}

// close waits for the end of the driver and its lease.
func (l *loginLab) close(tab string) {
	l.t.Helper()
	requireOK(l.t, l.m.Close(l.ctx, l.actor, tab))
	l.m.cleanup.Wait()
}

func (l *loginLab) page(tab string) *loginTestPage {
	l.t.Helper()
	live, err := l.m.lookup(l.ctx, l.actor, tab)
	requireOK(l.t, err)
	page, ok := live.driver.(*loginTestPage)
	if !ok {
		l.t.Fatal("The tab has no page of the lab.")
	}
	return page
}

// show puts the page on a site. A runtime switch loads the same address again.
func (l *loginLab) show(tab, site string) {
	l.t.Helper()
	address := "https://" + site + "/"
	page := l.page(tab)
	page.mu.Lock()
	page.address = address
	page.mu.Unlock()
	live, err := l.m.lookup(l.ctx, l.actor, tab)
	requireOK(l.t, err)
	live.mu.Lock()
	live.info.URL = address
	live.mu.Unlock()
}

func (l *loginLab) switchTo(tab string, runtime LoginRuntime) error {
	_, err := l.m.SwitchRuntime(l.ctx, l.actor, tab, SwitchRuntimeRequest{
		Runtime: RuntimeKind(runtime), Scope: switchProfileScope,
	})
	return err
}

func (l *loginLab) checkpointTab(tab string) {
	l.t.Helper()
	requireOK(l.t, l.m.CheckpointTab(l.ctx, l.actor, tab))
}

// requestSignIn opens a sign-in request on a site.
func (l *loginLab) requestSignIn(tab, site string) string {
	l.t.Helper()
	l.show(tab, site)
	request, err := l.m.RequestLogin(l.ctx, l.actor, tab, LoginRequest{Reason: "Sign in"})
	requireOK(l.t, err)
	return request.ID
}

// finishSignIn is Done signing in on the page of the tab.
func (l *loginLab) finishSignIn(tab, request string) error {
	_, err := l.m.ResolveLogin(l.ctx, l.actor, tab, request, LoginResolution{Outcome: loginCompleted})
	return err
}

// signIn answers a sign-in request on a site by hand or with an import.
func (l *loginLab) signIn(tab, site string, by LoginCompletedBy) {
	l.t.Helper()
	request := l.requestSignIn(tab, site)
	if by == LoginCompletedByOperator {
		requireOK(l.t, l.finishSignIn(tab, request))
		return
	}
	_, err := l.m.cfg.Login.state.handoff.CompleteImport(l.ctx, l.actor, tab, request)
	requireOK(l.t, err)
}

func (l *loginLab) apply(change LoginChange) LoginApplyResult {
	l.t.Helper()
	result, err := l.m.ApplyLogins(l.ctx, l.actor.ProfileID, change)
	requireOK(l.t, err)
	return result
}

func (l *loginLab) importAll(profile string, set ...LoginSiteCookies) LoginApplyResult {
	l.t.Helper()
	return l.apply(LoginChange{Targets: []string{profile}, Kind: LoginChangeImportAll, Set: set})
}

func (l *loginLab) sync(profile string, set ...LoginSiteCookies) LoginApplyResult {
	l.t.Helper()
	return l.apply(LoginChange{Targets: []string{profile}, Kind: LoginChangeSync, Set: set})
}

// seed stores what the jars of a browser profile have for one site, and the login of its record.
func (l *loginLab) seed(profile, site string, jars map[LoginRuntime]jarState, record string) {
	l.t.Helper()
	var writes browserdata.LoginWrites
	for runtime, have := range jars {
		if have.login != "" {
			l.jar(profile, runtime).put(testLogin(site, have.login))
		}
		if have.status != "" {
			writes.PutSites = append(writes.PutSites, browserdata.LoginSite{
				BrowserProfile: profile, Runtime: runtime, Site: site, Status: have.status,
			})
		}
	}
	if record != "" {
		revision := newLoginRevision()
		cookies := recordCookies([]Cookie{testLogin(site, record)}, time.Now())
		sealed, err := sealLogin(l.reader, ProcessKey{l.actor.ProfileID, profile}, site, revision, cookies)
		requireOK(l.t, err)
		writes.PutRecords = []browserdata.LoginRecordWrite{{
			Site: site, Revision: revision, Sealed: sealed, Fingerprint: []byte(record),
		}}
	}
	requireOK(l.t, l.store.BrowserLogins.UpdateLogins(l.ctx, l.actor.ProfileID, []string{profile},
		func(state browserdata.LoginState) (browserdata.LoginUpdate, error) {
			writes.Generation = state.Profiles[profile].Generation
			return browserdata.LoginUpdate{Profiles: map[string]browserdata.LoginWrites{profile: writes}}, nil
		}))
}

func (l *loginLab) status(profile string, runtime LoginRuntime, site string) LoginSiteStatus {
	l.t.Helper()
	rows, err := l.store.LoginSites(l.ctx, l.actor.ProfileID, profile)
	requireOK(l.t, err)
	for _, row := range rows {
		if row.Runtime == runtime && row.Site == site {
			return row.Status
		}
	}
	return ""
}

func (l *loginLab) require(step, profile string, runtime LoginRuntime, site string, want jarState) {
	l.t.Helper()
	got := jarState{l.status(profile, runtime, site), l.jar(profile, runtime).logins()[site]}
	if got != want {
		l.t.Errorf("%s: the %s jar has the status %q, want %q. Its login is correct: %t.",
			step, runtime, got.status, want.status, got.login == want.login)
	}
}

func (l *loginLab) requireLoaded(step, tab string, want map[string]string) {
	l.t.Helper()
	if got := l.page(tab).loadedLogins(); !maps.Equal(got, want) {
		l.t.Errorf("%s: the page had %d logins at its first request, want the given %d.", step, len(got), len(want))
	}
}

// record returns the stored login of a site and its revision.
func (l *loginLab) record(profile, site string) (cookies []Cookie, revision string) {
	l.t.Helper()
	rows, err := l.store.Logins(l.ctx, l.actor.ProfileID, profile)
	requireOK(l.t, err)
	for i := range rows.Records {
		if rows.Records[i].Site == site {
			cookies, err = openLogin(l.reader, ProcessKey{l.actor.ProfileID, profile}, &rows.Records[i])
			requireOK(l.t, err)
			return cookies, rows.Records[i].Revision
		}
	}
	return nil, ""
}

func (l *loginLab) requireRecord(step, profile, site, want string) {
	l.t.Helper()
	cookies, _ := l.record(profile, site)
	if got := loginValues(cookies)[site]; got != want {
		l.t.Errorf("%s: the record has a login: %t, want one: %t.", step, got != "", want != "")
	}
}

func (l *loginLab) checkpoint(profile string) map[string]string {
	l.t.Helper()
	s, key := l.m.cfg.Runtime.state, ProcessKey{l.actor.ProfileID, profile}
	row, err := s.store.checkpoint(l.ctx, key)
	requireOK(l.t, err)
	if len(row.CookieSyncBlob) == 0 {
		return nil
	}
	cookies, err := s.cookies.Open(key, uint64(row.ProfileGen), row.CookieSyncBlob)
	requireOK(l.t, err)
	return loginValues(cookies)
}

func TestLoginRules(t *testing.T) {
	t.Parallel()
	from := []LoginSiteStatus{
		loginNoRow, siteWaiting, siteApplying, siteImported, siteKept, siteExcluded, siteRemoving,
	}
	for _, tc := range []struct {
		name     string
		event    loginEvent
		runtime  LoginRuntime
		recorded bool
		want     []LoginSiteStatus
	}{
		{
			name: "Should ignore a sync of a site of the operator", event: loginSynced, recorded: true,
			want: []LoginSiteStatus{
				siteWaiting, siteWaiting, siteApplying, siteImported, siteKept, siteExcluded, siteRemoving,
			},
		},
		{
			name: "Should decide again after an import of all sites", event: loginImportedAll, recorded: true,
			want: []LoginSiteStatus{
				siteWaiting, siteWaiting, siteApplying, siteImported, siteWaiting, siteWaiting, siteRemoving,
			},
		},
		{
			name: "Should decide again after an import of named sites", event: loginImportedNamed, recorded: true,
			want: []LoginSiteStatus{
				siteWaiting, siteWaiting, siteApplying, siteImported, siteWaiting, siteWaiting, siteRemoving,
			},
		},
		{
			name: "Should remove only the logins that CompozyOS wrote", event: loginRemoved,
			want: []LoginSiteStatus{
				loginNoRow, loginNoRow, siteRemoving, siteRemoving, siteKept, siteExcluded, siteRemoving,
			},
		},
		{
			name: "Should exclude each site after a sign-in in its jar", event: loginSignedIn,
			want: []LoginSiteStatus{
				siteExcluded, siteExcluded, siteExcluded, siteExcluded, siteExcluded, siteExcluded, siteExcluded,
			},
		},
		{
			name:  "Should keep an imported login of the desktop app after a sign-in in the other jar",
			event: loginSignedInElsewhere, runtime: jarDesktop,
			want: []LoginSiteStatus{
				loginNoRow, siteExcluded, siteImported, siteImported, siteKept, siteExcluded, siteRemoving,
			},
		},
		{
			name:  "Should remove an imported headless login after a sign-in in the other jar",
			event: loginSignedInElsewhere, runtime: jarHeadless,
			want: []LoginSiteStatus{
				loginNoRow, siteExcluded, siteRemoving, siteRemoving, siteKept, siteExcluded, siteRemoving,
			},
		},
		{
			name: "Should wait for a new record after a deletion", event: loginDeleted, recorded: true,
			want: []LoginSiteStatus{
				loginNoRow, siteWaiting, siteApplying, siteImported, siteKept, siteExcluded, siteWaiting,
			},
		},
		{
			name: "Should end the row after a deletion with no record", event: loginDeleted,
			want: []LoginSiteStatus{
				loginNoRow, siteWaiting, siteApplying, siteImported, siteKept, siteExcluded, loginNoRow,
			},
		},
		{
			name:  "Should keep an imported login of the desktop app with no record",
			event: loginUnsupported, runtime: jarDesktop,
			want: []LoginSiteStatus{
				loginNoRow, loginNoRow, siteImported, siteImported, siteKept, siteExcluded, siteRemoving,
			},
		},
		{
			name:  "Should remove an imported headless login with no record",
			event: loginUnsupported, runtime: jarHeadless,
			want: []LoginSiteStatus{
				loginNoRow, loginNoRow, siteRemoving, siteRemoving, siteKept, siteExcluded, siteRemoving,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for i, status := range from {
				site := browserdata.LoginSite{Runtime: tc.runtime, Site: alphaSite, Status: status}
				if got := nextLoginSite(site, tc.event, tc.recorded).Status; got != tc.want[i] {
					t.Errorf("status %q became %q, want %q", status, got, tc.want[i])
				}
			}
		})
	}
	t.Run("Should keep the choice of the operator until the import writes the login", func(t *testing.T) {
		t.Parallel()
		for _, status := range []LoginSiteStatus{loginNoRow, siteWaiting, siteKept, siteExcluded, siteRemoving} {
			site := nextLoginSite(browserdata.LoginSite{Status: status}, loginImportedNamed, true)
			for _, event := range []loginEvent{loginSynced, loginImportedAll, loginDeleted, loginAccepted} {
				if site = nextLoginSite(site, event, true); !site.Replace {
					t.Fatalf("status %q lost the choice at the event %d", status, event)
				}
			}
			if site = nextLoginSite(site, loginWritten, true); site.Replace || site.Status != siteImported {
				t.Fatalf("status %q ended as %q with the choice: %t", status, site.Status, site.Replace)
			}
		}
	})
	t.Run("Should give a checkpoint only the cookies of sites that CompozyOS did not write", func(t *testing.T) {
		t.Parallel()
		hidden := testLogin(alphaSite, visitorOne)
		hidden.Name, hidden.Opaque = "hidden", true
		cookies := []Cookie{testLogin(alphaSite, ownOne), hidden, testLogin(betaSite, ownOne)}
		for _, status := range from {
			j := &loginJar{sites: map[string]browserdata.LoginSite{alphaSite: {Site: alphaSite, Status: status}}}
			own, imported := j.divide(cookies)
			wantOwn, wantImported := []Cookie{cookies[0], cookies[2]}, []Cookie(nil)
			if status == siteApplying || status == siteImported || status == siteRemoving {
				wantOwn, wantImported = cookies[2:], cookies[:2]
			}
			if !slices.Equal(own, wantOwn) || !slices.Equal(imported, wantImported) {
				t.Errorf("status %q gave %d cookies to the checkpoint and %d to the record",
					status, len(own), len(imported))
			}
		}
	})
	t.Run("Should copy the state of a site to its record", func(t *testing.T) {
		t.Parallel()
		now := time.Now()
		change := func(value string, expires float64) Cookie {
			c := testLogin(alphaSite, value)
			c.Expires, c.Session = expires, expires <= 0
			return c
		}
		partitioned := testLogin(alphaSite, chromeOne)
		partitioned.PartitionKey = `{"topLevelSite":"https://beta.example","hasCrossSiteAncestor":true}`
		opaque := testLogin(alphaSite, chromeOne)
		opaque.Opaque = true
		for _, tc := range []struct {
			name         string
			record, jar  Cookie
			runtime      LoginRuntime
			next, expire []Cookie
		}{
			{
				name:   "a new expiry",
				record: change(chromeOne, loginExpiry), jar: change(chromeTwo, renewedExpiry),
				next: []Cookie{change(chromeTwo, renewedExpiry)},
			},
			{
				name:   "a session cookie",
				record: change(chromeOne, loginExpiry), jar: change(chromeTwo, inMemory),
				next: []Cookie{change(chromeTwo, loginExpiry)},
			},
			{
				name: "a headless cookie after its real expiry", runtime: jarHeadless,
				record: change(chromeOne, 1), jar: change(chromeOne, inMemory),
				expire: []Cookie{change(chromeOne, inMemory)},
			},
			{name: "a cookie that no client can export", record: partitioned, jar: opaque, next: []Cookie{partitioned}},
		} {
			runtime := cmp.Or(tc.runtime, jarDesktop)
			next, expired := updateLogin([]Cookie{tc.record}, []Cookie{tc.jar}, runtime, now)
			if !slices.Equal(next, tc.next) || !slices.Equal(expired, tc.expire) {
				t.Errorf("%s gave %d cookies to the record and %d to delete", tc.name, len(next), len(expired))
			}
		}
		if next, expired := updateLogin([]Cookie{partitioned}, nil, jarDesktop, now); len(next)+len(expired) != 0 {
			t.Error("A cookie that the site deleted stayed in the record.")
		}
	})
}

type switchRow struct {
	name                string
	source, target      jarState
	record              string
	ready, locked, lost jarState
}

func TestImportedLoginSwitch(t *testing.T) {
	t.Parallel()
	toDesktop := []switchRow{
		{
			name:   "Should delete a removed login",
			target: jarState{siteRemoving, chromeOne},
		},
		{
			name:   "Should move the login of the operator over a removed one",
			source: jarState{login: ownOne}, target: jarState{siteRemoving, chromeOne},
			ready: jarState{login: ownOne}, locked: jarState{login: ownOne}, lost: jarState{login: ownOne},
		},
		{
			name:   "Should set a removed site that was imported again",
			source: jarState{siteImported, chromeOne}, target: jarState{siteRemoving, chromeOne}, record: chromeTwo,
			ready: jarState{siteImported, chromeTwo}, locked: jarState{status: siteWaiting},
		},
		{
			name:   "Should set an imported site from its record",
			source: jarState{siteImported, chromeOne}, target: jarState{siteImported, chromeOne}, record: chromeTwo,
			ready: jarState{siteImported, chromeTwo}, locked: jarState{siteImported, chromeOne},
			lost: jarState{siteImported, chromeOne},
		},
		{
			name:   "Should move a new login of the operator over an import with no record",
			source: jarState{siteExcluded, ownOne}, target: jarState{siteImported, chromeOne},
			ready: jarState{siteExcluded, ownOne}, locked: jarState{siteExcluded, ownOne},
			lost: jarState{siteExcluded, ownOne},
		},
		{
			name:   "Should keep an import that has its record",
			source: jarState{siteKept, ownOne}, target: jarState{siteImported, chromeOne}, record: chromeTwo,
			ready: jarState{siteImported, chromeTwo}, locked: jarState{siteImported, chromeOne},
			lost: jarState{siteExcluded, ownOne},
		},
		{
			name:   "Should not move a cookie that is no account",
			source: jarState{login: visitorOne}, target: jarState{siteImported, chromeOne},
			ready: jarState{siteImported, chromeOne}, locked: jarState{siteImported, chromeOne},
			lost: jarState{siteImported, chromeOne},
		},
		{
			name:   "Should keep a login of the operator that only the new jar kept",
			source: jarState{siteImported, chromeOne}, target: jarState{siteKept, ownOne}, record: chromeOne,
			ready: jarState{siteKept, ownOne}, locked: jarState{siteKept, ownOne}, lost: jarState{siteKept, ownOne},
		},
		{
			name:   "Should keep a login of the operator that only the new jar excluded",
			source: jarState{login: ownTwo}, target: jarState{siteExcluded, ownOne},
			ready: jarState{siteExcluded, ownOne}, locked: jarState{siteExcluded, ownOne},
			lost: jarState{siteExcluded, ownOne},
		},
		{
			name:   "Should move the login of the operator between two jars of the operator",
			source: jarState{siteExcluded, ownTwo}, target: jarState{siteKept, ownOne},
			ready: jarState{siteKept, ownTwo}, locked: jarState{siteKept, ownTwo}, lost: jarState{siteKept, ownTwo},
		},
		{
			name:   "Should keep the cookies of a site that only the old jar imported",
			source: jarState{siteImported, chromeOne}, target: jarState{login: ownOne}, record: chromeOne,
			ready: jarState{login: ownOne}, locked: jarState{login: ownOne},
		},
		{
			name:   "Should decide for a waiting site with an account",
			source: jarState{siteImported, chromeOne}, target: jarState{siteWaiting, ownOne}, record: chromeOne,
			ready: jarState{siteKept, ownOne}, locked: jarState{siteWaiting, ownOne},
		},
		{
			name:   "Should set a waiting site with no account",
			source: jarState{siteImported, chromeOne}, target: jarState{status: siteWaiting}, record: chromeTwo,
			ready: jarState{siteImported, chromeTwo}, locked: jarState{status: siteWaiting},
		},
		{
			name:   "Should move a site that no jar imported",
			source: jarState{login: ownTwo}, target: jarState{login: ownOne},
			ready: jarState{login: ownTwo}, locked: jarState{login: ownTwo}, lost: jarState{login: ownTwo},
		},
	}
	toHeadless := []switchRow{
		{
			name:   "Should set an imported headless site from its record",
			source: jarState{siteImported, chromeOne}, target: jarState{siteImported, chromeOne}, record: chromeTwo,
			ready: jarState{siteImported, chromeTwo}, locked: jarState{siteImported, chromeOne},
		},
		{
			name:   "Should delete a headless import with no record and move the login of the operator",
			source: jarState{siteExcluded, ownOne}, target: jarState{siteImported, chromeOne},
			ready: jarState{login: ownOne}, locked: jarState{login: ownOne}, lost: jarState{login: ownOne},
		},
		{
			name:   "Should keep a login of the operator in the headless jar",
			source: jarState{siteImported, chromeOne}, target: jarState{siteKept, ownOne}, record: chromeOne,
			ready: jarState{siteKept, ownOne}, locked: jarState{siteKept, ownOne}, lost: jarState{siteKept, ownOne},
		},
		{
			name:   "Should move a site that no jar imported with its expiry",
			source: jarState{login: ownTwo}, target: jarState{login: ownOne},
			ready: jarState{login: ownTwo}, locked: jarState{login: ownTwo}, lost: jarState{login: ownTwo},
		},
	}
	for _, key := range []LoginKeyState{LoginKeyReady, LoginKeyLocked, LoginKeyLost} {
		t.Run("Should follow the table of a runtime switch with a key that is "+string(key), func(t *testing.T) {
			t.Parallel()
			l := newLoginLab(t)
			for i := range toDesktop {
				l.run(toDesktop[i].name, func() {
					l.checkSwitch(fmt.Sprintf("desktop-%d", i), key, jarHeadless, jarDesktop, &toDesktop[i])
				})
			}
			for i := range toHeadless {
				l.run(toHeadless[i].name, func() {
					l.checkSwitch(fmt.Sprintf("headless-%d", i), key, jarDesktop, jarHeadless, &toHeadless[i])
				})
			}
		})
	}
	t.Run("Should give the other runtime each change before its first request", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		l.createProfile("work")
		for _, profile := range []string{profileDefault, "work"} {
			l.run("Should follow an import and a removal in "+profile, func() {
				tab := l.open(profile, jarHeadless)
				result := l.importAll(profile, chromeLogin(alphaSite, chromeOne))
				if len(result.Failed) != 0 ||
					!slices.Equal(result.Waiting, []LoginJar{{BrowserProfile: profile, Runtime: jarDesktop}}) {
					l.t.Errorf("The import names %d waiting and %d failed browsers.",
						len(result.Waiting), len(result.Failed))
				}
				l.close(tab)
				l.restart()
				l.key.set(LoginKeyLocked)
				tab = l.open(profile, jarDesktop)
				l.requireLoaded("locked key", tab, map[string]string{})
				l.require("locked key", profile, jarDesktop, alphaSite, jarState{status: siteWaiting})
				l.key.set(LoginKeyReady)
				l.checkpointTab(tab)
				l.require("unlock", profile, jarDesktop, alphaSite, jarState{siteImported, chromeOne})
				l.close(tab)
				tab = l.open(profile, jarHeadless)
				l.requireLoaded("headless", tab, map[string]string{alphaSite: chromeOne})
				result = l.apply(LoginChange{Targets: []string{profile}, Remove: []string{alphaSite}})
				if !slices.Equal(result.Waiting, []LoginJar{{BrowserProfile: profile, Runtime: jarDesktop}}) {
					l.t.Errorf("The removal names %d waiting browsers.", len(result.Waiting))
				}
				l.require("removal", profile, jarHeadless, alphaSite, jarState{})
				l.require("removal", profile, jarDesktop, alphaSite, jarState{siteRemoving, chromeOne})
				l.close(tab)
				l.restart()
				l.key.set(LoginKeyLocked)
				defer l.key.set(LoginKeyReady)
				tab = l.open(profile, jarDesktop)
				l.requireLoaded("removal with a locked key", tab, map[string]string{})
				l.require("removal with a locked key", profile, jarDesktop, alphaSite, jarState{})
				l.close(tab)
			})
		}
	})
	t.Run("Should keep a login and its real expiry in a switch and a restart", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		tab := l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		l.jar(profileDefault, jarHeadless).put(testLogin(betaSite, ownOne))
		want := map[string]string{alphaSite: chromeOne, betaSite: ownOne}
		for _, to := range []LoginRuntime{jarDesktop, jarHeadless} {
			l.show(tab, alphaSite)
			requireOK(t, l.switchTo(tab, to))
			l.requireLoaded("switch", tab, want)
			l.restart()
			tab = l.open(profileDefault, to)
			l.requireLoaded("restart", tab, want)
			cookies, _ := l.record(profileDefault, alphaSite)
			if len(cookies) != 1 || cookies[0].Expires != loginExpiry {
				t.Errorf("The record lost the expiry in the switch to %s.", to)
			}
			expires := map[LoginRuntime]float64{jarDesktop: loginExpiry, jarHeadless: inMemory}[to]
			if l.jar(profileDefault, to).cookie(alphaSite, "sid").Expires != expires ||
				l.jar(profileDefault, to).cookie(betaSite, "sid").Expires != loginExpiry {
				t.Errorf("A login has the wrong expiry in the %s jar.", to)
			}
		}
	})
	t.Run("Should keep the desktop login of the operator after a removal in the other runtime", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		l.createProfile("work")
		for _, tc := range []struct {
			profile, visit, want string
			signIn               bool
		}{
			{profileDefault, visitorOne, ownOne, false},
			{"work", ownTwo, ownTwo, true},
		} {
			l.seed(tc.profile, alphaSite, map[LoginRuntime]jarState{
				jarDesktop: {siteKept, ownOne}, jarHeadless: {siteImported, chromeOne},
			}, chromeOne)
			tab := l.open(tc.profile, jarHeadless)
			l.apply(LoginChange{Targets: []string{tc.profile}, RemoveAll: true})
			l.require("removal", tc.profile, jarHeadless, alphaSite, jarState{})
			l.require("removal", tc.profile, jarDesktop, alphaSite, jarState{siteKept, ownOne})
			l.jar(tc.profile, jarHeadless).put(testLogin(alphaSite, tc.visit))
			if tc.signIn {
				l.signIn(tab, alphaSite, LoginCompletedByOperator)
				l.require("sign-in", tc.profile, jarHeadless, alphaSite, jarState{siteExcluded, tc.visit})
			}
			l.show(tab, alphaSite)
			requireOK(t, l.switchTo(tab, jarDesktop))
			l.require("switch", tc.profile, jarDesktop, alphaSite, jarState{siteKept, tc.want})
			l.requireLoaded("switch", tab, map[string]string{alphaSite: tc.want})
		}
	})
	for _, tc := range []struct {
		name         string
		left, accept int
	}{
		{"Should lose no login of the operator if the store stops in a switch", 0, -1},
		{"Should lose no login of the operator if the browser stops in a switch", -1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l := newLoginLab(t)
			seed := func(site string, desktop, headless jarState, record string) {
				l.seed(profileDefault, site, map[LoginRuntime]jarState{
					jarDesktop: desktop, jarHeadless: headless,
				}, record)
			}
			seed(alphaSite, jarState{siteKept, ownOne}, jarState{siteImported, chromeOne}, chromeOne)
			seed(betaSite, jarState{siteImported, chromeOne}, jarState{siteExcluded, ownTwo}, "")
			seed(gammaSite, jarState{login: ownOne}, jarState{login: ownTwo}, "")
			tab := l.open(profileDefault, jarHeadless)
			l.show(tab, alphaSite)
			l.store.left.Store(int64(tc.left))
			l.jar(profileDefault, jarDesktop).refuse(tc.accept)
			if err := l.switchTo(tab, jarDesktop); err == nil {
				t.Fatal("The switch did not stop.")
			}
			l.store.left.Store(-1)
			l.jar(profileDefault, jarDesktop).refuse(-1)
			l.require("stop", profileDefault, jarDesktop, alphaSite, jarState{siteKept, ownOne})
			l.require("stop", profileDefault, jarHeadless, betaSite, jarState{siteExcluded, ownTwo})
			l.require("stop", profileDefault, jarHeadless, gammaSite, jarState{login: ownTwo})
			l.kill()
			tab = l.open(profileDefault, jarHeadless)
			l.show(tab, alphaSite)
			requireOK(t, l.switchTo(tab, jarDesktop))
			l.require("switch", profileDefault, jarDesktop, alphaSite, jarState{siteKept, ownOne})
			l.require("switch", profileDefault, jarDesktop, betaSite, jarState{siteExcluded, ownTwo})
			l.require("switch", profileDefault, jarDesktop, gammaSite, jarState{login: ownTwo})
		})
	}
}

// checkSwitch runs one row of the table in ADR-005 (12) in its own browser profile.
func (l *loginLab) checkSwitch(profile string, key LoginKeyState, from, to LoginRuntime, row *switchRow) {
	l.t.Helper()
	l.createProfile(profile)
	l.seed(profile, alphaSite, map[LoginRuntime]jarState{from: row.source, to: row.target}, row.record)
	l.key.set(key)
	defer l.key.set(LoginKeyReady)
	want := map[LoginKeyState]jarState{
		LoginKeyReady: row.ready, LoginKeyLocked: row.locked, LoginKeyLost: row.lost,
	}[key]
	tab := l.open(profile, from)
	l.show(tab, alphaSite)
	requireOK(l.t, l.switchTo(tab, to))
	l.require("switch", profile, to, alphaSite, want)
	if l.page(tab).loadedLogins()[alphaSite] != want.login {
		l.t.Error("The page loaded before its jar was complete.")
	}
	expires := loginExpiry
	if want.login == chromeTwo && to == jarHeadless {
		expires = inMemory
	}
	if want.login != "" && l.jar(profile, to).cookie(alphaSite, "sid").Expires != expires {
		l.t.Error("The login has the wrong expiry.")
	}
	own := want.login
	if loginImported(want.status) {
		own = ""
	}
	if l.checkpoint(profile)[alphaSite] != own {
		l.t.Error("The checkpoint does not have the logins of the operator.")
	}
	if key == LoginKeyLocked {
		l.key.set(LoginKeyReady)
		l.checkpointTab(tab)
		l.require("unlock", profile, to, alphaSite, row.ready)
	}
	l.close(tab)
}

func TestImportedLogins(t *testing.T) {
	t.Parallel()
	t.Run("Should give an import to each closed browser before its first request", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		l.jar(profileAgents, jarHeadless).put(testLogin(alphaSite, ownOne))
		result := l.apply(LoginChange{
			Targets: []string{profileDefault, profileAgents}, Kind: LoginChangeImportAll, Import: activeImport,
			Set: []LoginSiteCookies{chromeLogin(alphaSite, chromeOne), chromeLogin(betaSite, chromeOne)},
		})
		want := []LoginJar{
			{BrowserProfile: profileAgents, Runtime: jarHeadless},
			{BrowserProfile: profileDefault, Runtime: jarDesktop},
			{BrowserProfile: profileDefault, Runtime: jarHeadless},
		}
		counts, err := l.store.LoginCounts(l.ctx, l.actor.ProfileID)
		requireOK(t, err)
		if result.Sites != 2 || len(result.Failed) != 0 || !slices.Equal(result.Waiting, want) ||
			!slices.Equal(counts.Pending, want) {
			t.Fatalf("The import changed %d sites. %d browsers wait and %d failed.",
				result.Sites, len(result.Waiting), len(result.Failed))
		}
		l.restart()
		l.requireLoaded("agents", l.open(profileAgents, jarHeadless),
			map[string]string{alphaSite: ownOne, betaSite: chromeOne})
		l.require("agents", profileAgents, jarHeadless, alphaSite, jarState{siteKept, ownOne})
		l.require("agents", profileAgents, jarHeadless, betaSite, jarState{siteImported, chromeOne})
		l.requireLoaded("default", l.open(profileDefault, jarDesktop),
			map[string]string{alphaSite: chromeOne, betaSite: chromeOne})
		row, err := l.store.LoginImport(l.ctx, l.actor.ProfileID)
		requireOK(t, err)
		if row.State != browserdata.LoginImportActive || row.KeptCount != 1 {
			t.Fatalf("import state = %q, kept sites = %d", row.State, row.KeptCount)
		}
	})
	for _, stop := range []struct {
		name         string
		left, accept int
		status       LoginSiteStatus
	}{
		{"before the record", 0, -1, ""},
		{"before the decision", 1, -1, siteWaiting},
		{"in the middle of a site", -1, 1, siteApplying},
		{"after the last write", 2, -1, siteApplying},
	} {
		for _, next := range []string{"checkpoint", "start"} {
			t.Run("Should complete an import that stopped "+stop.name+" at the next "+next, func(t *testing.T) {
				t.Parallel()
				l := newLoginLab(t)
				jar := l.jar(profileDefault, jarDesktop)
				tab := l.open(profileDefault, jarDesktop)
				zone := testLogin(alphaSite, chromeOne)
				zone.Name = "zone"
				change := LoginChange{
					Targets: []string{profileDefault}, Kind: LoginChangeImportAll,
					Set: []LoginSiteCookies{chromeLogin(alphaSite, chromeOne, zone)},
				}
				l.store.left.Store(int64(stop.left))
				jar.refuse(stop.accept)
				result, err := l.m.ApplyLogins(l.ctx, l.actor.ProfileID, change)
				l.store.left.Store(-1)
				jar.refuse(-1)
				failed := []LoginJar{{BrowserProfile: profileDefault, Runtime: jarDesktop}}
				if stop.left == 0 {
					failed = nil
				}
				if (err != nil) != (stop.left == 0) || !slices.Equal(result.Failed, failed) {
					t.Fatalf(
						"The import reported an error: %t, and %d failed browsers.",
						err != nil,
						len(result.Failed),
					)
				}
				if got := l.status(profileDefault, jarDesktop, alphaSite); got != stop.status {
					t.Fatalf("status after the stop = %q, want %q", got, stop.status)
				}
				if stop.left == 0 {
					l.require("stop", profileDefault, jarDesktop, alphaSite, jarState{})
					l.requireRecord("stop", profileDefault, alphaSite, "")
					l.apply(change)
				}
				if next == "start" {
					l.kill()
					tab = l.open(profileDefault, jarDesktop)
					l.requireLoaded("start", tab, map[string]string{alphaSite: chromeOne})
				}
				l.checkpointTab(tab)
				l.require("next step", profileDefault, jarDesktop, alphaSite, jarState{siteImported, chromeOne})
				if jar.cookie(alphaSite, "zone").Value != chromeOne {
					t.Error("The browser has only a part of the login.")
				}
			})
		}
	}
	t.Run("Should name only the open browser that did not get an import", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		l.open(profileAgents, jarHeadless)
		tab := l.open(profileDefault, jarDesktop)
		l.store.left.Store(3)
		result := l.apply(LoginChange{
			Targets: []string{profileAgents, profileDefault}, Kind: LoginChangeImportAll,
			Set: []LoginSiteCookies{chromeLogin(alphaSite, chromeOne)},
		})
		l.store.left.Store(-1)
		if !slices.Equal(result.Failed, []LoginJar{{BrowserProfile: profileDefault, Runtime: jarDesktop}}) {
			t.Errorf("The import names %d failed browsers.", len(result.Failed))
		}
		l.require("import", profileAgents, jarHeadless, alphaSite, jarState{siteImported, chromeOne})
		l.require("import", profileDefault, jarDesktop, alphaSite, jarState{status: siteWaiting})
		l.checkpointTab(tab)
		l.require("checkpoint", profileDefault, jarDesktop, alphaSite, jarState{siteImported, chromeOne})
	})
	t.Run("Should keep the desktop login and end the headless one after the key is lost", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		tab := l.open(profileAgents, jarHeadless)
		desktop := l.open(profileDefault, jarDesktop)
		targets := []string{profileAgents, profileDefault}
		l.apply(LoginChange{
			Targets: targets, Kind: LoginChangeImportAll, Import: activeImport,
			Set: []LoginSiteCookies{chromeLogin(alphaSite, chromeOne)},
		})
		l.close(tab)
		l.close(desktop)
		l.restart()
		l.key.set(LoginKeyLost)
		tab = l.open(profileAgents, jarHeadless)
		l.requireLoaded("lost key", tab, map[string]string{})
		l.require("lost key", profileAgents, jarHeadless, alphaSite, jarState{})
		row, err := l.store.LoginImport(l.ctx, l.actor.ProfileID)
		requireOK(t, err)
		if row.State != browserdata.LoginImportPaused || row.PausedReason != browserdata.LoginPausedKeyLost {
			t.Errorf("import state = %q, reason = %q", row.State, row.PausedReason)
		}
		l.jar(profileAgents, jarHeadless).put(testLogin(alphaSite, ownOne))
		l.close(tab)
		if l.checkpoint(profileAgents)[alphaSite] != ownOne {
			t.Error("The checkpoint does not have the new login of the operator.")
		}
		l.jar(profileAgents, jarHeadless).end()
		l.requireLoaded("idle stop", l.open(profileAgents, jarHeadless), map[string]string{alphaSite: ownOne})
		l.requireLoaded("desktop", l.open(profileDefault, jarDesktop), map[string]string{alphaSite: chromeOne})
		l.require("desktop", profileDefault, jarDesktop, alphaSite, jarState{siteImported, chromeOne})
		l.requireRecord("desktop", profileDefault, alphaSite, "")
		l.key.set(LoginKeyReady)
		l.apply(LoginChange{
			Targets: targets, Kind: LoginChangeImportAll,
			Set: []LoginSiteCookies{chromeLogin(alphaSite, chromeTwo)},
		})
		l.require("new import", profileDefault, jarDesktop, alphaSite, jarState{siteImported, chromeTwo})
		l.require("new import", profileAgents, jarHeadless, alphaSite, jarState{siteKept, ownOne})
	})
	t.Run("Should replace the login of the operator only for a named site", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		l.jar(profileDefault, jarHeadless).put(testLogin(alphaSite, ownOne), testLogin(betaSite, visitorOne))
		l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne), chromeLogin(betaSite, chromeOne))
		l.require("all sites", profileDefault, jarHeadless, alphaSite, jarState{siteKept, ownOne})
		l.require("all sites", profileDefault, jarHeadless, betaSite, jarState{siteImported, chromeOne})
		l.sync(profileDefault, chromeLogin(alphaSite, chromeTwo))
		l.require("sync", profileDefault, jarHeadless, alphaSite, jarState{siteKept, ownOne})
		l.importNamed(profileDefault, chromeLogin(alphaSite, chromeOne))
		l.require("named site", profileDefault, jarHeadless, alphaSite, jarState{siteImported, chromeOne})
	})
	t.Run("Should sync only known sites and decide nothing for an imported one", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		// The headless jar waits for a login that the operator named. A sync must not forget that.
		l.jar(profileDefault, jarHeadless).put(testLogin(alphaSite, ownOne))
		tab := l.open(profileDefault, jarDesktop)
		l.importNamed(profileDefault, chromeLogin(alphaSite, chromeOne))
		l.close(tab)
		same := l.sync(profileDefault, chromeLogin(alphaSite, chromeOne), chromeLogin(betaSite, chromeOne))
		if same.Sites != 0 || l.status(profileDefault, jarDesktop, betaSite) != "" {
			t.Errorf("An equal sync of a chosen site changed %d sites.", same.Sites)
		}
		// An account in an imported site is not an account of the operator.
		l.jar(profileDefault, jarDesktop).put(testLogin(alphaSite, ownTwo))
		changed := l.apply(LoginChange{
			Targets: []string{profileDefault}, AddSites: true,
			Set: []LoginSiteCookies{chromeLogin(alphaSite, chromeTwo), chromeLogin(betaSite, chromeOne)},
		})
		if changed.Sites != 2 {
			t.Errorf("The sync changed %d sites, want 2.", changed.Sites)
		}
		want := map[string]string{alphaSite: chromeTwo, betaSite: chromeOne}
		for _, runtime := range []LoginRuntime{jarDesktop, jarHeadless} {
			tab = l.open(profileDefault, runtime)
			l.requireLoaded(string(runtime), tab, want)
			l.require(string(runtime), profileDefault, runtime, alphaSite, jarState{siteImported, chromeTwo})
			l.close(tab)
		}
	})
	t.Run("Should keep a cookie that Chrome no longer has", func(t *testing.T) {
		t.Parallel()
		for _, runtime := range []LoginRuntime{jarDesktop, jarHeadless} {
			l := newLoginLab(t)
			zone := testLogin(alphaSite, chromeOne)
			zone.Name, zone.Expires, zone.Session = "zone", inMemory, true
			l.open(profileDefault, runtime)
			l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne, zone))
			l.sync(profileDefault, chromeLogin(alphaSite, chromeTwo))
			l.require("sync", profileDefault, runtime, alphaSite, jarState{siteImported, chromeTwo})
			cookies, _ := l.record(profileDefault, alphaSite)
			if l.jar(profileDefault, runtime).cookie(alphaSite, "zone").Value != chromeOne || len(cookies) != 2 {
				t.Errorf("The sync deleted a session cookie from the %s jar or from the record.", runtime)
			}
		}
	})
	t.Run("Should open pages with a locked key and set the logins after the unlock", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		jar := l.jar(profileDefault, jarHeadless)
		tab := l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne), chromeLogin(betaSite, chromeOne))
		l.close(tab)
		l.restart()
		_, before := l.record(profileDefault, alphaSite)
		l.key.set(LoginKeyLocked)
		tab = l.open(profileDefault, jarHeadless)
		l.requireLoaded("locked key", tab, map[string]string{})
		anonymous := testLogin(alphaSite, visitorOne)
		anonymous.Expires, anonymous.Session = inMemory, true
		jar.put(anonymous, testLogin(gammaSite, ownOne))
		l.checkpointTab(tab)
		if saved := l.checkpoint(profileDefault); !maps.Equal(saved, map[string]string{gammaSite: ownOne}) {
			t.Errorf("The checkpoint has %d logins, want 1.", len(saved))
		}
		if _, after := l.record(profileDefault, alphaSite); after != before {
			t.Error("The record changed while its key was locked.")
		}
		_, err := l.m.ApplyLogins(l.ctx, l.actor.ProfileID, LoginChange{
			Targets: []string{profileDefault}, Kind: LoginChangeImportAll,
			Set: []LoginSiteCookies{chromeLogin(gammaSite, chromeOne)},
		})
		if !errors.Is(err, ErrLoginKeyLocked) {
			t.Error("An import did not report the locked key.")
		}
		l.apply(LoginChange{Remove: []string{betaSite}})
		l.require("removal", profileDefault, jarHeadless, betaSite, jarState{})
		l.key.set(LoginKeyReady)
		l.checkpointTab(tab)
		l.require("unlock", profileDefault, jarHeadless, alphaSite, jarState{siteImported, chromeOne})
		l.require("unlock", profileDefault, jarHeadless, gammaSite, jarState{login: ownOne})
		l.requireRecord("unlock", profileDefault, alphaSite, chromeOne)
		l.requireLoaded("unlock", tab, map[string]string{})
	})
	t.Run("Should not let a jar with an old revision change the record", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		jar := l.jar(profileDefault, jarHeadless)
		tab := l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		jar.refuse(0)
		result := l.sync(profileDefault, chromeLogin(alphaSite, chromeTwo))
		if !slices.Equal(result.Failed, []LoginJar{{BrowserProfile: profileDefault, Runtime: jarHeadless}}) {
			t.Errorf("The sync names %d failed browsers.", len(result.Failed))
		}
		renewed := testLogin(alphaSite, "chrome-3")
		jar.put(renewed)
		l.checkpointTab(tab)
		l.require("old revision", profileDefault, jarHeadless, alphaSite, jarState{siteImported, "chrome-3"})
		l.requireRecord("old revision", profileDefault, alphaSite, chromeTwo)
		jar.refuse(-1)
		l.checkpointTab(tab)
		l.require("new revision", profileDefault, jarHeadless, alphaSite, jarState{siteImported, chromeTwo})
		l.requireRecord("new revision", profileDefault, alphaSite, chromeTwo)
	})
	t.Run("Should commit nothing after the import ended or the browser profile was cleared", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		tab := l.open(profileDefault, jarHeadless)
		change := LoginChange{
			Targets: []string{profileDefault}, Kind: LoginChangeImportAll,
			Set: []LoginSiteCookies{chromeLogin(alphaSite, chromeOne)},
		}
		off := errors.New("the sync is off")
		change.Import = func(LoginImport) (*LoginImport, error) { return nil, off }
		if _, err := l.m.ApplyLogins(l.ctx, l.actor.ProfileID, change); !errors.Is(err, off) {
			t.Error("The change did not stop with the import.")
		}
		l.require("ended import", profileDefault, jarHeadless, alphaSite, jarState{})
		l.requireRecord("ended import", profileDefault, alphaSite, "")
		requireOK(t, l.m.cfg.Runtime.Catalog.ClearBrowserProfile(l.ctx, browserdata.BrowserProfile{
			ProfileID: l.actor.ProfileID, ID: profileDefault, ProfileGen: 1,
		}, false, nil))
		change.Import = nil
		_, err := l.m.ApplyLogins(l.ctx, l.actor.ProfileID, change)
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		l.require("cleared profile", profileDefault, jarHeadless, alphaSite, jarState{})
		l.requireRecord("cleared profile", profileDefault, alphaSite, "")
		l.close(tab)
	})
	t.Run("Should report a browser that refused a removal and complete it with a repeat", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		l.open(profileAgents, jarHeadless)
		l.open(profileDefault, jarDesktop)
		desktop := l.jar(profileDefault, jarDesktop)
		desktop.put(testLogin(betaSite, ownOne))
		l.importAll(profileAgents, chromeLogin(alphaSite, chromeOne))
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		desktop.refuse(0)
		result := l.apply(LoginChange{RemoveAll: true})
		if !slices.Equal(result.Failed, []LoginJar{{BrowserProfile: profileDefault, Runtime: jarDesktop}}) {
			t.Errorf("The removal names %d failed browsers.", len(result.Failed))
		}
		l.require("removal", profileAgents, jarHeadless, alphaSite, jarState{})
		l.require("removal", profileDefault, jarDesktop, alphaSite, jarState{siteRemoving, chromeOne})
		l.requireRecord("removal", profileDefault, alphaSite, "")
		desktop.refuse(-1)
		if result = l.apply(LoginChange{RemoveAll: true}); len(result.Failed) != 0 {
			t.Errorf("The repeat names %d failed browsers.", len(result.Failed))
		}
		l.require("repeat", profileDefault, jarDesktop, alphaSite, jarState{})
		l.require("repeat", profileDefault, jarDesktop, betaSite, jarState{login: ownOne})
	})
	t.Run("Should keep a page closed while its browser refuses a removal", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			runtime LoginRuntime
			remove  func(*loginLab)
			done    jarState
		}{
			{jarDesktop, func(l *loginLab) { l.apply(LoginChange{RemoveAll: true}) }, jarState{}},
			// Nobody removed this login. The browser lost its protection and cannot keep it.
			{jarHeadless, func(l *loginLab) { l.expose(jarHeadless, true) }, jarState{status: siteWaiting}},
		} {
			l := newLoginLab(t)
			tab := l.open(profileDefault, tc.runtime)
			l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
			l.close(tab)
			tc.remove(l)
			jar := l.jar(profileDefault, tc.runtime)
			jar.refuse(0)
			_, err := l.m.Open(l.ctx, l.actor, OpenRequest{
				BrowserProfile: profileDefault, Runtime: RuntimeKind(tc.runtime),
			})
			requireCode(t, err, ErrorCodeLoginRemovalPending)
			if strings.Contains(err.Error(), alphaSite) {
				t.Error("The error names a site.")
			}
			if page := l.pages[len(l.pages)-1]; page.loadedLogins() != nil {
				t.Error("The page sent a request.")
			}
			l.require("refusal", profileDefault, tc.runtime, alphaSite, jarState{siteRemoving, chromeOne})
			jar.refuse(-1)
			l.requireLoaded("next open", l.open(profileDefault, tc.runtime), map[string]string{})
			l.require("next open", profileDefault, tc.runtime, alphaSite, tc.done)
		}
	})
	t.Run("Should give a new page the changes that came while the last page was closing", func(t *testing.T) {
		t.Parallel()
		for _, runtime := range []LoginRuntime{jarDesktop, jarHeadless} {
			l := newLoginLab(t)
			jar := l.jar(profileDefault, runtime)
			hold := make(chan struct{})
			jar.hold = hold
			old := l.open(profileDefault, runtime)
			jar.hold = nil
			l.importAll(profileDefault,
				chromeLogin(alphaSite, chromeOne), chromeLogin(betaSite, chromeOne), chromeLogin(gammaSite, chromeOne))
			requireOK(t, l.m.Close(l.ctx, l.actor, old))
			// The site renews this login after the last checkpoint. The record has the old value.
			jar.put(testLogin(gammaSite, chromeTwo))
			l.sync(profileDefault, chromeLogin(betaSite, chromeTwo))
			result := l.apply(LoginChange{Targets: []string{profileDefault}, Remove: []string{alphaSite}})
			if len(result.Failed) != 0 || len(result.Waiting) != 2 {
				t.Errorf(
					"The removal names %d waiting and %d failed browsers.",
					len(result.Waiting),
					len(result.Failed),
				)
			}
			l.require("closing page", profileDefault, runtime, alphaSite, jarState{siteRemoving, chromeOne})
			tab := l.open(profileDefault, runtime)
			l.requireLoaded("new page", tab, map[string]string{betaSite: chromeTwo, gammaSite: chromeTwo})
			l.require("new page", profileDefault, runtime, alphaSite, jarState{})
			l.require("new page", profileDefault, runtime, betaSite, jarState{siteImported, chromeTwo})
			close(hold)
			l.m.cleanup.Wait()
			l.checkpointTab(tab)
			l.requireRecord("checkpoint", profileDefault, gammaSite, chromeTwo)
		}
	})
	t.Run("Should end the sync and forget the logins of a cleared browser profile", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		l.apply(LoginChange{
			Targets: []string{profileAgents, profileDefault}, Kind: LoginChangeImportAll, Import: activeImport,
			Set: []LoginSiteCookies{chromeLogin(alphaSite, chromeOne)},
		})
		requireOK(t, l.m.ClearProfile(l.ctx, l.actor, profileAgents))
		l.require("clear", profileAgents, jarHeadless, alphaSite, jarState{})
		l.requireRecord("clear", profileAgents, alphaSite, "")
		l.require("clear", profileDefault, jarDesktop, alphaSite, jarState{status: siteWaiting})
		l.requireRecord("clear", profileDefault, alphaSite, chromeOne)
		row, err := l.store.LoginImport(l.ctx, l.actor.ProfileID)
		requireOK(t, err)
		if row.KeepInSync || row.State != browserdata.LoginImportImported {
			t.Errorf("import state = %q, sync = %t", row.State, row.KeepInSync)
		}
	})
	t.Run("Should delete a removed login before a new import of the same site", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		zone := testLogin(alphaSite, chromeOne)
		zone.Name = "zone"
		tab := l.open(profileDefault, jarDesktop)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne, zone))
		l.close(tab)
		l.jar(profileDefault, jarHeadless).put(testLogin(alphaSite, ownOne))
		l.apply(LoginChange{RemoveAll: true})
		l.require("removal", profileDefault, jarDesktop, alphaSite, jarState{siteRemoving, chromeOne})
		// The headless jar did not get the login before its removal, so the login of the operator stays.
		tab = l.open(profileDefault, jarHeadless)
		l.requireLoaded("removal", tab, map[string]string{alphaSite: ownOne})
		l.require("removal", profileDefault, jarHeadless, alphaSite, jarState{login: ownOne})
		l.close(tab)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeTwo))
		l.require("new import", profileDefault, jarDesktop, alphaSite, jarState{siteRemoving, chromeOne})
		tab = l.open(profileDefault, jarDesktop)
		l.requireLoaded("new import", tab, map[string]string{alphaSite: chromeTwo})
		l.require("new import", profileDefault, jarDesktop, alphaSite, jarState{siteImported, chromeTwo})
		if l.jar(profileDefault, jarDesktop).cookie(alphaSite, "zone").Value != "" {
			t.Error("The browser kept a cookie of the removed login.")
		}
	})
	t.Run("Should never mix the logins of two Chrome profiles in a sync", func(t *testing.T) {
		t.Parallel()
		const named, first, second = "work", "Default", "Profile 2"
		l := newLoginLab(t)
		l.createProfile(named)
		l.open(profileDefault, jarDesktop)
		zone := testLogin(alphaSite, chromeOne)
		zone.Name = "zone"
		l.apply(LoginChange{
			Targets: []string{profileDefault}, Kind: LoginChangeImportAll, SourceProfile: first,
			Set: []LoginSiteCookies{chromeLogin(alphaSite, chromeOne, zone)},
		})
		l.apply(LoginChange{
			Targets: []string{named}, Kind: LoginChangeImportNamed, SourceProfile: second,
			Set: []LoginSiteCookies{chromeLogin(alphaSite, ownOne)},
		})
		sync := func(source, value string) {
			l.apply(LoginChange{
				Targets: []string{profileDefault, named}, SourceProfile: source, AddSites: true,
				Set: []LoginSiteCookies{chromeLogin(alphaSite, value), chromeLogin(gammaSite, value)},
			})
		}
		sync(first, chromeTwo)
		l.requireRecord("first source", profileDefault, alphaSite, chromeTwo)
		l.requireRecord("first source", profileDefault, gammaSite, chromeTwo)
		l.requireRecord("first source", named, alphaSite, ownOne)
		if l.jar(profileDefault, jarDesktop).cookie(alphaSite, "zone").Value != chromeOne {
			t.Error("A sync of the same Chrome profile deleted a cookie.")
		}
		// The second Chrome profile has no login for this site yet, so its import keeps the old record.
		l.apply(LoginChange{
			Targets: []string{profileDefault}, Kind: LoginChangeImportAll, SourceProfile: second,
			Set: []LoginSiteCookies{chromeLogin(betaSite, ownOne)},
		})
		l.requireRecord("second import", profileDefault, alphaSite, chromeTwo)
		sync(second, ownTwo)
		l.requireRecord("second source", profileDefault, alphaSite, ownTwo)
		l.require("second source", profileDefault, jarDesktop, alphaSite, jarState{siteImported, ownTwo})
		l.requireRecord("second source", named, alphaSite, ownTwo)
		l.requireRecord("second source", named, gammaSite, "")
		cookies, _ := l.record(profileDefault, alphaSite)
		if len(cookies) != 1 || l.jar(profileDefault, jarDesktop).cookie(alphaSite, "zone").Value != "" {
			t.Error("A login has the cookies of two Chrome profiles.")
		}
	})
	t.Run("Should finish only the open removal of an earlier import", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		finish := func(step string, sites int, failed, waiting []LoginJar) {
			t.Helper()
			result := l.apply(LoginChange{Targets: []string{profileDefault}, Outstanding: true})
			if result.Sites != sites || !slices.Equal(result.Failed, failed) ||
				!slices.Equal(result.Waiting, waiting) {
				t.Errorf("%s: %d sites are done. %d browsers wait and %d failed.",
					step, result.Sites, len(result.Waiting), len(result.Failed))
			}
		}
		jar := []LoginJar{{BrowserProfile: profileDefault, Runtime: jarDesktop}}
		tab := l.open(profileDefault, jarDesktop)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		desktop := l.jar(profileDefault, jarDesktop)
		desktop.refuse(0)
		l.apply(LoginChange{RemoveAll: true})
		l.importAll(profileDefault, chromeLogin(gammaSite, chromeOne))
		finish("refusal", 0, jar, nil)
		l.require("refusal", profileDefault, jarDesktop, alphaSite, jarState{siteRemoving, chromeOne})
		desktop.refuse(-1)
		finish("repeat", 1, nil, nil)
		l.require("repeat", profileDefault, jarDesktop, alphaSite, jarState{})
		l.require("repeat", profileDefault, jarDesktop, gammaSite, jarState{siteImported, chromeOne})
		l.requireRecord("repeat", profileDefault, gammaSite, chromeOne)

		l.close(tab)
		l.apply(LoginChange{RemoveAll: true})
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeTwo))
		finish("closed browser", 0, nil, jar)
		l.requireRecord("closed browser", profileDefault, alphaSite, chromeTwo)
		l.requireLoaded("next page", l.open(profileDefault, jarDesktop), map[string]string{alphaSite: chromeTwo})
		finish("next page", 0, nil, nil)
	})
	t.Run("Should name an open browser that refuses a removal of rule 19 in a repeat", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		desktopJar := LoginJar{BrowserProfile: profileDefault, Runtime: jarDesktop}
		headlessJar := LoginJar{BrowserProfile: profileDefault, Runtime: jarHeadless}
		tab := l.open(profileDefault, jarDesktop)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		l.close(tab)
		l.apply(LoginChange{RemoveAll: true})
		l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(betaSite, chromeOne))
		// Nobody removed this login. The browser lost its protection after its last checkpoint.
		l.expose(jarHeadless, true)
		headless := l.jar(profileDefault, jarHeadless)
		for _, tc := range []struct {
			step            string
			accept, sites   int
			failed, removes []LoginJar
			want            jarState
		}{
			{"refusal", 0, 0, []LoginJar{headlessJar}, []LoginJar{desktopJar, headlessJar},
				jarState{siteRemoving, chromeOne}},
			{"repeat", -1, 1, nil, []LoginJar{desktopJar}, jarState{status: siteWaiting}},
		} {
			headless.refuse(tc.accept)
			result := l.apply(LoginChange{Targets: []string{profileDefault}, Outstanding: true})
			if result.Sites != tc.sites || !slices.Equal(result.Failed, tc.failed) ||
				!slices.Equal(result.Waiting, []LoginJar{desktopJar}) {
				t.Errorf("%s: %d sites are done. %d browsers wait and %d failed.",
					tc.step, result.Sites, len(result.Waiting), len(result.Failed))
			}
			counts, err := l.store.LoginCounts(l.ctx, l.actor.ProfileID)
			requireOK(t, err)
			if !slices.Equal(counts.Removing, tc.removes) {
				t.Errorf("%s: the rows name %d browsers with a removal, want %d.",
					tc.step, len(counts.Removing), len(tc.removes))
			}
			l.require(tc.step, profileDefault, jarHeadless, betaSite, tc.want)
			l.require(tc.step, profileDefault, jarDesktop, alphaSite, jarState{siteRemoving, chromeOne})
		}
	})
}

// activeImport is the import of all sites with an active sync.
func activeImport(row LoginImport) (*LoginImport, error) {
	row.Source, row.AllSites, row.KeepInSync, row.State = "chrome", true, true, browserdata.LoginImportActive
	return &row, nil
}

func (l *loginLab) importNamed(profile string, set ...LoginSiteCookies) LoginApplyResult {
	l.t.Helper()
	return l.apply(LoginChange{Targets: []string{profile}, Kind: LoginChangeImportNamed, Set: set})
}

func TestImportedLoginBrowser(t *testing.T) {
	t.Parallel()
	t.Run("Should give the logins again after a browser crash with two pages", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		jar := l.jar(profileDefault, jarHeadless)
		tab := l.open(profileDefault, jarHeadless)
		l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		jar.put(testLogin(betaSite, ownOne), testLogin(gammaSite, ownOne))
		l.checkpointTab(tab)
		jar.put(testLogin(betaSite, ownTwo))
		jar.drop(gammaSite)
		l.kill()
		tab = l.open(profileDefault, jarHeadless)
		l.requireLoaded("crash", tab, map[string]string{alphaSite: chromeOne, betaSite: ownTwo})
	})
	t.Run("Should make the jar of a new browser process ready while an old page is open", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		jar := l.jar(profileDefault, jarHeadless)
		jar.deaf = true
		old := l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		jar.end()
		jar.deaf = false
		tab := l.open(profileDefault, jarHeadless)
		l.requireLoaded("new process", tab, map[string]string{alphaSite: chromeOne})
		if result := l.sync(profileDefault, chromeLogin(alphaSite, chromeTwo)); len(result.Failed) != 0 {
			t.Errorf("The sync names %d failed browsers.", len(result.Failed))
		}
		l.require("sync", profileDefault, jarHeadless, alphaSite, jarState{siteImported, chromeTwo})
		l.requireRecord("sync", profileDefault, alphaSite, chromeTwo)
		l.close(old)
	})
	t.Run("Should fill an empty browser with both kinds of logins after a failed start", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		jar := l.jar(profileDefault, jarHeadless)
		tab := l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		jar.put(testLogin(betaSite, ownOne))
		l.close(tab)
		jar.end()
		if !maps.Equal(jar.logins(), map[string]string{betaSite: ownOne}) {
			t.Error("The file of the browser does not have only the login of the operator.")
		}
		jar.drop(betaSite)
		jar.refuse(0)
		_, err := l.m.Open(l.ctx, l.actor, OpenRequest{Runtime: RuntimeHeadless})
		if err == nil {
			t.Fatal("The page opened without its checkpoint.")
		}
		jar.refuse(-1)
		tab = l.open(profileDefault, jarHeadless)
		l.requireLoaded("new tab", tab, map[string]string{alphaSite: chromeOne, betaSite: ownOne})
	})
	t.Run("Should prefer the record over the file of a closed browser", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		l.seed(profileDefault, alphaSite, map[LoginRuntime]jarState{
			jarHeadless: {siteImported, chromeOne},
		}, chromeTwo)
		l.jar(profileDefault, jarHeadless).put(testLogin(betaSite, ownOne))
		l.importNamed(profileDefault, chromeLogin(betaSite, chromeOne))
		tab := l.open(profileDefault, jarHeadless)
		l.requireLoaded("start", tab, map[string]string{alphaSite: chromeTwo, betaSite: chromeOne})
	})
	t.Run("Should keep a sign-in with a locked key until the unlock", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		jar := l.jar(profileDefault, jarHeadless)
		tab := l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		l.close(tab)
		l.restart()
		l.key.set(LoginKeyLocked)
		tab = l.open(profileDefault, jarHeadless)
		jar.put(testLogin(alphaSite, ownOne))
		l.close(tab)
		jar.end()
		tab = l.open(profileDefault, jarHeadless)
		l.requireLoaded("idle stop", tab, map[string]string{alphaSite: ownOne})
		l.key.set(LoginKeyReady)
		l.checkpointTab(tab)
		l.require("unlock", profileDefault, jarHeadless, alphaSite, jarState{siteImported, chromeOne})
	})
	t.Run("Should take the logins out of a headless browser without its protection", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		jar := l.jar(profileDefault, jarHeadless)
		tab := l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		l.expose(jarHeadless, true)
		l.checkpointTab(tab)
		l.require("exposed", profileDefault, jarHeadless, alphaSite, jarState{status: siteWaiting})
		l.expose(jarHeadless, false)
		l.checkpointTab(tab)
		l.require("protected", profileDefault, jarHeadless, alphaSite, jarState{siteImported, chromeOne})
		l.close(tab)
		jar.end()
		l.expose(jarHeadless, true)
		tab = l.open(profileDefault, jarHeadless)
		l.requireLoaded("exposed start", tab, map[string]string{})
		jar.put(testLogin(alphaSite, ownOne))
		l.close(tab)
		jar.end()
		tab = l.open(profileDefault, jarHeadless)
		l.requireLoaded("idle stop", tab, map[string]string{alphaSite: ownOne})
		l.expose(jarHeadless, false)
		l.checkpointTab(tab)
		l.require("protected again", profileDefault, jarHeadless, alphaSite, jarState{siteKept, ownOne})
	})
	t.Run("Should change nothing in a desktop browser without its protection", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		tab := l.open(profileDefault, jarDesktop)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		l.expose(jarDesktop, true)
		result := l.sync(profileDefault, chromeLogin(alphaSite, chromeTwo))
		if !slices.Equal(result.Failed, []LoginJar{{BrowserProfile: profileDefault, Runtime: jarDesktop}}) {
			t.Errorf("The sync names %d failed browsers.", len(result.Failed))
		}
		l.require("exposed", profileDefault, jarDesktop, alphaSite, jarState{siteImported, chromeOne})
		l.expose(jarDesktop, false)
		l.checkpointTab(tab)
		l.require("protected", profileDefault, jarDesktop, alphaSite, jarState{siteImported, chromeTwo})
	})
	t.Run("Should delete a cookie after its real expiry", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		tab := l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		live, err := l.m.lookup(l.ctx, l.actor, tab)
		requireOK(t, err)
		live.lease.mu.Lock()
		live.lease.logins.held[alphaSite].cookies[0].Expires = 1
		live.lease.mu.Unlock()
		l.checkpointTab(tab)
		l.require("expiry", profileDefault, jarHeadless, alphaSite, jarState{status: siteImported})
		l.requireRecord("expiry", profileDefault, alphaSite, "")
		l.restart()
		l.requireLoaded("restart", l.open(profileDefault, jarHeadless), map[string]string{})
	})
	t.Run("Should keep a sign-out on an imported site", func(t *testing.T) {
		t.Parallel()
		for _, runtime := range []LoginRuntime{jarDesktop, jarHeadless} {
			l := newLoginLab(t)
			tab := l.open(profileDefault, runtime)
			l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
			l.jar(profileDefault, runtime).drop(alphaSite)
			l.close(tab)
			l.restart()
			l.requireLoaded("sign-out", l.open(profileDefault, runtime), map[string]string{})
			l.requireRecord("sign-out", profileDefault, alphaSite, "")
		}
	})
	for _, tc := range []struct {
		name         string
		left, accept int
		end          func(*loginLab, string)
	}{
		{
			name: "Should take a renewed cookie out of the file when the last page closes", left: -1, accept: -1,
			end: func(l *loginLab, tab string) { l.close(tab) },
		},
		{
			name: "Should take a renewed cookie out of the file when the daemon stops", left: -1, accept: -1,
			end: func(l *loginLab, _ string) { l.stop(); l.start() },
		},
		{
			name: "Should take a renewed cookie out of the file after the browser refused it", left: -1, accept: 0,
			end: func(l *loginLab, tab string) {
				l.close(tab)
				l.requireRenewedInFile()
				l.jar(profileDefault, jarHeadless).refuse(-1)
				requireOK(l.t, l.m.Sweep(l.ctx, time.Now()))
			},
		},
		{
			name: "Should take a renewed cookie out of the file for a canceled stop of the daemon", left: -1, accept: 0,
			end: func(l *loginLab, tab string) {
				l.close(tab)
				l.requireRenewedInFile()
				l.jar(profileDefault, jarHeadless).refuse(-1)
				ctx, cancel := context.WithCancel(l.ctx)
				cancel()
				requireOK(l.t, l.m.Shutdown(ctx))
				l.start()
			},
		},
		{
			name: "Should take a renewed cookie out of the file only after the record has it", left: 0, accept: -1,
			end: func(l *loginLab, tab string) {
				l.close(tab)
				l.requireRenewedInFile()
				l.requireRecord("store failure", profileDefault, alphaSite, chromeOne)
				l.store.left.Store(-1)
				l.stop()
				l.start()
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l := newLoginLab(t)
			jar := l.jar(profileDefault, jarHeadless)
			tab := l.open(profileDefault, jarHeadless)
			l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
			renewed := testLogin(alphaSite, chromeTwo)
			renewed.Expires = renewedExpiry
			jar.put(renewed, testLogin(betaSite, ownOne))
			l.store.left.Store(int64(tc.left))
			jar.refuse(tc.accept)
			tc.end(l, tab)
			if jar.cookie(alphaSite, "sid").Expires != inMemory {
				t.Error("The browser can write the imported login to its file.")
			}
			if jar.cookie(betaSite, "sid").Expires != loginExpiry {
				t.Error("The login of the operator lost its expiry.")
			}
			cookies, _ := l.record(profileDefault, alphaSite)
			if len(cookies) != 1 || cookies[0].Value != chromeTwo || cookies[0].Expires != renewedExpiry {
				t.Error("The record does not have the renewed login.")
			}
			l.restart()
			l.requireLoaded("desktop", l.open(profileDefault, jarDesktop),
				map[string]string{alphaSite: chromeTwo, betaSite: ownOne})
			if l.jar(profileDefault, jarDesktop).cookie(alphaSite, "sid").Expires != renewedExpiry {
				t.Error("The desktop browser does not have the new expiry.")
			}
		})
	}
	t.Run("Should stop to change a site after a sign-in in the headless browser", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		tab := l.open(profileDefault, jarDesktop)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		l.close(tab)
		tab = l.open(profileDefault, jarHeadless)
		l.signIn(tab, alphaSite, LoginCompletedByImport)
		l.require("import", profileDefault, jarHeadless, alphaSite, jarState{siteImported, chromeOne})
		l.jar(profileDefault, jarHeadless).put(testLogin(alphaSite, ownOne))
		l.signIn(tab, alphaSite, LoginCompletedByOperator)
		l.require("sign-in", profileDefault, jarHeadless, alphaSite, jarState{siteExcluded, ownOne})
		l.require("sign-in", profileDefault, jarDesktop, alphaSite, jarState{siteImported, chromeOne})
		l.requireRecord("sign-in", profileDefault, alphaSite, "")
		if l.checkpoint(profileDefault)[alphaSite] != ownOne {
			t.Error("The checkpoint does not have the login of the operator.")
		}
		if result := l.sync(profileDefault, chromeLogin(alphaSite, chromeTwo)); result.Sites != 0 {
			t.Errorf("A sync changed %d sites after the sign-in.", result.Sites)
		}
		l.close(tab)
		l.requireLoaded("desktop", l.open(profileDefault, jarDesktop), map[string]string{alphaSite: chromeOne})
	})
	t.Run("Should keep a sign-in request open until its sites leave the import", func(t *testing.T) { // IT-010
		t.Parallel()
		l := newLoginLab(t)
		tab := l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne), chromeLogin(betaSite, chromeOne))
		request := l.requestSignIn(tab, alphaSite)
		l.jar(profileDefault, jarHeadless).put(testLogin(alphaSite, ownOne), testLogin(betaSite, ownOne))
		l.show(tab, betaSite)
		l.store.left.Store(0)
		if err := l.finishSignIn(tab, request); err == nil {
			t.Error("The operator did not see the failure.")
		}
		l.store.left.Store(-1)
		record, err := l.m.cfg.Login.state.handoff.Get(l.ctx, l.actor, tab, request)
		requireOK(t, err)
		view, err := l.m.Get(l.ctx, l.actor, tab)
		requireOK(t, err)
		if record.Status != loginPending || view.Control.LoginReqID != request ||
			view.Control.Owner != l.actor.OwnerKey() {
			t.Errorf("request after a failure = %q, control = %+v", record.Status, view.Control)
		}
		// The page moves to a third site before the operator tries again.
		l.show(tab, gammaSite)
		requireOK(t, l.finishSignIn(tab, request))
		result := l.sync(profileDefault, chromeLogin(alphaSite, chromeTwo), chromeLogin(betaSite, chromeTwo))
		if result.Sites != 0 {
			t.Errorf("A sync changed %d sites after the sign-in.", result.Sites)
		}
		for _, site := range []string{alphaSite, betaSite} {
			l.require("sync", profileDefault, jarHeadless, site, jarState{siteExcluded, ownOne})
			l.requireRecord("sync", profileDefault, site, "")
		}
	})
	t.Run("Should take the import out of the headless browser after a sign-in in the desktop app", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		tab := l.open(profileDefault, jarHeadless)
		l.importAll(profileDefault, chromeLogin(alphaSite, chromeOne))
		l.close(tab)
		l.importAll(profileDefault, chromeLogin(betaSite, chromeOne))
		tab = l.open(profileDefault, jarDesktop)
		l.jar(profileDefault, jarDesktop).put(testLogin(alphaSite, ownOne), testLogin(betaSite, ownOne))
		for _, site := range []string{alphaSite, betaSite} {
			l.signIn(tab, site, LoginCompletedByOperator)
			l.require("sign-in", profileDefault, jarDesktop, site, jarState{siteExcluded, ownOne})
			l.requireRecord("sign-in", profileDefault, site, "")
		}
		if got := l.status(profileDefault, jarHeadless, alphaSite); got != siteRemoving {
			t.Errorf("status of the imported headless site = %q, want %q", got, siteRemoving)
		}
		if got := l.status(profileDefault, jarHeadless, betaSite); got != siteExcluded {
			t.Errorf("status of the waiting headless site = %q, want %q", got, siteExcluded)
		}
		l.close(tab)
		tab = l.open(profileDefault, jarHeadless)
		if _, ok := l.page(tab).loadedLogins()[alphaSite]; ok {
			t.Error("The headless browser loaded a page with the old import.")
		}
		l.require("headless", profileDefault, jarHeadless, alphaSite, jarState{})
	})
}

// requireRenewedInFile proves that a failure at the last close did not delete the only copy of a renewed login.
func (l *loginLab) requireRenewedInFile() {
	l.t.Helper()
	c := l.jar(profileDefault, jarHeadless).cookie(alphaSite, "sid")
	if c.Value != chromeTwo || c.Expires != renewedExpiry {
		l.t.Error("A failure changed the renewed login in the browser.")
	}
}

// slowJar is a headless jar that refuses the last step of its logins after slowJarTime.
type slowJar struct{ testJarClient }

const slowJarTime = 1500 * time.Millisecond

func (slowJar) ExportCookies(ctx context.Context) ([]Cookie, error) {
	select {
	case <-time.After(slowJarTime):
		return nil, os.ErrDeadlineExceeded
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// slowPurge is a catalog with a purge that does not end before the test closes a channel.
type slowPurge struct {
	ProfileCatalog
	started, end chan struct{}
}

func (p slowPurge) FinishHeadlessPurge(ctx context.Context, profile, id string) error {
	close(p.started)
	<-p.end
	return p.ProfileCatalog.FinishHeadlessPurge(ctx, profile, id)
}

func TestImportedLoginShutdown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// left is the time until the deadline of the caller. Zero is a canceled caller with no deadline.
		left, want time.Duration
		// hold starts another step that does not end before the shutdown.
		hold func(*testing.T, *Manager, *ProfileLease) (release func())
		// unknown says that the step also holds the list of the leases.
		unknown bool
	}{
		{
			name: "Should give two slow jars the deadline of the caller", left: 3 * time.Second,
			want: 2 * time.Second,
		},
		{
			name: "Should give two slow jars a short time after the deadline of the caller", left: -time.Second,
			want: 500 * time.Millisecond,
		},
		{
			name: "Should not wait after the deadline for a step that holds a jar", left: 3 * time.Second,
			want: 2 * time.Second,
			hold: func(_ *testing.T, _ *Manager, l *ProfileLease) func() {
				l.mu.Lock()
				return l.mu.Unlock
			},
		},
		{
			name: "Should not pass a short deadline of the caller", left: 100 * time.Millisecond,
			want: 100 * time.Millisecond,
			hold: func(_ *testing.T, _ *Manager, l *ProfileLease) func() {
				l.mu.Lock()
				return l.mu.Unlock
			},
		},
		{
			name: "Should not wait after the fixed limit for a step that holds a jar", want: 30 * time.Second,
			hold: func(_ *testing.T, _ *Manager, l *ProfileLease) func() {
				l.mu.Lock()
				return l.mu.Unlock
			},
		},
		{
			name: "Should not wait after the deadline for a runtime operation", left: 3 * time.Second,
			want: 2 * time.Second,
			hold: func(t *testing.T, m *Manager, _ *ProfileLease) func() {
				t.Helper()
				gate := m.cfg.Runtime.state.gate
				requireOK(t, gate.RLock(t.Context()))
				return gate.RUnlock
			},
		},
		{
			name: "Should not wait after the deadline for the list of the leases", left: 3 * time.Second,
			want: 2 * time.Second, unknown: true,
			hold: func(t *testing.T, m *Manager, _ *ProfileLease) func() {
				t.Helper()
				s := m.cfg.Runtime.state
				requireOK(t, s.gate.Lock(t.Context()))
				s.leases.mu.Lock()
				return func() {
					s.leases.mu.Unlock()
					s.gate.Unlock()
				}
			},
		},
		{
			name: "Should not wait after the deadline for the close of a page", left: 3 * time.Second,
			want: 2 * time.Second,
			hold: func(_ *testing.T, m *Manager, _ *ProfileLease) func() {
				closed := make(chan struct{})
				m.cleanup.Go(func() { <-closed })
				return func() { close(closed) }
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// The shutdown saves the open tab. The database stays outside the fake clock.
			base, _, op, _ := loginService(t)
			synctest.Test(t, func(t *testing.T) {
				jar := slowJar{testJarClient{jar: &testJar{runtime: jarHeadless}, process: make(chan struct{})}}
				m := NewService(&ServiceConfig{
					Database:    base.cfg.Database,
					OpenIdleJar: func(headless.Profile) (IdleJar, bool) { return jar, true },
				})
				lease := func(profile string) *ProfileLease {
					l, err := m.cfg.Runtime.state.leases.For(ProcessKey{op.ProfileID, profile}, 1)
					requireOK(t, err)
					l.logins = newLoginJar(RuntimeHeadless, jar)
					l.logins.held[alphaSite] = heldLogin{}
					return l
				}
				// The first jar has an open page. The last page of the second jar closed before.
				open, closed := lease(profileDefault), lease(profileAgents)
				closed.idle = closed.logins
				tab := m.newLiveTab(op, "tab", OpenRequest{Runtime: RuntimeHeadless, BrowserProfile: profileDefault})
				page := &servicePage{}
				tab.driver, tab.control, tab.lease = page, NewSessionControl(page), open
				tab.media.life, tab.cancel = context.WithCancel(t.Context())
				tab.watchDone = tab.media.life.Done()
				tab.ready, tab.opening = true, false
				m.tabs[tab.id] = tab
				requireOK(t, m.persist(t.Context(), tab, saveNewTab))
				_, err := open.Acquire(tab.pageKey(), RuntimeHeadless, false)
				requireOK(t, err)
				release := func() {}
				if tc.hold != nil {
					release = tc.hold(t, m, open)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.left == 0 {
					cancel()
				} else {
					ctx, cancel = context.WithTimeout(ctx, tc.left)
					defer cancel()
				}
				start := time.Now()
				err = m.Shutdown(ctx)
				if elapsed := time.Since(start); elapsed != tc.want {
					t.Errorf("Shutdown time = %v, want %v", elapsed, tc.want)
				}
				if err != nil && !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("Shutdown error = %v, want only the deadline", err)
				}
				got, known := m.cfg.Runtime.state.leases.openLogins()
				if known == tc.unknown || known && got != 2 {
					t.Errorf("open jars = %d, known = %t, want 2 jars, known = %t", got, known, !tc.unknown)
				}
				if !page.isClosed() {
					t.Error("The shutdown did not close the driver of the page.")
				}
				release()
				start = time.Now()
				requireOK(t, m.Shutdown(t.Context()))
				if elapsed := time.Since(start); elapsed != 0 {
					t.Errorf("Second shutdown time = %v, want 0", elapsed)
				}
			})
		})
	}
	t.Run("Should not wait after the deadline for the purge of a cleared browser profile", func(t *testing.T) {
		t.Parallel()
		l := newLoginLab(t)
		l.importAll(profileAgents, chromeLogin(alphaSite, chromeOne))
		purge := slowPurge{l.m.cfg.Runtime.Catalog, make(chan struct{}), make(chan struct{})}
		l.m.cfg.Runtime.Catalog = purge
		cleared, stopped := make(chan error, 1), make(chan error, 1)
		go func() { cleared <- l.m.ClearProfile(l.ctx, l.actor, profileAgents) }()
		select {
		case <-purge.started:
		case err := <-cleared:
			t.Fatal("The clear ended before its purge:", err)
		}
		ctx, cancel := context.WithTimeout(l.ctx, 100*time.Millisecond)
		defer cancel()
		go func() { stopped <- l.m.Shutdown(ctx) }()
		select {
		case err := <-stopped:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Shutdown error = %v, want the deadline", err)
			}
			if _, known := l.m.cfg.Runtime.state.leases.openLogins(); !known {
				t.Error("The purge holds the list of the leases.")
			}
		case <-time.After(5 * time.Second):
			t.Error("The shutdown waited for the purge.")
		}
		close(purge.end)
		requireOK(t, <-cleared)
	})
}
