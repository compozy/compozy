package browser

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

type wakeWaitContext struct {
	context.Context
	joined func()
}

func (c *wakeWaitContext) Done() <-chan struct{} {
	c.joined()
	return c.Context.Done()
}

type unloadTestPage struct {
	servicePage
	activity DesktopActivity
	err      error
}

func (p *unloadTestPage) DesktopClient() string     { return "desk" }
func (p *unloadTestPage) Supports(name string) bool { return name == "input_activity" }
func (p *unloadTestPage) LastInput(context.Context) (DesktopActivity, error) {
	return p.activity, p.err
}

type runtimeTestPage struct {
	servicePage
	cookies   []Cookie
	muteErr   error
	exportErr error
	onExport  func(context.Context)
	events    chan CDPEvent
	stopped   <-chan struct{}
	reject    bool
	runtime   RuntimeKind
}

func (p *runtimeTestPage) Runtime() RuntimeKind { return p.runtime }
func (p *runtimeTestPage) SetMuted(_ context.Context, muted bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.methods = append(p.methods, fmt.Sprintf("SetMuted(%t)", muted))
	return p.muteErr
}
func (p *runtimeTestPage) ExportCookies(ctx context.Context) ([]Cookie, error) {
	if p.onExport != nil {
		p.onExport(ctx)
	}
	return p.cookies, p.exportErr
}
func (p *runtimeTestPage) SubscribeEvents(ctx context.Context) (<-chan CDPEvent, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped == nil {
		p.stopped = ctx.Done()
	}
	return p.events, nil
}

func (p *runtimeTestPage) endEvents(t *testing.T) {
	t.Helper()
	p.mu.Lock()
	stopped := p.stopped
	p.mu.Unlock()
	close(p.events)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("The tab did not observe the driver crash.")
	}
}

type switchCheckpointStore struct {
	CookieCheckpointStore
	onCommit func()
}

type reopenProfileCatalog struct {
	ProfileCatalog
	afterRead func()
}

func (c reopenProfileCatalog) ListBrowserProfiles(
	ctx context.Context,
	profile string,
) ([]browserdata.BrowserProfile, error) {
	rows, err := c.ProfileCatalog.ListBrowserProfiles(ctx, profile)
	if err == nil {
		c.afterRead()
	}
	return rows, err
}

type runtimeCloseJournal struct{ serviceJournal }

func (j *runtimeCloseJournal) Record(
	ctx context.Context, a Actor, tab *TabSnapshot, values *RedactedValues, entry JournalEntry,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("missing journal write deadline")
	}
	return j.serviceJournal.Record(ctx, a, tab, values, entry)
}

func (s switchCheckpointStore) SaveCheckpoint(ctx context.Context, expected uint64, row CookieCheckpoint) error {
	if row.Generation > expected {
		s.onCommit()
	}
	return s.CookieCheckpointStore.SaveCheckpoint(ctx, expected, row)
}

func (p *runtimeTestPage) ImportCookies(_ context.Context, c []Cookie) (CookieImportReport, error) {
	if p.reject {
		return CookieImportReport{}, errors.New("cannot import cookies")
	}
	p.cookies = c
	return CookieImportReport{ImportedCount: len(c)}, nil
}
func (p *runtimeTestPage) ReplaceCookies(_ context.Context, c []Cookie, _ []string) error {
	if p.reject {
		return errors.New("cannot import cookies")
	}
	p.cookies = c
	return nil
}

type runtimeTestDesktop struct {
	attachErr     error
	refuseMuteFor string
	purgeErr      error
	offline       bool
	onAttach      func(context.Context, DesktopTab)
	reject        bool
	pages         []*runtimeTestPage
	relay         DesktopConnection
}

func (d *runtimeTestDesktop) Connected(_, client string) bool {
	return !d.offline && (client == "" || client == "desktop")
}
func (d *runtimeTestDesktop) Open(ctx context.Context, tab DesktopTab) (PageDriver, error) {
	if d.attachErr != nil {
		return nil, d.attachErr
	}
	if d.onAttach != nil {
		d.onAttach(ctx, tab)
	}
	p := &runtimeTestPage{reject: d.reject, runtime: RuntimeDesktop}
	if tab.ID == d.refuseMuteFor {
		p.muteErr = errors.New("audio state is unavailable")
	}
	d.pages = append(d.pages, p)
	return p, nil
}
func (d *runtimeTestDesktop) Purge(context.Context, []PartitionPurge) error { return d.purgeErr }
func (d *runtimeTestDesktop) RefreshPolicy(context.Context) error           { return nil }
func (d *runtimeTestDesktop) Close() error                                  { return nil }
func (d *runtimeTestDesktop) Serve(_ context.Context, c DesktopConnection, _ io.ReadWriteCloser) error {
	d.relay = c
	return nil
}

func showRuntimeGuest(t *testing.T, m *Manager, a Actor, id string) {
	t.Helper()
	page, err := m.lookup(t.Context(), a, id)
	requireOK(t, err)
	c := page.control
	c.mu.Lock()
	c.page.desktopClient = "desktop"
	c.mu.Unlock()
	_, err = c.setScreen(&Viewer{actor: a, mode: AttachRead}, clientView{id: "desktop", visible: true}, false)
	requireOK(t, err)
}

func runtimeService(t *testing.T) (*Manager, Actor, *runtimeTestDesktop, *profileFixture) {
	t.Helper()
	ctx := t.Context()
	a := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "alpha", WorkspaceID: "ws-runtime", IsOperator: true}
	db, err := workspacedb.Open(
		ctx,
		workspacedb.Options{HomeDir: t.TempDir(), WorkspaceID: a.WorkspaceID, WorkspaceRoot: t.TempDir()},
	)
	requireOK(t, err)
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	block, err := aes.NewCipher(make([]byte, 32))
	requireOK(t, err)
	seal, err := cipher.NewGCMWithRandomNonce(block)
	requireOK(t, err)
	desktop := &runtimeTestDesktop{}
	purges := &profileFixture{}
	global, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), store.GlobalDatabaseName))
	requireOK(t, err)
	t.Cleanup(func() { requireOK(t, global.Close(context.WithoutCancel(ctx))) })
	purges.queue = &globaldb.BrowserPurges{DB: global.DB()}
	m := NewService(&ServiceConfig{
		Runtime: RuntimeConfig{
			Catalog:    &globaldb.BrowserCatalog{DB: global.DB()},
			Purges:     purges,
			Desktop:    desktop,
			Cipher:     testCipher{seal},
			ProfileIDs: func(context.Context) ([]string, error) { return []string{"alpha", "beta"}, nil },
		},
		Database: func(context.Context, string) (*workspacedb.DB, error) { return db, nil },
		OpenPage: func(context.Context, headless.Profile) (PageDriver, error) {
			return &runtimeTestPage{runtime: RuntimeHeadless, cookies: []Cookie{{Name: "fixture", Session: true}}}, nil
		},
	})
	t.Cleanup(func() {
		if err := m.Shutdown(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	return m, a, desktop, purges
}

const firstVisitURL = "https://example.test/first"

func runtimeVisitPage(t *testing.T) (*Manager, Actor, *liveTab) {
	t.Helper()
	ctx := t.Context()
	m, actor, _, _ := runtimeService(t)
	m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
		page := &runtimeTestPage{runtime: RuntimeHeadless}
		return mockPage{
			PageDriver: page,
			call: func(ctx context.Context, sid string, epoch uint64, method string, params, out any) error {
				if reply, ok := out.(*evaluateReply); ok && method == cdpEvaluate {
					reply.Result.Value = []byte(`{"url":"` + firstVisitURL + `","title":"New title"}`)
					return nil
				}
				return page.Call(ctx, sid, epoch, method, params, out)
			},
		}, nil
	}
	tab, err := m.Open(ctx, actor, OpenRequest{Runtime: RuntimeHeadless})
	requireOK(t, err)
	live, err := m.lookup(ctx, actor, tab.TabID)
	requireOK(t, err)
	live.mu.Lock()
	live.info.URL = firstVisitURL
	live.info.Title = "Original"
	live.mu.Unlock()
	requireOK(t, m.persist(ctx, live, saveTitle))
	return m, actor, live
}

type closingDesktop struct {
	*runtimeTestDesktop
	page *closingGuest
}

func (d *closingDesktop) Open(context.Context, DesktopTab) (PageDriver, error) {
	return d.page, nil
}

type closingGuest struct {
	*runtimeTestPage
	tab              *liveTab
	closed           chan<- struct{}
	acknowledged     atomic.Bool
	requests         int
	devToolsRequests int
	left             bool
	noDebugger       bool
	replyFirst       bool
	failReply        bool
	beforeUnload     func()
	onRequest        func()
}

// framedGuest records the commands that attach and prepare the frames of its page.
type framedGuest struct {
	*runtimeTestPage
	commands chan string
}

func (p *framedGuest) Call(ctx context.Context, sid string, epoch uint64, method string, params, out any) error {
	if sid != "" || strings.HasPrefix(method, "Target.") {
		args, err := json.Marshal(params)
		if err != nil {
			return err
		}
		p.commands <- sid + " " + method + " " + string(args)
	}
	if sid == "gone" {
		return errors.New("desktop CDP call failed")
	}
	return p.runtimeTestPage.Call(ctx, sid, epoch, method, params, out)
}

func (p *closingGuest) Supports(name string) bool { return name == pageDialogsCapability }
func (p *closingGuest) PageClosed() bool          { return p.acknowledged.Load() }
func (p *closingGuest) CancelPageClose()          { p.closed = nil }
func (p *closingGuest) CloseDevTools(ctx context.Context) error {
	if !p.tab.control.Observe().DevTools {
		return nil
	}
	p.devToolsRequests++
	if p.noDebugger {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 2*time.Second {
			return errors.New("missing debugger deadline")
		}
		return context.DeadlineExceeded
	}
	return p.tab.notifyDesktop(ctx, "devtools", false, 0, "")
}

func (p *closingGuest) RequestPageClose(ctx context.Context, closed chan<- struct{}) error {
	p.requests++
	p.closed = closed
	if p.onRequest != nil {
		p.onRequest()
		return nil
	}
	if p.beforeUnload != nil {
		p.beforeUnload()
		p.acknowledgeClose()
		return nil
	}
	if p.tab.control.Observe().DevTools {
		p.acknowledgeClose()
		return nil
	}
	_, err := p.tab.mediaEvent(ctx, CDPEvent{Method: "Page.javascriptDialogOpening",
		Params: []byte(`{"type":"beforeunload"}`)})
	return err
}

func (p *closingGuest) Call(ctx context.Context, sid string, epoch uint64, method string, params, out any) error {
	if method != "Page.handleJavaScriptDialog" {
		return p.runtimeTestPage.Call(ctx, sid, epoch, method, params, out)
	}
	args, ok := params.(map[string]any)
	reply, valid := out.(*dialogResult)
	if !ok || !valid {
		return errors.New("missing dialog parameters or result")
	}
	if p.failReply {
		return errors.Join(errors.New("dialog reply failed"), p.finishDialog(ctx, false))
	}
	if args["accept"] == true {
		if p.beforeUnload != nil {
			p.beforeUnload()
		}
		p.left = true
		reply.Leave = "continued"
		if p.replyFirst {
			return nil
		}
	}
	return p.finishDialog(ctx, args["accept"] == true)
}

func (p *closingGuest) finishDialog(ctx context.Context, leave bool) error {
	_, err := p.tab.mediaEvent(ctx, CDPEvent{Method: "Page.javascriptDialogClosed", Params: []byte(`{}`)})
	if err != nil || !leave {
		return err
	}
	p.tab.mu.Lock()
	defer p.tab.mu.Unlock()
	if p.closed == nil {
		return errors.New("the dialog event canceled the accepted close")
	}
	p.acknowledgeClose()
	return nil
}

func (p *closingGuest) acknowledgeClose() {
	p.acknowledged.Store(true)
	close(p.closed)
}

func (p *closingGuest) answer(t *testing.T, a Actor, answer *DialogResponse) (ActResult, error) {
	t.Helper()
	m := p.tab.manager
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req := ActRequest{Action: actionDialog, Dialog: answer}
	if !p.replyFirst || !answer.Accept {
		return m.Act(ctx, a, p.tab.id, req)
	}
	// The catalog update confirms that finishDialogAnswer cleared the prompt.
	events, err := m.CatalogStream(ctx, a, CatalogRequest{WorkspaceID: a.WorkspaceID})
	requireOK(t, err)
	done := make(chan error, 1)
	go func() {
		for event := range events {
			if event.TabID == p.tab.id && p.tab.snapshot().PendingDialog == nil {
				done <- p.finishDialog(ctx, true)
				return
			}
		}
		done <- ctx.Err()
	}()
	reply, err := m.Act(ctx, a, p.tab.id, req)
	return reply, errors.Join(err, <-done)
}

func openWithUnavailableJournal(t *testing.T) (*Manager, Actor, TabSnapshot, *closingGuest) {
	t.Helper()
	m, a, desktop, _ := runtimeService(t)
	m.cfg.Journal = &serviceJournal{
		observed: make(chan observedJournalEntry, 16),
		err:      errors.New("journal unavailable"),
	}
	ctx := t.Context()
	page := &closingGuest{runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop}}
	m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
	tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
	requireOK(t, err)
	page.tab, err = m.lookup(ctx, a, tab.TabID)
	requireOK(t, err)
	return m, a, tab, page
}

