package importer

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/cookiesite"
	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/macsec/macsectest"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const (
	testProfile     = "profile-1"
	testSourceID    = "Default"
	testSourceName  = "Source person"
	testOtherSource = "Profile 2"
	testCookieName  = "synthetic-cookie"
)

var (
	testChromeKey = macsec.Item{Service: "test chrome", Account: "test"}
	testDiaKey    = macsec.Item{Service: "test dia", Account: "test"}
	testRecordKey = macsec.Item{Service: "test records", Account: "test"}

	testWindow   = Caller{Kind: CallerOperator, ProfileID: testProfile, AppWindow: true, ID: "window-1"}
	testOperator = Caller{Kind: CallerOperator, ProfileID: testProfile, ID: "operator"}
	testAgent    = Caller{Kind: CallerAgent, ProfileID: testProfile, ID: "session-1"}
)

// testHome is a service with a real database and a real Keychain queue. The source, the jars and the sign-in
// requests are fakes.
type testHome struct {
	service *Service
	source  *testSource
	// dia is not installed until a test needs a second browser.
	dia      *testSource
	keychain *macsectest.Backend
	jars     *testJars
	signIns  *testSignIns
	key      *testKey
	gate     *testGate
	logins   *globaldb.BrowserLogins
	log      *testLog
	// known is the memory of the sync loop between two calls of tick.
	known map[string]*syncMemory

	mu      sync.Mutex
	at      time.Time
	enabled bool
	granted map[string]bool
	events  []Event
}

// newTestHome has a source with one profile. Each macOS prompt gets the answer.
func newTestHome(t *testing.T, answer macsectest.Answer) *testHome {
	t.Helper()
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "global.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Errorf("close the database: %v", err)
		}
	})
	keychain := macsectest.New()
	keychain.AddForeign(testChromeKey, []byte("synthetic-chrome-key"))
	keychain.AddForeign(testDiaKey, []byte("synthetic-dia-key"))
	if err := keychain.Create(testRecordKey, []byte("synthetic-record-key")); err != nil {
		t.Fatal(err)
	}
	keychain.SetAnswer(func(macsec.Item) macsectest.Answer { return answer })
	system := macsec.New(keychain)
	logins := &globaldb.BrowserLogins{DB: db.DB(), ReadDB: db.ReadDB()}
	h := &testHome{
		source:   newTestSource(system, testChromeKey, true),
		dia:      newTestSource(system, testDiaKey, false),
		keychain: keychain,
		jars:     &testJars{store: logins, catalog: &globaldb.BrowserCatalog{DB: db.DB()}},
		signIns:  &testSignIns{},
		key:      &testKey{keychain: system, state: browser.LoginKeyReady},
		gate:     &testGate{},
		logins:   logins,
		log:      &testLog{},
		known:    make(map[string]*syncMemory),
		at:       time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
		enabled:  true,
		granted:  make(map[string]bool),
	}
	h.start(t)
	return h
}

// start runs a new daemon process on the same data.
func (h *testHome) start(t *testing.T) {
	t.Helper()
	service := New(t.Context(), Config{
		Sources: map[string]Source{SourceChrome: h.source, SourceDia: h.dia}, Records: h.logins, Destinations: h.jars,
		SignIns: h.signIns, RecordKey: h.key, Gate: h.gate, KeyAnswer: h,
		Enabled: func() bool {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.enabled
		},
		Report: func(_ context.Context, event Event) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.events = append(h.events, event)
		},
		Logger: slog.New(slog.NewTextHandler(h.log, nil)),
	})
	service.now = func() time.Time {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.at
	}
	h.service, h.known = service, make(map[string]*syncMemory)
	t.Cleanup(func() { h.stop(t, service) })
}

func (h *testHome) stop(t *testing.T, service *Service) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 10*time.Second)
	defer cancel()
	if err := service.Close(ctx); err != nil {
		t.Errorf("close the service: %v", err)
	}
}

func (h *testHome) KeyGranted(_ context.Context, source string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.granted[source], nil
}