func TestServiceRuntime(t *testing.T) {
	t.Parallel()
	testBlockedOpeningRedirect(t)
	for _, tc := range []struct{ name, action string }{
		{"Should save the new desktop cookie at the deadline without another sweep", "deadline"},
		{"Should save the new desktop cookie before the app quits", "app"},
		{"Should save the new desktop cookie before the last tab closes", "tab"},
		{"Should save the new desktop cookie before the daemon stops", "daemon"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, a, desktop, _ := runtimeService(t)
			ctx := t.Context()
			tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
			requireOK(t, err)
			page := desktop.pages[0]
			page.cookies = []Cookie{{Name: "old", Session: true}}
			requireOK(t, m.CheckpointTab(ctx, a, tab.TabID))
			key := ProcessKey{ProfileID: a.ProfileID, BrowserProfile: profileDefault}
			state := m.cfg.Runtime.state
			page.cookies = []Cookie{{Name: "latest", Session: true}}
			now := time.Now()
			if tc.action == "deadline" {
				// Leave a short interval on the real timer. The export must not depend on a second event.
				state.mu.Lock()
				state.saved[key] = now.Add(-9900 * time.Millisecond)
				state.mu.Unlock()
			}
			exported := make(chan struct{}, 1)
			page.onExport = func(context.Context) {
				select {
				case exported <- struct{}{}:
				default:
				}
			}
			requireOK(t, m.checkpointRuntime(ctx, now))
			switch tc.action {
			case "deadline":
				select {
				case <-exported:
					m.cleanup.Wait()
				case <-time.After(5 * time.Second):
					t.Fatal("The deferred checkpoint did not run.")
				}
			case "app":
				requireOK(t, m.checkpointDesktop(ctx, a.ProfileID))
			case "tab":
				requireOK(t, m.Close(ctx, a, tab.TabID))
				m.cleanup.Wait()
			case "daemon":
				requireOK(t, m.Shutdown(ctx))
			}
			row, err := state.store.checkpoint(ctx, key)
			requireOK(t, err)
			cookies, err := state.cookies.Open(key, 1, row.CookieSyncBlob)
			requireOK(t, err)
			if len(cookies) != 1 || cookies[0].Name != "latest" {
				t.Fatal("The checkpoint lost the latest sign-in.")
			}
		})
	}
	t.Run("Should save cookies after DevTools closes and before the page asks to leave", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		page := &closingGuest{runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop}}
		m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		page.tab, err = m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		requireOK(t, page.tab.notifyDesktop(ctx, "devtools", true, 0, ""))
		page.cookies = []Cookie{{Name: "latest", Session: true}}
		page.onExport = func(context.Context) {
			if page.tab.control.Observe().DevTools || page.requests != 0 {
				t.Error("Cookie export must follow the debugger return and precede close_page")
			}
		}
		result, err := m.CloseLife(ctx, a, tab.TabID, tab.Life)
		page.onExport = nil
		requireOK(t, err)
		if result.Closed || result.Tab == nil || result.Tab.PendingDialog == nil ||
			page.devToolsRequests != 1 || page.requests != 1 {
			t.Fatal(result, page.devToolsRequests, page.requests)
		}
		key := ProcessKey{ProfileID: a.ProfileID, BrowserProfile: profileDefault}
		row, err := m.cfg.Runtime.state.store.checkpoint(ctx, key)
		requireOK(t, err)
		cookies, err := m.cfg.Runtime.state.cookies.Open(key, 1, row.CookieSyncBlob)
		requireOK(t, err)
		if len(cookies) != 1 || cookies[0].Name != "latest" {
			t.Fatal("The checkpoint lacks the cookie from the last sign-in")
		}
		dialog := result.Tab.PendingDialog
		_, err = page.answer(t, a, &DialogResponse{DialogID: dialog.DialogID, DocumentGen: dialog.DocumentGen})
		requireOK(t, err)
		view, err := m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		if view.Control.DevTools || view.PendingDialog != nil || view.Life != tab.Life {
			t.Fatal("Stay must keep the same page with DevTools closed")
		}
	})
	t.Run("Should take the debugger back before the app checkpoint exports cookies", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		page := &closingGuest{runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop}}
		m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		page.tab, err = m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		requireOK(t, page.tab.notifyDesktop(ctx, "devtools", true, 0, ""))
		exports := 0
		page.onExport = func(context.Context) {
			exports++
			if page.tab.control.Observe().DevTools {
				t.Error("DevTools still has the debugger")
			}
		}
		requireOK(t, m.checkpointDesktop(ctx, a.ProfileID))
		page.onExport = nil
		if exports == 0 || page.devToolsRequests != 1 {
			t.Fatalf("Got %d exports and %d DevTools requests", exports, page.devToolsRequests)
		}
	})
	t.Run("Should run the deferred checkpoint through another tab when DevTools has the debugger", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		var tabs []*liveTab
		for range 2 {
			view, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
			requireOK(t, err)
			tab, err := m.lookup(ctx, a, view.TabID)
			requireOK(t, err)
			tabs = append(tabs, tab)
		}
		requireOK(t, tabs[0].notifyDesktop(ctx, "devtools", true, 0, ""))
		desktop.pages[0].exportErr = errors.New("DevTools owns the debugger")
		exported := make(chan struct{}, 1)
		desktop.pages[1].onExport = func(context.Context) {
			select {
			case exported <- struct{}{}:
			default:
			}
		}
		state := m.cfg.Runtime.state
		state.mu.Lock()
		clear(state.saved)
		state.mu.Unlock()
		m.mu.Lock()
		clear(state.delayed)
		m.mu.Unlock()
		m.delayCheckpoint(tabs[0].lease, time.Now())
		select {
		case <-exported:
			m.cleanup.Wait()
		case <-time.After(5 * time.Second):
			t.Fatal("The deferred checkpoint did not use the other tab.")
		}
		desktop.pages[0].exportErr, desktop.pages[1].onExport = nil, nil
	})
	t.Run("Should save the shared cookies through another tab when one tab cannot export them", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		for range 2 {
			_, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
			requireOK(t, err)
		}
		for i, page := range desktop.pages {
			other := desktop.pages[1-i]
			page.exportErr = errors.New("the guest crashed")
			other.exportErr = nil
			requireOK(t, m.checkpointDesktop(ctx, a.ProfileID))
		}
		for _, page := range desktop.pages {
			page.exportErr = errors.New("the guest crashed")
		}
		err := m.checkpointDesktop(ctx, a.ProfileID)
		for _, page := range desktop.pages {
			page.exportErr = nil
		}
		if err == nil || !strings.Contains(err.Error(), "cannot save the desktop browser checkpoint") {
			t.Fatalf("The checkpoint without an export returned %v", err)
		}
	})
	t.Run("Should attach the frames of a native page again after DevTools takes the debugger", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		page := &framedGuest{
			runtimeTestPage: &runtimeTestPage{events: make(chan CDPEvent, 8), runtime: RuntimeDesktop},
			commands:        make(chan string, 32),
		}
		m.cfg.Runtime.Desktop = labDesktop{desktop, func(string) (PageDriver, error) { return page, nil }}
		view, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		// The app checks each request, so a frame must not wait for the daemon.
		const attach = ` Target.setAutoAttach {"autoAttach":true,"filter":[{"type":"iframe"}],` +
			`"flatten":true,"waitForDebuggerOnStart":false}`
		prepared := func(sid string) []string {
			return []string{sid + ` Page.enable null`, sid + ` Page.setInterceptFileChooserDialog {"enabled":true}`,
				sid + attach}
		}
		attached := func(parent, sid, frame string) {
			page.events <- CDPEvent{SessionID: parent, Method: targetAttached, Params: json.RawMessage(fmt.Sprintf(
				`{"sessionId":%q,"waitingForDebugger":false,"targetInfo":{"type":"iframe","targetId":%q}}`, sid, frame,
			))}
		}
		check := func(frames map[string]string, want ...string) {
			t.Helper()
			var got []string
			for range want {
				select {
				case command := <-page.commands:
					got = append(got, command)
				case <-ctx.Done():
					t.Fatalf("Frame commands = %q, want %q", got, want)
				}
			}
			slices.Sort(got)
			slices.Sort(want)
			tab.mu.Lock()
			defer tab.mu.Unlock()
			if !slices.Equal(got, want) || !maps.Equal(tab.frames, frames) || len(tab.requests) != 0 {
				t.Fatalf(
					"Frame commands = %q, want %q. Frames = %v, requests = %v",
					got,
					want,
					tab.frames,
					tab.requests,
				)
			}
		}
		page.events <- CDPEvent{Method: cdpNetworkRequestWillBeSent, Params: json.RawMessage(
			`{"requestId":"1","type":"Document","frameId":"pay","request":{"url":"https://pay.test/","method":"GET"}}`)}
		attached("", "first", "pay")
		attached("first", "nested", "bank")
		attached("", "gone", "advert")
		check(map[string]string{"": "", "first": "pay", "nested": "bank", "gone": "advert"},
			slices.Concat([]string{attach, "gone" + attach}, prepared("first"), prepared("nested"))...)

		requireOK(t, tab.notifyDesktop(ctx, "devtools", true, 0, ""))
		check(map[string]string{"": ""})
		requireOK(t, tab.notifyDesktop(ctx, "devtools", false, 0, ""))
		attached("", "second", "pay")
		check(map[string]string{"": "", "second": "pay"}, prepared("second")...)

		// A frame that moves to another process gets a new session. The frames inside it end with it.
		attached("second", "inner", "bank")
		check(map[string]string{"": "", "second": "pay", "inner": "bank"}, prepared("inner")...)
		attached("", "third", "pay")
		check(map[string]string{"": "", "third": "pay"}, prepared("third")...)
		_, err = m.Get(ctx, a, view.TabID)
		requireOK(t, err)
	})
	t.Run("Should release a native page while DevTools owns the debugger", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		page := &closingGuest{runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop}}
		m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		page.tab, err = m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		page.tab.control.mu.Lock()
		page.tab.control.state.DevTools = true
		page.tab.control.mu.Unlock()
		page.exportErr = errors.New("DevTools owns the debugger")
		page.noDebugger = true
		result, err := m.CloseLife(ctx, a, tab.TabID, tab.Life)
		requireOK(t, err)
		if !result.Closed || page.requests != 1 || page.devToolsRequests != 1 {
			t.Fatal(result, page.requests, page.devToolsRequests)
		}
	})
	t.Run("Should recover a dormant tab when the store fails after Leave", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		page := &closingGuest{runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop}}
		m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
		db, err := m.cfg.Database(ctx, a.WorkspaceID)
		requireOK(t, err)
		var fail atomic.Bool
		storeErr := errors.New("tab store unavailable")
		m.cfg.Database = func(context.Context, string) (*workspacedb.DB, error) {
			if fail.Load() {
				return nil, storeErr
			}
			return db, nil
		}
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		page.tab, err = m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		page.tab.mu.Lock()
		page.tab.info.URL = firstVisitURL
		page.tab.nav.history.live = PagePosition{Entries: []HistoryEntry{{URL: firstVisitURL}}, ScrollY: 90}
		page.tab.mu.Unlock()
		result, err := m.CloseLife(ctx, a, tab.TabID, tab.Life)
		requireOK(t, err)
		if result.Tab == nil || result.Tab.PendingDialog == nil {
			t.Fatal(result)
		}
		dialog := result.Tab.PendingDialog
		fail.Store(true)
		_, err = page.answer(t, a, &DialogResponse{
			DialogID: dialog.DialogID, DocumentGen: dialog.DocumentGen, Accept: true,
		})
		fail.Store(false)
		if !errors.Is(err, storeErr) {
			t.Fatalf("Leave after a failed store write = %v", err)
		}
		m.cleanup.Wait()
		m.mu.Lock()
		active := m.tabs[tab.TabID] != nil
		saved, ok := m.dormant[tab.TabID]
		m.mu.Unlock()
		if active || !ok || !page.isClosed() {
			t.Fatal("The manager kept a closed guest instead of a dormant tab")
		}
		position := saved.request.position
		if position == nil || !position.current(firstVisitURL) || position.ScrollY != 90 {
			t.Fatal(position)
		}
		row, err := db.GetBrowserTab(ctx, a.ProfileID, tab.TabID)
		requireOK(t, err)
		if row.Closed || row.Life != tab.Life {
			t.Fatal(row.Closed, row.Life)
		}
	})
	t.Run("Should allow a new close after the Leave reply fails", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		page := &closingGuest{runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop}}
		m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		page.tab, err = m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		for _, fail := range []bool{true, false} {
			page.failReply = fail
			result, err := m.CloseLife(ctx, a, tab.TabID, tab.Life)
			requireOK(t, err)
			if result.Closed || result.Tab == nil || result.Tab.PendingDialog == nil {
				t.Fatal(result)
			}
			dialog := result.Tab.PendingDialog
			answer := &DialogResponse{DialogID: dialog.DialogID, DocumentGen: dialog.DocumentGen, Accept: true}
			reply, err := page.answer(t, a, answer)
			if fail {
				if err == nil || page.closed != nil {
					t.Fatal("The failed answer left the close active")
				}
			} else {
				requireOK(t, err)
				if !reply.OK || reply.Leave != "continued" || page.requests != 2 {
					t.Fatal(reply, page.requests)
				}
			}
		}
	})
	t.Run("Should preserve a page pinned after the window read its tab list", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := runtimeService(t)
		ctx := t.Context()
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		list, err := m.List(ctx, a, ListRequest{})
		requireOK(t, err)
		if !list.WindowClose || len(list.Tabs) != 1 || list.Tabs[0].Pinned {
			t.Fatal(list)
		}
		raw := fmt.Appendf(nil, `{"life":%d,"window_close":true}`, tab.Life)
		_, err = m.executeCloseSelection(ctx, a, tab.TabID, []byte(`{"window_close":true}`))
		requireCode(t, err, ErrorCodeInvalidRequest)
		other := a
		other.IsOperator = false
		_, err = m.executeCloseSelection(ctx, other, tab.TabID, raw)
		requireCode(t, err, ErrorCodeInvalidRequest)
		_, err = m.UpdateTab(ctx, a, tab.TabID, UpdateTabRequest{Pinned: new(true)})
		requireOK(t, err)
		got, err := m.executeCloseSelection(ctx, a, tab.TabID, raw)
		requireOK(t, err)
		result, ok := got.(CloseResult)
		if !ok || result.Closed || result.Tab == nil || !result.Tab.Pinned {
			t.Fatal(got)
		}
		explicit, err := m.CloseLife(ctx, a, tab.TabID, tab.Life)
		requireOK(t, err)
		if !explicit.Closed {
			t.Fatal(explicit)
		}
		otherClose, err := m.closeLife(ctx, a, tab.TabID, tab.Life, nil, closeWindow)
		requireOK(t, err)
		if otherClose.Closed || otherClose.Tab != nil {
			t.Fatal(otherClose)
		}
		retry, err := m.CloseLife(ctx, a, tab.TabID, tab.Life)
		requireOK(t, err)
		if !retry.Closed {
			t.Fatal(retry)
		}
	})
	t.Run("Should keep a live desktop page without native dialog support on window close", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		result, err := m.closeLife(ctx, a, tab.TabID, tab.Life, nil, closeWindow)
		requireOK(t, err)
		if result.Closed || result.Tab == nil || result.Tab.Life != tab.Life || desktop.pages[0].isClosed() {
			t.Fatal(result)
		}
		explicit, err := m.CloseLife(ctx, a, tab.TabID, tab.Life)
		requireOK(t, err)
		if !explicit.Closed {
			t.Fatal(explicit)
		}
	})
	t.Run("Should report the committed window close when the journal fails", func(t *testing.T) {
		t.Parallel()
		m, a, tab, page := openWithUnavailableJournal(t)
		page.onRequest = page.acknowledgeClose
		raw := fmt.Appendf(nil, `{"life":%d,"window_close":true}`, tab.Life)
		response, err := m.Execute(t.Context(), a, opClose, tab.TabID, raw)
		requireOK(t, err)
		data, err := json.Marshal(response)
		requireOK(t, err)
		var reply struct {
			CloseResult
			Warning JournalWarning `json:"journal_warning"`
		}
		requireOK(t, json.Unmarshal(data, &reply))
		if !reply.Closed || reply.TabID != tab.TabID || reply.Warning.Code != string(journalUnrecorded) ||
			reply.Warning.Retryable {
			t.Fatalf("Window close result = %s", data)
		}
	})
	t.Run("Should preserve confirmed Leave when the journal cannot record the close", func(t *testing.T) {
		t.Parallel()
		m, a, tab, _ := openWithUnavailableJournal(t)
		ctx := t.Context()
		result, err := m.closeLife(ctx, a, tab.TabID, tab.Life, nil, closeWindow)
		requireOK(t, err)
		if result.Tab == nil || result.Tab.PendingDialog == nil {
			t.Fatal(result)
		}
		dialog := result.Tab.PendingDialog
		raw, err := json.Marshal(ActRequest{Action: actionDialog, Dialog: &DialogResponse{
			DialogID: dialog.DialogID, DocumentGen: dialog.DocumentGen, Accept: true,
		}})
		requireOK(t, err)
		response, err := m.Execute(ctx, a, opAct, tab.TabID, raw)
		requireOK(t, err)
		warning, ok := response.(UnrecordedResult)
		if !ok || warning.Warning.Retryable {
			t.Fatal(response)
		}
		reply, ok := warning.Result.(ActResult)
		if !ok || !reply.OK || reply.Leave != leaveContinued || reply.Outcome != journalUnrecorded {
			t.Fatal(response)
		}
	})
	t.Run("Should return a delayed Leave prompt to the original window close request", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		m.cfg.Runtime.CleanupTimeout = time.Second
		page := &closingGuest{runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop}}
		m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		page.tab, err = m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		sent := make(chan error, 1)
		page.onRequest = func() {
			timer := time.AfterFunc(pageCloseTimeout+100*time.Millisecond, func() {
				_, promptErr := page.tab.mediaEvent(ctx, CDPEvent{Method: "Page.javascriptDialogOpening",
					Params: []byte(`{"type":"beforeunload"}`)})
				sent <- promptErr
			})
			t.Cleanup(func() { timer.Stop() })
		}
		result, err := m.closeLife(ctx, a, tab.TabID, tab.Life, nil, closeWindow)
		requireOK(t, err)
		if result.Closed || result.Tab == nil || result.Tab.PendingDialog == nil || page.requests != 1 {
			t.Fatal(result, page.requests)
		}
		requireOK(t, <-sent)
	})
	t.Run("Should keep the document when the window disconnects before a prompt or acknowledgment", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		request, disconnect := context.WithCancel(ctx)
		defer disconnect()
		page := &closingGuest{runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop}, onRequest: disconnect}
		m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		page.tab, err = m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		result, err := m.closeLife(request, a, tab.TabID, tab.Life, nil, closeWindow)
		requireCode(t, err, ErrorCodeTimeout)
		current, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		if result.Closed || current != page.tab || page.closed == nil || page.isClosed() {
			t.Fatal(result)
		}
		_, err = m.UpdateTab(ctx, a, tab.TabID, UpdateTabRequest{Pinned: new(true)})
		requireCode(t, err, ErrorCodePermissionDenied)
		_, err = page.tab.mediaEvent(ctx, CDPEvent{Method: "Page.javascriptDialogOpening",
			Params: []byte(`{"type":"beforeunload"}`)})
		requireOK(t, err)
		dialog := page.tab.snapshot().PendingDialog
		if dialog == nil {
			t.Fatal("The late prompt did not reach the tab.")
		}
		_, err = m.UpdateTab(ctx, a, tab.TabID, UpdateTabRequest{Pinned: new(true)})
		requireOK(t, err)
		reply, err := page.answer(t, a, &DialogResponse{
			DialogID: dialog.DialogID, DocumentGen: dialog.DocumentGen, Accept: true,
		})
		requireOK(t, err)
		current, err = m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		if current != page.tab || page.left || page.closed != nil || reply.Leave != "" {
			t.Fatal(reply)
		}
		_, err = m.UpdateTab(ctx, a, tab.TabID, UpdateTabRequest{Pinned: new(false)})
		requireOK(t, err)
		page.onRequest = nil
		retry, err := m.closeLife(ctx, a, tab.TabID, tab.Life, nil, closeWindow)
		requireOK(t, err)
		if retry.Closed || retry.Tab == nil || retry.Tab.PendingDialog == nil {
			t.Fatal(retry)
		}
	})
	t.Run("Should finish a delayed window close after a concurrent close releases the tab", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		request, disconnect := context.WithCancel(ctx)
		defer disconnect()
		bulk, abortWrite := context.WithCancel(ctx)
		defer abortWrite()
		requested := make(chan struct{})
		result := make(chan error, 1)
		page := &closingGuest{runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop},
			onRequest: func() { close(requested) }}
		m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
		database := m.cfg.Database
		var windowErr error
		m.cfg.Database = func(call context.Context, ws string) (*workspacedb.DB, error) {
			db, err := database(call, ws)
			if call == bulk {
				// The bulk close owns the reservation. Disconnect the window before the write fails.
				disconnect()
				select {
				case windowErr = <-result:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				abortWrite()
			}
			return db, err
		}
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		page.tab, err = m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		go func() {
			_, closeErr := m.closeLife(request, a, tab.TabID, tab.Life, nil, closeWindow)
			result <- closeErr
		}()
		select {
		case <-requested:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		out, err := m.BulkClose(bulk, a, BulkCloseRequest{Tabs: []TabLife{{TabID: tab.TabID, Life: tab.Life}}})
		requireOK(t, err)
		requireCode(t, windowErr, ErrorCodeTimeout)
		if len(out.Closed) != 0 || len(out.Failed) != 1 || out.Failed[0].TabID != tab.TabID {
			t.Fatal(out)
		}
		current, err := m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		if current.State != tabReady || current.Life != tab.Life || page.isClosed() {
			t.Fatal(current)
		}
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		events, err := m.CatalogStream(wait, a, CatalogRequest{WorkspaceID: a.WorkspaceID})
		requireOK(t, err)
		if page.closed == nil {
			t.Fatal("The disconnect removed the pending desktop close.")
		}
		page.acknowledgeClose()
		for event := range events {
			if event.Kind == catalogRemoved && event.TabID == tab.TabID && event.Reason == CloseByUser {
				_, err = m.Get(ctx, a, tab.TabID)
				requireCloseReason(t, err, CloseByUser)
				return
			}
		}
		t.Fatal("The desktop acknowledged the close, but the tab remained in the catalog.")
	})
	t.Run("Should reject a pin after native close starts without a prompt", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		page := &closingGuest{runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop}}
		m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		page.tab, err = m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		var pinErr, watchErr, useErr error
		page.beforeUnload = func() {
			_, pinErr = m.UpdateTab(ctx, a, tab.TabID, UpdateTabRequest{Pinned: new(true)})
			_, _, watchErr = m.SubscribeBrowser(ctx, monitor.Spec{
				SessionID: "session", BrowserTabID: tab.TabID, ProfileID: a.ProfileID,
				WorkspaceID: a.WorkspaceID, Until: monitor.UntilHTTPError,
			})
			agent := Actor{Kind: ActorAgent, ID: "session", WorkspaceID: a.WorkspaceID,
				ProfileID: a.ProfileID, RunID: "run", RunGeneration: 1}
			_, useErr = m.Execute(ctx, agent, opGet, tab.TabID, nil)
		}
		result, err := m.closeLife(ctx, a, tab.TabID, tab.Life, nil, closeWindow)
		requireOK(t, err)
		requireCode(t, pinErr, ErrorCodePermissionDenied)
		requireCode(t, watchErr, ErrorCodeTabNotFound)
		requireCode(t, useErr, ErrorCodeTabNotFound)
		if !result.Closed || page.requests != 1 {
			t.Fatal(result, page.requests)
		}
	})
	t.Run("Should keep a page pinned during the native leave prompt", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		page := &closingGuest{runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop}}
		m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		page.tab, err = m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		result, err := m.closeLife(ctx, a, tab.TabID, tab.Life, nil, closeWindow)
		requireOK(t, err)
		if result.Closed || result.Tab == nil || result.Tab.PendingDialog == nil {
			t.Fatal(result)
		}
		err = page.tab.pinLogin(
			ctx,
			LoginReceipt{ID: "pending", TabID: tab.TabID, Requester: a},
		)
		requireCode(t, err, ErrorCodePermissionDenied)
		_, err = m.UpdateTab(ctx, a, tab.TabID, UpdateTabRequest{Pinned: new(true)})
		requireOK(t, err)
		dialog := result.Tab.PendingDialog
		reply, err := page.answer(
			t,
			a,
			&DialogResponse{DialogID: dialog.DialogID, DocumentGen: dialog.DocumentGen, Accept: true},
		)
		requireOK(t, err)
		list, err := m.List(ctx, a, ListRequest{})
		requireOK(t, err)
		if page.left || page.closed != nil || reply.Leave != "" || len(list.Tabs) != 1 || !list.Tabs[0].Pinned ||
			list.Tabs[0].Life != tab.Life {
			t.Fatal(reply, list)
		}
		current, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		if current != page.tab {
			t.Fatal("The pin did not preserve the original document.")
		}
		_, err = m.UpdateTab(ctx, a, tab.TabID, UpdateTabRequest{Pinned: new(false)})
		requireOK(t, err)
		next, err := m.closeLife(ctx, a, tab.TabID, tab.Life, nil, closeWindow)
		requireOK(t, err)
		if next.Tab == nil || next.Tab.PendingDialog == nil {
			t.Fatal(next)
		}
		dialog = next.Tab.PendingDialog
		spec := monitor.Spec{
			SessionID: "session", BrowserTabID: tab.TabID, ProfileID: a.ProfileID,
			WorkspaceID: a.WorkspaceID, Until: monitor.UntilHTTPError,
		}
		_, release, err := m.SubscribeBrowser(ctx, spec)
		requireOK(t, err)
		release()
		var pinErr, watchErr error
		page.beforeUnload = func() {
			_, pinErr = m.UpdateTab(ctx, a, tab.TabID, UpdateTabRequest{Pinned: new(true)})
			_, _, watchErr = m.SubscribeBrowser(ctx, spec)
		}
		reply, err = page.answer(
			t,
			a,
			&DialogResponse{DialogID: dialog.DialogID, DocumentGen: dialog.DocumentGen, Accept: true},
		)
		requireOK(t, err)
		requireCode(t, pinErr, ErrorCodePermissionDenied)
		requireCode(t, watchErr, ErrorCodeTabNotFound)
		if !page.left || reply.Leave != leaveContinued {
			t.Fatal(reply)
		}
	})
	t.Run("Should preserve the native tab on Stay and close it once on Leave", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name       string
			replyFirst bool
		}{
			{"event before reply", false},
			{"reply before event", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				m, a, desktop, _ := runtimeService(t)
				ctx := t.Context()
				page := &closingGuest{
					replyFirst:      tc.replyFirst,
					runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop},
				}
				m.cfg.Runtime.Desktop = &closingDesktop{runtimeTestDesktop: desktop, page: page}
				tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
				requireOK(t, err)
				page.tab, err = m.lookup(ctx, a, tab.TabID)
				requireOK(t, err)
				for _, accept := range []bool{false, true} {
					result, err := m.CloseLife(ctx, a, tab.TabID, tab.Life)
					requireOK(t, err)
					if result.Closed || result.Tab == nil || result.Tab.Life != tab.Life ||
						result.Tab.PendingDialog == nil || result.Tab.PendingDialog.Type != "beforeunload" {
						t.Fatal(result)
					}
					dialog := result.Tab.PendingDialog
					answer := &DialogResponse{
						DialogID:    dialog.DialogID,
						DocumentGen: dialog.DocumentGen,
						Accept:      accept,
					}
					reply, err := page.answer(t, a, answer)
					requireOK(t, err)
					if accept {
						if !reply.OK || reply.Leave != "continued" {
							t.Fatal(reply)
						}
						continue
					}
					view, err := m.Get(ctx, a, tab.TabID)
					requireOK(t, err)
					if view.PendingDialog != nil || view.Life != tab.Life || reply.Leave != "" || page.closed != nil {
						t.Fatal(view)
					}
				}
				m.mu.Lock()
				reason := m.closeReasonLocked(a, tab.TabID)
				active := m.tabs[tab.TabID] != nil
				m.mu.Unlock()
				if reason != CloseByUser || active || page.requests != 2 {
					t.Fatal(reason, active, page.requests)
				}
			})
		}
	})

	t.Run("Should cancel the finish timer on resume and sleep only after the next finish", func(t *testing.T) {
		t.Parallel()
		m, a, op, _ := loginService(t)
		m.cfg.IdleTimeout = time.Hour
		dir := browserHomes(a)
		m.cfg.Sessions = dir
		ctx := t.Context()
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		private, err := m.Open(ctx, a, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		now := time.Now()
		event := func(at time.Duration, finished bool) {
			t.Helper()
			dir.facts[a.ID] = SessionFact{ID: a.ID, Finished: finished}
			requireOK(t, m.Sweep(ctx, now.Add(at)))
		}
		event(0, true)
		event(time.Minute, false)
		event(3*time.Minute, true)
		event(5*time.Minute-time.Millisecond, true)
		before, err := m.List(ctx, op, ListRequest{State: "awake"})
		requireOK(t, err)
		if before.Total != 2 {
			t.Fatal(before)
		}
		event(5*time.Minute, true)
		requireSleepingPage(t, m, op, tab.TabID)
		_, err = m.Get(ctx, op, private.TabID)
		requireCode(t, err, ErrorCodeTabNotFound)
		woke, err := m.Get(ctx, op, tab.TabID)
		requireOK(t, err)
		if woke.Origin.CreatorID != a.ID || woke.Group.Key != tab.Group.Key {
			t.Fatal(woke)
		}
		dir.facts[a.ID] = SessionFact{ID: a.ID, Archived: true}
		requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
		requireSleepingPage(t, m, op, tab.TabID)
	})
	t.Run("Should recheck every active page exemption before the driver stop", func(t *testing.T) {
		t.Parallel()
		for _, hold := range []string{"screen", "typed", "call", "control", "dialog", "file", "download", "login", "annotation", "devtools", "monitor", "dependent", "audio"} {
			t.Run(hold, func(t *testing.T) {
				ctx := t.Context()
				m, a, _, _ := runtimeService(t)
				tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
				requireOK(t, err)
				live, err := m.lookup(ctx, a, tab.TabID)
				requireOK(t, err)
				driver := live.driver.(*runtimeTestPage)
				checkpointed := false
				driver.onExport = func(context.Context) {
					checkpointed = true
					holdBrowserPage(live, hold)
				}
				requireOK(t, m.Sleep(ctx, a, live.id))
				if !checkpointed || driver.isClosed() {
					t.Fatal("The driver stopped after a new exemption.")
				}
				driver.onExport = nil
				requireOK(t, m.Sleep(ctx, a, live.id))
				page, err := m.List(ctx, a, ListRequest{State: "awake"})
				requireOK(t, err)
				if page.Total != 1 || driver.isClosed() {
					t.Fatal(page)
				}
				clearBrowserHold(live)
				requireOK(t, m.Sleep(ctx, a, live.id))
				requireSleepingPage(t, m, a, live.id)
			})
		}
	})
	t.Run("Should keep a hidden page when the last input report contains a keystroke", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		page := &unloadTestPage{activity: DesktopActivity{ClientID: "desk", Typed: true}}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }
		tab, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		live, err := m.lookup(ctx, op, tab.TabID)
		requireOK(t, err)
		live.control.documentChanged("form")
		page.activity.Document = "form"
		_, err = m.SetControl(ctx, op, tab.TabID, ControlTake)
		requireOK(t, err)
		_, err = m.SetControl(ctx, op, tab.TabID, ControlRelease)
		requireOK(t, err)
		requireOK(t, m.Sleep(ctx, op, tab.TabID))
		if page.isClosed() || !live.control.sleepHeld() {
			t.Fatal("The last keystroke was lost.")
		}
		live.control.documentChanged("next")
		page.activity = DesktopActivity{ClientID: "desk", Document: "next"}
		requireOK(t, m.Sleep(ctx, op, tab.TabID))
		requireSleepingPage(t, m, op, tab.TabID)
	})
	t.Run("Should join five actions during unload and reject the old page after wake", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		m, a, _, _ := loginService(t)
		old := newSleepDriver()
		release := sync.OnceFunc(func() { close(old.release) })
		defer release()
		var opens atomic.Int32
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			if opens.Add(1) == 1 {
				return old, nil
			}
			return &servicePage{}, nil
		}
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		before, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		stopped := make(chan error, 1)
		go func() { stopped <- m.Sleep(ctx, a, tab.TabID) }()
		select {
		case <-old.started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		short, deadline := context.WithTimeout(ctx, 50*time.Millisecond)
		defer deadline()
		if _, err := m.Get(short, a, tab.TabID); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		const actions = 5
		joined, results := make(chan struct{}, actions), make(chan error, actions)
		for range actions {
			waiter := &wakeWaitContext{Context: ctx, joined: sync.OnceFunc(func() { joined <- struct{}{} })}
			go func() {
				_, err := m.Execute(waiter, a, opAct, tab.TabID, []byte(`{"action":"set_appearance","zoom":1.1}`))
				results <- err
			}()
		}
		// Each action first reads Done when lockPage waits for this unload.
		for range actions {
			select {
			case <-joined:
			case err := <-results:
				t.Fatalf("An action returned before the driver stopped: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		release()
		requireOK(t, <-stopped)
		for range actions {
			requireOK(t, <-results)
		}
		after, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		if opens.Load() != 2 || after.pageKey() == before.pageKey() || m.currentPage(before) || !m.currentPage(after) {
			t.Fatal(opens.Load(), after.pageKey(), before.pageKey())
		}
	})
	t.Run("Should keep one wake for four actions after the first caller leaves", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		m, a, _, _ := loginService(t)
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.Sleep(ctx, a, tab.TabID))

		var opens atomic.Int32
		started, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		m.cfg.OpenPage = func(work context.Context, _ headless.Profile) (PageDriver, error) {
			if opens.Add(1) == 1 {
				close(started)
			}
			select {
			case <-work.Done():
				return nil, work.Err()
			case <-release:
				return &servicePage{}, nil
			}
		}
		act := func(call context.Context, result chan<- error) {
			_, err := m.Execute(call, a, opAct, tab.TabID, []byte(`{"action":"set_appearance","zoom":1.1}`))
			result <- err
		}
		first, leave := context.WithCancel(ctx)
		defer leave()
		left := make(chan error, 1)
		go act(first, left)
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		joined, results := make(chan struct{}, 4), make(chan error, 4)
		for range 4 {
			waiter := &wakeWaitContext{Context: ctx, joined: sync.OnceFunc(func() { joined <- struct{}{} })}
			go act(waiter, results)
		}
		for range 4 {
			select {
			case <-joined:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		leave()
		select {
		case err := <-left:
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		unblock()
		for range 4 {
			requireOK(t, <-results)
		}
		if opens.Load() != 1 {
			t.Fatal(opens.Load())
		}
	})
	t.Run("Should cancel the driver open when the operator closes a waking page", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		m, a, op, _ := loginService(t)
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.Sleep(ctx, a, tab.TabID))
		started := make(chan struct{})
		m.cfg.OpenPage = func(work context.Context, _ headless.Profile) (PageDriver, error) {
			close(started)
			<-work.Done()
			return nil, work.Err()
		}
		wake := make(chan error, 1)
		go func() { _, err := m.Get(ctx, a, tab.TabID); wake <- err }()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		requireOK(t, m.Close(ctx, op, tab.TabID))
		requireCode(t, <-wake, ErrorCodeTabNotFound)
		page, err := m.List(ctx, a, ListRequest{})
		requireOK(t, err)
		if page.Total != 0 || ctx.Err() != nil {
			t.Fatal(page, ctx.Err())
		}
	})

	t.Run(
		"Should switch the surviving tabs when active and dormant siblings close",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, a, desktop, _ := runtimeService(t)
			db, _, err := m.storage(ctx, a)
			requireOK(t, err)
			saved, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
			requireOK(t, err)
			requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
			requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) { return nil, nil }, nil))
			page, err := m.List(ctx, a, ListRequest{State: "asleep"})
			requireOK(t, err)
			if len(page.Tabs) != 1 || page.Tabs[0].TabID != saved.TabID {
				t.Fatal(page)
			}
			ids := make([]string, 3)
			for i := range ids {
				tab, openErr := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
				requireOK(t, openErr)
				ids[i] = tab.TabID
			}
			desktop.onAttach = func(ctx context.Context, _ DesktopTab) {
				desktop.onAttach = nil
				requireOK(t, m.Close(ctx, a, saved.TabID))
				// Simulate the close transaction winning while the profile lease is held.
				closed, closeErr := db.CloseBrowserTabLife(ctx, a.ProfileID, ids[1], 1, string(CloseByUser))
				requireOK(t, closeErr)
				if !closed.Closed {
					t.Fatal(closed)
				}
				m.mu.Lock()
				old := m.tabs[ids[1]]
				old.closing = true
				delete(m.tabs, old.id)
				m.mu.Unlock()
			}
			result, err := m.SwitchRuntime(
				ctx,
				a,
				ids[0],
				SwitchRuntimeRequest{Runtime: RuntimeDesktop, Scope: switchProfileScope},
			)
			requireOK(t, err)
			want := []string{ids[0], ids[2]}
			slices.Sort(want)
			if !slices.Equal(result.MigratedTabs, want) {
				t.Fatal(result.MigratedTabs)
			}
			for _, id := range want {
				tab, getErr := m.Get(ctx, a, id)
				requireOK(t, getErr)
				if tab.Runtime != RuntimeDesktop {
					t.Fatal(tab)
				}
			}
			_, err = m.Get(ctx, a, ids[1])
			requireCode(t, err, ErrorCodeTabNotFound)
			row, err := db.GetBrowserTab(ctx, a.ProfileID, saved.TabID)
			requireOK(t, err)
			if !row.Closed || row.RequestedRuntime != string(RuntimeHeadless) {
				t.Fatal(row)
			}
		},
	)
	t.Run("Should report a missing requested tab if its close commits before the runtime write", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		desktop.onAttach = func(ctx context.Context, _ DesktopTab) {
			// The close has reached SQLite but has not removed the page from the Manager yet.
			row, err := db.CloseBrowserTabLife(ctx, a.ProfileID, tab.TabID, tab.Life, string(CloseByUser))
			requireOK(t, err)
			if !row.CloseApplied {
				t.Fatal(row)
			}
		}
		result, err := m.SwitchRuntime(ctx, a, tab.TabID, SwitchRuntimeRequest{Runtime: RuntimeDesktop})
		requireCode(t, err, ErrorCodeTabNotFound)
		if len(result.MigratedTabs) != 0 {
			t.Fatal(result.MigratedTabs)
		}
	})
	t.Run("Should retire a driver when a saved close precedes the last history write", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		view, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		live.mu.Lock()
		live.nav.pendingVisit = true
		live.mu.Unlock()
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		_, err = db.CloseBrowserTabLife(ctx, a.ProfileID, view.TabID, view.Life, string(CloseByUser))
		requireOK(t, err)
		requireOK(t, m.Close(ctx, a, view.TabID))
		m.cleanup.Wait()
		if !live.driver.(*runtimeTestPage).isClosed() {
			t.Fatal("The already closed tab kept its driver.")
		}
	})
	t.Run("Should retain the tab after a failed visit write and omit display changes from history", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		live.mu.Lock()
		live.info.URL = "https://example.org/catalog?secret=test#item"
		live.mu.Unlock()
		requireOK(t, m.persist(ctx, live, saveDisplay))
		rows, err := m.recentVisits(ctx, a)
		requireOK(t, err)
		if len(rows.Visits) != 0 {
			t.Fatal("a display change created a visit")
		}
		requireOK(t, m.persist(ctx, live, saveNavigation))
		rows, err = m.recentVisits(ctx, a)
		requireOK(t, err)
		if len(rows.Visits) != 1 || rows.Visits[0].URL != "https://example.org/catalog" {
			t.Fatal(rows)
		}
		_, err = m.cfg.Runtime.Catalog.(*globaldb.BrowserCatalog).DB.ExecContext(
			ctx,
			`CREATE TRIGGER reject_visit BEFORE INSERT ON browser_recent_urls BEGIN SELECT RAISE(ABORT,'visit rejected'); END`,
		)
		requireOK(t, err)
		live.mu.Lock()
		live.info.URL = "https://example.org/second"
		live.mu.Unlock()
		requireOK(t, m.persist(ctx, live, saveNavigation))
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		saved, err := db.GetBrowserTab(ctx, a.ProfileID, tab.TabID)
		requireOK(t, err)
		if saved.LastURL != "https://example.org/second" {
			t.Fatal("the recent URL failure rolled back the tab")
		}
	})
	t.Run("Should save one visit and position when the first document commits after open", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, actor, _, _ := runtimeService(t)
		j := &serviceJournal{observed: make(chan observedJournalEntry, 4)}
		m.cfg.Journal = j
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			page := &runtimeTestPage{runtime: RuntimeHeadless}
			return mockPage{
				PageDriver: page,
				call: func(ctx context.Context, sid string, epoch uint64, method string, params, out any) error {
					switch method {
					case "Page.navigate":
						return json.Unmarshal([]byte(`{"loaderId":"first"}`), out)
					case getHistory:
						return json.Unmarshal(
							[]byte(`{"currentIndex":0,"entries":[{"id":1,"url":"`+firstVisitURL+`"}]}`),
							out,
						)
					case cdpEvaluate:
						if reply, ok := out.(*evaluateReply); ok {
							reply.Result.Value = []byte(`{"url":"` + firstVisitURL + `","title":"First"}`)
							return nil
						}
					}
					return page.Call(ctx, sid, epoch, method, params, out)
				},
			}, nil
		}
		const request = `{"runtime":"headless","url":"https://example.test/start","readiness":"none"}`
		out, err := m.Execute(ctx, actor, opOpen, "", []byte(request))
		requireOK(t, err)
		tab := out.(TabSnapshot)
		live, err := m.lookup(ctx, actor, tab.TabID)
		requireOK(t, err)
		catalog := m.cfg.Runtime.Catalog
		rows, err := catalog.Visits(ctx, actor.ProfileID)
		requireOK(t, err)
		if len(rows) != 0 || !tab.Loading {
			t.Fatalf("Before commit = %+v, visits = %+v", tab, rows)
		}
		event := CDPEvent{
			Method: cdpPageFrameNavigated,
			Params: []byte(`{"frame":{"id":"main","url":"` + firstVisitURL + `","loaderId":"first"}}`),
		}
		requireOK(t, live.handle(ctx, &m.cfg, event))
		live.refreshCommittedPage(ctx)
		rows, err = catalog.Visits(ctx, actor.ProfileID)
		requireOK(t, err)
		if len(rows) != 1 || rows[0].URL != firstVisitURL || rows[0].Title != "First" {
			t.Fatalf("After commit = %+v", rows)
		}
		db, _, err := m.storage(ctx, actor)
		requireOK(t, err)
		row, err := db.GetBrowserTab(ctx, actor.ProfileID, tab.TabID)
		requireOK(t, err)
		if pos := decodePosition(
			row.PositionJSON,
			firstVisitURL,
		); row.LastURL != firstVisitURL || pos == nil ||
			len(pos.Entries) != 1 {
			t.Fatalf("Saved URL = %q, position = %+v", row.LastURL, pos)
		}
		const next = "https://example.test/next"
		live.observe(monitor.UntilURLMatch, next, 0)
		for _, kind := range []string{opOpen, opNavigate} {
			select {
			case entry := <-j.observed:
				if entry.Kind != kind || kind == opNavigate && entry.URL != next {
					t.Fatalf("Journal entry = %+v", entry)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("Missing %s entry", kind)
			}
		}
	})
	t.Run("Should update the title of a background page without changing its visit time", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, actor, live := runtimeVisitPage(t)
		catalog := m.cfg.Runtime.Catalog
		for i, url := range []string{firstVisitURL, "https://example.test/second"} {
			visit := globaldb.BrowserVisit{URL: url, Title: "Original", VisitedAt: int64(i + 1)}
			requireOK(t, catalog.RecordVisit(ctx, actor.ProfileID, profileDefault, live.profileGeneration, visit))
		}
		page, err := live.metadata(ctx)
		requireOK(t, err)
		if page.Title != "New title" {
			t.Fatalf("live title = %q", page.Title)
		}
		live.refreshCommittedPage(ctx)
		rows, err := catalog.Visits(ctx, actor.ProfileID)
		requireOK(t, err)
		if len(rows) != 2 || rows[1].URL != firstVisitURL || rows[1].VisitedAt != 1 ||
			rows[1].Title != "New title" {
			t.Fatalf("title refresh reordered the recent addresses or lost the title: %+v", rows)
		}
		db, _, err := m.storage(ctx, actor)
		requireOK(t, err)
		saved, err := db.GetBrowserTab(ctx, actor.ProfileID, live.id)
		requireOK(t, err)
		if saved.Title != rows[1].Title {
			t.Fatalf("saved title = %q", saved.Title)
		}
	})
	t.Run("Should retry a navigation after a failed workspace save", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, actor, live := runtimeVisitPage(t)
		live.mu.Lock()
		live.nav.trackVisit(true)
		live.mu.Unlock()
		database := m.cfg.Database
		m.cfg.Database = func(context.Context, string) (*workspacedb.DB, error) {
			return nil, errors.New("workspace unavailable")
		}
		live.refreshCommittedPage(ctx)
		m.cfg.Database = database
		rows, err := m.cfg.Runtime.Catalog.Visits(ctx, actor.ProfileID)
		requireOK(t, err)
		if len(rows) != 0 {
			t.Fatal("The failed save recorded a visit.")
		}
		live.refreshCommittedPage(ctx)
		rows, err = m.cfg.Runtime.Catalog.Visits(ctx, actor.ProfileID)
		requireOK(t, err)
		if len(rows) != 1 || rows[0].URL != firstVisitURL {
			t.Fatalf("visits after retry = %+v", rows)
		}
	})
	t.Run("Should retain a newer same-document visit while the previous save completes", func(t *testing.T) {
		t.Parallel()
		m, _, live := runtimeVisitPage(t)
		live.mu.Lock()
		live.nav.trackVisit(true)
		live.mu.Unlock()
		database := m.cfg.Database
		m.cfg.Database = func(ctx context.Context, ws string) (*workspacedb.DB, error) {
			live.mu.Lock()
			live.nav.trackVisit(true)
			live.mu.Unlock()
			return database(ctx, ws)
		}
		live.refreshCommittedPage(t.Context())
		m.cfg.Database = database
		live.mu.Lock()
		pending := live.nav.pendingVisit && live.nav.visitGeneration == 2
		live.mu.Unlock()
		if !pending {
			t.Fatal("The earlier save consumed the new navigation.")
		}
		live.refreshCommittedPage(t.Context())
		live.mu.Lock()
		defer live.mu.Unlock()
		if live.nav.pendingVisit {
			t.Fatal("The new navigation stayed pending after its own save.")
		}
	})
	t.Run("Should authorize the profile without granting workspace tab access", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := runtimeService(t)
		m.cfg.Authorize = func(context.Context, Actor) error { return denied() }
		m.cfg.Runtime.AuthorizeProfile = func(_ context.Context, who Actor) error {
			if who.ProfileID != a.ProfileID {
				return denied()
			}
			return nil
		}
		a.WorkspaceID = ""
		_, err := m.ListProfiles(t.Context(), a)
		requireOK(t, err)
		a.WorkspaceID = "ws_a"
		_, err = m.Open(t.Context(), a, OpenRequest{})
		requireCode(t, err, ErrorCodePermissionDenied)
	})
	t.Run("Should preserve a pending legacy tab and close it if the slug remains unknown", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		const id = "brw_unknown"
		requireOK(t, db.SaveBrowserTab(ctx, workspacedb.BrowserTab{
			ID: id, ProfileID: a.ProfileID, BrowserProfile: "missing", CreatorKind: "human", CreatorID: a.ID,
			TaintedSecretRefsJSON: "[]", LastURL: blankURL, ViewportJSON: "{}",
		}, true))
		for _, pending := range []bool{true, false} {
			m.cfg.Runtime.ResetPending = func(string, string) bool { return pending }
			requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) { return nil, nil }, nil))
			row, err := db.GetBrowserTab(ctx, a.ProfileID, id)
			requireOK(t, err)
			if row.Closed == pending {
				t.Fatalf("pending=%t, closed=%t", pending, row.Closed)
			}
		}
	})
	t.Run("Should keep a new explicit runtime after the previous lease ends", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		first, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		_, err = m.SwitchRuntime(ctx, a, first.TabID, SwitchRuntimeRequest{Scope: "profile", Runtime: RuntimeDesktop})
		requireOK(t, err)
		requireOK(t, m.Close(ctx, a, first.TabID))
		next, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) { return nil, nil }, nil))
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		row, err := db.GetBrowserTab(ctx, a.ProfileID, next.TabID)
		requireOK(t, err)
		if row.Closed || row.RequestedRuntime != string(RuntimeHeadless) {
			t.Fatalf("fresh tab after restart: closed=%t runtime=%q", row.Closed, row.RequestedRuntime)
		}
	})
	t.Run("Should retire unclosed tabs even after the same slug is recreated", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		create := CreateProfileRequest{ID: "qa", Name: "QA"}
		_, err := m.CreateProfile(ctx, a, create)
		requireOK(t, err)
		stale, err := m.Open(ctx, a, OpenRequest{BrowserProfile: create.ID, Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		catalog := m.cfg.Runtime.Catalog
		prior, err := catalog.GetBrowserProfile(ctx, a.ProfileID, create.ID)
		requireOK(t, err)
		// Interrupt deletion after the global commit, before the workspace closes the tab.
		requireOK(t, catalog.ClearBrowserProfile(ctx, prior, true, nil))
		requireOK(t, m.cfg.RecoverHeadlessPurges(ctx))
		_, err = m.CreateProfile(ctx, a, create)
		requireOK(t, err)
		next, err := catalog.GetBrowserProfile(ctx, a.ProfileID, create.ID)
		requireOK(t, err)
		if next.ProfileGen != prior.ProfileGen+2 || next.ClearedAt == 0 {
			t.Fatalf("recreated generation=%d, retirement=%d", next.ProfileGen, next.ClearedAt)
		}
		requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) { return nil, nil }, nil))
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		row, err := db.GetBrowserTab(ctx, a.ProfileID, stale.TabID)
		requireOK(t, err)
		if !row.Closed {
			t.Fatal("old tab reappeared under the recreated slug")
		}
	})
	t.Run("Should repair interrupted clears and switches before restored tabs become available", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		catalog := m.cfg.Runtime.Catalog
		requireOK(t, catalog.SaveBrowserCheckpoint(ctx, a.ProfileID, profileDefault, 1, 2, nil, string(RuntimeDesktop)))
		reconcile := func() {
			t.Helper()
			requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) { return nil, nil }, nil))
		}
		reconcile()
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		saved, err := db.GetBrowserTab(ctx, a.ProfileID, tab.TabID)
		requireOK(t, err)
		if saved.RequestedRuntime != string(RuntimeDesktop) || saved.Closed {
			t.Fatal("the interrupted switch did not converge")
		}
		p, err := catalog.GetBrowserProfile(ctx, a.ProfileID, profileDefault)
		requireOK(t, err)
		requireOK(t, catalog.ClearBrowserProfile(ctx, p, false, nil))
		reconcile()
		reconcile()
		saved, err = db.GetBrowserTab(ctx, a.ProfileID, tab.TabID)
		requireOK(t, err)
		if !saved.Closed {
			t.Fatal("the retired tab remained open")
		}
		page, err := m.List(ctx, a, ListRequest{})
		requireOK(t, err)
		if len(page.Tabs) > 0 {
			t.Fatal("the retired tab remained in the index")
		}
	})
	t.Run("Should finish an interrupted clear or delete before Chromium can reuse its data", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		m.cfg.Pool = headless.NewPool(headless.Config{ProfileRoot: t.TempDir()})
		catalog := m.cfg.Runtime.Catalog
		_, err := m.CreateProfile(ctx, a, CreateProfileRequest{ID: "retired", Name: "Retired"})
		requireOK(t, err)
		directory := func(profile, id string) string {
			return m.cfg.Pool.ProfileDir(headless.Profile{ProfileID: profile, BrowserProfile: id})
		}
		other := directory("beta", profileDefault)
		requireOK(t, os.MkdirAll(other, 0o700))
		ids := []string{profileDefault, "retired"}
		for _, id := range ids {
			requireOK(t, os.MkdirAll(directory(a.ProfileID, id), 0o700))
			p, err := catalog.GetBrowserProfile(ctx, a.ProfileID, id)
			requireOK(t, err)
			requireOK(t, catalog.ClearBrowserProfile(ctx, p, id != profileDefault, nil))
		}
		_, err = m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		requireOK(t, m.cfg.RecoverHeadlessPurges(ctx))
		for _, id := range ids {
			if _, err := os.Stat(directory(a.ProfileID, id)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("retired directory %q still exists, stat error = %v", id, err)
			}
		}
		_, err = os.Stat(other)
		requireOK(t, err)
		fresh := directory(a.ProfileID, profileDefault)
		requireOK(t, os.MkdirAll(fresh, 0o700))
		requireOK(t, m.cfg.RecoverHeadlessPurges(ctx))
		_, err = os.Stat(fresh)
		requireOK(t, err)
		_, err = m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
	})
	t.Run("Should keep invalid sources intact and skip deleted slugs on retry", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		_, err = db.DB().ExecContext(ctx, `INSERT INTO browser_profiles
			(profile_id,id,name,kind,partition_hash,profile_gen,cookie_sync_blob,created_at,updated_at)
			VALUES(?,'qa','Legacy','persistent','00000000000000000000',1,x'ff',1,2)`, a.ProfileID)
		requireOK(t, err)
		_, err = db.DB().ExecContext(ctx, `INSERT INTO browser_recent_urls (profile_id,url,title,visited_at)
			VALUES(?,'https://example.test','Legacy',1)`, a.ProfileID)
		requireOK(t, err)
		retry := func() error { return m.cfg.ResetLegacyProfiles(ctx, a.ProfileID, a.WorkspaceID) }
		requireCode(t, retry(), ErrorCodeInvalidRequest)
		var retained int
		requireOK(t, db.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM browser_profiles p
			JOIN browser_recent_urls v USING (profile_id) WHERE p.profile_id=? AND p.cookie_sync_blob=x'ff'`, a.ProfileID).Scan(&retained))
		if retained != 1 {
			t.Fatal("failed validation retired source data")
		}
		_, err = m.CreateProfile(ctx, a, CreateProfileRequest{ID: "qa", Name: "QA"})
		requireOK(t, err)
		requireOK(t, m.DeleteProfile(ctx, a, "qa"))
		hash := sha256.Sum256([]byte(a.ProfileID + "\x00" + a.WorkspaceID + "\x00qa"))
		_, err = db.DB().
			ExecContext(ctx, `UPDATE browser_profiles SET partition_hash=? WHERE profile_id=?`, fmt.Sprintf("%x", hash[:10]), a.ProfileID)
		requireOK(t, err)
		requireOK(t, retry())
		requireOK(t, retry())
		profiles, err := m.ListProfiles(ctx, a)
		requireOK(t, err)
		if slices.ContainsFunc(profiles, func(p ProfileSummary) bool { return p.ID == "qa" }) {
			t.Fatal("pending reset recreated a deleted slug")
		}
	})
	t.Run("Should retire legacy jars once and keep every distinct profile name", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, purges := runtimeService(t)
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		for i := range MaxNamedProfiles + 1 {
			slug := fmt.Sprintf("qa-%d", i)
			legacy := sha256.Sum256([]byte(a.ProfileID + "\x00" + a.WorkspaceID + "\x00" + slug))
			_, err := db.DB().
				ExecContext(ctx, `INSERT INTO browser_profiles(profile_id,id,name,kind,partition_hash,profile_gen,cookie_sync_blob,created_at,updated_at)
				VALUES(?,?,?,'persistent',?,5,x'ff',1,2)`, a.ProfileID, slug, slug, fmt.Sprintf("%x", legacy[:10]))
			requireOK(t, err)
		}
		for range 2 {
			requireOK(t, m.cfg.ResetLegacyProfiles(ctx, a.ProfileID, a.WorkspaceID))
		}
		list, err := m.ListProfiles(ctx, a)
		requireOK(t, err)
		rows, err := purges.Pending(ctx)
		requireOK(t, err)
		if len(list) != MaxNamedProfiles+3 || len(rows) != MaxNamedProfiles+1 {
			t.Fatalf("profiles %d, purges %d", len(list), len(rows))
		}
		p, err := m.cfg.Runtime.Catalog.GetBrowserProfile(ctx, a.ProfileID, "qa-0")
		requireOK(t, err)
		if p.ProfileGen != 1 || len(p.CookieSyncBlob) != 0 ||
			p.PartitionHash != newProfile(a, "qa-0", "qa-0").PartitionHash {
			t.Fatal("unexpected migrated browser profile")
		}
		var count int
		requireOK(
			t,
			db.DB().
				QueryRowContext(ctx, `SELECT count(*) FROM browser_profiles WHERE cookie_sync_blob IS NOT NULL`).
				Scan(&count),
		)
		if count != 0 {
			t.Fatalf("retained %d old checkpoints", count)
		}
		_, err = m.CreateProfile(ctx, a, CreateProfileRequest{ID: "new", Name: "New"})
		requireCode(t, err, ErrorCodeProfileLimitReached)
	})
	t.Run("Should require an explicit owner for a non-operator runtime switch", func(t *testing.T) {
		t.Parallel()
		op := runtimeSwitch{actor: Actor{Kind: ActorAgent}}
		if op.canSwitch("") || op.canSwitch(userWorkspace) {
			t.Fatal("an unbound caller could switch a runtime")
		}
		op.actor.WorkspaceID = userWorkspace
		if op.canSwitch("") || !op.canSwitch(userWorkspace) {
			t.Fatal("User scope must match its explicit owner")
		}
	})
	t.Run("Should share a lease across projects and User while retaining tab ownership", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		user := a
		user.WorkspaceID = userWorkspace
		userStorage := WorkspaceStorageID(a.ProfileID, user.WorkspaceID)
		userDB, err := workspacedb.Open(
			ctx,
			workspacedb.Options{HomeDir: t.TempDir(), WorkspaceID: userStorage, WorkspaceRoot: t.TempDir()},
		)
		requireOK(t, err)
		t.Cleanup(func() { requireOK(t, userDB.Close(context.WithoutCancel(ctx))) })
		projectStore := m.cfg.Database
		m.cfg.Database = func(ctx context.Context, storage string) (*workspacedb.DB, error) {
			if storage == userStorage {
				return userDB, nil
			}
			return projectStore(ctx, storage)
		}
		global := a
		global.WorkspaceID = ""
		m.cfg.Runtime.WorkspaceIDs = func(context.Context) ([]string, error) { return []string{a.WorkspaceID, user.WorkspaceID}, nil }
		first, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		second, err := m.Open(ctx, user, OpenRequest{Runtime: RuntimeAuto})
		requireOK(t, err)
		if second.Runtime != RuntimeHeadless || second.RuntimeReason != runtimeLeased {
			t.Fatal(second.Runtime)
		}
		_, err = m.Get(ctx, user, first.TabID)
		requireCode(t, err, ErrorCodeTabNotFound)
		_, err = m.Open(ctx, user, OpenRequest{Runtime: RuntimeDesktop})
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		if strings.Contains(err.Error(), first.TabID) || !strings.Contains(err.Error(), string(RuntimeHeadless)) {
			t.Fatalf("runtime conflict disclosed the project tab or omitted the runtime: %v", err)
		}
		res, err := m.Execute(ctx, global, "all-list", "", []byte(`{"limit":1}`))
		requireOK(t, err)
		page := res.(TabPage)
		if page.Total != 2 || len(page.Tabs) != 1 || page.NextCursor == "" || page.Tabs[0].WorkspaceID == "" {
			t.Fatal(page)
		}
		next, err := m.aggregateTabs(ctx, []Actor{a, user}, ListRequest{Limit: 1, Cursor: page.NextCursor})
		requireOK(t, err)
		if len(next.Tabs) != 1 || next.Tabs[0].WorkspaceID == page.Tabs[0].WorkspaceID || next.NextCursor != "" {
			t.Fatal(next)
		}
		agent := Actor{
			Kind:          ActorAgent,
			ID:            "agent",
			ProfileID:     a.ProfileID,
			WorkspaceID:   a.WorkspaceID,
			RunID:         "run",
			RunGeneration: 1,
		}
		_, err = m.SwitchRuntime(
			ctx,
			agent,
			first.TabID,
			SwitchRuntimeRequest{Runtime: RuntimeDesktop, Scope: "profile"},
		)
		requireCode(t, err, ErrorCodeDesktopUnavailable)
		switched, err := m.SwitchRuntime(
			ctx,
			a,
			first.TabID,
			SwitchRuntimeRequest{Runtime: RuntimeDesktop, Scope: "profile"},
		)
		requireOK(t, err)
		if len(switched.MigratedTabs) != 2 {
			t.Fatalf("migrated tabs = %v", switched.MigratedTabs)
		}
		for _, entry := range []struct {
			actor Actor
			id    string
		}{{a, first.TabID}, {user, second.TabID}} {
			id := entry.id
			db, _, err := m.storage(ctx, entry.actor)
			requireOK(t, err)
			row, err := db.GetBrowserTab(ctx, a.ProfileID, id)
			requireOK(t, err)
			if row.RequestedRuntime != string(RuntimeDesktop) {
				t.Fatal("a workspace retained its original runtime")
			}
		}
		preview, err := m.ProfileClear(ctx, global, profileDefault, true)
		requireOK(t, err)
		if preview.AffectedTabs != 2 {
			t.Fatal(preview)
		}
		requireOK(t, m.ClearProfile(ctx, global, profileDefault))
		_, err = m.Get(ctx, user, second.TabID)
		requireCloseReason(t, err, CloseProfileCleared)
	})
	t.Run(
		"Should refresh the catalog when a peer appears during reopen and stop if it stays absent",
		func(t *testing.T) {
			t.Parallel()
			m, a, _, _ := runtimeService(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
			requireOK(t, err)
			db, _, err := m.storage(ctx, a)
			requireOK(t, err)
			peer, err := db.GetBrowserTab(ctx, a.ProfileID, tab.TabID)
			requireOK(t, err)
			requireOK(t, m.Close(ctx, a, tab.TabID))
			m.cleanup.Wait()

			// A second tab takes the closed tab's position after the first catalog read.
			peer.ID = newTabID()
			d, err := dormantFromRow(a, peer)
			requireOK(t, err)
			reads := 0
			savePeer := false
			var saveErr error
			m.cfg.Runtime.Catalog = reopenProfileCatalog{
				ProfileCatalog: m.cfg.Runtime.Catalog,
				afterRead: func() {
					reads++
					if reads == 1 {
						m.mu.Lock()
						m.dormant[peer.ID] = d
						m.mu.Unlock()
					}
					if savePeer {
						savePeer = false
						saveErr = db.SaveBrowserTab(ctx, peer, true)
					}
				},
			}
			_, err = m.Reopen(ctx, a, tab.TabID, ReopenRequest{})
			requireCode(t, err, ErrorCodeTabNotFound)
			if reads != 3 {
				t.Fatalf("Got %d catalog reads for an absent peer, want 3.", reads)
			}
			savePeer = true
			_, err = m.Reopen(ctx, a, tab.TabID, ReopenRequest{})
			requireOK(t, saveErr)
			requireOK(t, err)
			requireGroupPositions(t, m, a, tab.TabID, peer.ID)
		},
	)
	t.Run("Should retire a reopened tab when profile clear starts after the profile read", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.Close(ctx, a, tab.TabID))
		m.cleanup.Wait()

		cleared := make(chan error, 1)
		m.cfg.Runtime.Catalog = reopenProfileCatalog{
			ProfileCatalog: m.cfg.Runtime.Catalog,
			afterRead: sync.OnceFunc(func() {
				// A writer must not enter between the profile read and dormant publication.
				gate := &m.cfg.Runtime.state.gate
				if gate.TryLock() {
					gate.Unlock()
					t.Error("Profile clear can invalidate the profile before the tab enters the catalog.")
				}
				go func() { cleared <- m.ClearProfile(ctx, a, tab.BrowserProfile) }()
			}),
		}
		reopened, err := m.Reopen(ctx, a, tab.TabID, ReopenRequest{})
		requireOK(t, err)
		if reopened.State != "dormant" {
			t.Fatalf("Reopened tab state = %s", reopened.State)
		}
		select {
		case err := <-cleared:
			requireOK(t, err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		_, err = m.Get(ctx, a, tab.TabID)
		requireCloseReason(t, err, CloseProfileCleared)
		_, err = m.Reopen(ctx, a, tab.TabID, ReopenRequest{})
		requireCode(t, err, ErrorCodeTabNotReopenable)
	})
	t.Run("Should preserve visits after a failed close until the process exits", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		driver := newSleepDriver()
		driver.err = errors.New("target close failed")
		close(driver.release)
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return driver, nil }
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		catalog := m.cfg.Runtime.Catalog
		visit := globaldb.BrowserVisit{URL: firstVisitURL, Title: "Original", VisitedAt: 1}
		requireOK(t, catalog.RecordVisit(ctx, a.ProfileID, profileDefault, live.profileGeneration, visit))
		requireOK(t, m.Close(ctx, a, tab.TabID))
		m.cleanup.Wait()

		// The process can live until idle cleanup, so the clear must not wait for it.
		result, err := m.ProfileClear(ctx, a, profileDefault, false)
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		rows, err := catalog.Visits(ctx, a.ProfileID)
		requireOK(t, err)
		if result.Partial || result.Cleared || len(rows) != 1 || rows[0] != visit {
			t.Fatalf("Clear while the process owns the profile = %+v, visits = %+v", result, rows)
		}

		close(driver.ended)
		result, err = m.ProfileClear(ctx, a, profileDefault, false)
		requireOK(t, err)
		rows, err = catalog.Visits(ctx, a.ProfileID)
		requireOK(t, err)
		if !result.Cleared || result.Partial || len(rows) != 0 {
			t.Fatalf("Clear after process exit = %+v, visits = %+v", result, rows)
		}
	})
	t.Run("Should wait for a detached driver before clearing its live sibling", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		_, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		old, release := holdHeadlessStop(ctx, t, m, a)
		call := &wakeWaitContext{Context: ctx, joined: func() {
			old.lease.mu.Lock()
			defer old.lease.mu.Unlock()
			if old.lease.closeChanged != nil {
				release()
			}
		}}
		result, err := m.ProfileClear(call, a, profileDefault, false)
		requireOK(t, err)
		if !result.Cleared || result.ClosedTabs != 1 || result.Partial {
			t.Fatalf("Clear after the detached driver stopped = %+v", result)
		}
	})
	t.Run("Should report a partial purge when no tabs were open", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		_, err := m.CreateProfile(ctx, a, CreateProfileRequest{ID: "qa", Name: "QA"})
		requireOK(t, err)
		desktop.purgeErr = errors.New("desktop unavailable")
		result, err := m.ProfileClear(ctx, a, "qa", false)
		detail, ok := errors.AsType[*Error](err)
		if !ok || detail.ClearResult == nil || !detail.ClearResult.Partial || !result.Partial ||
			result.ClosedTabs != 0 || result.Cleared || !errors.Is(err, desktop.purgeErr) {
			t.Fatalf("Partial purge without open tabs = %+v, %v", result, err)
		}
	})
	t.Run("Should preview the profile scope and report a partial purge", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		_, err := m.CreateProfile(ctx, a, CreateProfileRequest{ID: "qa", Name: "QA"})
		requireOK(t, err)
		one, err := m.Open(ctx, a, OpenRequest{BrowserProfile: "qa"})
		requireOK(t, err)
		two, err := m.Open(ctx, a, OpenRequest{BrowserProfile: "qa"})
		requireOK(t, err)
		other, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		preview, err := m.ProfileClear(ctx, a, "qa", true)
		requireOK(t, err)
		if preview.AffectedTabs != 2 || preview.ClosedTabs != 0 || preview.Cleared || len(preview.Blockers) > 0 {
			t.Fatalf("Clear preview = %+v", preview)
		}
		for _, tab := range []TabSnapshot{one, two, other} {
			_, err = m.Get(ctx, a, tab.TabID)
			requireOK(t, err)
		}
		desktop.purgeErr = errors.New("desktop unavailable")
		result, err := m.ProfileClear(ctx, a, "qa", false)
		failure, ok := errors.AsType[*Error](err)
		if !ok || failure.ClearResult == nil || !result.Partial || result.ClosedTabs != 2 || result.Cleared {
			t.Fatalf("Partial purge = %+v, %v", result, err)
		}
		for _, tab := range []TabSnapshot{one, two} {
			_, err = m.Get(ctx, a, tab.TabID)
			requireCloseReason(t, err, CloseProfileCleared)
		}
		_, err = m.Get(ctx, a, other.TabID)
		requireOK(t, err)
	})
	t.Run("Should choose a persistent agent profile before reuse", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name              string
			connected, leased bool
			request, want     string
		}{
			{"no app", false, false, "", profileDefault},
			{"connected app", true, false, "", profileAgents},
			{"desktop lease during disconnect", false, true, "", profileAgents},
			{"named profile", true, false, "qa", "qa"},
			{"explicit default", true, false, profileDefault, profileDefault},
			{"private", true, false, profileIncognito, profileIncognito},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx := t.Context()
				m, operator, desktop, _ := runtimeService(t)
				agent := Actor{Kind: ActorAgent, ID: "agent", RunID: "run", RunGeneration: 1,
					ProfileID: operator.ProfileID, WorkspaceID: operator.WorkspaceID}
				if tc.leased {
					_, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeDesktop})
					requireOK(t, err)
				}
				if tc.request == "qa" {
					_, err := m.CreateProfile(ctx, operator, CreateProfileRequest{ID: "qa", Name: "QA"})
					requireOK(t, err)
				}
				desktop.offline = !tc.connected
				req := OpenRequest{BrowserProfile: tc.request, Reveal: true, ReuseExisting: true}
				view, err := m.Open(ctx, agent, req)
				requireOK(t, err)
				if view.BrowserProfile != tc.want || view.Runtime != RuntimeHeadless {
					t.Fatalf("Unexpected profile %q or runtime %q", view.BrowserProfile, view.Runtime)
				}
				if tc.want == profileIncognito {
					return
				}
				desktop.offline = true
				again, err := m.Open(ctx, agent, req)
				requireOK(t, err)
				if again.TabID != view.TabID {
					t.Fatal("The agent lost the original profile after disconnect.")
				}
				profiles, err := m.ListProfiles(ctx, operator)
				requireOK(t, err)
				agents := ProfileSummary{ID: profileAgents, Name: "Agents", Kind: "persistent"}
				if slices.Contains(profiles, agents) != (tc.want == profileAgents) {
					t.Fatalf("Unexpected profiles: %+v", profiles)
				}
			})
		}
	})
	t.Run("Should preserve the opener profile and isolate an implicit agent open", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, op, desktop, _ := runtimeService(t)
		agent := Actor{Kind: ActorAgent, ID: "agent", RunID: "run", RunGeneration: 1,
			ProfileID: op.ProfileID, WorkspaceID: op.WorkspaceID}
		desktop.offline = true
		first, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		desktop.offline = false
		child, err := m.Open(ctx, agent, OpenRequest{OpenerTabID: &first.TabID})
		requireOK(t, err)
		if child.BrowserProfile != profileDefault || child.OpenerTabID != first.TabID {
			t.Fatal("The child left its opener profile.")
		}
		next, err := m.Open(ctx, agent, OpenRequest{ReuseExisting: true})
		requireOK(t, err)
		if next.BrowserProfile != profileAgents || next.TabID == first.TabID || next.TabID == child.TabID {
			t.Fatal("Reuse selected an operator profile tab.")
		}
		desktop.offline = true
		for _, kind := range []ActorKind{ActorExtension, ActorApp, ActorSystem} {
			actor := agent
			actor.Kind, actor.AppAllowed = kind, true
			view, err := m.Open(ctx, actor, OpenRequest{})
			requireOK(t, err)
			if view.BrowserProfile != profileAgents || view.Runtime != RuntimeHeadless {
				t.Fatalf("Unexpected profile for %s: %q", kind, view.BrowserProfile)
			}
		}
	})
	t.Run("Should keep the Agents profile headless and support clear and delete", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, op, desktop, _ := runtimeService(t)
		agent := Actor{Kind: ActorAgent, ID: "agent", RunID: "run", RunGeneration: 1,
			ProfileID: op.ProfileID, WorkspaceID: op.WorkspaceID}
		m.cfg.Runtime.Default = RuntimeDesktop
		tab, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		_, err = m.SwitchRuntime(ctx, op, tab.TabID, SwitchRuntimeRequest{Runtime: RuntimeDesktop})
		requireCode(t, err, ErrorCodeDesktopUnavailable)
		_, err = m.Open(ctx, op, OpenRequest{BrowserProfile: profileAgents, Runtime: RuntimeDesktop})
		requireCode(t, err, ErrorCodeDesktopUnavailable)
		requireOK(t, m.ClearProfile(ctx, op, profileAgents))
		view, err := m.Open(ctx, op, OpenRequest{BrowserProfile: profileAgents, Reveal: true})
		requireOK(t, err)
		if view.Runtime != RuntimeHeadless || len(desktop.pages) != 0 {
			t.Fatal("The operator opened the Agents profile in the desktop runtime.")
		}
		requireOK(t, m.DeleteProfile(ctx, op, profileAgents))
		_, err = m.Open(ctx, op, OpenRequest{BrowserProfile: profileAgents})
		requireCode(t, err, ErrorCodeInvalidRequest)
		tab, err = m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		if tab.BrowserProfile != profileAgents || tab.Runtime != RuntimeHeadless {
			t.Fatal("The next agent open did not recreate the profile.")
		}
	})
	t.Run("Should leave a sleeping tab dormant until the operator joins the desktop lease", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, op, desktop, _ := runtimeService(t)
		agent := Actor{Kind: ActorAgent, ID: "agent", RunID: "run", RunGeneration: 1,
			ProfileID: op.ProfileID, WorkspaceID: op.WorkspaceID}
		tab, err := m.Open(ctx, agent, OpenRequest{BrowserProfile: profileDefault, Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.Sleep(ctx, op, tab.TabID))
		_, err = m.Open(ctx, op, OpenRequest{Runtime: RuntimeDesktop})
		requireOK(t, err)
		for _, open := range []func() (TabSnapshot, error){
			func() (TabSnapshot, error) { return m.Get(ctx, agent, tab.TabID) },
			func() (TabSnapshot, error) { return m.Open(ctx, agent, OpenRequest{Runtime: RuntimeDesktop}) },
			func() (TabSnapshot, error) {
				return m.Open(ctx, agent, OpenRequest{BrowserProfile: profileDefault, ReuseExisting: true})
			},
		} {
			_, err := open()
			if detail, ok := errors.AsType[*Error](err); !ok || detail.Code != ErrorCodeDesktopUnavailable ||
				detail.Cause != "background_unsupported" {
				t.Fatalf("Unexpected background error: %v", err)
			}
		}
		if len(desktop.pages) != 1 {
			t.Fatal("A background operation requested another desktop guest.")
		}
		view, err := m.Get(ctx, op, tab.TabID)
		requireOK(t, err)
		if view.Runtime != RuntimeDesktop || len(desktop.pages) != 2 {
			t.Fatal("The operator did not wake the page in the current desktop runtime.")
		}
	})
	t.Run("Should explain each automatic runtime choice without exposing a client ID", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		for _, tc := range []struct {
			want string
			kind RuntimeKind
		}{
			{runtimeVisible, RuntimeDesktop},
			{runtimeOffline, RuntimeHeadless},
			{runtimeRemote, RuntimeHeadless},
			{runtimeUnattended, RuntimeHeadless},
			{runtimeAttachFailed, RuntimeHeadless},
			{runtimeLeased, RuntimeHeadless},
		} {
			t.Run(tc.want, func(t *testing.T) {
				m, a, desktop, purges := runtimeService(t)
				switch tc.want {
				case runtimeOffline:
					desktop.offline = true
				case runtimeRemote:
					m.cfg.Runtime.Remote = func(context.Context) bool { return true }
				case runtimeLeased:
					_, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
					requireOK(t, err)
				case runtimeAttachFailed:
					p, err := m.cfg.Runtime.state.profiles.OpenProfile(
						ctx,
						a,
						OpenRequest{BrowserProfile: profileDefault},
					)
					requireOK(t, err)
					purges.pending = []PartitionPurge{{Partition: p.Partition()}}
				}
				tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeAuto, Reveal: tc.want != runtimeUnattended})
				requireOK(t, err)
				if tab.Runtime != tc.kind || tab.RuntimeReason != tc.want {
					t.Fatalf("Runtime = %q, reason = %q", tab.Runtime, tab.RuntimeReason)
				}
			})
		}
	})
	t.Run("Should keep desktop failures scoped to the current document", func(t *testing.T) {
		t.Parallel()
		const destination = "https://example.test/private?token=secret#fragment"
		m, _, _, _ := runtimeService(t)
		page := &liveTab{
			id:          "brw_loading",
			manager:     m,
			incarnation: m.nextPage.Add(1),
			info:        TabSnapshot{URL: destination, Loading: true},
		}
		m.mu.Lock()
		m.tabs[page.id] = page
		m.mu.Unlock()
		page.info.URL = page.values.Scrub(destination)
		page.media.capturedLoaderID = "captured"
		binding := m.desktopTab(page, ProfileRecord{})
		if !binding.CapturedDocument("captured") || binding.CapturedDocument("") || binding.CapturedDocument("other") {
			t.Fatal("The captured loader did not match its document.")
		}
		binding.LoadFailed(destination, -3)
		binding.LoadFailed("https://previous.test/", -101)
		if page.info.LoadError != nil || !page.info.Loading {
			t.Fatal("A canceled or replaced load changed the current page.")
		}
		for _, tc := range []struct {
			code int
			want string
		}{
			{-7, "net::ERR_TIMED_OUT"},
			{-101, "net::ERR_CONNECTION_RESET"},
			{-102, "net::ERR_CONNECTION_REFUSED"},
			{-105, "net::ERR_NAME_NOT_RESOLVED"},
			{-106, "net::ERR_INTERNET_DISCONNECTED"},
			{-107, "net::ERR_SSL_PROTOCOL_ERROR"},
			{-118, "net::ERR_CONNECTION_TIMED_OUT"},
			{-200, "net::ERR_CERT_COMMON_NAME_INVALID"},
			{-201, "net::ERR_CERT_DATE_INVALID"},
			{-202, "net::ERR_CERT_AUTHORITY_INVALID"},
			{-310, "net::ERR_TOO_MANY_REDIRECTS"},
			{-9999, "load_failed"},
		} {
			page.info.Loading = true
			page.info.LoadError = nil
			binding.LoadFailed(destination, tc.code)
			if page.info.Loading || page.info.LoadError == nil || page.info.LoadError.Code != tc.want ||
				page.info.LoadError.URL != "https://example.test/private" {
				t.Fatalf("Navigation error for %d = %+v, want %q", tc.code, page.info.LoadError, tc.want)
			}
		}
		m.mu.Lock()
		delete(m.tabs, page.id)
		m.mu.Unlock()
		if binding.CapturedDocument("captured") {
			t.Fatal("A retired page still matched the captured document.")
		}
	})
	t.Run("Should distinguish a closed direct link from an unresolved tab after restart", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, owner, _, _ := runtimeService(t)
		tab, err := m.Open(ctx, owner, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.Close(ctx, owner, tab.TabID))
		// The workspace row outlives the manager's bounded close history.
		restarted := NewService(&ServiceConfig{Database: m.cfg.Database})
		t.Cleanup(func() { requireOK(t, restarted.Shutdown(context.WithoutCancel(ctx))) })
		const unresolved = "brw_resolving"
		ids, err := restarted.RestorableTabs(ctx, owner, nil, tab.TabID, unresolved)
		requireOK(t, err)
		if open, known := ids[tab.TabID]; !known || open {
			t.Fatalf("closed link = %v", ids)
		}
		if _, known := ids[unresolved]; known {
			t.Fatalf("unresolved link = %v", ids)
		}
	})
	t.Run("Should recheck the project on each desktop request while User remains enabled", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, owner, desktop, _ := runtimeService(t)
		var disabled atomic.Bool
		m.cfg.Runtime.AuthorizeProfile = func(context.Context, Actor) error { return nil }
		m.cfg.Authorize = func(_ context.Context, actor Actor) error {
			if disabled.Load() && actor.WorkspaceID == owner.WorkspaceID {
				return browserDisabled()
			}
			return nil
		}
		var guest DesktopTab
		desktop.onAttach = func(_ context.Context, tab DesktopTab) { guest = tab }
		_, err := m.Open(ctx, owner, OpenRequest{Reveal: true, Runtime: RuntimeDesktop})
		requireOK(t, err)
		request := func() error { return guest.Guard(ctx, "https://example.test/page", resourceDocument, true, false) }
		requireOK(t, request())
		disabled.Store(true)
		requireCode(t, request(), ErrorCodeDisabled)
		disabled.Store(false)
		handle, err := m.PrepareWorkspaceRemoval(ctx, owner.WorkspaceID)
		requireOK(t, err)
		requireCode(t, request(), ErrorCodePermissionDenied)
		requireOK(t, m.RollbackWorkspaceRemoval(ctx, handle))
		requireOK(t, request())
	})
	t.Run("Should save a background link without a guest, a visit or an awake slot", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, op, desktop, _ := runtimeService(t)
		m.cfg.WorkspaceTabs = 1
		owner, err := m.Open(ctx, op, OpenRequest{Runtime: RuntimeDesktop})
		requireOK(t, err)
		page, err := m.lookup(ctx, op, owner.TabID)
		requireOK(t, err)
		child, err := page.openIndependent(ctx, &pageCause{actor: op}, firstVisitURL)
		requireOK(t, err)
		if child.State != "dormant" || child.URL != firstVisitURL || child.OpenerTabID != owner.TabID ||
			child.AttachCause != "" || len(desktop.pages) != 1 || desktop.pages[0].isClosed() {
			t.Fatalf("Unexpected background tab: %+v", child)
		}
		list, err := m.List(ctx, op, ListRequest{})
		requireOK(t, err)
		if list.Total != 2 || list.Awake != 1 {
			t.Fatalf("Total = %d, awake = %d", list.Total, list.Awake)
		}
		db, _, err := m.storage(ctx, op)
		requireOK(t, err)
		row, err := db.GetBrowserTab(ctx, op.ProfileID, child.TabID)
		requireOK(t, err)
		if row.LastURL != firstVisitURL || row.OpenerTabID != owner.TabID {
			t.Fatal("The stored tab lost its address or opener.")
		}
		visits, err := m.cfg.Runtime.Catalog.Visits(ctx, op.ProfileID)
		requireOK(t, err)
		if len(visits) != 0 {
			t.Fatal("The browser recorded a visit before the page loaded.")
		}
	})

	t.Run("Should keep a private page in its own layout before the guest attaches", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, op, desktop, _ := runtimeService(t)
		page, err := m.Open(ctx, op, OpenRequest{
			Runtime: RuntimeDesktop, Ephemeral: true, Reveal: true, Background: true, URL: firstVisitURL,
		})
		requireOK(t, err)
		if page.State != tabDormant || len(desktop.pages) != 0 {
			t.Fatal("The private page started before selection.")
		}
		scope := actorScope(op)
		layout := m.BrowserLayoutTabs(scope)[page.TabID]
		if layout == nil || layout.TabID != page.TabID || layout.Position != page.Position ||
			layout.URL != "" || layout.Title != "" || layout.Origin != nil {
			t.Fatal("The reserved page lost its place or exposed private data in the layout.")
		}
		for _, other := range []SessionScope{
			{ProfileID: "beta", WorkspaceID: scope.WorkspaceID},
			{ProfileID: scope.ProfileID, WorkspaceID: "another-workspace"},
		} {
			if m.BrowserLayoutTabs(other)[page.TabID] != nil {
				t.Fatal("A different profile or workspace received the private page.")
			}
		}
		ready, err := m.Get(ctx, op, page.TabID)
		requireOK(t, err)
		if ready.State != tabReady || ready.BrowserProfile != profileIncognito || len(desktop.pages) != 1 {
			t.Fatal("The selected private page did not attach to one guest.")
		}
		guest := desktop.pages[0]
		guest.mu.Lock()
		addresses := slices.Clone(guest.navigations)
		guest.mu.Unlock()
		if ready.URL != firstVisitURL || !slices.Equal(addresses, []string{firstVisitURL}) {
			t.Fatal("The private page must send its original address to the guest exactly once.")
		}
	})

	t.Run("Should report a fresh open and its opener only while the new guest attaches", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, op, desktop, _ := runtimeService(t)
		owner, err := m.Open(ctx, op, OpenRequest{Runtime: RuntimeDesktop})
		requireOK(t, err)
		var attaching TabSnapshot
		var getErr error
		desktop.onAttach = func(ctx context.Context, tab DesktopTab) {
			attaching, getErr = m.Get(ctx, op, tab.ID)
		}
		child, err := m.Open(ctx, op, OpenRequest{OpenerTabID: &owner.TabID})
		requireOK(t, err)
		requireOK(t, getErr)
		if child.AttachCause != "" || attaching.State != "attaching" || attaching.AttachCause != "open" ||
			attaching.TabID != child.TabID || attaching.OpenerTabID != owner.TabID {
			t.Fatalf("Unexpected attaching view: %+v", attaching)
		}
		saved, err := m.Open(ctx, op, OpenRequest{OpenerTabID: &owner.TabID, Background: true})
		requireOK(t, err)
		if saved.State != "dormant" || len(desktop.pages) != 2 {
			t.Fatal("The background request did not honor the desktop lease.")
		}
		woke, err := m.Get(ctx, op, saved.TabID)
		requireOK(t, err)
		requireOK(t, getErr)
		if woke.State != tabReady || attaching.State != "attaching" || attaching.AttachCause != "" ||
			attaching.TabID != saved.TabID || attaching.OpenerTabID != owner.TabID || len(desktop.pages) != 3 {
			t.Fatalf("Unexpected wake: %+v", attaching)
		}
	})

	t.Run("Should publish a dormant tab only when the guest misses its attachment deadline", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, op, desktop, _ := runtimeService(t)
		m.cfg.WorkspaceTabs = 1
		events, err := m.CatalogStream(ctx, op, CatalogRequest{WorkspaceID: op.WorkspaceID})
		requireOK(t, err)
		<-events
		desktop.attachErr = context.DeadlineExceeded
		_, err = m.Open(ctx, op, OpenRequest{Runtime: RuntimeDesktop})
		requireCode(t, err, ErrorCodeTimeout)
		if len(events) != 1 || (<-events).Kind != catalogRemoved {
			t.Fatal("The failed new tab did not publish its removal.")
		}
		desktop.attachErr = errors.Join(DesktopUnavailable("attach_failed"), ErrDesktopAttachTimeout)
		view, err := m.Open(ctx, op, OpenRequest{Runtime: RuntimeDesktop, URL: firstVisitURL})
		requireOK(t, err)
		if view.State != "dormant" || view.URL != firstVisitURL || view.AttachCause != "" {
			t.Fatalf("Unexpected result for an unmounted guest: %+v", view)
		}
		select {
		case event := <-events:
			if event.Kind != "upserted" || event.TabID != view.TabID || event.Reveal != nil {
				t.Fatal(event)
			}
		default:
			t.Fatal("The attaching window did not receive the catalog update.")
		}
		_, err = m.Get(ctx, op, view.TabID)
		requireCode(t, err, ErrorCodeDesktopUnavailable)
		if len(events) != 1 {
			t.Fatalf("Expected one change for the failed wake, got %d", len(events))
		}
		if event := <-events; event.Kind != "upserted" || event.TabID != view.TabID {
			t.Fatalf("Change after the failed wake = %+v", event)
		}
		listed, err := m.List(ctx, op, ListRequest{State: "asleep"})
		requireOK(t, err)
		if len(listed.Tabs) != 1 || listed.Tabs[0].TabID != view.TabID {
			t.Fatalf("Saved tabs = %+v", listed)
		}
		desktop.attachErr = nil
		live, err := m.Open(ctx, op, OpenRequest{Runtime: RuntimeHeadless, Background: true})
		requireOK(t, err)
		if live.State != tabReady || live.Runtime != RuntimeHeadless {
			t.Fatal("The dormant tab retained a slot or the desktop lease.")
		}
	})

	t.Run("Should let the local renderer mount a desktop guest before the driver accepts commands", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		attaches := 0
		desktop.onAttach = func(ctx context.Context, tab DesktopTab) {
			attaches++
			preview, err := m.Get(ctx, a, tab.ID)
			requireOK(t, err)
			if preview.State != "attaching" || preview.TabID != tab.ID || preview.Runtime != RuntimeDesktop ||
				!preview.Control.Draining ||
				preview.URL != blankURL ||
				preview.Viewport.Width == 0 {
				t.Fatalf("desktop attachment = %+v", preview)
			}
			ids, err := m.RestorableTabs(ctx, a, nil)
			requireOK(t, err)
			if !ids[tab.ID] {
				t.Fatal("window reconciliation removed the attaching guest")
			}
			other := a
			other.IsOperator = false
			_, err = m.Get(ctx, other, tab.ID)
			requireCode(t, err, ErrorCodeTabNotFound)
			other = a
			other.WorkspaceID = "another-workspace"
			_, err = m.Get(ctx, other, tab.ID)
			requireCode(t, err, ErrorCodeTabNotFound)
			other = a
			other.ProfileID = "beta"
			_, err = m.Get(ctx, other, tab.ID)
			requireCode(t, err, ErrorCodeTabNotFound)
			ids, err = m.RestorableTabs(ctx, other, nil)
			requireOK(t, err)
			if ids[tab.ID] {
				t.Fatal("the guest appeared in a different profile")
			}
			_, err = m.Act(ctx, a, tab.ID, ActRequest{Action: "click", Selector: "button"})
			requireCode(t, err, ErrorCodeTabNotFound)
		}
		tab, err := m.Open(ctx, a, OpenRequest{Reveal: true, Runtime: RuntimeDesktop})
		requireOK(t, err)
		ready, err := m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		if attaches != 1 || ready.Control.Draining || ready.Runtime != RuntimeDesktop ||
			ready.RuntimeReason != runtimeRequested {
			t.Fatalf("attachments = %d, ready = %+v", attaches, ready)
		}
	})
	t.Run("Should keep an attaching guest only while its loop is active", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, operator, desktop, _ := runtimeService(t)
		owner := operator
		owner.LoopRunID = "loop"
		attached := false
		desktop.onAttach = func(ctx context.Context, tab DesktopTab) {
			attached = true
			for _, live := range []bool{true, false} {
				ids, err := m.RestorableTabs(ctx, operator, func(id string) (bool, error) {
					return live && id == owner.LoopRunID, nil
				})
				requireOK(t, err)
				if ids[tab.ID] != live {
					t.Fatalf("guest retained = %t, loop active = %t", ids[tab.ID], live)
				}
			}
		}
		_, err := m.Open(ctx, owner, OpenRequest{Reveal: true, Runtime: RuntimeDesktop})
		requireOK(t, err)
		if !attached {
			t.Fatal("The desktop guest never attached.")
		}
	})

	t.Run("Should use live runtime defaults and limits without changing an open tab", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		live := m.liveConfig()
		live.DefaultRuntime = RuntimeAuto
		live.DefaultViewport = "960x600"
		var current atomic.Pointer[LiveConfig]
		current.Store(new(live))
		m.cfg.LiveConfig = func() LiveConfig { return *current.Load() }
		first, err := m.Open(ctx, a, OpenRequest{Reveal: true, Ephemeral: true})
		requireOK(t, err)
		if first.Runtime != RuntimeDesktop || first.Viewport.Width != 960 {
			t.Fatalf("initial tab = %+v", first)
		}
		live.DefaultRuntime = RuntimeHeadless
		live.DefaultViewport = "1280x800"
		live.WorkspaceTabs = 2
		current.Store(new(live))
		second, err := m.Open(ctx, a, OpenRequest{Reveal: true, Ephemeral: true})
		requireOK(t, err)
		if second.Runtime != RuntimeHeadless || second.Viewport.Width != 1280 {
			t.Fatalf("new tab = %+v", second)
		}
		unchanged, err := m.Get(ctx, a, first.TabID)
		requireOK(t, err)
		if unchanged.Runtime != first.Runtime || unchanged.Viewport != first.Viewport {
			t.Fatal("a settings update changed an open tab")
		}
		_, err = m.Open(ctx, a, OpenRequest{})
		requireCode(t, err, ErrorCodeTabLimitReached)
		live.Disabled = true
		current.Store(new(live))
		_, err = m.Get(ctx, a, first.TabID)
		requireCode(t, err, ErrorCodeDisabled)
		live.Disabled = false
		current.Store(new(live))
		_, err = m.Get(ctx, a, first.TabID)
		requireOK(t, err)
	})
	t.Run("Should checkpoint the last tab and preserve a newer persistent jar", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := runtimeService(t)
		ctx := t.Context()
		var page *runtimeTestPage
		var initial []Cookie
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			page = &runtimeTestPage{runtime: RuntimeHeadless, cookies: initial}
			return page, nil
		}
		open := func() string {
			t.Helper()
			tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
			requireOK(t, err)
			return tab.TabID
		}
		id := open()
		page.cookies = []Cookie{{Name: "old", Session: true}}
		requireOK(t, m.CheckpointTab(ctx, a, id))
		page.cookies = []Cookie{{Name: "login", Session: true}}
		requireOK(t, m.Close(ctx, a, id))
		m.cleanup.Wait()
		id = open()
		if len(page.cookies) != 1 || page.cookies[0].Name != "login" {
			t.Fatal("The close lost the recent login.")
		}
		requireOK(t, m.Close(ctx, a, id))
		m.cleanup.Wait()
		initial = []Cookie{{Name: "newer", Session: true}}
		id = open()
		if len(page.cookies) != 1 || page.cookies[0].Name != "newer" {
			t.Fatal("A checkpoint replaced the newer cookie jar.")
		}
		page.cookies = nil
		requireOK(t, m.Close(ctx, a, id))
		m.cleanup.Wait()
		initial = nil
		open()
		if len(page.cookies) != 0 {
			t.Fatal("The restore reversed a logout.")
		}
	})
	t.Run(
		"Should reject a native press during a close and accept a retry after a failed write",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, a, desktop, _ := runtimeService(t)
			var binding DesktopTab
			desktop.onAttach = func(_ context.Context, tab DesktopTab) { binding = tab }
			tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
			requireOK(t, err)
			page := desktop.pages[0]
			closeWithPress := func(epoch uint64) error {
				t.Helper()
				var pressErr error
				page.onExport = func(ctx context.Context) {
					pressErr = binding.Notify(ctx, "human_input", false, epoch+1, a.ID)
				}
				closeErr := m.Close(ctx, a, tab.TabID)
				page.onExport = nil
				requireCode(t, pressErr, ErrorCodeProfileRuntimeConflict)
				return closeErr
			}
			database := m.cfg.Database
			storeErr := errors.New("tab store unavailable")
			var pressErr error
			m.cfg.Database = func(ctx context.Context, _ string) (*workspacedb.DB, error) {
				pressErr = binding.Notify(ctx, "human_input", false, tab.Control.Epoch+1, a.ID)
				return nil, storeErr
			}
			err = m.Close(ctx, a, tab.TabID)
			m.cfg.Database = database
			requireCode(t, pressErr, ErrorCodeProfileRuntimeConflict)
			if !errors.Is(err, storeErr) {
				t.Fatalf("Close after a failed store write = %v", err)
			}
			resumed, err := m.Get(ctx, a, tab.TabID)
			requireOK(t, err)
			if resumed.State != "ready" || resumed.Control.Owner != Unclaimed ||
				resumed.Control.Draining || resumed.Control.Epoch != tab.Control.Epoch {
				t.Fatalf("Control after rollback = %+v", resumed.Control)
			}
			requireOK(t, binding.Notify(ctx, "human_input", false, tab.Control.Epoch+1, a.ID))
			control, err := m.SetControl(ctx, a, tab.TabID, ControlRelease)
			requireOK(t, err)
			requireOK(t, closeWithPress(control.Epoch))
			_, err = m.Get(ctx, a, tab.TabID)
			requireCloseReason(t, err, CloseByUser)
		},
	)
	t.Run("Should keep the last committed checkpoint if cookie export fails during close", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := runtimeService(t)
		ctx := t.Context()
		var page *runtimeTestPage
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			page = &runtimeTestPage{runtime: RuntimeHeadless, events: make(chan CDPEvent)}
			return page, nil
		}
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		page.cookies = []Cookie{{Name: "saved", Session: true}}
		requireOK(t, m.CheckpointTab(ctx, a, tab.TabID))
		j := new(serviceJournal)
		m.cfg.Journal = j
		page.exportErr = errors.New("target crashed")
		_, err = m.Execute(ctx, a, opClose, tab.TabID, nil)
		requireOK(t, err)
		m.cleanup.Wait()
		_, err = m.Get(ctx, a, tab.TabID)
		requireCloseReason(t, err, CloseByUser)
		requireCheckpointFailure(t, j, &tab)
		if !page.isClosed() {
			t.Fatal("The crashed driver is still open.")
		}
		_, err = m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		if len(page.cookies) != 1 || page.cookies[0].Name != "saved" {
			t.Fatal("The reopened tab lost the last committed checkpoint.")
		}
	})
	for _, state := range []string{"opening", "switching", "rolling back"} {
		t.Run("Should preserve an operator close while "+state, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, a, desktop, _ := runtimeService(t)
			db, _, err := m.storage(ctx, a)
			requireOK(t, err)
			var id string
			desktop.onAttach = func(ctx context.Context, binding DesktopTab) {
				id = binding.ID
				requireOK(t, m.Close(ctx, a, id))
				row, err := db.GetBrowserTab(ctx, a.ProfileID, id)
				requireOK(t, err)
				if !row.Closed || row.CloseReason != string(CloseByUser) {
					t.Fatalf("Close before the attach finished = %+v", row)
				}
			}
			if state == "opening" {
				_, err = m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
			} else {
				desktop.reject = state == "rolling back"
				tab, openErr := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
				requireOK(t, openErr)
				_, err = m.SwitchRuntime(ctx, a, tab.TabID, SwitchRuntimeRequest{Runtime: RuntimeDesktop})
			}
			if err == nil || id == "" || len(desktop.pages) != 1 || !desktop.pages[0].isClosed() {
				t.Fatalf("Late attach for %q left a page active, error = %v", id, err)
			}
			_, err = m.Get(ctx, a, id)
			requireCloseReason(t, err, CloseByUser)
			requireOK(t, m.Close(ctx, a, id))
			row, err := db.GetBrowserTab(ctx, a.ProfileID, id)
			requireOK(t, err)
			if !row.Closed || row.CloseReason != string(CloseByUser) || row.Life != 2 {
				t.Fatalf("Late attach changed the closed row = %+v", row)
			}
		})
	}
	t.Run("Should wait for the last driver and restore its cookies in another runtime", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		old, release := holdHeadlessStop(ctx, t, m, a)
		result := openDesktopDuringStop(ctx, t, old)
		release()
		requireOK(t, <-result)
		if len(desktop.pages) != 1 || len(desktop.pages[0].cookies) != 1 ||
			desktop.pages[0].cookies[0].Name != "latest" {
			t.Fatal("The desktop did not receive the final cookie checkpoint.")
		}
	})
	t.Run("Should reserve a profile until the process exits after a failed driver close", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		driver := newSleepDriver()
		driver.err = errors.New("target close failed")
		release := sync.OnceFunc(func() { close(driver.release) })
		defer release()
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return driver, nil }
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		old, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		requireOK(t, m.Close(ctx, a, tab.TabID))
		waiting := openDesktopDuringStop(ctx, t, old)
		release()
		requireCode(t, <-waiting, ErrorCodeProfileRuntimeConflict)
		_, err = m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop})
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		if len(desktop.pages) != 0 {
			t.Fatal("The desktop attached while Chromium still owned the profile.")
		}
		close(driver.ended)
		_, err = m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop})
		requireOK(t, err)
		if len(desktop.pages) != 1 {
			t.Fatal("The process exited but the desktop could not acquire the profile.")
		}
	})
	t.Run("Should return a runtime conflict while a sibling remains open", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		sibling, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		old, release := holdHeadlessStop(ctx, t, m, a)
		_, err = m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop})
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		requireOK(t, m.Close(ctx, a, sibling.TabID))
		result := openDesktopDuringStop(ctx, t, old)
		release()
		requireOK(t, <-result)
		if len(desktop.pages) != 1 || len(desktop.pages[0].cookies) != 1 ||
			desktop.pages[0].cookies[0].Name != "fixture" {
			t.Fatal("The last live sibling did not save its cookies.")
		}
	})
	t.Run("Should cancel a runtime wait even without cookie storage", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		m.cfg.Runtime.Cipher = nil
		m.cfg.Runtime.state.cookies.Cipher = nil
		old, _ := holdHeadlessStop(ctx, t, m, a)
		call, leave := context.WithCancel(ctx)
		defer leave()
		result := openDesktopDuringStop(call, t, old)
		leave()
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("Canceled open = %v", err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	})
	t.Run("Should report a conflict when an automatic open joins the stopping runtime", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		old, _ := holdHeadlessStop(ctx, t, m, a)
		result := openDesktopDuringStop(ctx, t, old)
		joined, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeAuto})
		requireOK(t, err)
		if joined.Runtime != RuntimeHeadless {
			t.Fatalf("Joined runtime = %s", joined.Runtime)
		}
		requireCode(t, <-result, ErrorCodeProfileRuntimeConflict)
	})
	t.Run("Should keep the new lifetime when the old driver stops late", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		page := &delayedClosePage{started: make(chan struct{}), release: make(chan struct{})}
		page.runtime = RuntimeHeadless
		page.cookies = []Cookie{{Name: "latest", Session: true}}
		unblock := sync.OnceFunc(func() { close(page.release) })
		defer unblock()
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		joined := &runtimeTestPage{runtime: RuntimeHeadless, cookies: page.cookies}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return joined, nil }
		old, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		closed, err := m.CloseLife(ctx, a, tab.TabID, tab.Life)
		requireOK(t, err)
		if !closed.Closed {
			t.Fatal("The committed close did not succeed.")
		}
		select {
		case <-page.started:
		case <-time.After(5 * time.Second):
			t.Fatal("The old driver did not start cleanup.")
		}
		next, err := m.Reopen(ctx, a, tab.TabID, ReopenRequest{})
		requireOK(t, err)
		if next.TabID != tab.TabID || next.Life != tab.Life+2 {
			t.Fatalf("Reopened lifetime = %+v", next)
		}
		retry, err := m.CloseLife(ctx, a, tab.TabID, tab.Life)
		requireOK(t, err)
		if retry.Closed || retry.Tab == nil || retry.Tab.Life != next.Life {
			t.Fatalf("Close retry = %+v", retry)
		}
		result, err := m.BulkClose(ctx, a, BulkCloseRequest{Tabs: []TabLife{{TabID: tab.TabID, Life: tab.Life}}})
		requireOK(t, err)
		if len(result.Closed) != 0 || len(result.Failed) != 1 || result.Failed[0].Reason != "reopened" ||
			result.Failed[0].Code != ErrorCodeTabNotFound {
			t.Fatalf("Bulk retry = %+v", result)
		}
		current, err := m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		nextPage, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		if nextPage.lease != old.lease || nextPage.incarnation == old.incarnation ||
			len(joined.cookies) != 1 || joined.cookies[0].Name != "latest" {
			t.Fatal("The new page did not join the same runtime with its current cookies.")
		}
		unblock()
		m.cleanup.Wait()
		live, err := m.lookup(ctx, a, next.TabID)
		requireOK(t, err)
		runtime, _, ids := live.lease.State()
		if current.Life != next.Life || runtime != RuntimeHeadless || !slices.Equal(ids, []string{tab.TabID}) {
			t.Fatalf("New page after the late stop = %+v, lease = %v, %v", current, runtime, ids)
		}
	})
	for _, tc := range []struct {
		name     string
		rollback bool
		runtime  RuntimeKind
	}{
		{"Should preserve session moves and archives on switch commit", false, RuntimeDesktop},
		{"Should preserve session moves and archives on switch rollback", true, RuntimeHeadless},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, op, desktop, _ := runtimeService(t)
			agent := Actor{Kind: ActorAgent, ID: "agent", RunID: "run", RunGeneration: 1,
				ProfileID: op.ProfileID, WorkspaceID: op.WorkspaceID}
			dir := browserHomes(agent)
			m.cfg.Sessions = dir
			peer := agent
			peer.ID = "peer"
			dir.homes[peer.ID] = "next"
			archive := "archive"
			dir.facts[archive] = SessionFact{ID: archive}
			req := OpenRequest{BrowserProfile: profileDefault, Runtime: RuntimeHeadless}
			stays, err := m.Open(ctx, peer, req)
			requireOK(t, err)
			moves, err := m.Open(ctx, agent, req)
			requireOK(t, err)
			req.SessionID = &archive
			hidden, err := m.Open(ctx, op, req)
			requireOK(t, err)
			source, err := m.lookup(ctx, op, hidden.TabID)
			requireOK(t, err)
			desktop.reject = tc.rollback
			hiddenIndex := -1
			desktop.onAttach = func(ctx context.Context, binding DesktopTab) {
				switch binding.ID {
				case moves.TabID:
					dir.homes[agent.ID] = "next"
					requireOK(t, m.SessionChanged(ctx, dir.scope, agent.ID))
				case hidden.TabID:
					hiddenIndex = len(desktop.pages)
					dir.facts[archive] = SessionFact{ID: archive, Archived: true}
					requireOK(t, m.SessionChanged(ctx, dir.scope, archive))
				}
			}
			result, err := m.SwitchRuntime(
				ctx,
				op,
				stays.TabID,
				SwitchRuntimeRequest{Runtime: RuntimeDesktop, Scope: "profile"},
			)
			if (err != nil) != tc.rollback || slices.Contains(result.MigratedTabs, hidden.TabID) {
				t.Fatalf("Switch = %+v, error = %v", result, err)
			}
			moved, err := m.Get(ctx, op, moves.TabID)
			requireOK(t, err)
			if moved.Runtime != tc.runtime || moved.HomeSessionID != stays.HomeSessionID ||
				moved.Group.Key != moves.Group.Key || moved.Group.Order <= stays.Group.Order ||
				moved.Group.Color == stays.Group.Color || moved.Position != 1 {
				t.Fatalf("Moved tab = %+v, existing group = %+v", moved, stays.Group)
			}
			_, err = m.Get(ctx, op, hidden.TabID)
			requireCode(t, err, ErrorCodeTabNotFound)
			db, _, err := m.storage(ctx, op)
			requireOK(t, err)
			row, err := db.GetBrowserTab(ctx, op.ProfileID, hidden.TabID)
			requireOK(t, err)
			_, _, ids := source.lease.State()
			if !row.ShelvedAt.Valid || row.Closed || slices.Contains(ids, hidden.TabID) ||
				!source.driver.(*runtimeTestPage).isClosed() || hiddenIndex < 0 || !desktop.pages[hiddenIndex].isClosed() {
				t.Fatalf("Archived tab = %+v, leased tabs = %v", row, ids)
			}
		})
	}
	t.Run("Should retain both source tabs on a failed import and switch them together on retry", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		first, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		second, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		muted := true
		for _, id := range []string{first.TabID, second.TabID} {
			_, err = m.UpdateTab(ctx, a, id, UpdateTabRequest{Muted: &muted})
			requireOK(t, err)
		}
		desktop.refuseMuteFor = second.TabID
		_, err = m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop})
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		req := SwitchRuntimeRequest{Runtime: RuntimeDesktop}
		_, err = m.SwitchRuntime(ctx, a, first.TabID, req)
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		req.Scope = "profile"
		desktop.onAttach = func(ctx context.Context, _ DesktopTab) {
			for _, id := range []string{first.TabID, second.TabID} {
				view, err := m.Get(ctx, a, id)
				requireOK(t, err)
				if view.State != "switching" || view.Viewer.CanDrive || view.Viewer.CanClose {
					t.Fatalf("Switch in progress = %+v", view)
				}
				other := a
				other.WorkspaceID = "other"
				requireCode(t, m.Close(ctx, other, id), ErrorCodeTabNotFound)
			}
		}
		desktop.reject = true
		_, err = m.SwitchRuntime(ctx, a, first.TabID, req)
		if err == nil || len(desktop.pages) != 2 || !desktop.pages[0].isClosed() || !desktop.pages[1].isClosed() {
			t.Fatalf("Partial target remains after the failed import. Error = %v", err)
		}
		for _, id := range []string{first.TabID, second.TabID} {
			tab, err := m.Get(ctx, a, id)
			requireOK(t, err)
			if tab.State != "ready" || tab.Runtime != RuntimeHeadless || tab.Control.Draining {
				t.Fatal("The source tab did not resume.")
			}
			saved, err := db.GetBrowserTab(ctx, a.ProfileID, id)
			requireOK(t, err)
			if saved.RequestedRuntime != string(RuntimeHeadless) || !saved.Muted || !tab.Muted {
				t.Fatalf("Rollback changed the source runtime or mute setting for %s", id)
			}
		}
		desktop.reject = false
		result, err := m.SwitchRuntime(ctx, a, first.TabID, req)
		desktop.onAttach = nil
		requireOK(t, err)
		if len(result.MigratedTabs) != 2 || len(desktop.pages[2].cookies) != 1 {
			t.Fatal("The switch did not migrate both tabs with the shared jar.")
		}
		for _, id := range []string{first.TabID, second.TabID} {
			switched, err := m.Get(ctx, a, id)
			requireOK(t, err)
			if switched.RuntimeReason != runtimeSwitched || switched.State != "ready" ||
				!switched.Viewer.CanDrive || !switched.Viewer.CanClose {
				t.Fatalf("Tab after the runtime switch = %+v", switched)
			}
			live, err := m.lookup(ctx, a, id)
			requireOK(t, err)
			methods := live.driver.(*runtimeTestPage).recordedMethods()
			wantMuted := id == first.TabID
			muteIndex := slices.Index(methods, "SetMuted(true)")
			if switched.Muted != wantMuted {
				t.Fatalf("Tab %s muted = %t, want %t. Driver calls = %v", id, switched.Muted, wantMuted, methods)
			}
			if muteIndex < 0 || muteIndex >= slices.Index(methods, "Page.enable") {
				t.Fatalf("The new driver must attempt mute before page startup. Calls = %v", methods)
			}
			saved, err := db.GetBrowserTab(ctx, a.ProfileID, id)
			requireOK(t, err)
			if saved.RequestedRuntime != string(RuntimeDesktop) || saved.Muted != wantMuted {
				t.Fatalf("Tab %s saved runtime = %q, muted = %t", id, saved.RequestedRuntime, saved.Muted)
			}
		}
		joined, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeAuto})
		requireOK(t, err)
		if joined.Runtime != RuntimeDesktop || joined.RuntimeReason != runtimeLeased {
			t.Fatal("An automatic tab did not join the active desktop lease.")
		}
		if slices.Contains(desktop.pages[len(desktop.pages)-1].recordedMethods(), "SetMuted(true)") {
			t.Fatal("The desktop muted a new tab with no saved mute setting.")
		}
		key := ProcessKey{ProfileID: a.ProfileID, BrowserProfile: "default"}
		row, err := m.cfg.Runtime.state.store.checkpoint(ctx, key)
		requireOK(t, err)
		if row.ProfileGen != 2 {
			t.Fatalf("Generation = %d", row.ProfileGen)
		}
		cookies, err := m.cfg.Runtime.state.cookies.Open(key, 2, row.CookieSyncBlob)
		requireOK(t, err)
		if len(cookies) != 1 || cookies[0].Name != "fixture" {
			t.Fatal("The committed checkpoint lacks the source cookie.")
		}
		requireOK(t, m.Close(ctx, a, first.TabID))
		_, err = m.Get(ctx, a, first.TabID)
		requireCloseReason(t, err, CloseByUser)
		desktop.refuseMuteFor = first.TabID
		_, err = m.Reopen(ctx, a, first.TabID, ReopenRequest{})
		requireOK(t, err)
		reopened, err := m.Get(ctx, a, first.TabID)
		requireOK(t, err)
		saved, err := db.GetBrowserTab(ctx, a.ProfileID, first.TabID)
		requireOK(t, err)
		if reopened.State != "ready" || reopened.Muted || saved.Muted {
			t.Fatal("The reopened tab kept a mute setting that the desktop rejected.")
		}
	})
	for _, tc := range []struct {
		name     string
		rollback bool
	}{
		{"Should close a finished Loop tab on switch commit", false},
		{"Should close a finished Loop tab on switch rollback", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, operator, desktop, _ := runtimeService(t)
			agent := Actor{
				Kind: ActorAgent, ID: "agent", RunID: "turn", RunGeneration: 1, LoopRunID: "finished",
				ProfileID: operator.ProfileID, WorkspaceID: operator.WorkspaceID,
			}
			tab, err := m.Open(ctx, agent, OpenRequest{BrowserProfile: profileDefault, Runtime: RuntimeHeadless})
			requireOK(t, err)
			other, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeHeadless})
			requireOK(t, err)
			j := new(serviceJournal)
			m.cfg.Journal = j
			desktop.reject = tc.rollback
			desktop.onAttach = func(ctx context.Context, binding DesktopTab) {
				if binding.ID != tab.TabID {
					return
				}
				// The profile lease is locked and neither driver is available for this tab.
				requireOK(t, m.CloseLoopRunTabs(ctx, agent.LoopRunID, CloseLoopEnded))
			}
			_, err = m.SwitchRuntime(
				ctx,
				operator,
				tab.TabID,
				SwitchRuntimeRequest{Runtime: RuntimeDesktop, Scope: "profile"},
			)
			if (err != nil) != tc.rollback {
				t.Fatalf("Switch rollback = %v, error = %v", tc.rollback, err)
			}
			_, err = m.Get(ctx, operator, tab.TabID)
			requireCloseReason(t, err, CloseLoopEnded)
			_, err = m.Get(ctx, operator, other.TabID)
			requireOK(t, err)
			requireOK(t, m.CloseLoopRunTabs(ctx, agent.LoopRunID, CloseLoopEnded))
			j.requireClose(t, &tab, ActorSystem, CloseLoopEnded)
		})
	}
	t.Run("Should retire a finished Loop tab even when the switch cannot export cookies", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		a.LoopRunID = "finished"
		page := &runtimeTestPage{runtime: RuntimeHeadless}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		j := new(serviceJournal)
		m.cfg.Journal = j
		page.exportErr = errors.New("cookie export failed")
		page.onExport = func(ctx context.Context) {
			page.onExport = nil
			requireOK(t, m.CloseLoopRunTabs(ctx, a.LoopRunID, CloseLoopEnded))
		}
		_, err = m.SwitchRuntime(ctx, a, tab.TabID, SwitchRuntimeRequest{Runtime: RuntimeDesktop})
		if !errors.Is(err, page.exportErr) {
			t.Fatalf("Switch error = %v", err)
		}
		_, err = m.Get(ctx, a, tab.TabID)
		requireCloseReason(t, err, CloseLoopEnded)
		j.requireClose(t, &tab, ActorSystem, CloseLoopEnded)
	})
	t.Run("Should retire a Loop tab once when Done runs during a failed cookie export", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		a.LoopRunID = "finished"
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		j := new(serviceJournal)
		m.cfg.Journal = j
		page := desktop.pages[0]
		page.exportErr = errors.New("cookie export failed")
		page.onExport = func(ctx context.Context) {
			requireOK(t, m.CloseLoopRunTabs(ctx, a.LoopRunID, CloseLoopEnded))
		}
		_, err = m.Execute(ctx, a, opClose, tab.TabID, nil)
		requireOK(t, err)
		m.cleanup.Wait()
		_, err = m.Get(ctx, a, tab.TabID)
		requireCloseReason(t, err, CloseByUser)
		requireOK(t, m.CloseLoopRunTabs(ctx, a.LoopRunID, CloseLoopEnded))
		requireCheckpointFailure(t, j, &tab)
		if !page.isClosed() {
			t.Fatal("The retired Loop still owns its page.")
		}
	})
	t.Run("Should reject a Loop open when Done runs during authorization", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		a.LoopRunID = "finished"
		m.cfg.Authorize = func(ctx context.Context, actor Actor) error {
			return m.CloseLoopRunTabs(ctx, actor.LoopRunID, CloseLoopEnded)
		}
		_, err := m.Execute(ctx, a, opOpen, "", []byte(`{"runtime":"desktop","reveal":true}`))
		requireCloseReason(t, err, CloseLoopEnded)
		if len(desktop.pages) != 0 {
			t.Fatal("The finished Loop started a desktop page.")
		}
	})
	t.Run("Should persist a Loop close when cookie export consumes the cleanup context", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		a.LoopRunID = "finished"
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		j := new(runtimeCloseJournal)
		m.cfg.Journal = j
		cleanup, cancel := context.WithCancel(ctx)
		defer cancel()
		page := desktop.pages[0]
		page.onExport = func(context.Context) { cancel() }
		page.exportErr = context.Canceled
		err = m.CloseLoopRunTabs(cleanup, a.LoopRunID, CloseLoopEnded)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Close after cookie export cancellation = %v", err)
		}
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		rows, err := db.ListOpenBrowserTabs(ctx, a.ProfileID)
		requireOK(t, err)
		if len(rows) != 0 {
			t.Fatalf("Open tabs after Loop retirement = %d", len(rows))
		}
		j.requireClose(t, &tab, ActorSystem, CloseLoopEnded)
	})
	t.Run("Should retire a fresh tab when its Loop finishes before publication", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, operator, desktop, _ := runtimeService(t)
		agent := Actor{
			Kind: ActorAgent, ID: "agent", RunID: "turn", RunGeneration: 1, LoopRunID: "finished",
			ProfileID: operator.ProfileID, WorkspaceID: operator.WorkspaceID,
		}
		j := new(serviceJournal)
		m.cfg.Journal = j
		id := newTabID()
		page := &runtimeTestPage{runtime: RuntimeHeadless}
		m.cfg.OpenPage = func(ctx context.Context, _ headless.Profile) (PageDriver, error) {
			requireOK(t, m.CloseLoopRunTabs(ctx, agent.LoopRunID, CloseLoopEnded))
			return page, nil
		}
		_, err := m.openNew(ctx, agent, id, OpenRequest{Reveal: true})
		requireCloseReason(t, err, CloseLoopEnded)
		_, err = m.Get(ctx, operator, id)
		requireCloseReason(t, err, CloseLoopEnded)
		j.requireClose(t, &TabSnapshot{TabID: id, URL: blankURL}, ActorSystem, CloseLoopEnded)
		if len(desktop.pages) != 0 || !page.isClosed() {
			t.Fatal("The unpublished page retained a driver.")
		}
	})
	t.Run("Should retire a failed source instead of resuming it on rollback", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		page := &runtimeTestPage{runtime: RuntimeHeadless, events: make(chan CDPEvent)}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		desktop.onAttach = func(context.Context, DesktopTab) { page.endEvents(t) }
		desktop.reject = true
		_, err = m.SwitchRuntime(ctx, a, tab.TabID, SwitchRuntimeRequest{Runtime: RuntimeDesktop})
		if err == nil {
			t.Fatal("The rejected cookie import succeeded.")
		}
		m.cleanup.Wait()
		_, err = m.Get(ctx, a, tab.TabID)
		requireCloseReason(t, err, CloseCrashed)
		if !page.isClosed() || !desktop.pages[0].isClosed() {
			t.Fatal("Rollback left a failed driver open.")
		}
	})
	t.Run("Should retire a target that loses events during the final checkpoint", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop})
		requireOK(t, err)
		target := &runtimeTestPage{runtime: RuntimeHeadless, events: make(chan CDPEvent)}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return target, nil }
		syncer := &m.cfg.Runtime.state.cookies
		syncer.Store = switchCheckpointStore{syncer.Store, func() { target.endEvents(t) }}
		_, err = m.SwitchRuntime(ctx, a, tab.TabID, SwitchRuntimeRequest{Runtime: RuntimeHeadless})
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		m.cleanup.Wait()
		_, err = m.Get(ctx, a, tab.TabID)
		requireCloseReason(t, err, CloseCrashed)
		if !target.isClosed() || !desktop.pages[0].isClosed() {
			t.Fatal("The switch left the old or failed driver open.")
		}
	})
	for _, tc := range []struct {
		name  string
		clear bool
	}{
		{name: "Should cancel a middle-click open when a runtime switch retires the opener"},
		{name: "Should cancel a middle-click open when a profile clear retires the opener", clear: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, a, desktop, _ := runtimeService(t)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			entered, resume, waiting := make(chan struct{}), make(chan struct{}), make(chan struct{})
			worker := &wakeWaitContext{joined: sync.OnceFunc(func() { close(waiting) })}
			// The opener is still live at selection. Reserve the child only after
			// the writer has selected the tabs it will retire.
			signalEntry := sync.OnceFunc(func() { close(entered) })
			m.cfg.Authorize = func(call context.Context, _ Actor) error {
				if call == worker {
					signalEntry()
					select {
					case <-resume:
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				return call.Err()
			}
			tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
			requireOK(t, err)
			source, err := m.lookup(ctx, a, tab.TabID)
			requireOK(t, err)
			work, stop := context.WithTimeout(source.media.life, 10*time.Second)
			defer stop()
			worker.Context = work
			finished := make(chan error, 1)
			source.workers.Go(func() {
				_, err := source.openIndependent(worker, &pageCause{actor: a}, blankURL)
				finished <- err
			})
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			var childID string
			waitForReader := func() {
				close(resume)
				// The gate reads Done after the child enters both maps.
				select {
				case <-waiting:
				case <-ctx.Done():
					t.Error(ctx.Err())
					return
				}
				m.mu.Lock()
				defer m.mu.Unlock()
				for _, child := range m.pending {
					if m.tabs[child.id] == child && child.info.OpenerTabID == tab.TabID {
						childID = child.id
					}
				}
			}
			if tc.clear {
				m.cfg.ObserveTab = func(_ context.Context, _ Actor, view *TabSnapshot, reason CloseReason) {
					if reason == CloseProfileCleared && view.TabID == tab.TabID {
						waitForReader()
					}
				}
				err = m.ClearProfile(ctx, a, tab.BrowserProfile)
				requireOK(t, err)
				_, err = m.Get(ctx, a, tab.TabID)
				requireCloseReason(t, err, CloseProfileCleared)
			} else {
				desktop.onAttach = func(context.Context, DesktopTab) { waitForReader() }
				result, err := m.SwitchRuntime(ctx, a, tab.TabID, SwitchRuntimeRequest{Runtime: RuntimeDesktop})
				requireOK(t, err)
				if !slices.Equal(result.MigratedTabs, []string{tab.TabID}) {
					t.Fatalf("Migrated tabs = %v", result.MigratedTabs)
				}
			}
			if childID == "" {
				t.Fatal("The worker did not reserve a child before the opener stopped.")
			}
			select {
			case err := <-finished:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("Middle-click open error = %v", err)
				}
			default:
				t.Fatal("The writer returned before the opener worker stopped.")
			}
			m.mu.Lock()
			_, dormant := m.dormant[childID]
			reserved := len(m.pending) != 0 || m.tabs[childID] != nil || dormant
			m.mu.Unlock()
			if reserved {
				t.Fatal("The canceled child still has a reservation or a catalog entry.")
			}
			db, _, err := m.storage(ctx, a)
			requireOK(t, err)
			rows, err := db.ListOpenBrowserTabs(ctx, a.ProfileID)
			requireOK(t, err)
			for _, row := range rows {
				if row.ID == childID {
					t.Fatal("The canceled child has a saved open tab.")
				}
			}
		})
	}
	t.Run("Should release the profile lease before joining a popup worker during a runtime switch", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		source, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		binding := AttachBinding{a.ProfileID, a.WorkspaceID, tab.TabID, AttachRead}
		var ticket AttachTicket
		var ticketErr error
		registered := make(chan error, 1)
		desktop.onAttach = func(context.Context, DesktopTab) {
			source.workers.Go(func() {
				<-source.watchDone
				// Fail without blocking shutdown if the switch still holds the lease.
				if !source.lease.mu.TryLock() {
					registered <- errors.New("profile lease still locked during driver retirement")
					return
				}
				source.lease.mu.Unlock()
				// The replacement is live while the old hub waits for this worker.
				ticket, ticketErr = m.MintAttachTicket(ctx, a, binding)
				registered <- source.registerPopup(ctx, &popupPage{opener: source, PageDriver: source.driver})
			})
		}
		_, err = m.SwitchRuntime(ctx, a, tab.TabID, SwitchRuntimeRequest{Runtime: RuntimeDesktop})
		requireOK(t, err)
		select {
		case err := <-registered:
			requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		default:
			t.Fatal("The switch returned before the popup worker stopped.")
		}
		requireOK(t, ticketErr)
		stream, err := m.Attach(ctx, a, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		requireOK(t, stream.Close(ctx))
		runtime, _, ids := source.lease.State()
		if runtime != RuntimeDesktop || !slices.Equal(ids, []string{tab.TabID}) {
			t.Fatalf("Lease after the switch = %s, tabs = %v", runtime, ids)
		}
	})
	t.Run("Should keep the original driver when a modal blocks the switch", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		source, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		source.mu.Lock()
		source.info.PendingDialog = &Dialog{Type: "alert"}
		source.mu.Unlock()
		_, err = m.SwitchRuntime(ctx, a, tab.TabID, SwitchRuntimeRequest{Runtime: RuntimeDesktop})
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		got, err := m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		if got.PendingDialog == nil || got.Control.Draining || len(desktop.pages) > 0 {
			t.Fatal("The runtime switch lost the dialog or started the new driver.")
		}
	})
	t.Run("Should require explicit takeover when an agent drives the desktop tab", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, operator, desktop, _ := runtimeService(t)
		var binding DesktopTab
		desktop.onAttach = func(_ context.Context, tab DesktopTab) { binding = tab }
		agent := Actor{
			Kind: ActorAgent, ID: "agent", RunID: "turn", RunGeneration: 1,
			ProfileID: operator.ProfileID, WorkspaceID: operator.WorkspaceID,
		}
		tab, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		control, err := m.SetControl(ctx, agent, tab.TabID, ControlTake)
		requireOK(t, err)
		err = binding.Notify(ctx, "human_input", false, control.Epoch+1, operator.ID)
		requireCode(t, err, ErrorCodeControlLost)
		current, err := m.Get(ctx, operator, tab.TabID)
		requireOK(t, err)
		if current.Control.Owner != agent.OwnerKey() || current.Control.Epoch != control.Epoch {
			t.Fatalf("Native input changed control = %+v", current.Control)
		}
		_, err = m.SetControl(ctx, operator, tab.TabID, ControlTake)
		requireOK(t, err)
		if binding.Writer() != ActorHuman {
			t.Fatal("Explicit takeover did not transfer control.")
		}
	})
	t.Run("Should journal the redacted tab title on close before desktop reconnect", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		var binding DesktopTab
		desktop.onAttach = func(_ context.Context, tab DesktopTab) { binding = tab }
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		live.values.Register("private-value")
		live.mu.Lock()
		live.info.Title = "Report private-value"
		live.mu.Unlock()
		j := new(serviceJournal)
		m.cfg.Journal = j
		desktop.offline = true
		requireOK(t, binding.Notify(ctx, "disconnected", false, 0, a.ID))
		_, err = m.Execute(ctx, a, opClose, tab.TabID, nil)
		requireOK(t, err)
		tab.Title = "Report " + redacted
		j.requireClose(t, &tab, ActorHuman, CloseByUser)
	})
	t.Run("Should hide a pending login on dormant close after desktop disconnect", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		var binding DesktopTab
		desktop.onAttach = func(_ context.Context, tab DesktopTab) { binding = tab }
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		live.mu.Lock()
		live.info.Title = "Private login"
		live.info.URL = "https://example.org/private"
		live.mu.Unlock()
		_, err = m.RequestLogin(ctx, a, tab.TabID, LoginRequest{Reason: "Complete MFA"})
		requireOK(t, err)
		j := new(serviceJournal)
		m.cfg.Journal = j
		desktop.offline = true
		requireOK(t, binding.Notify(ctx, "disconnected", false, 0, a.ID))
		tabs, err := m.List(ctx, a, ListRequest{})
		requireOK(t, err)
		if len(tabs.Tabs) != 1 || tabs.Tabs[0].Title != "" || tabs.Tabs[0].URL != "" {
			t.Fatal("The dormant tab exposed the login page.")
		}
		_, err = m.Execute(ctx, a, opClose, tab.TabID, nil)
		requireOK(t, err)
		j.requireClose(t, &TabSnapshot{TabID: tab.TabID}, ActorHuman, CloseByUser)
	})
	t.Run("Should preserve tab origin, desktop intent and native size across relay loss", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		var binding DesktopTab
		desktop.onAttach = func(_ context.Context, tab DesktopTab) { binding = tab }
		agent := Actor{
			Kind: ActorAgent, ID: "agent", RunID: "turn", RunGeneration: 1,
			ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID,
		}
		initial, err := m.Open(ctx, a, OpenRequest{
			origin: creatorOf(agent), Reveal: true, Viewport: Viewport{Mode: viewportFill},
		})
		requireOK(t, err)
		showRuntimeGuest(t, m, a, initial.TabID)
		page := desktop.pages[0]
		beforeSize := page.recordedMethods()
		if slices.Contains(beforeSize, "Emulation.setDeviceMetricsOverride") {
			t.Fatal("The desktop applied a metrics override in fill mode.")
		}
		requireOK(t, binding.ViewerSize(ctx, 944, 733))
		for _, method := range page.recordedMethods()[len(beforeSize):] {
			if method == "Emulation.setDeviceMetricsOverride" || method == "Emulation.clearDeviceMetricsOverride" {
				t.Fatalf("The size report sent %s back to the guest.", method)
			}
		}
		snapshot, err := m.Get(ctx, a, initial.TabID)
		requireOK(t, err)
		if snapshot.Viewport != (Viewport{Mode: viewportFill, Width: 944, Height: 733}) {
			t.Fatal("The guest layout size was lost.")
		}
		requireOK(t, binding.Notify(ctx, "human_input", false, 2, a.ID))
		current, err := m.Get(ctx, a, initial.TabID)
		requireOK(t, err)
		if current.Control.Owner != a.OwnerKey() || binding.Writer() != ActorHuman {
			t.Fatal("The desktop used the transport identity.")
		}
		desktop.offline = true
		requireOK(t, binding.Notify(ctx, "disconnected", false, 0, a.ID))
		if len(desktop.pages) != 1 || !desktop.pages[0].isClosed() {
			t.Fatal("The disconnected page was not retired.")
		}
		_, err = m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		desktop.offline = false
		m.restoreDesktop(ctx, a)
		recovered, err := m.Get(ctx, a, initial.TabID)
		requireOK(t, err)
		if recovered.Runtime != RuntimeDesktop || len(desktop.pages) != 2 {
			t.Fatal("The relay did not recover the desktop tab.")
		}
		if recovered.Origin == nil || recovered.Origin.CreatorKind != ActorAgent || !recovered.Origin.Background {
			t.Fatalf("Tab origin after relay recovery = %+v", recovered.Origin)
		}
		requireOK(t, m.Close(ctx, a, initial.TabID))
		requireOK(t, binding.Notify(ctx, "crashed", false, 0, a.ID))
		m.restoreDesktop(ctx, a)
		if len(desktop.pages) != 2 {
			t.Fatal("A late crash reopened a closed tab.")
		}
	})
	t.Run("Should deny a remote desktop restore without binding a guest or blocking headless tabs", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		saved, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		auto, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeAuto, Reveal: true})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) {
			return map[string]bool{saved.TabID: true, auto.TabID: true}, nil
		}, nil))
		m.cfg.Runtime.Remote = func(context.Context) bool { return true }
		_, err = m.Get(ctx, a, saved.TabID)
		requireCode(t, err, ErrorCodePermissionDenied)
		if len(desktop.pages) != 2 {
			t.Fatal("The remote GET created a desktop guest.")
		}
		old, release := holdHeadlessStop(ctx, t, m, a)
		// The restore worker checks locality inside the profile open gate. Keep
		// the last driver in cleanup until that worker has made its first decision.
		state := m.cfg.Runtime.state
		var first sync.Once
		var waited atomic.Bool
		m.cfg.Runtime.Remote = func(context.Context) bool {
			state.mu.Lock()
			done := state.opening[old.lease.key]
			state.mu.Unlock()
			if done != nil {
				first.Do(func() {
					m.cleanup.Go(func() {
						<-done
						old.lease.mu.Lock()
						waited.Store(old.lease.runtimeChanged != nil)
						old.lease.mu.Unlock()
						release()
					})
				})
			}
			return false
		}
		local, err := m.Get(ctx, a, saved.TabID)
		requireOK(t, err)
		if !waited.Load() || local.Runtime != RuntimeDesktop || len(desktop.pages) != 3 {
			t.Fatalf("Local restore waited=%t, runtime=%s, guests=%d", waited.Load(), local.Runtime, len(desktop.pages))
		}
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		row, err := db.GetBrowserTab(ctx, a.ProfileID, saved.TabID)
		requireOK(t, err)
		if row.RequestedRuntime != string(RuntimeDesktop) {
			t.Fatalf("The closing headless driver replaced the saved runtime with %q.", row.RequestedRuntime)
		}
		m.cfg.Runtime.Remote = func(context.Context) bool { return true }
		_, err = m.Get(ctx, a, auto.TabID)
		requireCode(t, err, ErrorCodePermissionDenied)
		if len(desktop.pages) != 3 {
			t.Fatal("The remote GET created a guest through the active desktop lease.")
		}
	})
	t.Run("Should leave a saved windowless desktop tab dormant on relay connect", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) { return nil, nil }, nil))
		m.restoreDesktop(ctx, a)
		page, err := m.List(ctx, a, ListRequest{})
		requireOK(t, err)
		if len(desktop.pages) != 1 || len(page.Tabs) != 1 || page.Tabs[0].TabID != tab.TabID ||
			page.Tabs[0].State != "dormant" || page.Tabs[0].Runtime != RuntimeDesktop {
			t.Fatalf("Tabs after relay connect = %+v", page.Tabs)
		}
		desktop.offline = true
		m.cfg.Runtime.Remote = func(context.Context) bool { return true }
		remote, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		if remote.Runtime != RuntimeHeadless {
			t.Fatalf("Remote runtime = %q", remote.Runtime)
		}
	})
	for _, first := range []RuntimeKind{RuntimeAuto, RuntimeHeadless} {
		t.Run("Should restore a shared headless lease with "+string(first)+" first", func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, a, desktop, _ := runtimeService(t)
			head, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless, Reveal: true})
			requireOK(t, err)
			auto, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeAuto, Reveal: true})
			requireOK(t, err)
			requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
			requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) {
				return map[string]bool{head.TabID: true, auto.TabID: true}, nil
			}, nil))
			ids := []string{head.TabID, auto.TabID}
			if first == RuntimeAuto {
				slices.Reverse(ids)
			}
			for _, id := range ids {
				tab, err := m.Get(ctx, a, id)
				requireOK(t, err)
				if tab.Runtime != RuntimeHeadless || len(desktop.pages) != 0 {
					t.Fatalf("Restored tab = %+v", tab)
				}
			}
		})
	}
	t.Run("Should apply the configured default to a visible legacy tab", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		initial, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.Close(ctx, a, initial.TabID))
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		row, err := db.GetBrowserTab(ctx, a.ProfileID, initial.TabID)
		requireOK(t, err)
		row.ID, row.RequestedRuntime = "brw_legacy", ""
		requireOK(t, db.SaveBrowserTab(ctx, row, true))
		m.cfg.Runtime.Default = RuntimeHeadless
		requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) {
			return map[string]bool{row.ID: true}, nil
		}, nil))
		tab, err := m.Get(ctx, a, row.ID)
		requireOK(t, err)
		if tab.Runtime != RuntimeHeadless || len(desktop.pages) != 0 {
			t.Fatalf("Legacy tab = %+v", tab)
		}
	})
	t.Run("Should choose the local desktop for a restored visible window without a transport ID", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := runtimeService(t)
		ctx := t.Context()
		initial, err := m.Open(ctx, a, OpenRequest{Reveal: true})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, initial.TabID)
		requireOK(t, err)
		requireOK(t, m.closeTab(ctx, live, ""))
		requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) {
			return map[string]bool{initial.TabID: true}, nil
		}, nil))
		view, err := m.Get(ctx, a, initial.TabID)
		requireOK(t, err)
		if view.Runtime != RuntimeDesktop {
			t.Fatal("The visible window lost its desktop intent.")
		}
	})
	t.Run(
		"Should recover a failed desktop guest without replacing its sibling or changing runtime",
		func(t *testing.T) {
			t.Parallel()
			m, a, _, _ := runtimeService(t)
			ctx := t.Context()
			first, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop})
			requireOK(t, err)
			second, err := m.Open(ctx, a, OpenRequest{})
			requireOK(t, err)
			source, err := m.lookup(ctx, a, first.TabID)
			requireOK(t, err)
			sibling, err := m.lookup(ctx, a, second.TabID)
			requireOK(t, err)
			showRuntimeGuest(t, m, a, first.TabID)
			requireOK(t, m.desktopDetached(ctx, source))
			current, err := m.lookup(ctx, a, second.TabID)
			requireOK(t, err)
			if current != sibling {
				t.Fatal("The sibling was replaced.")
			}
			for _, id := range []string{first.TabID, second.TabID} {
				tab, err := m.lookup(ctx, a, id)
				requireOK(t, err)
				if tab.snapshot().Runtime != RuntimeDesktop || tab.lease != source.lease || tab == source {
					t.Fatal("The profile lost its native binding.")
				}
			}
		},
	)
	t.Run("Should close live and saved profile tabs once even if the journal fails", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := runtimeService(t)
		ctx := t.Context()
		saved, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.RestoreWorkspace(ctx, a, nil, nil))
		live, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		j := &serviceJournal{err: errors.New("journal unavailable")}
		m.cfg.Journal = j
		result, err := m.ProfileClear(ctx, a, profileDefault, false)
		requireOK(t, err)
		if !result.Cleared || result.ClosedTabs != 2 || len(j.operations) != 2 {
			t.Fatalf("Profile clear = %+v, journal = %+v", result, j.operations)
		}
		for _, tab := range []*TabSnapshot{&saved, &live} {
			_, err = m.Get(ctx, a, tab.TabID)
			requireCloseReason(t, err, CloseProfileCleared)
			j.requireTabClose(t, tab, ActorSystem, CloseProfileCleared)
		}
	})
	t.Run("Should save the final shared checkpoint before removing a workspace", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := runtimeService(t)
		tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.CheckpointTab(ctx, a, tab.TabID))
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		page := live.driver.(*runtimeTestPage)
		page.cookies = []Cookie{{Name: "latest", Session: true}}
		h, err := m.PrepareWorkspaceRemoval(ctx, a.WorkspaceID)
		requireOK(t, err)
		m.cfg.Database = func(context.Context, string) (*workspacedb.DB, error) {
			return nil, errors.New("workspace already removed")
		}
		page.exportErr = errors.New("temporary export failure")
		if err := m.CommitWorkspaceRemoval(ctx, h); !errors.Is(err, page.exportErr) || page.isClosed() {
			t.Fatalf("failed export closed the driver or lost its error: %v", err)
		}
		page.exportErr = nil
		requireOK(t, m.CommitWorkspaceRemoval(ctx, h))
		if !page.isClosed() {
			t.Fatal("workspace driver remained open")
		}
		key := ProcessKey{ProfileID: a.ProfileID, BrowserProfile: profileDefault}
		row, err := m.cfg.Runtime.state.store.checkpoint(ctx, key)
		requireOK(t, err)
		cookies, err := m.cfg.Runtime.state.cookies.Open(key, 1, row.CookieSyncBlob)
		requireOK(t, err)
		if len(cookies) != 1 || cookies[0].Name != "latest" {
			t.Fatal("workspace removal kept a stale checkpoint")
		}
	})
	t.Run(
		"Should scope profile deletion and preserve shared profiles on workspace removal",
		func(t *testing.T) {
			t.Parallel()
			m, a, _, purges := runtimeService(t)
			ctx := t.Context()
			b := a
			b.ProfileID = "beta"
			for _, actor := range []Actor{a, b} {
				_, err := m.CreateProfile(ctx, actor, CreateProfileRequest{ID: "qa", Name: "QA"})
				requireOK(t, err)
			}
			requireOK(t, m.ClearProfile(ctx, a, "qa"))
			queue := globaldb.BrowserPurges{DB: m.cfg.Runtime.Catalog.(*globaldb.BrowserCatalog).DB}
			read := func() []globaldb.DesktopPartitionPurge {
				rows, err := queue.Pending(ctx)
				requireOK(t, err)
				return rows
			}
			first := read()[0]
			requireOK(t, m.ClearProfile(ctx, a, "qa"))
			_, err := m.Open(ctx, a, OpenRequest{BrowserProfile: "qa", Runtime: RuntimeDesktop})
			requireCode(t, err, ErrorCodeDesktopUnavailable)
			requireOK(t, m.DeleteProfile(ctx, a, "qa"))
			list, err := m.ListProfiles(ctx, b)
			requireOK(t, err)
			if len(list) != 3 || len(read()) != 1 || read()[0] != first || first.WorkspaceID != "" ||
				first.ProfileID != a.ProfileID {
				t.Fatal("Unexpected profile purge scope.")
			}
			requireOK(t, purges.Acknowledge(ctx, first.ID))
			h, err := m.PrepareWorkspaceRemoval(ctx, a.WorkspaceID)
			requireOK(t, err)
			if len(purges.pending) != 0 || len(purges.staged) != 0 {
				t.Fatal("Workspace removal staged a shared partition.")
			}
			requireOK(t, m.RollbackWorkspaceRemoval(ctx, h))
			if len(purges.pending) != 0 || len(purges.staged) != 0 {
				t.Fatal("The rollback retained a purge.")
			}
			h, err = m.PrepareWorkspaceRemoval(ctx, a.WorkspaceID)
			requireOK(t, err)
			requireOK(t, m.CommitWorkspaceRemoval(ctx, h))
			b.WorkspaceID = "@user"
			list, err = m.ListProfiles(ctx, b)
			requireOK(t, err)
			if len(purges.pending) != 0 || len(list) != 3 {
				t.Fatal("Workspace removal affected a shared profile.")
			}
		},
	)
	t.Run("Should require a current desktop answer before unload", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := &unloadTestPage{activity: DesktopActivity{ClientID: "desk", Document: "first", Typed: true}}
		tab := testInputStream(t, AttachRead, page).tab
		c := tab.control
		defer c.Close()
		c.bindPage(tab)
		c.documentChanged("first")
		if err := tab.prepareUnload(ctx); !errors.Is(err, errPageInUse) || !c.sleepHeld() {
			t.Fatalf("The last typed character did not prevent unload. Got %v", err)
		}
		c.documentChanged("second")
		if err := tab.prepareUnload(ctx); !errors.Is(err, errPageInUse) || c.sleepHeld() {
			t.Fatalf("A stale answer affected the new document. Got %v", err)
		}
		page.activity = DesktopActivity{ClientID: "desk", Document: "second"}
		requireOK(t, tab.prepareUnload(ctx))
		page.err = context.DeadlineExceeded
		if err := tab.prepareUnload(ctx); !errors.Is(err, context.DeadlineExceeded) || !c.sleepHeld() {
			t.Fatalf("The timeout did not prevent unload. Got %v", err)
		}
		c.documentChanged("third")
		if c.sleepHeld() {
			t.Fatal("The timeout blocked another document.")
		}
	})
	t.Run("Should hold only the current document and keep the input time bound to its epoch", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, operator, desktop, _ := runtimeService(t)
		var binding DesktopTab
		desktop.onAttach = func(_ context.Context, b DesktopTab) { binding = b }
		view, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeDesktop})
		requireOK(t, err)
		live, err := m.lookup(ctx, operator, view.TabID)
		requireOK(t, err)
		c := live.control
		c.documentChanged("first")
		requireOK(t, c.Take(ctx, operator))
		c.mu.Lock()
		before := c.page.lastInput
		c.mu.Unlock()
		old := DesktopActivity{Type: "input_activity", Epoch: 1, Document: "first", Typed: true}
		requireOK(t, binding.Activity(ctx, old))
		c.mu.Lock()
		after := c.page.lastInput
		c.mu.Unlock()
		if !c.sleepHeld() || before != after {
			t.Fatal("An earlier epoch lost its typed flag or changed the control timer.")
		}
		c.documentChanged("second")
		requireOK(t, binding.Activity(ctx, old))
		if c.sleepHeld() {
			t.Fatal("An earlier document blocked sleep.")
		}
		requireOK(t, binding.Activity(ctx, DesktopActivity{Type: "dependent_window", Count: 1}))
		if !c.sleepHeld() {
			t.Fatal("A dependent window did not hold its opener.")
		}
		desktop.offline = true
		requireOK(t, binding.Notify(ctx, "disconnected", false, 0, operator.ID))
		if c.sleepHeld() {
			t.Fatal("A disconnected desktop kept its window hold.")
		}
	})
	t.Run("Should negotiate only declared desktop capabilities without changing the old ticket", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		raw := []byte(`{"desktop_client_id":"desk","product_wc_id":17}`)
		for _, tc := range []struct {
			header string
			want   []string
		}{
			{"", nil},
			{"future_only", nil},
			{"cookie_checkpoint", []string{"cookie_checkpoint"}},
			{"page_position", []string{"page_position"}}, {"certificate_trust", []string{"certificate_trust"}},
			{"input_lease,page_dialogs,http_auth,hook_workspaces", []string{"input_lease", "page_dialogs", "http_auth", "hook_workspaces"}},
			{"input_activity, dependent_window, input_activity, unknown", []string{"input_activity", "dependent_window"}},
			{"chrome_files", []string{"chrome_files"}}, {"dia_files", []string{"dia_files"}},
			{"audio_state,cookie-encryption", []string{"audio_state", "cookie-encryption"}},
		} {
			req := ctx
			if tc.header != "" {
				req = WithDesktopCapabilities(ctx, tc.header)
			}
			value, err := m.relayTicket(req, a, raw)
			requireOK(t, err)
			result := value.(RelayTicketResult)
			want := []string{
				"input_activity",
				dependentWindow,
				"page_open",
				"gesture",
				"audio_state",
				"cookie-encryption",
				"input_lease",
				"page_dialogs",
				"http_auth",
				"hook_workspaces",
				"page_position",
				"certificate_trust",
				"cookie_checkpoint",
				"chrome_files",
				"dia_files",
			}
			if tc.header == "" {
				want = nil
			}
			if (tc.header == "") != (result.Capabilities == nil) || !slices.Equal(result.Capabilities, want) {
				t.Fatalf("Capabilities = %v", result.Capabilities)
			}
			client, server := net.Pipe()
			requireOK(t, m.ServeDesktopRelay(ctx, a, result.Ticket, server))
			requireOK(t, errors.Join(client.Close(), server.Close()))
			if !slices.Equal(desktop.relay.Capabilities, tc.want) {
				t.Fatalf("Negotiated = %v", desktop.relay.Capabilities)
			}
		}
	})
	t.Run("Should recover only the guest on screen without another reveal", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, operator, desktop, _ := runtimeService(t)
		agent := Actor{
			Kind:          ActorAgent,
			ID:            "agent",
			ProfileID:     operator.ProfileID,
			WorkspaceID:   operator.WorkspaceID,
			RunID:         "run",
			RunGeneration: 1,
		}
		var bindings []DesktopTab
		desktop.onAttach = func(_ context.Context, b DesktopTab) { bindings = append(bindings, b) }
		var agentTab string
		for range 3 {
			view, err := m.Open(ctx, agent, OpenRequest{Reveal: true})
			requireOK(t, err)
			if view.Runtime != RuntimeHeadless || view.BrowserProfile != profileAgents || len(bindings) != 0 {
				t.Fatalf("Unexpected runtime %s in %s", view.Runtime, view.BrowserProfile)
			}
			agentTab = view.TabID
		}
		for range 2 {
			_, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeDesktop})
			requireOK(t, err)
		}
		showRuntimeGuest(t, m, operator, bindings[0].ID)
		events, err := m.CatalogStream(ctx, operator, CatalogRequest{WorkspaceID: operator.WorkspaceID})
		requireOK(t, err)
		<-events
		desktop.offline = true
		for _, b := range bindings {
			requireOK(t, b.Notify(ctx, "disconnected", false, 0, operator.ID))
			if m.dormant[b.ID].request.Reveal {
				t.Fatal("Recovery requested a reveal.")
			}
		}
		desktop.offline = false
		m.restoreDesktop(ctx, operator)
		if len(bindings) != 3 || bindings[2].ID != bindings[0].ID {
			t.Fatal("Recovery must restore only the visible desktop guest.")
		}
		if !m.dormant[bindings[1].ID].listed(operator) {
			t.Fatal("Recovery lost the dormant tab.")
		}
		for len(events) > 0 {
			if e := <-events; e.Reveal != nil {
				t.Fatal("Recovery emitted a reveal.")
			}
		}
		requireOK(t, m.Reveal(ctx, agent, RevealEvent{TabID: agentTab, TurnAge: 41 * time.Second}))
		for {
			select {
			case e := <-events:
				if e.Reveal == nil {
					continue
				}
				if e.EventID != "" || e.Reveal.TurnAge != 41*time.Second || e.Reveal.ExpiresIn != 10*time.Second {
					t.Fatal(e)
				}
				return
			default:
				t.Fatal("Missing live reveal.")
			}
		}
	})
	t.Run("Should free the failed desktop slot and leave no stored row", func(t *testing.T) {
		t.Parallel()
		m, a, desktop, _ := runtimeService(t)
		ctx := t.Context()
		m.cfg.WorkspaceTabs = 2
		_, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop})
		requireOK(t, err)
		agent := Actor{
			Kind:          ActorAgent,
			ID:            "agent",
			ProfileID:     a.ProfileID,
			WorkspaceID:   a.WorkspaceID,
			RunID:         "run",
			RunGeneration: 1,
		}
		desktop.attachErr = DesktopUnavailable("attach_failed")
		_, err = m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop})
		if failure, ok := errors.AsType[*Error](
			err,
		); !ok || failure.Code != ErrorCodeDesktopUnavailable ||
			failure.Cause != "attach_failed" {
			t.Fatalf("Open error = %v", err)
		}
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		rows, err := db.ListBrowserTabs(ctx, a.ProfileID)
		requireOK(t, err)
		if len(rows) != 1 {
			t.Fatalf("Stored rows = %d", len(rows))
		}
		desktop.attachErr = nil
		view, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		if view.Runtime != RuntimeHeadless || view.BrowserProfile != profileAgents {
			t.Fatalf("Runtime = %s, profile = %s", view.Runtime, view.BrowserProfile)
		}
	})
	t.Run("Should bind a single use relay ticket to the operator profile and product window", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		desktop := &runtimeTestDesktop{}
		m := NewService(&ServiceConfig{Runtime: RuntimeConfig{Desktop: desktop, Purges: &profileFixture{}}})
		a := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "alpha", IsOperator: true}
		raw := []byte(`{"desktop_client_id":"client","product_wc_id":42}`)
		v, err := m.executeRuntime(ctx, a, "relay-ticket", "", raw)
		requireOK(t, err)
		token := v.(RelayTicketResult).Ticket
		client, server := net.Pipe()
		t.Cleanup(func() {
			if err := errors.Join(client.Close(), server.Close(), m.Shutdown(context.WithoutCancel(ctx))); err != nil {
				t.Error(err)
			}
		})
		requireOK(t, m.ServeDesktopRelay(ctx, a, token, server))
		if desktop.relay.ClientID != "client" || desktop.relay.ProductWCID != 42 || desktop.relay.ProfileID != "alpha" {
			t.Fatal("The relay lost its binding.")
		}
		requireCode(t, m.ServeDesktopRelay(ctx, a, token, server), ErrorCodePermissionDenied)
		v, err = m.executeRuntime(ctx, a, "relay-ticket", "", raw)
		requireOK(t, err)
		a.ProfileID = "beta"
		requireCode(t, m.ServeDesktopRelay(ctx, a, v.(RelayTicketResult).Ticket, server), ErrorCodePermissionDenied)
	})
}

func requireCheckpointFailure(t *testing.T, journal *serviceJournal, tab *TabSnapshot) {
	t.Helper()
	if len(journal.operations) != 2 {
		t.Fatalf("Expected a close and a cleanup failure, got %+v", journal.operations)
	}
	closed := serviceJournal{operations: journal.operations[:1]}
	closed.requireClose(t, tab, ActorHuman, CloseByUser)
	entry := journal.operations[1]
	if entry.TabID != tab.TabID || entry.Kind != "cleanup" || entry.Outcome != journalFailed ||
		entry.Detail == nil || entry.Detail.Action != "cookie_checkpoint" || entry.ErrorCode == "" {
		t.Fatalf("Cookie cleanup failure = %+v", entry)
	}
}

type delayedClosePage struct {
	runtimeTestPage
	started chan struct{}
	release chan struct{}
}

func (p *delayedClosePage) Close(ctx context.Context) error {
	close(p.started)
	select {
	case <-p.release:
		return errors.New("driver did not stop cleanly")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func holdHeadlessStop(ctx context.Context, t *testing.T, m *Manager, a Actor) (*liveTab, func()) {
	t.Helper()
	page := &delayedClosePage{started: make(chan struct{}), release: make(chan struct{})}
	page.runtime = RuntimeHeadless
	page.cookies = []Cookie{{Name: "latest", Session: true}}
	release := sync.OnceFunc(func() { close(page.release) })
	t.Cleanup(release)
	open := m.cfg.OpenPage
	m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }
	tab, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
	requireOK(t, err)
	m.cfg.OpenPage = open
	old, err := m.lookup(ctx, a, tab.TabID)
	requireOK(t, err)
	requireOK(t, m.Close(ctx, a, tab.TabID))
	select {
	case <-page.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	return old, release
}

func openDesktopDuringStop(ctx context.Context, t *testing.T, old *liveTab) <-chan error {
	t.Helper()
	waiting := make(chan struct{})
	signal := sync.OnceFunc(func() { close(waiting) })
	// Database reads can also consult Done. Only signal after lease registration.
	// The open reads the database again while it holds the lease, so Done takes the lock only until the signal.
	call := &wakeWaitContext{Context: ctx, joined: func() {
		select {
		case <-waiting:
			return
		default:
		}
		old.lease.mu.Lock()
		defer old.lease.mu.Unlock()
		if old.lease.runtimeChanged != nil {
			signal()
		}
	}}
	result := make(chan error, 1)
	go func() {
		_, err := old.manager.Open(call, old.owner, OpenRequest{Runtime: RuntimeDesktop})
		result <- err
	}()
	select {
	case <-waiting:
	case err := <-result:
		t.Fatalf("The open returned before the last driver stopped: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	return result
}

func holdBrowserPage(t *liveTab, hold string) {
	t.manager.mu.Lock()
	defer t.manager.mu.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.control
	c.mu.Lock()
	defer c.mu.Unlock()
	switch hold {
	case "screen":
		c.page.views = map[*Viewer]clientView{new(Viewer): {visible: true}}
	case "typed":
		c.page.typed = true
	case "dependent":
		c.page.dependent = 1
	case "call":
		t.calls++
	case "control":
		c.state.Owner = t.owner.OwnerKey()
	case "dialog":
		t.info.PendingDialog = &Dialog{}
	case "file":
		t.info.PendingFileChoosers = []FileChooser{{}}
	case "download":
		t.media.transfers = make(chan mediaTransfer)
	case "login":
		c.state.LoginReqID = "login"
	case "annotation":
		c.state.Annotating = true
	case "devtools":
		c.state.DevTools = true
	case "audio":
		t.info.Audible = true
	case "monitor":
		t.watches.mu.Lock()
		t.watches.listeners = map[chan monitor.BrowserEvent]string{make(chan monitor.BrowserEvent): "held"}
		t.watches.mu.Unlock()
	}
}

func clearBrowserHold(t *liveTab) {
	t.manager.mu.Lock()
	defer t.manager.mu.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.control
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state = ControlState{Owner: Unclaimed, Epoch: c.state.Epoch}
	c.page.views = nil
	c.page.typed = false
	c.page.dependent = 0
	t.calls = 0
	t.info.PendingDialog = nil
	t.info.PendingFileChoosers = nil
	t.media.transfers = nil
	t.info.Audible = false
	t.watches.mu.Lock()
	t.watches.listeners = nil
	t.watches.mu.Unlock()
}

type startupDesktop struct {
	*runtimeTestDesktop
	page *startupGuest
}

func (d *startupDesktop) Open(_ context.Context, tab DesktopTab) (PageDriver, error) {
	d.page.restore = tab.Restores
	return d.page, nil
}

type startupGuest struct {
	*runtimeTestPage
	restore, stall bool
}

func (p *startupGuest) signIn(ctx context.Context) error {
	select {
	case p.events <- CDPEvent{Method: "Fetch.authRequired", Params: []byte(`{"requestId":"first"}`)}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *startupGuest) Call(ctx context.Context, sid string, epoch uint64, method string, params, result any) error {
	if method == "Page.navigate" {
		if err := p.signIn(ctx); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	}
	return p.runtimeTestPage.Call(ctx, sid, epoch, method, params, result)
}

func (p *startupGuest) Supports(name string) bool { return name == "page_position" }

func (p *startupGuest) RestorePage(ctx context.Context, position *PagePosition) error {
	if !p.restore || p.stopped == nil || len(p.cookies) != 1 || p.cookies[0].Name != "fixture" ||
		!position.current("https://example.test/protected") {
		return errors.New("the saved page started before the cookie import or subscription")
	}
	if p.stall {
		return nil
	}
	return p.signIn(ctx)
}

func TestNativeStartup(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name           string
		restore, stall bool
	}{
		{"Should publish the first sign-in before the navigation reply", false, false},
		{"Should restore cookies before the saved page requests sign-in", true, false},
		{"Should stop a saved page before the first response", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, a, desktop, _ := runtimeService(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			previous, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
			requireOK(t, err)
			requireOK(t, m.Close(ctx, a, previous.TabID))
			m.cleanup.Wait()
			page := &startupGuest{
				runtimeTestPage: &runtimeTestPage{runtime: RuntimeDesktop, events: make(chan CDPEvent, 1)},
				stall:           tc.stall,
			}
			m.cfg.Runtime.Desktop = &startupDesktop{runtimeTestDesktop: desktop, page: page}
			r := OpenRequest{Runtime: RuntimeDesktop, Reveal: true, URL: "https://example.test/protected"}
			if tc.restore {
				r.position = &PagePosition{Entries: []HistoryEntry{{URL: r.URL}}}
			}
			v, err := m.Open(ctx, a, r)
			requireOK(t, err)
			if v.State != tabReady || !v.Loading || v.LoadError != nil || page.restore != tc.restore {
				t.Fatalf("First page = %+v", v)
			}
			live, err := m.lookup(ctx, a, v.TabID)
			requireOK(t, err)
			if tc.stall {
				_, err = m.Navigate(ctx, a, v.TabID, NavigateRequest{Direction: "stop", NavigationID: v.NavigationID})
				requireOK(t, err)
				if live.snapshot().Loading || !slices.Contains(page.recordedMethods(), "Page.stopLoading") {
					t.Fatal("The saved request did not stop.")
				}
				return
			}
			requireOK(t, live.until(ctx, func() (bool, error) { return live.snapshot().PendingDialog != nil, nil }))
			dialog := live.snapshot().PendingDialog
			answer := DialogResponse{DialogID: dialog.DialogID, DocumentGen: dialog.DocumentGen}
			body, err := json.Marshal(ActRequest{Action: actionDialog, Dialog: &answer, TimeoutMS: 1000})
			requireOK(t, err)
			_, err = m.Execute(ctx, a, opAct, v.TabID, body)
			requireOK(t, err)
			if live.snapshot().PendingDialog != nil ||
				!slices.Contains(page.recordedMethods(), "Fetch.continueWithAuth") {
				t.Fatal("The first sign-in did not receive the answer.")
			}
		})
	}
}

func TestPositionRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the selected history entry after a crash or reopen", func(t *testing.T) {
		t.Parallel()
		m, _, op, _ := loginService(t)
		ctx := t.Context()
		db, _, err := m.storage(ctx, op)
		requireOK(t, err)
		v, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, op, v.TabID)
		requireOK(t, err)
		tab.mu.Lock()
		tab.info.URL = "https://example.test/first"
		tab.nav.history.restore(
			&PagePosition{
				Entries: []HistoryEntry{
					{URL: "https://example.test/"},
					{URL: tab.info.URL},
					{URL: "https://example.test/second"},
				},
				Index: 1,
			},
		)
		tab.mu.Unlock()
		requireOK(t, m.persist(ctx, tab, saveNavigation))
		for _, closed := range []bool{false, true} {
			if closed {
				requireOK(t, m.Close(ctx, op, tab.id))
			}
			row, err := db.GetBrowserTab(ctx, op.ProfileID, tab.id)
			requireOK(t, err)
			d, err := dormantFromRow(op, row)
			requireOK(t, err)
			restored := m.newLiveTab(op, row.ID, d.request)
			p := restored.savedPosition()
			if row.Closed != closed || p == nil || p.Index != 1 || len(p.Entries) != 3 || !p.current(row.LastURL) {
				t.Fatalf("Recovered position = %+v", p)
			}
		}
	})
}