func (h *testHome) SetKeyGranted(_ context.Context, source string, granted bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.granted[source] = granted
	return nil
}

func (h *testHome) enable(enabled bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.enabled = enabled
}

func (h *testHome) advance(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.at = h.at.Add(d)
}

func (h *testHome) reported() []Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.events)
}

// tick runs one check of the sync loop, without its timer.
func (h *testHome) tick(t *testing.T) {
	t.Helper()
	h.service.syncActive(t.Context(), h.known)
}

func (h *testHome) row(t *testing.T) browserdata.LoginImport {
	t.Helper()
	row, err := h.logins.LoginImport(t.Context(), testProfile)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

// records returns the source and the login of each stored record, by browser profile and site.
func (h *testHome) records(t *testing.T) map[string]map[string]string {
	t.Helper()
	state, err := h.logins.LoginState(t.Context(), testProfile)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]map[string]string)
	for id, rows := range state.Profiles {
		out[id] = make(map[string]string)
		for _, record := range rows.Records {
			out[id][record.Site] = record.SourceProfile + ": " + string(record.Fingerprint)
		}
	}
	return out
}

func (h *testHome) status(t *testing.T) LoginImportStatus {
	t.Helper()
	status, err := h.service.Status(t.Context(), testWindow)
	if err != nil {
		t.Fatal(err)
	}
	return status
}

// finish waits for the running operation, then it reads the result of operationID.
func (h *testHome) finish(t *testing.T, operationID string) LoginImportOperation {
	t.Helper()
	h.service.workers.Wait()
	operation, err := h.service.Operation(t.Context(), testWindow, operationID)
	if err != nil {
		t.Fatal(err)
	}
	return operation
}

// run starts an import from an app window and returns its result.
func (h *testHome) run(t *testing.T, request LoginImportRequest) LoginImportOperation {
	t.Helper()
	status, err := h.service.Import(t.Context(), testWindow, request)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != StateImporting || status.OperationID == "" {
		t.Fatalf("started import = %+v, want importing with an operation", status)
	}
	return h.finish(t, status.OperationID)
}

// importAll imports every site and fails the test if the import fails.
func (h *testHome) importAll(t *testing.T) {
	t.Helper()
	if operation := h.run(t, everySite()); operation.Result != OperationDone {
		t.Fatalf("import = %+v, want done", operation)
	}
}

func everySite() LoginImportRequest {
	return LoginImportRequest{SourceProfile: testSourceID, PromptAnnounced: true}
}

// holdPrompt keeps the next macOS prompt open until release runs. opened gets one value for each prompt.
func (h *testHome) holdPrompt(t *testing.T, answer macsectest.Answer) (opened <-chan struct{}, release func()) {
	t.Helper()
	open, closed := make(chan struct{}, 8), make(chan struct{})
	h.keychain.SetAnswer(func(macsec.Item) macsectest.Answer {
		open <- struct{}{}
		<-closed
		return answer
	})
	release = sync.OnceFunc(func() { close(closed) })
	t.Cleanup(release)
	return open, release
}

func waitForPrompt(t *testing.T, opened <-chan struct{}) {
	t.Helper()
	select {
	case <-opened:
	case <-time.After(10 * time.Second):
		t.Fatal("macOS opened no prompt")
	}
}

func requireCode(t *testing.T, err error, want browser.ErrorCode) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Fatalf("error = %v, want none", err)
		}
		return
	}
	if got, ok := errors.AsType[*browser.Error](err); !ok || got.Code != want {
		t.Fatalf("error = %v, want the code %s", err, want)
	}
}

func requireFailure(t *testing.T, operation LoginImportOperation, want browser.ErrorCode) {
	t.Helper()
	if operation.Result != OperationFailed || operation.Error == nil || operation.Error.Code != want {
		t.Fatalf("operation = %+v, error = %+v, want failed with %s", operation, operation.Error, want)
	}
}

// testSource is the folder of a browser in memory. Its key is in the test Keychain.
type testSource struct {
	keychain macsec.Keychain
	key      macsec.Item

	mu        sync.Mutex
	installed bool
	profiles  []SourceProfile
	// cookies has the value of the only cookie of each host, per source profile.
	cookies map[string]map[string]string
	version int
	// fail stops each read of the folder.
	fail error
	// reading runs before each read of the key.
	reading func()
	reads   int
}

var _ Source = (*testSource)(nil)

func newTestSource(keychain macsec.Keychain, key macsec.Item, installed bool) *testSource {
	return &testSource{
		keychain: keychain, key: key, installed: installed,
		profiles: []SourceProfile{{ID: testSourceID, Name: testSourceName, LastUsed: true}},
		cookies:  make(map[string]map[string]string),
	}
}

func (s *testSource) install() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.installed = true
}

// put changes the login of one host in the first source profile.
func (s *testSource) put(host, value string) { s.putIn(testSourceID, host, value) }

func (s *testSource) putIn(profile, host, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cookies[profile] == nil {
		s.cookies[profile] = make(map[string]string)
	}
	s.cookies[profile][host] = value
	s.version++
}

func (s *testSource) setFailure(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = err
}

// decryptions counts the calls that read cookies.
func (s *testSource) decryptions() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

func (s *testSource) Installed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.installed
}

func (s *testSource) Profiles(context.Context) ([]SourceProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.profiles), s.fail
}

// load groups the cookies by site. The fingerprint is the list of the values.
func (s *testSource) load(profile string) (map[string]*browser.LoginSiteCookies, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return nil, "", s.fail
	}
	if !slices.ContainsFunc(s.profiles, func(p SourceProfile) bool { return p.ID == profile }) {
		return nil, "", ErrSourceMissing
	}
	hosts := make([]string, 0, len(s.cookies[profile]))
	for host := range s.cookies[profile] {
		hosts = append(hosts, host)
	}
	slices.Sort(hosts)
	sites := make(map[string]*browser.LoginSiteCookies)
	for _, host := range hosts {
		site, value := cookiesite.Of(host), s.cookies[profile][host]
		if sites[site] == nil {
			sites[site] = &browser.LoginSiteCookies{Site: site}
		}
		sites[site].Cookies = append(sites[site].Cookies, browser.Cookie{
			Name: testCookieName, Value: value, Domain: host, Path: "/", Session: true,
		})
		sites[site].Fingerprint = append(sites[site].Fingerprint, host+"="+value+";"...)
	}
	return sites, strconv.Itoa(s.version), nil
}

func (s *testSource) Sites(_ context.Context, profile string) ([]Site, error) {
	groups, _, err := s.load(profile)
	if err != nil {
		return nil, err
	}
	if len(groups) == 0 {
		return nil, ErrSourceEmpty
	}
	sites := make([]Site, 0, len(groups))
	for site, login := range groups {
		sites = append(sites, Site{Site: site, CookieCount: len(login.Cookies)})
	}
	slices.SortFunc(sites, func(a, b Site) int { return bytes.Compare([]byte(a.Site), []byte(b.Site)) })
	return sites, nil
}

func (s *testSource) Changed(_ context.Context, profile string, prev SourceState) (SourceState, []string, error) {
	groups, version, err := s.load(profile)
	if err != nil || version == prev.Version {
		return prev, nil, err
	}
	state, changed := SourceState{Version: version, Sites: make(map[string][]byte)}, []string(nil)
	for site, login := range groups {
		state.Sites[site] = login.Fingerprint
		if !bytes.Equal(prev.Sites[site], login.Fingerprint) {
			changed = append(changed, site)
		}
	}
	slices.Sort(changed)
	return state, changed, nil
}

func (s *testSource) Cookies(
	ctx context.Context,
	profile string,
	sites []string,
	access KeyAccess,
) ([]browser.LoginSiteCookies, error) {
	s.mu.Lock()
	s.reads++
	s.mu.Unlock()
	groups, _, err := s.load(profile)
	if err != nil {
		return nil, err
	}
	var logins []browser.LoginSiteCookies
	for site, login := range groups {
		if sites == nil || slices.Contains(sites, site) {
			logins = append(logins, *login)
		}
	}
	if len(logins) == 0 {
		if sites == nil {
			return nil, ErrSourceEmpty
		}
		return nil, nil
	}
	slices.SortFunc(logins, func(a, b browser.LoginSiteCookies) int {
		return bytes.Compare([]byte(a.Site), []byte(b.Site))
	})
	if err := s.ProbeKey(ctx, access); err != nil {
		return nil, err
	}
	return logins, nil
}

func (s *testSource) ProbeKey(ctx context.Context, access KeyAccess) error {
	s.mu.Lock()
	reading := s.reading
	s.mu.Unlock()
	if reading != nil {
		reading()
	}
	read := s.keychain.ReadSilent
	if access == KeyInteractive {
		read = s.keychain.ReadInteractive
	}
	_, err := read(ctx, s.key)
	switch {
	case errors.Is(err, macsec.ErrInteractionRequired):
		return fmt.Errorf("%w: %w", ErrPromptRequired, err)
	case errors.Is(err, macsec.ErrDenied):
		return fmt.Errorf("%w: %w", ErrKeyDenied, err)
	case errors.Is(err, macsec.ErrLocked), errors.Is(err, macsec.ErrBusy):
		return fmt.Errorf("%w: %w", ErrKeyUnavailable, err)
	}
	return err
}

// testJars stores each change in the real database. No jar is open, unless a test names it in failed.
type testJars struct {
	store   *globaldb.BrowserLogins
	catalog *globaldb.BrowserCatalog

	mu      sync.Mutex
	applied []browser.LoginChange
	failed  []browser.LoginJar
}

var _ Destinations = (*testJars)(nil)

// changes returns each change that is durable.
func (j *testJars) changes() []browser.LoginChange {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.applied)
}

// setFailed names the open jars that do not take the next changes.
func (j *testJars) setFailed(jars ...browser.LoginJar) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.failed = jars
}

func (j *testJars) ApplyLogins(
	ctx context.Context,
	profileID string,
	change browser.LoginChange,
) (browser.LoginApplyResult, error) {
	j.mu.Lock()
	failed := slices.Clone(j.failed)
	j.mu.Unlock()
	if err := j.create(ctx, profileID, change.Targets); err != nil {
		return browser.LoginApplyResult{}, err
	}
	changed := make(map[string]bool)
	err := j.store.UpdateLogins(ctx, profileID, change.Targets, func(
		state browserdata.LoginState,
	) (browserdata.LoginUpdate, error) {
		clear(changed)
		update := browserdata.LoginUpdate{Profiles: make(map[string]browserdata.LoginWrites)}
		if change.Import != nil {
			var err error
			if update.Import, err = change.Import(state.Import); err != nil {
				return browserdata.LoginUpdate{}, err
			}
		}
		for id, rows := range state.Profiles {
			update.Profiles[id] = planTestLogins(id, rows, change, failed, changed)
		}
		return update, nil
	})
	if err != nil {
		return browser.LoginApplyResult{}, err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.applied = append(j.applied, change)
	return browser.LoginApplyResult{Sites: len(changed), Failed: failed}, nil
}

func (j *testJars) create(ctx context.Context, profileID string, ids []string) error {
	existing, err := j.catalog.ListBrowserProfiles(ctx, profileID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if slices.ContainsFunc(existing, func(p browserdata.BrowserProfile) bool { return p.ID == id }) {
			continue
		}
		if err := j.catalog.InsertBrowserProfile(ctx, browserdata.BrowserProfile{
			ProfileID: profileID, ID: id, Name: id, PartitionHash: profileID + "-" + id,
		}); err != nil {
			return err
		}
	}
	return nil
}

func planTestLogins(
	id string,
	rows browserdata.LoginRows,
	change browser.LoginChange,
	failed []browser.LoginJar,
	changed map[string]bool,
) browserdata.LoginWrites {
	writes := browserdata.LoginWrites{Generation: rows.Generation}
	records := make(map[string]browserdata.LoginRecord)
	for _, record := range rows.Records {
		records[record.Site] = record
		if change.RemoveAll {
			writes.DropRecords = append(writes.DropRecords, record.Site)
		}
	}
	for _, site := range rows.Sites {
		if !change.RemoveAll && (!change.Outstanding || site.Status != browserdata.LoginSiteRemoving) {
			continue
		}
		stays := slices.Contains(failed, browser.LoginJar{BrowserProfile: id, Runtime: site.Runtime})
		if change.RemoveAll || !stays {
			changed[site.Site] = true
		}
		if !stays {
			writes.DropSites = append(writes.DropSites, site)
			continue
		}
		site.Status = browserdata.LoginSiteRemoving
		writes.PutSites = append(writes.PutSites, site)
	}
	for _, login := range change.Set {
		old, known := records[login.Site]
		if change.Kind == browser.LoginChangeSync {
			named := !slices.Contains(destinationProfiles(), id)
			if !known && (named || !change.AddSites) || known && named && old.SourceProfile != change.SourceProfile {
				continue
			}
		}
		changed[login.Site] = true
		writes.PutRecords = append(writes.PutRecords, browserdata.LoginRecordWrite{
			Site: login.Site, Expected: old.Revision, Revision: rand.Text(), Sealed: []byte("synthetic"),
			Fingerprint: login.Fingerprint, SourceProfile: change.SourceProfile,
		})
		writes.PutSites = append(writes.PutSites, browserdata.LoginSite{
			BrowserProfile: id, Runtime: browserdata.LoginRuntimeHeadless,
			Site: login.Site, Status: browserdata.LoginSiteImported,
		})
	}
	return writes
}

// replacedImport changes the import directly after its first read, as a different window can do.
type replacedImport struct {
	Records
	once    sync.Once
	replace func()
}

func (r *replacedImport) LoginImport(ctx context.Context, profileID string) (browserdata.LoginImport, error) {
	row, err := r.Records.LoginImport(ctx, profileID)
	r.once.Do(r.replace)
	return row, err
}

// testSignIns has one open sign-in request.
type testSignIns struct {
	mu        sync.Mutex
	target    browser.LoginImportTarget
	asked     []browser.Actor
	completed []string
}

var _ SignIns = (*testSignIns)(nil)

func (s *testSignIns) open(target browser.LoginImportTarget) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.target = target
}

func (s *testSignIns) completions() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.completed)
}

func (s *testSignIns) LoginImportTarget(
	_ context.Context, a browser.Actor, _, _ string,
) (browser.LoginImportTarget, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, a)
	return s.target, nil
}

func (s *testSignIns) CompleteLoginImport(_ context.Context, _ browser.Actor, _, requestID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.completed = append(s.completed, requestID)
	return nil
}

// testKey is the record key. It stays in memory after its first read, like the real one.
type testKey struct {
	keychain macsec.Keychain

	mu    sync.Mutex
	state browser.LoginKeyState
}

var _ RecordKey = (*testKey)(nil)

func (k *testKey) set(state browser.LoginKeyState) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.state = state
}

func (k *testKey) Known() browser.LoginKeyState {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.state
}

func (k *testKey) State(ctx context.Context) browser.LoginKeyState {
	if k.Known() == browser.LoginKeyLocked {
		if _, err := k.keychain.ReadSilent(ctx, testRecordKey); err == nil {
			k.set(browser.LoginKeyReady)
		}
	}
	return k.Known()
}

func (k *testKey) Prepare(ctx context.Context) error {
	if k.State(ctx) == browser.LoginKeyLocked {
		return browser.ErrLoginKeyLocked
	}
	// A lost key gets a new one.
	k.set(browser.LoginKeyReady)
	return nil
}

type testGate struct {
	mu      sync.Mutex
	code    browser.ErrorCode
	missing bool
}

var _ Gate = (*testGate)(nil)

func (g *testGate) set(code browser.ErrorCode, missing bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.code, g.missing = code, missing
}

func (g *testGate) Check(context.Context) browser.ErrorCode {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.code
}

func (g *testGate) ProtectionMissing() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.missing
}

type testLog struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *testLog) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(line)
}

func (l *testLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}
