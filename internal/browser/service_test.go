package browser

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
	"github.com/compozy/compozy/internal/browser/driver"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

type servicePage struct {
	PageDriver
	mu          sync.Mutex
	methods     []string
	navigations []string
	network     any
	fail        string
	closed      bool
}

func (*servicePage) NotifyPointer(context.Context, PointerEvent) error { return nil }
func (p *servicePage) DriverGeneration() uint64                        { return 1 }
func (p *servicePage) Call(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.methods = append(p.methods, method)
	switch method {
	case "Network.enable":
		p.network = params
	case "Page.navigate":
		args, _ := params.(map[string]string)
		p.navigations = append(p.navigations, args[fieldURL])
	}
	if method == p.fail {
		return errors.New("CDP unavailable")
	}
	return nil
}
func (p *servicePage) SubscribeEvents(context.Context) (<-chan CDPEvent, error) { return nil, nil }
func (p *servicePage) FenceTakeover(context.Context, uint64) error              { return nil }

func (p *servicePage) Close(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	return nil
}

func (p *servicePage) isClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

func (p *servicePage) recordedMethods() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.methods)
}

func (p *servicePage) resetMethods() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.methods = nil
	p.navigations = nil
}

func (p *servicePage) failOn(method string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fail = method
}

type popupFencePage struct {
	servicePage
	fences int
}

func (p *popupFencePage) FenceTakeover(context.Context, uint64) error {
	p.fences++
	return nil
}

type observedJournalEntry struct {
	JournalEntry
	loopRunID string
}

type serviceJournal struct {
	JournalBackend
	operations []JournalEntry
	observed   chan observedJournalEntry
	err        error
}

func (*serviceJournal) Watch(Actor)                            {}
func (*serviceJournal) ForgetWorkspace(string)                 {}
func (*serviceJournal) Prune(context.Context, time.Time) error { return nil }

func (j *serviceJournal) Record(
	ctx context.Context,
	a Actor,
	_ *TabSnapshot,
	_ *RedactedValues,
	entry JournalEntry,
) error {
	if j.observed != nil {
		select {
		case j.observed <- observedJournalEntry{JournalEntry: entry, loopRunID: a.LoopRunID}:
			return j.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	j.operations = append(j.operations, entry)
	return j.err
}

func (j *serviceJournal) requireClose(t *testing.T, tab *TabSnapshot, actor ActorKind, reason CloseReason) {
	t.Helper()
	if len(j.operations) != 1 {
		t.Fatalf("Expected one close entry, got %+v", j.operations)
	}
	j.requireTabClose(t, tab, actor, reason)
}

func (j *serviceJournal) requireTabClose(t *testing.T, tab *TabSnapshot, actor ActorKind, reason CloseReason) {
	t.Helper()
	for _, entry := range j.operations {
		if entry.TabID != tab.TabID {
			continue
		}
		if entry.Kind != opClose || entry.ActorKind != actor || entry.Outcome != journalOK ||
			entry.Detail == nil || entry.Detail.Action != string(reason) || entry.TabTitle != tab.Title || entry.URL != tab.URL {
			t.Fatalf(
				"Close = %+v, expected %s for %s at %q with title %q",
				entry,
				reason,
				tab.TabID,
				tab.URL,
				tab.Title,
			)
		}
		return
	}
	t.Fatalf("Missing close entry for %s", tab.TabID)
}

type browserHomeFixture struct {
	unreadable   string
	scope        SessionScope
	homes        map[string]string
	facts        map[string]SessionFact
	fail         error
	beforeReturn func()
}

func (d *browserHomeFixture) Home(_ context.Context, scope SessionScope, id string) (SessionFact, error) {
	if d.fail != nil && (d.unreadable == "" || id == d.unreadable) {
		return SessionFact{}, d.fail
	}
	root, ok := d.homes[id]
	if !ok {
		root = id
	}
	home, ok := d.facts[root]
	if !ok || scope != d.scope {
		return SessionFact{}, ErrSessionUnknown
	}
	if d.beforeReturn != nil {
		d.beforeReturn()
	}
	return home, nil
}

func (d *browserHomeFixture) Describe(
	_ context.Context,
	scope SessionScope,
	ids []string,
) (map[string]SessionFact, error) {
	out := make(map[string]SessionFact)
	if scope == d.scope {
		for _, id := range ids {
			if fact, ok := d.facts[id]; ok {
				out[id] = fact
			}
		}
	}
	return out, d.fail
}

func (d *browserHomeFixture) CreatorLabels(
	_ context.Context,
	scope SessionScope,
	keys []string,
) (map[string]string, error) {
	out := make(map[string]string)
	if scope == d.scope {
		for _, key := range keys {
			switch key {
			case "extension:docs":
				out[key] = "Documentation"
			case "app:viewer":
				out[key] = "Preview"
			case "loop:run":
				out[key] = "Checks"
			}
		}
	}
	return out, nil
}

func browserHomes(a Actor) *browserHomeFixture {
	return &browserHomeFixture{
		scope: actorScope(a),
		homes: map[string]string{a.ID: "root"},
		facts: map[string]SessionFact{
			"root": {ID: "root", Name: "Main"}, "next": {ID: "next", Name: "Next"}, a.ID: {ID: a.ID, Name: "Reviewer"},
		},
	}
}

func testPopupTakeover(t *testing.T, takeChild bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), popupTimeout)
	defer cancel()
	m, agent, operator, _ := loginService(t)
	view, err := m.Open(ctx, agent, OpenRequest{Runtime: RuntimeHeadless, colorScheme: "light"})
	requireOK(t, err)
	opener, err := m.lookup(ctx, operator, view.TabID)
	requireOK(t, err)
	page := opener.driver.(*servicePage)
	page.resetMethods()
	requireOK(t, opener.guard(ctx, "child", targetPage))
	p := &popupPage{opener: opener, sid: "child", target: "popup", waiting: true, subs: make(map[chan CDPEvent]string)}
	var epochs []uint64
	var theme string
	p.PageDriver = mockPage{PageDriver: page, call: func(
		work context.Context, sid string, epoch uint64, method string, params, result any,
	) error {
		switch method {
		case "Emulation.setDeviceMetricsOverride":
			epochs = append(epochs, epoch)
			if !takeChild && len(epochs) == 1 {
				// Change the opener after popupPage.session mapped this command.
				_, err := m.SetControl(work, operator, opener.id, ControlTake)
				if err != nil {
					return err
				}
			}
			if epoch < opener.control.Observe().Epoch {
				return cdp.ErrControlLost
			}
		case "Emulation.setEmulatedMedia":
			features := params.(map[string]any)["features"].([]map[string]string)
			theme = features[0][fieldValue]
		}
		return page.Call(work, sid, epoch, method, params, result)
	}}
	requireOK(t, opener.registerPopup(ctx, p))
	child, err := m.lookup(ctx, operator, p.tab.id)
	requireOK(t, err)
	box, scheme := view.Viewport, view.ColorScheme
	wantEpochs := []uint64{1, 2}
	if takeChild {
		state, err := m.SetControl(ctx, operator, child.id, ControlTake)
		requireOK(t, err)
		box, scheme = Viewport{Mode: viewportFreeform, Width: 930, Height: 640}, "dark"
		requireOK(t, child.resize(ctx, state.Epoch, box))
		requireOK(t, child.setAppearance(ctx, state.Epoch, scheme, nil))
		wantEpochs = []uint64{1} // The child still shares the opener's first epoch.
	}
	requireOK(t, p.resume(ctx, false))
	after, err := m.lookup(ctx, operator, child.id)
	requireOK(t, err)
	info := after.snapshot()
	if after != child || info.Viewport != box || info.ColorScheme != scheme || theme != scheme ||
		!slices.Equal(epochs, wantEpochs) {
		t.Fatalf("Popup display = %v, theme = %q, resize epochs = %v", info.Viewport, theme, epochs)
	}
	methods := page.recordedMethods()
	// The isolated binding and the Clipboard API wrapper each install once.
	scripts := 0
	for _, method := range methods {
		if method == "Page.addScriptToEvaluateOnNewDocument" {
			scripts++
		}
	}
	if scripts != 2 {
		t.Fatalf("Expected two page scripts, got %v", methods)
	}
	for _, method := range []string{"Fetch.enable", "Runtime.runIfWaitingForDebugger", "Runtime.addBinding",
		"Page.setInterceptFileChooserDialog"} {
		i := slices.Index(methods, method)
		if i < 0 || slices.Contains(methods[i+1:], method) {
			t.Fatalf("Expected one %s, got %v", method, methods)
		}
	}
}

func testPopupAlert(t *testing.T, interrupt string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), popupTimeout)
	defer cancel()
	m, _, operator, _ := loginService(t)
	box := Viewport{Mode: viewportFreeform, Width: 930, Height: 640}
	view, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeHeadless, Viewport: box, colorScheme: "dark"})
	requireOK(t, err)
	opener, err := m.lookup(ctx, operator, view.TabID)
	requireOK(t, err)
	requireOK(t, opener.guard(ctx, "child", targetPage))
	p := &popupPage{opener: opener, sid: "child", target: "popup", waiting: true, subs: make(map[chan CDPEvent]string)}
	var sizes []Viewport
	var themes []string
	opened := false
	p.PageDriver = mockPage{PageDriver: opener.driver, call: func(
		work context.Context, sid string, epoch uint64, method string, params, result any,
	) error {
		if method == interrupt && !opened {
			opened = true
			setPageAlert(t, p.tab, true)
			return work.Err()
		}
		switch method {
		case "Emulation.setDeviceMetricsOverride":
			fields := params.(map[string]any)
			sizes = append(sizes, Viewport{
				Mode: viewportFreeform, Width: fields[fieldWidth].(int), Height: fields[fieldHeight].(int),
			})
		case "Emulation.setEmulatedMedia":
			features := params.(map[string]any)["features"].([]map[string]string)
			themes = append(themes, features[0][fieldValue])
		}
		return opener.driver.Call(work, sid, epoch, method, params, result)
	}}
	requireOK(t, opener.registerPopup(ctx, p))
	if interrupt == "" {
		setPageAlert(t, p.tab, true)
	}
	requireOK(t, p.resume(ctx, false))
	child, err := m.lookup(ctx, operator, p.tab.id)
	requireOK(t, err)
	if child != p.tab || !child.pageDialogOpen() || len(child.hub.Viewers()) != 0 {
		t.Fatal("The popup lost its alert before a viewer attached.")
	}
	if len(themes) != 0 || interrupt != "Emulation.setEmulatedMedia" && len(sizes) != 0 {
		t.Fatalf("Display while the alert was open = %v, %v", sizes, themes)
	}
	setPageAlert(t, child, false)
	requireOK(t, child.waitDisplayReplay(ctx))
	current, _ := child.media.viewport.Current()
	if current != box || !slices.Equal(sizes, []Viewport{box}) || !slices.Equal(themes, []string{view.ColorScheme}) {
		t.Fatalf("Popup display after the alert = %+v, applied sizes = %v, themes = %v", current, sizes, themes)
	}
}

func TestBrowserService(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve repeated keys, side and keypad in Chromium", func(t *testing.T) {
		t.Parallel()
		var events []map[string]any
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
			if method == cdpDispatchKeyEvent {
				events = append(events, params.(map[string]any))
			}
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		ctx := t.Context()
		requireOK(t, s.tab.control.Take(ctx, s.viewer.actor))
		for _, raw := range []string{
			`{"type":"key","action":"rawKeyDown","key":"ArrowDown","repeat":true}`,
			`{"type":"key","action":"rawKeyDown","key":"Shift","code":"ShiftRight","location":2}`,
			`{"type":"key","action":"rawKeyDown","key":"5","code":"Numpad5","location":3,"keypad":true}`,
			`{"type":"key","action":"keyUp","key":"ArrowDown","repeat":true}`,
		} {
			requireOK(t, s.Handle(ctx, []byte(raw)))
		}
		if len(events) != 4 || events[0]["autoRepeat"] != true || events[0]["windowsVirtualKeyCode"] != 40 ||
			events[1]["location"] != 2 ||
			events[2]["isKeypad"] != true ||
			events[2]["location"] != nil ||
			events[3]["autoRepeat"] != nil {
			t.Fatal(events)
		}
	})
	t.Run("Should translate editing shortcuts at the host and leave key releases free of commands", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			code    string
			mods    int
			command string
		}{
			{"KeyA", 4, "selectAll"}, {"KeyC", 4, "copy"}, {"KeyX", 4, "cut"}, {"KeyZ", 4, "undo"}, {"KeyZ", 12, "redo"}, {"ArrowLeft", 1, "moveWordLeft"}, {"ArrowLeft", 4, "moveToBeginningOfLine"}, {"Backspace", 1, "deleteWordBackward"},
		} {
			msg := streamInput{Action: cdpRawKeyDown, Platform: "mac", Code: tc.code, Modifiers: tc.mods}
			args := msg.keyParams("darwin")
			commands, _ := args["commands"].([]string)
			if !slices.Equal(commands, []string{tc.command}) {
				t.Fatal(tc.code, args)
			}
			msg.Action = cdpKeyUp
			if msg.keyParams("darwin")["commands"] != nil {
				t.Fatal("A key release applied the edit twice.")
			}
		}
		for _, key := range []string{"a", "c", "x"} {
			msg := streamInput{
				Action:    cdpRawKeyDown,
				Key:       key,
				Code:      "Key" + strings.ToUpper(key),
				Modifiers: 4,
				Platform:  "mac",
			}
			if args := msg.keyParams("linux"); args["modifiers"] != 2 || args["commands"] != nil {
				t.Fatal(args)
			}
		}
	})

	t.Run("Should map a hover and a wheel across a resize of the same document", func(t *testing.T) {
		t.Parallel()
		var events []string
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
			if method == cdpDispatchMouseEvent {
				args := params.(map[string]any)
				if args["x"] != float64(160) || args["y"] != float64(120) {
					t.Fatalf("Mapped point = %v", args)
				}
				events = append(events, args[fieldType].(string))
			}
			return nil
		}}
		ctx := t.Context()
		s := testInputStream(t, AttachOperate, page)
		requireOK(t, s.tab.control.Take(ctx, s.viewer.actor))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"resize","width":800,"height":600}`)))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"resize","width":640,"height":360}`)))
		move := []byte(`{"type":"mouse","action":"mouseMoved","x":200,"y":200,"revision":1,"generation":0}`)
		wheel := []byte(`{"type":"wheel","x":200,"y":200,"deltaY":10,"revision":1,"generation":0}`)
		press := []byte(
			`{"type":"mouse","action":"mousePressed","button":"left","x":200,"y":200,"revision":1,"generation":0}`,
		)
		requireOK(t, s.Handle(ctx, move))
		requireOK(t, s.Handle(ctx, wheel))
		requireCode(t, s.Handle(ctx, press), ErrorCodePermissionDenied)
		s.tab.commitStreamLocked(pageEvent{})
		for _, raw := range [][]byte{move, wheel, press} {
			requireCode(t, s.Handle(ctx, raw), ErrorCodePermissionDenied)
		}
		if !slices.Equal(events, []string{cdpMouseMoved, "mouseWheel"}) {
			t.Fatal(events)
		}
	})

	t.Run("Should report a CORS error as security and leave a missing image in the network log", func(t *testing.T) {
		t.Parallel()
		tab := &liveTab{logs: NewLogBuffers("tab", nil)}
		for _, raw := range []string{
			`{"entry":{"level":"error","source":"network","category":"cors","text":"blocked"}}`,
			`{"entry":{"level":"error","source":"network","text":"missing"}}`,
		} {
			requireOK(t, tab.consoleEvent(CDPEvent{Method: "Log.entryAdded", Params: []byte(raw)}))
		}
		logs, err := tab.logs.Read(LogsRequest{})
		requireOK(t, err)
		if len(logs.Entries) != 1 || logs.Entries[0].Source != "security" || logs.Entries[0].Text != "blocked" {
			t.Fatal(logs)
		}
		events, stop, err := tab.subscribeBrowser(t.Context(), monitor.Spec{Until: monitor.UntilConsoleError})
		requireOK(t, err)
		defer stop()
		for _, raw := range []string{
			`{"entry":{"level":"error","source":"javascript","category":"cors","text":"policy","timestamp":25}}`,
			`{"entry":{"level":"error","source":"network","category":"cors","text":"Failed to load resource",
				"networkRequestId":"123.4","url":"https://example.org/","timestamp":26}}`,
		} {
			requireOK(t, tab.consoleEvent(CDPEvent{Method: "Log.entryAdded", Params: []byte(raw)}))
		}
		logs, err = tab.logs.Read(LogsRequest{AfterSeq: logs.NextAfterSeq})
		requireOK(t, err)
		if len(events) != 1 || len(logs.Entries) != 1 || logs.Entries[0].Source != "security" ||
			logs.Entries[0].Text != "policy" {
			t.Fatal(logs, len(events))
		}
	})

	t.Run("Should ignore replays after DevTools without losing distinct errors", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			tab := &liveTab{logs: NewLogBuffers("tab", nil), values: new(RedactedValues)}
			tab.info.Runtime = RuntimeDesktop
			tab.control = NewSessionControl(fenceDriver{})
			defer tab.control.Close()
			tab.hub = NewStreamHub("profile", "workspace", "tab", nil, tab.control)
			report := func(method, raw string) {
				t.Helper()
				requireOK(t, tab.handle(ctx, &ServiceConfig{}, CDPEvent{Method: method, Params: []byte(raw)}))
			}
			const frame = `{"frame":{"id":"main","loaderId":"first","url":"https://example.org"}}`
			report(cdpPageFrameNavigated, frame)
			urls, unsubscribe, err := tab.subscribeBrowser(ctx, monitor.Spec{Until: monitor.UntilURLMatch})
			requireOK(t, err)
			defer unsubscribe()
			<-urls
			report("Fetch.authRequired", `{"requestId":"a","request":{"url":"https://example.org"}}`)
			prompt := tab.info.PendingDialog
			events, stop, err := tab.subscribeBrowser(ctx, monitor.Spec{Until: monitor.UntilConsoleError})
			requireOK(t, err)
			defer stop()
			for i, tc := range []struct{ method, raw string }{
				{"Runtime.exceptionThrown", `{"timestamp":1.25,"exceptionDetails":{"text":"same"}}`},
				{"Runtime.consoleAPICalled", `{"timestamp":1.25,"type":"error","args":[{"value":"same"}]}`},
				{"Log.entryAdded", `{"entry":{"timestamp":1.25,"level":"error","source":"security","text":"same"}}`},
			} {
				send := func(raw string) { report(tc.method, raw) }
				send(tc.raw)
				// Receipt and CDP times can differ when the debugger reconnects.
				time.Sleep(2 * time.Second)
				send(strings.Replace(tc.raw, "1.25", "101.25", 1))
				if want := i*2 + 1; len(events) != want {
					t.Fatalf("%s woke the monitor %d times, want %d", tc.method, len(events), want)
				}
				send(strings.Replace(tc.raw, "1.25", "1501.25", 1))
				time.Sleep(2 * time.Second)
				report(cdpPageFrameNavigated, frame)
				if tab.pageContext != 0 || len(urls) != 0 || prompt == nil || tab.info.PendingDialog != prompt ||
					tab.media.authRequest != "a" || tab.media.document != prompt.DocumentGen {
					t.Fatal("Debugger reattachment changed the document or kept the old context")
				}
				report(contextCreated, `{"context":{"id":9,"name":"compozy.page","auxData":{"frameId":"main"}}}`)
				if tab.pageContext != 9 {
					t.Fatal("The new page context was not available")
				}
				send(tc.raw)
				logs, err := tab.logs.Read(LogsRequest{})
				requireOK(t, err)
				if want := (i + 1) * 2; len(events) != want || len(logs.Entries) != want {
					t.Fatal(tc.method, len(events), len(logs.Entries))
				}
			}
			report(cdpPageFrameNavigated, strings.Replace(frame, "first", "second", 1))
			if len(urls) != 1 || tab.info.PendingDialog != nil || tab.media.authRequest != "" {
				t.Fatal("A new document did not replace the sign-in and report its URL")
			}
			report("Runtime.exceptionThrown", `{"timestamp":1.25,"exceptionDetails":{"text":"same"}}`)
			if len(events) != 7 {
				t.Fatal("A different document lost its exception")
			}
		})
	})

	t.Run("Should redact an exception and notify the monitor and hook once", func(t *testing.T) {
		t.Parallel()
		values := new(RedactedValues)
		values.Register("private")
		hooks := 0
		m := new(Manager)
		m.cfg.Observe = func(_ context.Context, _ NavigationRequest, _ bool, kind string) error {
			if kind == monitor.UntilConsoleError {
				hooks++
			}
			return nil
		}
		tab := &liveTab{
			manager: m,
			logs:    NewLogBuffers("tab", values),
			values:  values,
			control: NewSessionControl(fenceDriver{}),
		}
		events, stop, err := tab.subscribeBrowser(t.Context(), monitor.Spec{Until: monitor.UntilConsoleError})
		requireOK(t, err)
		defer stop()
		frame := `{"functionName":"private","url":"https://example.org/private","lineNumber":2,"columnNumber":4}`
		raw := `{"exceptionDetails":{"exception":{"description":"Error: private"},"stackTrace":{"callFrames":[` + strings.Repeat(
			frame+",",
			29,
		) + frame + `]}}}`
		for range 2 {
			requireOK(
				t,
				tab.handle(t.Context(), &m.cfg, CDPEvent{Method: "Runtime.exceptionThrown", Params: []byte(raw)}),
			)
		}
		result, err := tab.logs.Read(LogsRequest{})
		requireOK(t, err)
		if len(events) != 1 || hooks != 1 || len(result.Entries) != 1 {
			t.Fatal(len(events), hooks, result.NextAfterSeq)
		}
		e := result.Entries[0]
		if e.Source != "exception" || e.Line != 3 || e.Column != 5 || strings.Count(e.Stack, "at ") != 10 ||
			strings.Contains(e.Text+e.Stack+e.URL, "private") {
			t.Fatal(e)
		}
	})

	t.Run("Should close the victim during its final cookie export without a second export", func(t *testing.T) {
		t.Parallel()
		m, op, _, _ := runtimeService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		m.cfg.WorkspaceTabs = 1
		victim, err := m.Open(ctx, op, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		live, err := m.lookup(ctx, op, victim.TabID)
		requireOK(t, err)
		driver := live.driver.(*runtimeTestPage)
		exports := 0
		driver.onExport = func(work context.Context) {
			exports++
			if exports != 1 {
				return
			}
			requireOK(t, m.Close(work, op, victim.TabID))
			_, err := m.Open(work, op, OpenRequest{})
			requireCode(t, err, ErrorCodeTabLimitReached)
		}
		successor, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		page, err := m.List(ctx, op, ListRequest{})
		requireOK(t, err)
		if exports != 1 || !driver.isClosed() || page.Total != 1 || page.Tabs[0].TabID != successor.TabID {
			t.Fatal(exports, driver.isClosed(), page)
		}
	})

	for _, order := range [][]string{
		{"finish", "archive", "move", "resume", "unarchive", "delete"},
		{"archive", "finish", "unarchive", "resume", "move", "delete"},
		{"move", "finish", "archive", "unarchive", "resume", "delete"},
	} {
		t.Run("Should reconcile active, sleeping and closed tabs after "+strings.Join(order, "-"), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, a, op, _ := loginService(t)
			dir := browserHomes(a)
			m.cfg.Sessions = dir
			active, err := m.Open(ctx, a, OpenRequest{})
			requireOK(t, err)
			sleeping, err := m.Open(ctx, a, OpenRequest{})
			requireOK(t, err)
			requireOK(t, m.Sleep(ctx, a, sleeping.TabID))
			closed, err := m.Open(ctx, a, OpenRequest{})
			requireOK(t, err)
			requireOK(t, m.Close(ctx, op, closed.TabID))
			db, _, err := m.storage(ctx, a)
			requireOK(t, err)
			for _, event := range order {
				home := dir.homes[a.ID]
				switch event {
				case "finish", "resume":
					dir.facts[a.ID] = SessionFact{ID: a.ID, Finished: event == "finish"}
				case "archive", "unarchive":
					dir.facts[home] = SessionFact{ID: home, Archived: event == "archive"}
				case "move":
					dir.homes[a.ID] = "next"
				case "delete":
					delete(dir.facts, home)
				}
				requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
				requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
				if event == "archive" {
					for _, id := range []string{active.TabID, sleeping.TabID, closed.TabID} {
						_, err = m.Get(ctx, op, id)
						requireCode(t, err, ErrorCodeTabNotFound)
					}
				}
				if event == "move" || event == "unarchive" {
					page, err := m.List(ctx, op, ListRequest{})
					requireOK(t, err)
					if page.Total != 2 || page.Tabs[0].HomeSessionID != dir.homes[a.ID] ||
						page.Tabs[1].HomeSessionID != dir.homes[a.ID] {
						t.Fatal(event, page)
					}
					requireSleepingPage(t, m, op, sleeping.TabID)
				}
			}
			rows, err := db.ListBrowserTabs(ctx, a.ProfileID)
			requireOK(t, err)
			if len(rows) != 3 {
				t.Fatal(rows)
			}
			for i := range rows {
				reason := CloseSessionDeleted
				if rows[i].ID == closed.TabID {
					reason = CloseByUser
				}
				if !rows[i].Closed || rows[i].CloseReason != string(reason) || rows[i].HomeSessionID.String != "next" {
					t.Fatal(rows[i])
				}
			}
		})
	}

	t.Run("Should count opening pages and keep the workspace limit during twenty concurrent opens", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := loginService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		start := make(chan struct{})
		result := make(chan error, 20)
		for range 20 {
			go func() {
				<-start
				_, err := m.Open(ctx, a, OpenRequest{})
				result <- err
			}()
		}
		close(start)
		opened := 0
		for range 20 {
			err := <-result
			if err == nil {
				opened++
			} else {
				requireCode(t, err, ErrorCodeTabLimitReached)
			}
		}
		page, err := m.List(ctx, a, ListRequest{})
		requireOK(t, err)
		if opened < 16 || page.Total != opened || page.Awake != 16 {
			t.Fatal(opened, page.Total, page.Awake)
		}
	})
	t.Run("Should evict the least recently used agent page before an older operator page", func(t *testing.T) {
		t.Parallel()
		m, a, op, _ := loginService(t)
		ctx := t.Context()
		m.cfg.WorkspaceTabs = 3
		user, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		first, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		second, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		m.mu.Lock()
		m.tabs[user.TabID].activity = time.Unix(1, 0)
		m.tabs[first.TabID].activity = time.Unix(3, 0)
		m.tabs[second.TabID].activity = time.Unix(2, 0)
		m.mu.Unlock()
		_, err = m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		requireSleepingPage(t, m, op, second.TabID)
		status, err := m.engineResult(ctx, op, opStatus)
		requireOK(t, err)
		if status.Limit != 3 || status.Awake != 3 || status.Asleep != 1 || status.ActiveTabs != 3 {
			t.Fatal(status)
		}
	})
	t.Run("Should keep the daemon limit error within the caller profile and workspace", func(t *testing.T) {
		t.Parallel()
		m, a, op, _ := loginService(t)
		ctx := t.Context()
		m.cfg.MaxTabs = 4
		own, err := m.Open(ctx, a, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		otherProfile, otherWorkspace := op, op
		otherProfile.ProfileID = "foreign-profile"
		otherWorkspace.WorkspaceID = "foreign-workspace"
		var foreign []string
		for _, other := range []Actor{op, otherProfile, otherWorkspace} {
			tab, err := m.Open(ctx, other, OpenRequest{Ephemeral: other == op})
			requireOK(t, err)
			foreign = append(foreign, tab.TabID)
		}
		for _, scope := range []string{"daemon", "workspace"} {
			if scope == "workspace" {
				m.cfg.WorkspaceTabs = 2
			}
			_, err = m.Open(ctx, a, OpenRequest{})
			requireCode(t, err, ErrorCodeTabLimitReached)
			e, ok := errors.AsType[*Error](err)
			if !ok || e.Scope != scope || !slices.Equal(e.OwnTabIDs, []string{own.TabID}) {
				t.Fatal(err)
			}
			if scope == "daemon" && (e.Awake != nil || e.Limit != 4) ||
				scope == "workspace" && (e.Awake == nil || *e.Awake != 2 || e.Limit != 2) {
				t.Fatal(e)
			}
			data, err := json.Marshal(e)
			requireOK(t, err)
			for _, id := range foreign {
				if bytes.Contains(data, []byte(id)) {
					t.Fatal(string(data))
				}
			}
		}
	})
	t.Run("Should return an empty owner list when a reused tab cannot wake at either limit", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.Sleep(ctx, a, tab.TabID))
		blocker, err := m.Open(ctx, op, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		m.cfg.MaxTabs = 1
		for _, scope := range []string{"daemon", "workspace"} {
			if scope == "workspace" {
				m.cfg.WorkspaceTabs = 1
			}
			_, err = m.Open(ctx, a, OpenRequest{ReuseExisting: true, Reveal: true})
			requireCode(t, err, ErrorCodeTabLimitReached)
			e, ok := errors.AsType[*Error](err)
			if !ok || e.Scope != scope || e.OwnTabIDs == nil || len(e.OwnTabIDs) != 0 {
				t.Fatal(err)
			}
			data, err := json.Marshal(e)
			requireOK(t, err)
			var fields map[string]json.RawMessage
			requireOK(t, json.Unmarshal(data, &fields))
			if string(fields["own_tab_ids"]) != "[]" || bytes.Contains(data, []byte(blocker.TabID)) {
				t.Fatal(string(data))
			}
			requireSleepingPage(t, m, a, tab.TabID)
		}
		requireOK(t, m.Close(ctx, op, blocker.TabID))
		woke, err := m.Open(ctx, a, OpenRequest{ReuseExisting: true})
		requireOK(t, err)
		if woke.TabID != tab.TabID || woke.State != tabReady {
			t.Fatal(woke)
		}
	})
	t.Run("Should preserve a pin set while a wake evicts another page", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		m, op, _, _ := runtimeService(t)
		m.cfg.WorkspaceTabs = 1
		saved, err := m.Open(ctx, op, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.Sleep(ctx, op, saved.TabID))
		driver := newSleepDriver()
		release := sync.OnceFunc(func() { close(driver.release) })
		defer release()
		launch := m.cfg.OpenPage
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return driver, nil }
		_, err = m.Open(ctx, op, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		m.cfg.OpenPage = launch
		var woke TabSnapshot
		result := make(chan error, 1)
		go func() {
			var wakeErr error
			woke, wakeErr = m.Get(ctx, op, saved.TabID)
			result <- wakeErr
		}()
		select {
		case <-driver.started:
		case err := <-result:
			t.Fatalf("Wake returned before eviction: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		pinned := true
		change, err := m.UpdateTab(ctx, op, saved.TabID, UpdateTabRequest{Pinned: &pinned})
		requireOK(t, err)
		release()
		requireOK(t, <-result)
		if !change.Pinned || !woke.Pinned || woke.State != tabReady {
			t.Fatalf("Pin during eviction = %v, after wake = %v (%s)", change.Pinned, woke.Pinned, woke.State)
		}
	})
	for _, outcome := range []string{"close", "cancel", "stop error", "success"} {
		t.Run("Should hold the slot during a slow unload with "+outcome, func(t *testing.T) {
			t.Parallel()
			ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			m, op, _, _ := runtimeService(t)
			launch := m.cfg.OpenPage
			m.cfg.WorkspaceTabs = 1
			driver := newSleepDriver()
			if outcome == "stop error" {
				driver.err = errors.New("target stop failed")
			}
			m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return driver, nil }
			victim, err := m.Open(ctx, op, OpenRequest{Runtime: RuntimeHeadless})
			requireOK(t, err)
			m.cfg.OpenPage = launch
			next, cancel := context.WithCancel(ctx)
			defer cancel()
			result := make(chan error, 1)
			go func() { _, err := m.Open(next, op, OpenRequest{}); result <- err }()
			unblock := sync.OnceFunc(func() { close(driver.release) })
			defer unblock()
			select {
			case <-driver.started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			switch outcome {
			case "close":
				requireOK(t, m.Close(ctx, op, victim.TabID))
			case "cancel":
				cancel()
			}
			_, err = m.Open(ctx, op, OpenRequest{})
			requireCode(t, err, ErrorCodeTabLimitReached)
			unblock()
			err = <-result
			switch outcome {
			case "stop error":
				requireCode(t, err, ErrorCodeTabLimitReached)
				requireSleepingPage(t, m, op, victim.TabID)
				_, err = m.Open(ctx, op, OpenRequest{})
				requireCode(t, err, ErrorCodeTabLimitReached)
				close(driver.ended)
				_, err = m.Open(ctx, op, OpenRequest{})
				requireOK(t, err)
			case "cancel":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				_, err = m.Open(ctx, op, OpenRequest{})
				requireOK(t, err)
			default:
				requireOK(t, err)
			}
			page, err := m.List(ctx, op, ListRequest{})
			requireOK(t, err)
			if page.Awake != 1 || outcome == "close" && page.Total != 1 || outcome != "close" && page.Total != 2 {
				t.Fatal(page)
			}
		})
	}
	for _, failure := range []string{"cookie", "row"} {
		t.Run("Should retain the active driver after a failed "+failure+" save", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			m, op, _, _ := runtimeService(t)
			m.cfg.WorkspaceTabs = 1
			victim, err := m.Open(ctx, op, OpenRequest{Runtime: RuntimeHeadless})
			requireOK(t, err)
			live, err := m.lookup(ctx, op, victim.TabID)
			requireOK(t, err)
			driver := live.driver.(*runtimeTestPage)
			database := m.cfg.Database
			defer func() { driver.exportErr = nil; driver.onExport = nil; m.cfg.Database = database }()
			started, release := make(chan struct{}), make(chan struct{})
			driver.onExport = func(ctx context.Context) {
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
				}
			}
			if failure == "cookie" {
				driver.exportErr = errors.New("cannot export cookies")
			} else {
				m.cfg.Database = func(context.Context, string) (*workspacedb.DB, error) { return nil, errors.New("cannot update row") }
			}
			result := make(chan error, 1)
			go func() { _, err := m.Open(ctx, op, OpenRequest{}); result <- err }()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			_, err = m.Open(ctx, op, OpenRequest{})
			requireCode(t, err, ErrorCodeTabLimitReached)
			close(release)
			requireCode(t, <-result, ErrorCodeTabLimitReached)
			if driver.isClosed() || !m.currentPage(live) {
				t.Fatal("The failed save stopped the driver.")
			}
			driver.onExport = nil
			driver.exportErr = nil
			m.cfg.Database = database
			_, err = m.Open(ctx, op, OpenRequest{})
			requireOK(t, err)
			requireSleepingPage(t, m, op, victim.TabID)
		})
	}
	t.Run("Should leave no private record after idle time, an archived open and a restart", func(t *testing.T) {
		t.Parallel()
		m, a, op, _ := loginService(t)
		ctx := t.Context()
		dir := browserHomes(a)
		m.cfg.Sessions = dir
		tab, err := m.Open(ctx, a, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		requireOK(t, m.Sweep(ctx, tab.LastActivityAt.Add(time.Hour)))
		_, err = m.Get(ctx, a, tab.TabID)
		requireCode(t, err, ErrorCodeTabNotFound)
		dir.beforeReturn = func() {
			dir.beforeReturn = nil
			dir.facts["root"] = SessionFact{ID: "root", Archived: true}
			requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
		}
		_, err = m.Open(ctx, a, OpenRequest{Ephemeral: true})
		requireCode(t, err, ErrorCodeTabNotFound)
		dir.facts["root"] = SessionFact{ID: "root"}
		requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		rows, err := db.ListBrowserTabs(ctx, a.ProfileID)
		requireOK(t, err)
		groups, err := db.ListBrowserTabGroups(ctx, a.ProfileID)
		requireOK(t, err)
		if len(rows) != 0 || len(groups) != 0 {
			t.Fatal(rows, groups)
		}
		next := NewService(&ServiceConfig{Database: m.cfg.Database, OpenPage: m.cfg.OpenPage, Sessions: dir})
		defer func() { requireOK(t, next.Shutdown(ctx)) }()
		requireOK(t, next.ReconcileWorkspace(ctx, op, func() (map[string]bool, error) { return nil, nil }, nil))
		page, err := next.List(ctx, op, ListRequest{Closed: true})
		requireOK(t, err)
		if page.Total != 0 {
			t.Fatal(page)
		}
	})

	t.Run(
		"Should label extension, app and Loop groups without exposing a different creator to mine",
		func(t *testing.T) {
			t.Parallel()
			m, agent, op, _ := loginService(t)
			ctx := t.Context()
			m.cfg.Sessions = browserHomes(agent)
			for _, tc := range []struct {
				kind      ActorKind
				id, label string
			}{{ActorExtension, "docs", "Documentation"}, {ActorApp, "viewer", "Preview"}, {ActorAgent, "agent", "Checks"}} {
				a := agent
				a.Kind, a.ID, a.AppAllowed = tc.kind, tc.id, tc.kind == ActorApp
				if a.Kind == ActorAgent {
					a.LoopRunID = "run"
				}
				view, err := m.Open(ctx, a, OpenRequest{})
				requireOK(t, err)
				page, err := m.List(ctx, a, ListRequest{Mine: true})
				requireOK(t, err)
				if page.Total != 1 || page.Tabs[0].Group.Label != tc.label || view.Group.Label != tc.label {
					t.Fatal(tc, page)
				}
			}
			page, err := m.List(ctx, op, ListRequest{Mine: true})
			requireOK(t, err)
			if page.Total != 0 {
				t.Fatal(page)
			}
		},
	)
	t.Run(
		"Should resolve homes in the supplied scope and preserve the last facts on a directory error",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, a, op, _ := loginService(t)
			dir := browserHomes(a)
			m.cfg.Sessions = dir
			opened, err := m.Open(ctx, a, OpenRequest{})
			requireOK(t, err)
			if opened.HomeSessionID != "root" || opened.Group.Label != "Reviewer" {
				t.Fatal(opened)
			}
			different := a
			different.WorkspaceID = "other"
			_, err = m.Open(ctx, different, OpenRequest{})
			requireCode(t, err, ErrorCodeTabNotFound)
			dir.fail = errors.New("directory unavailable")
			if !errors.Is(m.refreshSessionTabs(ctx, dir.scope), dir.fail) {
				t.Fatal("The directory error was lost.")
			}
			partial, err := m.List(ctx, op, ListRequest{})
			requireOK(t, err)
			if partial.Total != 1 || partial.Tabs[0].Group.Label != "" {
				t.Fatal(partial)
			}
			dir.fail = nil
			dir.facts["root"] = SessionFact{}
			requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
			shifted, err := m.List(ctx, op, ListRequest{})
			requireOK(t, err)
			if shifted.Total != 1 || shifted.Tabs[0].HomeSessionID != "" {
				t.Fatal(shifted)
			}
			dir.facts["root"] = SessionFact{ID: "root"}
			requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
			delete(dir.homes, a.ID)
			delete(dir.facts, a.ID)
			requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
			page, err := m.List(ctx, op, ListRequest{})
			requireOK(t, err)
			if page.Total != 1 || page.Tabs[0].HomeSessionID != "root" || page.Tabs[0].Group.Label != "" {
				t.Fatal(page)
			}
			dir.facts["root"] = SessionFact{ID: "root", Archived: true}
			requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
			_, err = m.Get(ctx, op, opened.TabID)
			requireCode(t, err, ErrorCodeTabNotFound)
			dir.facts["root"] = SessionFact{ID: "root"}
			requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
			page, err = m.List(ctx, op, ListRequest{State: "asleep"})
			requireOK(t, err)
			if page.Total != 1 || page.Tabs[0].Life != opened.Life {
				t.Fatal(page)
			}
			delete(dir.facts, "root")
			requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
			page, err = m.List(ctx, op, ListRequest{})
			requireOK(t, err)
			if page.Total != 0 {
				t.Fatal(page)
			}
		},
	)
	for _, reason := range []CloseReason{CloseSessionArchived, CloseSessionDeleted} {
		t.Run("Should emit both private tab hooks without a stored row on "+string(reason), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, a, _, _ := loginService(t)
			dir := browserHomes(a)
			m.cfg.Sessions = dir
			var events []CloseReason
			var ids []string
			m.cfg.ObserveTab = func(_ context.Context, _ Actor, tab *TabSnapshot, event CloseReason) {
				if tab.HomeSessionID != "root" || tab.Origin == nil || tab.Origin.CreatorID != a.ID {
					t.Fatal(tab)
				}
				ids = append(ids, tab.TabID)
				events = append(events, event)
			}
			tab, err := m.Open(ctx, a, OpenRequest{Ephemeral: true})
			requireOK(t, err)
			if reason == CloseSessionArchived {
				dir.facts["root"] = SessionFact{ID: "root", Archived: true}
			} else {
				delete(dir.facts, "root")
			}
			requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
			requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
			if !slices.Equal(events, []CloseReason{"", reason}) || !slices.Equal(ids, []string{tab.TabID, tab.TabID}) {
				t.Fatal(ids, events)
			}
			db, _, err := m.storage(ctx, a)
			requireOK(t, err)
			rows, err := db.ListBrowserTabs(ctx, a.ProfileID)
			requireOK(t, err)
			groups, err := db.ListBrowserTabGroups(ctx, a.ProfileID)
			requireOK(t, err)
			if len(rows) != 0 || len(groups) != 0 {
				t.Fatal(rows, groups)
			}
		})
	}
	t.Run(
		"Should insert successive links after their opener and notify viewers of the displaced tab",
		func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			m, _, op, _ := loginService(t)
			events, err := m.CatalogStream(ctx, op, CatalogRequest{WorkspaceID: op.WorkspaceID})
			requireOK(t, err)
			first, err := m.Open(ctx, op, OpenRequest{})
			requireOK(t, err)
			last, err := m.Open(ctx, op, OpenRequest{})
			requireOK(t, err)
			requireOK(t, m.Sleep(ctx, op, last.TabID))
			requireSleepingPage(t, m, op, last.TabID)
			requireTabUpserts(ctx, t, events, first.TabID, last.TabID)
			source, err := m.lookup(ctx, op, first.TabID)
			requireOK(t, err)
			one, err := m.openFromOpener(ctx, op, source, OpenRequest{})
			requireOK(t, err)
			two, err := m.openFromOpener(ctx, op, source, OpenRequest{})
			requireOK(t, err)
			requireTabUpserts(ctx, t, events, one.TabID, two.TabID, last.TabID)
			requireGroupPositions(t, m, op, first.TabID, one.TabID, two.TabID, last.TabID)
			requireSleepingPage(t, m, op, last.TabID)
		},
	)
	t.Run("Should retry a page insertion when a sibling closes during the placement write", func(t *testing.T) {
		t.Parallel()
		for _, state := range []string{"awake", "asleep"} {
			t.Run(state, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				m, _, op, _ := loginService(t)
				first, err := m.Open(ctx, op, OpenRequest{})
				requireOK(t, err)
				peer, err := m.Open(ctx, op, OpenRequest{})
				requireOK(t, err)
				if state == "asleep" {
					requireOK(t, m.Sleep(ctx, op, peer.TabID))
					requireSleepingPage(t, m, op, peer.TabID)
				}
				source, err := m.lookup(ctx, op, first.TabID)
				requireOK(t, err)
				database := m.cfg.Database
				closed := false
				m.cfg.Database = func(call context.Context, ws string) (*workspacedb.DB, error) {
					db, err := database(call, ws)
					if err != nil || call != ctx || closed {
						return db, err
					}
					// The initial insert runs before the group move acquires the placement lock.
					if m.placements.TryLock() {
						m.placements.Unlock()
						return db, nil
					}
					closed = true
					if state == "awake" {
						return db, m.Close(ctx, op, peer.TabID)
					}
					// Hold the sleeping peer in the index until after the retry.
					_, err = db.CloseBrowserTabLife(ctx, op.ProfileID, peer.TabID, peer.Life, string(CloseByUser))
					return db, err
				}
				child, err := m.openFromOpener(ctx, op, source, OpenRequest{})
				requireOK(t, err)
				if !closed || child.Position != first.Position+1 {
					t.Fatalf("Sibling closed = %t, child position = %d.", closed, child.Position)
				}
				if state == "asleep" {
					requireOK(t, m.Close(ctx, op, peer.TabID))
				}
				requireGroupPositions(t, m, op, first.TabID, child.TabID)
				db, err := database(ctx, op.WorkspaceID)
				requireOK(t, err)
				row, err := db.GetBrowserTab(ctx, op.ProfileID, child.TabID)
				requireOK(t, err)
				if row.Closed || row.Position != child.Position {
					t.Fatal("The database lost the new tab or its position.")
				}
			})
		}
	})
	t.Run("Should keep a pending direct open last when a link takes its reserved position", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		first, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		second, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		request := OpenRequest{}
		pending, _, err := m.prepareAndReserve(ctx, op, "direct", &request, false)
		requireOK(t, err)
		source, err := m.lookup(ctx, op, first.TabID)
		requireOK(t, err)
		child, err := m.openFromOpener(ctx, op, source, OpenRequest{})
		requireOK(t, err)
		last, err := m.openReserved(ctx, pending, request)
		requireOK(t, err)
		requireGroupPositions(t, m, op, first.TabID, child.TabID, second.TabID, last.TabID)
	})
	t.Run("Should put children of a pinned opener first among unpinned tabs", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		other, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		parent, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		pin := true
		_, err = m.UpdateTab(ctx, op, parent.TabID, UpdateTabRequest{Pinned: &pin})
		requireOK(t, err)
		source, err := m.lookup(ctx, op, parent.TabID)
		requireOK(t, err)
		first, err := m.openFromOpener(ctx, op, source, OpenRequest{})
		requireOK(t, err)
		second, err := m.openFromOpener(ctx, op, source, OpenRequest{})
		requireOK(t, err)
		if first.Pinned || second.Pinned || !source.snapshot().Pinned {
			t.Fatal("A child inherited the pin or the opener lost it.")
		}
		requireGroupPositions(t, m, op, first.TabID, second.TabID, other.TabID, parent.TabID)
	})
	t.Run("Should keep the anchor of an opener and the creator of the action after a move", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		dir := browserHomes(a)
		m.cfg.Sessions = dir
		own, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		agent, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		peer, err := m.Open(ctx, op, OpenRequest{SessionID: &agent.HomeSessionID})
		requireOK(t, err)
		source, err := m.lookup(ctx, a, agent.TabID)
		requireOK(t, err)
		requireOK(t, source.control.Take(ctx, op))
		fromAgent, err := m.openFromOpener(ctx, op, source, OpenRequest{})
		requireOK(t, err)
		if fromAgent.HomeSessionID != "root" || fromAgent.Group.Key != "operator" ||
			fromAgent.Origin.CreatorID != op.ID || fromAgent.Position != peer.Position+1 {
			t.Fatal(fromAgent)
		}
		source, err = m.lookup(ctx, op, own.TabID)
		requireOK(t, err)
		requireOK(t, source.control.Take(ctx, a))
		fromOperator, err := m.openFromOpener(ctx, a, source, OpenRequest{})
		requireOK(t, err)
		if fromOperator.HomeSessionID != "" || fromOperator.Group.Key != "agent:"+a.ID {
			t.Fatal(fromOperator)
		}
		requireOK(t, m.Close(ctx, op, own.TabID))
		dir.homes[a.ID] = "next"
		requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
		moved, err := m.Get(ctx, op, fromAgent.TabID)
		requireOK(t, err)
		kept, err := m.Get(ctx, op, fromOperator.TabID)
		requireOK(t, err)
		if moved.HomeSessionID != "next" || kept.HomeSessionID != "" || kept.OpenerTabID != own.TabID {
			t.Fatal(moved, kept)
		}
		loop := a
		loop.ID, loop.LoopRunID = "loop-session", "run"
		dir.facts[loop.ID] = SessionFact{ID: loop.ID, Name: "Checks"}
		run, err := m.Open(ctx, loop, OpenRequest{})
		requireOK(t, err)
		if run.HomeSessionID != "" || run.Group.Key != "loop:run" {
			t.Fatal(run)
		}
		source, err = m.lookup(ctx, op, run.TabID)
		requireOK(t, err)
		popup, err := m.openFromOpener(ctx, Actor{}, source, OpenRequest{})
		requireOK(t, err)
		if popup.HomeSessionID != "" || popup.Group.Key != run.Group.Key {
			t.Fatal(popup)
		}
	})
	t.Run("Should reserve a color for each listed group and reuse only free colors", func(t *testing.T) {
		t.Parallel()
		history := make(groupHistory)
		b := layoutFor(history)
		for i := 1; i <= 9; i++ {
			k := groupID{"home", fmt.Sprintf("agent:%d", i)}
			g := b.choose(k)
			if g.Color != (i-1)%8+1 || g.Order != i {
				t.Fatal(i, g)
			}
			history[k] = g
			b.include(k.home, g, 1)
		}
		deleted := groupID{"home", "agent:2"}
		delete(b.listed, deleted)
		ninth := groupID{"home", "agent:9"}
		if b.choose(ninth).Color != 1 || b.choose(deleted).Color != 2 {
			t.Fatal("A listed group changed color.")
		}
		replacement := groupID{"home", "agent:new"}
		g := b.choose(replacement)
		b.include("home", g, 1)
		if g.Color != 2 || b.choose(deleted).Order <= g.Order {
			t.Fatal(g, b.choose(deleted))
		}
		delete(b.listed, groupID{"home", "agent:4"})
		m := NewService(&ServiceConfig{})
		a := Actor{ProfileID: "profile", WorkspaceID: "ws"}
		m.groups = map[SessionScope]groupHistory{actorScope(a): history}
		row := workspacedb.BrowserTab{ID: "closed", CreatorKind: "agent", CreatorID: "2"}
		row.HomeSessionID.Valid = true
		row.HomeSessionID.String = "home"
		restored := m.reopenPlacementLocked(a, row)
		if restored.Group.Color != 2 || restored.Group.Seq != 2 {
			t.Fatal(restored.Group)
		}
		if b.choose(deleted).Color != 4 {
			t.Fatal("The returning group took a color in use.")
		}
	})
	t.Run("Should prefer the caller then the home when a page can be reused", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		dir := browserHomes(a)
		m.cfg.Sessions = dir
		other, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		root := "root"
		team, err := m.Open(ctx, op, OpenRequest{SessionID: &root})
		requireOK(t, err)
		own, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		for _, id := range []string{own.TabID, team.TabID, other.TabID} {
			reused, err := m.Open(ctx, a, OpenRequest{ReuseExisting: true})
			requireOK(t, err)
			if reused.TabID != id {
				t.Fatalf("Reused %s, want %s.", reused.TabID, id)
			}
			requireOK(t, m.Close(ctx, op, id))
		}
	})
	t.Run("Should prefer awake matches within each reuse rank and wake the best sleeping match", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		m.cfg.Sessions = browserHomes(a)
		root := "root"
		var want []string
		for _, tc := range []struct {
			actor   Actor
			session *string
		}{{a, nil}, {op, &root}, {op, nil}} {
			req := OpenRequest{SessionID: tc.session}
			first, err := m.Open(ctx, tc.actor, req)
			requireOK(t, err)
			second, err := m.Open(ctx, tc.actor, req)
			requireOK(t, err)
			sleeping := min(first.TabID, second.TabID)
			requireOK(t, m.Sleep(ctx, op, sleeping))
			requireSleepingPage(t, m, a, sleeping)
			want = append(want, max(first.TabID, second.TabID), sleeping)
		}
		for _, id := range want {
			got, err := m.Open(ctx, a, OpenRequest{ReuseExisting: true})
			requireOK(t, err)
			if got.TabID != id || got.State != tabReady {
				t.Fatalf("Reused %s in state %s, want awake tab %s.", got.TabID, got.State, id)
			}
			requireOK(t, m.Close(ctx, op, id))
		}
	})
	t.Run("Should reveal the reused home without another open hook or catalog insertion", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		m.cfg.Sessions = browserHomes(a)
		opened := 0
		m.cfg.ObserveTab = func(_ context.Context, _ Actor, _ *TabSnapshot, reason CloseReason) {
			if reason == "" {
				opened++
			}
		}
		next := "next"
		tab, err := m.Open(ctx, op, OpenRequest{SessionID: &next})
		requireOK(t, err)
		requireOK(t, m.Sleep(ctx, op, tab.TabID))
		requireSleepingPage(t, m, a, tab.TabID)
		events, err := m.CatalogStream(ctx, op, CatalogRequest{WorkspaceID: op.WorkspaceID})
		requireOK(t, err)
		for _, asleep := range []bool{true, false} {
			before := m.catalogCursor()
			raw := []byte(`{"reuse_existing":true,"reveal":true}`)
			out, err := m.Execute(ctx, a, opOpen, "", raw)
			requireOK(t, err)
			view := out.(TabSnapshot)
			if view.TabID != tab.TabID || view.HomeSessionID != next || view.Life != tab.Life || opened != 1 {
				t.Fatal(view, opened)
			}
			if !asleep && m.catalogCursor() != before {
				t.Fatal("Reusing an awake tab changed the catalog.")
			}
			reveals := 0
			for len(events) > 0 {
				event := <-events
				if r := event.Reveal; r != nil {
					reveals++
					if r.TabID != tab.TabID || r.HomeSessionID != next || r.ExpiresIn != 10*time.Second ||
						event.EventID != "" {
						t.Fatal(event)
					}
				}
			}
			if reveals != 1 {
				t.Fatalf("Got %d reveal events, want one.", reveals)
			}
		}
	})
	t.Run("Should build viewer state only for the resolved session home", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		m.cfg.Sessions = browserHomes(a)
		type listRead struct{}
		var views atomic.Int32
		m.cfg.Runtime.Remote = func(ctx context.Context) bool {
			if ctx.Value(listRead{}) != nil {
				views.Add(1)
			}
			return false
		}
		own, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		_, err = m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		m.mu.Lock()
		for i := range 100 {
			m.dormant[fmt.Sprintf("other-home-%03d", i)] = dormantTab{
				profile: a.ProfileID, workspace: a.WorkspaceID,
				request: OpenRequest{
					BrowserProfile: profileIncognito, Ephemeral: true,
					origin: creatorOf(a), placement: tabPlacement{home: "next"},
				},
			}
		}
		m.mu.Unlock()
		all, err := m.List(ctx, op, ListRequest{Limit: 100})
		requireOK(t, err)
		if all.Total != 102 || all.Awake != 2 || len(all.Tabs) != 100 || all.NextCursor == "" {
			t.Fatalf("workspace totals = %d tabs, %d awake, cursor %q", all.Total, all.Awake, all.NextCursor)
		}
		page, err := m.List(context.WithValue(ctx, listRead{}, true), op, ListRequest{SessionID: &a.ID})
		requireOK(t, err)
		if page.Total != 1 || page.Awake != 1 || len(page.Tabs) != 1 || page.Tabs[0].TabID != own.TabID {
			t.Fatalf("unexpected session page: %+v", page)
		}
		if got := views.Load(); got != 1 {
			t.Fatalf("viewer checks = %d, want one", got)
		}
	})
	t.Run("Should page scoped tabs by immutable id across reorder and pin changes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		dir := browserHomes(a)
		m.cfg.Sessions = dir
		for i := range 150 {
			id := fmt.Sprintf("tab-%03d", i)
			m.dormant[id] = dormantTab{profile: a.ProfileID, workspace: a.WorkspaceID, request: OpenRequest{
				BrowserProfile: profileIncognito,
				Ephemeral:      true,
				origin:         creatorOf(a),
				placement: tabPlacement{
					home:     "root",
					anchor:   a.ID,
					group:    TabGroup{Key: "agent:" + a.ID, Color: 1, Order: 1},
					position: int64(i + 1),
					life:     1,
				},
			}}
		}
		for _, pair := range [][2]string{{"other", a.WorkspaceID}, {a.ProfileID, "elsewhere"}} {
			m.dormant[pair[0]] = dormantTab{
				profile:   pair[0],
				workspace: pair[1],
				request:   OpenRequest{origin: creatorOf(a)},
			}
		}
		human, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		page, err := m.List(
			ctx,
			a,
			ListRequest{
				Limit:            50,
				Mine:             true,
				SessionID:        &a.ID,
				Group:            "agent:" + a.ID,
				State:            "asleep",
				CreatorSessionID: a.ID,
			},
		)
		requireOK(t, err)
		if page.Total != 150 || len(page.Tabs) != 50 || page.NextCursor != "tab-049" || page.Awake != 0 {
			t.Fatal(page.Total, page.NextCursor)
		}
		ids := make(map[string]bool)
		for i := range page.Tabs {
			ids[page.Tabs[i].TabID] = true
		}
		first, pin := "", true
		moved, err := m.UpdateTab(ctx, op, "tab-142", UpdateTabRequest{Pinned: &pin, AfterTabID: &first})
		requireOK(t, err)
		if !moved.Pinned || moved.Position != 1 {
			t.Fatal(moved)
		}
		_, err = m.UpdateTab(ctx, op, "tab-143", UpdateTabRequest{AfterTabID: &human.TabID})
		requireCode(t, err, ErrorCodeInvalidRequest)
		for _, cursor := range []string{"tab-049", "tab-099"} {
			page, err = m.List(ctx, a, ListRequest{Limit: 50, Mine: true, Cursor: cursor})
			requireOK(t, err)
			for i := range page.Tabs {
				v := &page.Tabs[i]
				if ids[v.TabID] {
					t.Fatal("Duplicate tab", v.TabID)
				}
				ids[v.TabID] = true
			}
		}
		if len(ids) != 150 || page.NextCursor != "" {
			t.Fatal(len(ids), page.NextCursor)
		}
		page, err = m.List(ctx, op, ListRequest{SessionID: &first, State: "awake", Mine: true})
		requireOK(t, err)
		if page.Total != 1 || page.Tabs[0].TabID != human.TabID {
			t.Fatal(page)
		}
		page, err = m.List(ctx, op, ListRequest{})
		requireOK(t, err)
		if page.Total != 151 || page.Awake != 1 {
			t.Fatal(page.Total, page.Awake)
		}
	})
	t.Run("Should exclude workspace tabs from lists for unknown and foreign sessions", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		dir := browserHomes(a)
		dir.facts["foreign"] = SessionFact{}
		m.cfg.Sessions = dir
		tab, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		for _, closed := range []bool{false, true} {
			if closed {
				requireOK(t, m.Close(ctx, op, tab.TabID))
			}
			for _, id := range []string{"foreign", "unknown", ""} {
				page, err := m.List(ctx, op, ListRequest{SessionID: &id, Closed: closed})
				requireOK(t, err)
				if id == "" {
					if page.Total != 1 || len(page.Tabs) != 1 || page.Tabs[0].TabID != tab.TabID {
						t.Fatal(page)
					}
				} else if page.Total != 0 || page.Tabs == nil || len(page.Tabs) != 0 || page.NextCursor != "" {
					t.Fatalf("List for %q (closed %t) = %+v", id, closed, page)
				}
			}
		}
	})
	t.Run("Should report a missing tab when an update loses its stored row", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		m.dormant["gone"] = dormantTab{
			profile: op.ProfileID, workspace: op.WorkspaceID,
			request: OpenRequest{BrowserProfile: profileDefault, origin: creatorOf(op)},
		}
		pin := true
		_, err := m.UpdateTab(ctx, op, "gone", UpdateTabRequest{Pinned: &pin})
		requireCode(t, err, ErrorCodeTabNotFound)
	})
	t.Run("Should recheck the home before reserve, save and publication", func(t *testing.T) {
		t.Parallel()
		for _, event := range []string{"move", "archive", "delete"} {
			for _, phase := range []int{1, 2, 3} {
				t.Run(fmt.Sprintf("%s-%d", event, phase), func(t *testing.T) {
					ctx := t.Context()
					m, a, _, _ := loginService(t)
					dir := browserHomes(a)
					m.cfg.Sessions = dir
					reads := 0
					dir.beforeReturn = func() {
						reads++
						if reads != phase {
							return
						}
						dir.beforeReturn = nil
						switch event {
						case "move":
							dir.homes[a.ID] = "next"
						case "archive":
							dir.facts["root"] = SessionFact{ID: "root", Archived: true}
						case "delete":
							delete(dir.facts, "root")
						}
						requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
					}
					opened, err := m.Open(ctx, a, OpenRequest{})
					if event == "move" {
						requireOK(t, err)
						if opened.HomeSessionID != "next" {
							t.Fatal(opened)
						}
					} else {
						requireCode(t, err, ErrorCodeTabNotFound)
					}
					db, _, err := m.storage(ctx, a)
					requireOK(t, err)
					rows, err := db.ListBrowserTabs(ctx, a.ProfileID)
					requireOK(t, err)
					switch event {
					case "archive":
						if len(rows) != 1 || !rows[0].ShelvedAt.Valid {
							t.Fatal(rows)
						}
					case "delete":
						if len(rows) > 0 && !rows[0].Closed {
							t.Fatal(rows)
						}
					case "move":
						if len(rows) != 1 || rows[0].HomeSessionID.String != "next" {
							t.Fatal(rows)
						}
					}
					if len(m.pending) != 0 {
						t.Fatal("An open remained pending.")
					}
				})
			}
		}
	})
	t.Run(
		"Should clear agent activity once after three seconds and remove canceled control waits immediately",
		func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				m := NewService(&ServiceConfig{})
				agent := Actor{
					Kind:          ActorAgent,
					ID:            "agent",
					ProfileID:     "p",
					WorkspaceID:   "ws",
					RunID:         "run",
					RunGeneration: 1,
				}
				tab := m.newLiveTab(agent, "tab", OpenRequest{})
				tab.ready, tab.opening = true, false
				tab.control = NewSessionControl(fenceDriver{})
				m.tabs[tab.id] = tab
				events, err := m.CatalogStream(ctx, agent, CatalogRequest{WorkspaceID: agent.WorkspaceID})
				requireOK(t, err)
				<-events
				m.trackUse(agent, tab.id, opSnapshot, nil)()
				time.Sleep(time.Second)
				synctest.Wait()
				if len(events) != 1 {
					t.Fatal("Missing activity event.")
				}
				<-events
				m.trackUse(agent, tab.id, opGet, nil)()
				time.Sleep(3*time.Second - time.Millisecond)
				synctest.Wait()
				view, err := m.Get(ctx, agent, tab.id)
				requireOK(t, err)
				if len(events) != 0 || len(view.Use.Acting) != 1 {
					t.Fatal(view.Use, len(events))
				}
				time.Sleep(time.Millisecond)
				synctest.Wait()
				if len(events) != 1 {
					t.Fatal("Missing activity expiry.")
				}
				<-events
				end := m.trackUse(agent, tab.id, opWait, []byte(`{"control_available":true}`))
				view, err = m.Get(ctx, agent, tab.id)
				requireOK(t, err)
				if len(view.Use.Acting) != 0 || len(view.Use.Waiting) != 1 {
					t.Fatal(view.Use)
				}
				end()
				view, err = m.Get(ctx, agent, tab.id)
				requireOK(t, err)
				if len(view.Use.Acting) != 0 || len(view.Use.Waiting) != 0 {
					t.Fatal(view.Use)
				}
				cancel()
				tab.control.Close()
			})
		},
	)

	actor := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "profile", WorkspaceID: "ws", IsOperator: true}
	t.Run("Should send a copy request only to the operator who drives the current document", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, a, _ := loginService(t)
		view, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		requireOK(t, tab.control.Take(ctx, a))
		var stream *Stream
		attach := func(mode string) *wire.FrameWindow {
			t.Helper()
			window := wire.NewFrameWindow(nil)
			ticket, err := m.MintAttachTicket(ctx, a, AttachBinding{a.ProfileID, a.WorkspaceID, tab.id, mode})
			requireOK(t, err)
			v, err := tab.hub.Attach(ticket.Token, mode, window)
			requireOK(t, err)
			if mode == AttachOperate {
				stream = &Stream{tab: tab, viewer: v, window: window}
			}
			return window
		}
		driver, watcher := attach(AttachOperate), attach(AttachRead)
		tab.pageContext = 12
		send := func(id int) {
			body, err := json.Marshal(map[string]any{
				"name": pageBinding, "executionContextId": id, "payload": `{"type":"clipboard","text":"Selected text"}`,
			})
			requireOK(t, err)
			tab.pageEvent(CDPEvent{Method: pageBindingCalled, Params: body})
		}
		requireOK(
			t,
			stream.Handle(ctx, []byte(`{"type":"on_screen","client_id":"test","on_screen":true,"focused":true}`)),
		)
		send(12)
		without, err := driver.Flush(time.Now())
		requireOK(t, err)
		if len(without) != 0 {
			t.Fatal("A copy without a gesture reached the operator.")
		}
		requireOK(
			t,
			stream.Handle(ctx, []byte(`{"type":"mouse","action":"mousePressed","button":"left","clickCount":1}`)),
		)
		requireOK(
			t,
			stream.Handle(ctx, []byte(`{"type":"mouse","action":"mouseReleased","button":"left","clickCount":1}`)),
		)
		send(11)
		send(12)
		send(12)
		tab.mu.Lock()
		tab.info.VaultTainted = true
		tab.mu.Unlock()
		send(12)
		for window, want := range map[*wire.FrameWindow]int{driver: 1, watcher: 0} {
			messages, err := window.Flush(time.Now())
			requireOK(t, err)
			if len(messages) != want {
				t.Fatalf("Copy requests = %d, want %d", len(messages), want)
			}
		}
	})
	t.Run("Should keep a popup when an alert precedes the first resize", func(t *testing.T) {
		t.Parallel()
		testPopupAlert(t, "")
	})
	t.Run("Should resume the inherited popup size when an alert interrupts the first resize", func(t *testing.T) {
		t.Parallel()
		testPopupAlert(t, "Emulation.setDeviceMetricsOverride")
	})
	t.Run("Should resume only the popup theme when an alert follows the first resize", func(t *testing.T) {
		t.Parallel()
		testPopupAlert(t, "Emulation.setEmulatedMedia")
	})
	t.Run("Should keep a ready popup when control changes before the first resize", func(t *testing.T) {
		t.Parallel()
		t.Run("Should accept a click when a viewer reports the inherited size before startup", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), popupTimeout)
			defer cancel()
			m, _, operator, _ := loginService(t)
			box := Viewport{Mode: viewportFill, Width: 800, Height: 600}
			view, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeHeadless, Viewport: box})
			requireOK(t, err)
			opener, err := m.lookup(ctx, operator, view.TabID)
			requireOK(t, err)
			p := &popupPage{
				opener:  opener,
				sid:     "child",
				target:  "popup",
				waiting: true,
				subs:    make(map[chan CDPEvent]string),
			}
			var clicked string
			p.PageDriver = mockPage{PageDriver: opener.driver, call: func(
				work context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				if method == cdpDispatchMouseEvent {
					clicked = sid
				}
				return opener.driver.Call(work, sid, epoch, method, params, result)
			}}
			requireOK(t, opener.registerPopup(ctx, p))
			binding := AttachBinding{operator.ProfileID, operator.WorkspaceID, p.tab.id, AttachOperate}
			ticket, err := m.MintAttachTicket(ctx, operator, binding)
			requireOK(t, err)
			stream, err := m.Attach(ctx, operator, p.tab.id, ticket.Token, wire.NewFrameWindow(nil))
			requireOK(t, err)
			requireOK(t, stream.setDisplay(ctx, displayRequest{CSSWidth: 800, CSSHeight: 600, DPR: 2}))
			requireOK(t, p.resume(ctx, false))
			if current, revision := p.tab.media.viewport.Current(); current != box || revision != 0 {
				t.Fatalf("Initial popup viewport = %+v, revision = %d", current, revision)
			}
			generation, _ := p.tab.streamStamp()
			click := fmt.Sprintf(
				`{"type":"mouse","action":"mousePressed","button":"left","buttons":1,"revision":0,"generation":%d}`,
				generation,
			)
			requireOK(t, stream.Handle(ctx, []byte(click)))
			if clicked != p.sid {
				t.Fatalf("Click reached session %q, want %q", clicked, p.sid)
			}
			requireOK(t, stream.Close(ctx))
		})
		t.Run("Should keep the operator display after a child takeover", func(t *testing.T) {
			t.Parallel()
			testPopupTakeover(t, true)
		})
		t.Run("Should retry the mapped command after an opener takeover", func(t *testing.T) {
			t.Parallel()
			testPopupTakeover(t, false)
		})
	})
	t.Run("Should close a rejected popup before it can run", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, a, _ := loginService(t)
		view, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		m.cfg.MaxTabs = 1
		page := tab.driver.(*servicePage)
		page.resetMethods()
		event := pageEvent{SessionID: "child"}
		event.TargetInfo.Type = targetPage
		event.TargetInfo.TargetID = "page"
		requireOK(t, tab.attachPopup(ctx, event))
		methods := page.recordedMethods()
		if len(methods) == 0 || methods[len(methods)-1] != "Target.closeTarget" {
			t.Fatalf("Rejected popup calls = %v", methods)
		}
		for _, method := range methods {
			if method == "Runtime.runIfWaitingForDebugger" {
				t.Fatal("The rejected popup could run.")
			}
		}
		list, err := m.List(ctx, a, ListRequest{})
		requireOK(t, err)
		if len(list.Tabs) != 1 || list.Tabs[0].TabID != tab.id {
			t.Fatalf("Unexpected popup = %+v", list)
		}
	})
	t.Run(
		"Should release a guarded popup before close and close even if a guard or release fails",
		func(t *testing.T) {
			t.Parallel()
			for _, fail := range []string{
				"", "Fetch.enable", "Emulation.setScriptExecutionDisabled", "Runtime.runIfWaitingForDebugger",
			} {
				var calls []string
				page := mockPage{
					call: func(_ context.Context, sid string, _ uint64, method string, params, _ any) error {
						calls = append(calls, sid+"/"+method)
						if method == "Emulation.setScriptExecutionDisabled" {
							flags, _ := params.(map[string]bool)
							if !flags["value"] {
								t.Error("The popup can execute scripts.")
							}
						}
						if method == fail {
							return errors.New("CDP unavailable")
						}
						return nil
					},
				}
				tab := &liveTab{driver: page, control: NewSessionControl(fenceDriver{}), hub: &StreamHub{}}
				tab.info.Runtime = RuntimeHeadless
				tab.media.life = t.Context()
				tab.frames = map[string]string{"frame": "embedded"}
				requireOK(t, tab.handle(t.Context(), &ServiceConfig{}, CDPEvent{
					SessionID: "frame",
					Method:    "Page.windowOpen",
					Params:    []byte(`{"url":"https://example.org/coupon"}`),
				}))
				requireOK(t, tab.handle(t.Context(), &ServiceConfig{}, CDPEvent{
					Method: targetAttached, Params: []byte(`{"sessionId":"child","waitingForDebugger":true,
					"targetInfo":{"type":"page","targetId":"popup"}}`),
				}))
				tab.workers.Wait()
				requireOK(t, tab.popups["child"].Close(t.Context()))
				tab.workers.Wait()
				want := []string{"child/Fetch.enable"}
				if fail != "Fetch.enable" {
					want = append(want, "child/Emulation.setScriptExecutionDisabled")
				}
				if fail == "" || fail == "Runtime.runIfWaitingForDebugger" {
					want = append(want, "child/Runtime.runIfWaitingForDebugger")
				}
				if fail != "" {
					want = append(want, "child/Page.stopLoading")
				}
				want = append(want, "/Target.closeTarget")
				if !slices.Equal(calls, want) {
					t.Fatalf("Failed command %q, popup calls = %v, want %v", fail, calls, want)
				}
				if !slices.Equal(tab.media.blockedPopups, []string{"https://example.org/coupon"}) {
					t.Fatal("The iframe did not report the blocked window.")
				}
			}
		},
	)
	t.Run("Should keep the opener only when a rejected popup has already gone after detach", func(t *testing.T) {
		t.Parallel()
		for _, gone := range []bool{true, false} {
			local, peer := net.Pipe()
			client := cdp.New(local)
			t.Cleanup(func() { requireOK(t, errors.Join(client.Close(), peer.Close())) })
			requireOK(t, peer.SetDeadline(time.Now().Add(5*time.Second)))
			life, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			opener := &liveTab{id: "root", opening: true, cancel: cancel, watchDone: life.Done()}
			opener.media.life = life
			opener.manager = &Manager{tabs: map[string]*liveTab{opener.id: opener}}
			page := mockPage{call: func(
				ctx context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				if method == "Runtime.runIfWaitingForDebugger" {
					return client.ReleaseForClose(ctx, sid)
				}
				return client.Call(ctx, sid, epoch, method, params, result)
			}}
			popup := &popupPage{PageDriver: page, opener: opener, sid: "child", target: "popup", waiting: true}
			requireOK(t, popup.Close(life))
			reader := bufio.NewReader(peer)
			for _, method := range []string{"Fetch.enable", "Emulation.setScriptExecutionDisabled",
				"Runtime.runIfWaitingForDebugger", "Target.closeTarget", "Target.getTargetInfo"} {
				data, err := reader.ReadBytes(0)
				requireOK(t, err)
				var cmd struct {
					ID                uint64
					Method, SessionID string
					Params            struct{ TargetID string }
				}
				requireOK(t, json.Unmarshal(data[:len(data)-1], &cmd))
				if cmd.Method != method {
					t.Fatalf("Got %s, want %s", cmd.Method, method)
				}
				if method == "Runtime.runIfWaitingForDebugger" {
					// The pipe sees the detach before the driver updates its session map.
					_, err = peer.Write(
						[]byte(`{"method":"Target.detachedFromTarget","params":{"sessionId":"child"}}` + "\x00"),
					)
					requireOK(t, err)
					continue
				}
				reply := `"result":{}`
				if method == "Target.closeTarget" || method == "Target.getTargetInfo" {
					if cmd.SessionID != "" || cmd.Params.TargetID != "popup" {
						t.Fatal("The close or lookup addressed the wrong target.")
					}
					if method == "Target.closeTarget" || gone {
						reply = `"error":{"code":-32602}`
					}
				}
				_, err = fmt.Fprintf(peer, `{"id":%d,"sessionId":%q,%s}`+"\x00", cmd.ID, cmd.SessionID, reply)
				requireOK(t, err)
			}
			opener.workers.Wait()
			if opener.driverStopped() == gone {
				t.Fatalf("Popup gone = %v, opener stopped = %v", gone, opener.driverStopped())
			}
		}
	})
	t.Run("Should let the opener process events during rejected popup cleanup", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			guard := make(chan struct{})
			var stopped, closed bool
			page := mockPage{call: func(ctx context.Context, _ string, _ uint64, method string, _, _ any) error {
				switch method {
				case "Fetch.enable":
					select {
					case <-guard:
					case <-ctx.Done():
						return ctx.Err()
					}
				case "Runtime.runIfWaitingForDebugger":
					<-ctx.Done()
					return ctx.Err()
				case "Page.stopLoading":
					stopped = ctx.Err() == nil
				case "Target.closeTarget":
					closed = stopped && ctx.Err() == nil
				}
				return nil
			}}
			tab := &liveTab{
				driver:  page,
				control: NewSessionControl(fenceDriver{}),
				hub:     &StreamHub{tickets: &AttachTickets{}},
			}
			tab.media.life, tab.cancel = context.WithCancel(t.Context())
			event := pageEvent{SessionID: "child", WaitingForDebugger: true}
			event.TargetInfo.TargetID = "popup"
			handled := make(chan error, 1)
			go func() { handled <- tab.attachPopup(t.Context(), event) }()
			synctest.Wait()
			if len(handled) == 0 {
				t.Error("The opener waited for the popup guard.")
			}
			close(guard)
			requireOK(t, <-handled)
			started := time.Now()
			requireOK(t, tab.stopPage(t.Context()))
			if !closed || time.Since(started) > time.Second {
				t.Fatal("Tab shutdown did not wait for a bounded release and close.")
			}
		})
	})
	t.Run("Should join a paused child close before the opener stops the shared driver", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			m := NewService(&ServiceConfig{})
			op := Actor{Kind: ActorHuman, ID: "operator", IsOperator: true, ProfileID: "p", WorkspaceID: "ws"}
			publish := func(id string, driver PageDriver) *liveTab {
				tab := m.newLiveTab(op, id, OpenRequest{Runtime: RuntimeHeadless, BrowserProfile: profileIncognito})
				tab.driver, tab.control = driver, NewSessionControl(driver)
				tab.media.life, tab.cancel = context.WithCancel(ctx)
				tab.watchDone = tab.media.life.Done()
				tab.ready, tab.opening = true, false
				m.tabs[id] = tab
				return tab
			}
			base := &servicePage{}
			resume, reply := make(chan struct{}), make(chan struct{})
			page := mockPage{PageDriver: base, call: func(
				work context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				if method == "Fetch.enable" {
					close(resume)
				}
				if method == "Target.closeTarget" {
					<-reply
					if base.isClosed() {
						t.Error("The shared driver closed before the child received its close reply.")
					}
				}
				return base.Call(work, sid, epoch, method, params, result)
			}}
			opener := publish("root", page)
			p := &popupPage{PageDriver: page, opener: opener, sid: "child", target: "popup", waiting: true}
			p.tab = publish("child", p)
			// The child is visible, but its resume worker has not released the debugger yet.
			resumed := make(chan error, 1)
			opener.workers.Go(func() {
				<-resume
				resumed <- p.resume(opener.media.life, false)
			})
			// Hold the child's stop after it leaves the ready set until the opener also stops.
			p.tab.workers.Go(func() { <-opener.media.life.Done() })
			childDone, openerDone := make(chan error, 1), make(chan error, 1)
			go func() { childDone <- m.closeTab(ctx, p.tab, CloseByUser) }()
			synctest.Wait()
			go func() { openerDone <- m.closeTab(ctx, opener, CloseByUser) }()
			synctest.Wait()
			if len(childDone) != 1 || len(resumed) != 1 || len(openerDone) != 0 || base.isClosed() {
				t.Error("The opener did not wait for the paused child's close command.")
			}
			close(reply)
			requireOK(t, <-childDone)
			requireOK(t, <-openerDone)
			if !errors.Is(<-resumed, os.ErrClosed) || !base.isClosed() {
				t.Fatal("The child resumed after close or the driver did not stop.")
			}
			want := []string{"Fetch.enable", "Emulation.setScriptExecutionDisabled",
				"Runtime.runIfWaitingForDebugger", "Target.closeTarget"}
			if calls := base.recordedMethods(); !slices.Equal(calls, want) {
				t.Fatalf("Unexpected popup cleanup commands: %v", calls)
			}
		})
	})
	t.Run("Should close a popup probe when its first request precedes the resume reply", func(t *testing.T) {
		t.Parallel()
		opener := &liveTab{}
		opener.media.life = t.Context()
		p := &popupPage{opener: opener, sid: "child", target: "popup", waiting: true}
		var calls []string
		p.PageDriver = mockPage{call: func(ctx context.Context, sid string, _ uint64, method string, _, _ any) error {
			calls = append(calls, sid+"/"+method)
			if method == "Runtime.runIfWaitingForDebugger" {
				// A GET probe closes the original target before it opens an independent tab.
				return p.Close(ctx)
			}
			return nil
		}}
		requireOK(t, p.runIfWaiting(t.Context()))
		opener.workers.Wait()
		if !slices.Equal(calls, []string{"child/Runtime.runIfWaitingForDebugger", "/Target.closeTarget"}) {
			t.Fatalf("Unexpected probe commands = %v", calls)
		}
	})
	t.Run("Should preserve the operator close in the agent error, monitor and sign-in", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		tab, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		_, err = m.SetControl(ctx, agent, tab.TabID, ControlTake)
		requireOK(t, err)
		events, cancel, err := m.SubscribeBrowser(ctx, monitor.Spec{
			ProfileID: agent.ProfileID, WorkspaceID: agent.WorkspaceID, SessionID: agent.ID,
			BrowserTabID: tab.TabID, Until: monitor.UntilURLMatch,
		})
		requireOK(t, err)
		defer cancel()
		<-events
		login, err := m.RequestLogin(ctx, agent, tab.TabID, LoginRequest{Reason: "Sign in"})
		requireOK(t, err)
		requireOK(t, m.Close(ctx, operator, tab.TabID))
		requireOK(t, m.Close(ctx, operator, tab.TabID))
		event := <-events
		if event.Condition != monitor.ReasonBrowserClosed || event.CloseReason != string(CloseByUser) {
			t.Fatalf("Close event = %+v", event)
		}
		_, err = m.Execute(ctx, agent, opGet, tab.TabID, nil)
		requireCloseReason(t, err, CloseByUser)
		db, _, err := m.storage(ctx, agent)
		requireOK(t, err)
		row, err := db.GetBrowserTab(ctx, agent.ProfileID, tab.TabID)
		requireOK(t, err)
		receipt, err := db.GetBrowserLoginRequest(ctx, agent.ProfileID, login.ID)
		requireOK(t, err)
		if !row.Closed || row.CloseReason != string(CloseByUser) || receipt.Status != "tab_closed" ||
			receipt.CloseReason != row.CloseReason {
			t.Fatalf("Close reason = %q, sign-in = %q, %q", row.CloseReason, receipt.Status, receipt.CloseReason)
		}
		_, err = m.Reopen(ctx, agent, tab.TabID, ReopenRequest{})
		requireCode(t, err, ErrorCodeTabNotReopenable)
	})
	for _, tc := range []struct {
		name      string
		positions []float64
		stale     bool
	}{
		{name: "Should use the settled click target after a resize", positions: []float64{0, 10, 0, 20, 20}},
		{name: "Should reject a target that moves for ten frames", positions: []float64{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			node := NodeRef{BackendNodeID: 42}
			var frames, reads, hits int
			page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, out any) error {
				switch method {
				case "DOM.scrollIntoViewIfNeeded", "Page.getLayoutMetrics":
				case cdpEvaluate:
					frames++
				case "DOM.getBoxModel":
					if reads != frames || reads >= len(tc.positions) {
						t.Fatalf("Unexpected box read %d in frame %d", reads+1, frames)
					}
					x := tc.positions[reads]
					reads++
					out.(*struct{ Model nodeQuads }).Model.Content = []float64{x, 0, x + 10, 0, x + 10, 8, x, 8}
				case "DOM.getNodeForLocation":
					hits++
					point := params.(map[string]int)
					if tc.stale || reads != len(tc.positions) || point["x"] != 25 || point["y"] != 4 {
						t.Fatalf("Unexpected hit at %v after %d reads", point, reads)
					}
					*out.(*NodeRef) = node
				default:
					t.Fatalf("Unexpected command %s", method)
				}
				return nil
			}}
			tab := &liveTab{driver: page}
			local, viewer, err := tab.point(t.Context(), Actor{}, node, 1)
			if reads != len(tc.positions) || frames != reads-1 {
				t.Fatalf("Got %d box reads and %d frame waits", reads, frames)
			}
			if tc.stale {
				requireCode(t, err, ErrorCodeStaleRef)
				return
			}
			requireOK(t, err)
			if local.x != 25 || local.y != 4 || viewer != local || hits != 1 {
				t.Fatalf("Got local %v, viewer %v and %d hit checks", local, viewer, hits)
			}
		})
	}
	t.Run("Should keep a successful click when the page closes itself before the reply", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		m, agent, _, _ := loginService(t)
		committed, resume := make(chan struct{}), make(chan struct{})
		defer close(resume)
		// The close commits before the successful reply. Control teardown follows it.
		m.cfg.ObserveTab = func(_ context.Context, _ Actor, _ *TabSnapshot, reason CloseReason) {
			if reason == CloseByPage {
				close(committed)
				select {
				case <-resume:
				case <-ctx.Done():
				}
			}
		}
		var page *liveTab
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			base := &servicePage{}
			return mockPage{PageDriver: base, call: func(
				work context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				err := base.Call(work, sid, epoch, method, params, result)
				args, _ := params.(map[string]any)
				if err != nil || method != cdpDispatchMouseEvent || args[fieldType] != cdpMouseReleased {
					return err
				}
				page.retirePopup(CloseByPage)
				select {
				case <-committed:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}}, nil
		}
		tab, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		page, err = m.lookup(ctx, agent, tab.TabID)
		requireOK(t, err)
		out, err := m.Execute(ctx, agent, opAct, tab.TabID, []byte(`{"action":"click","x":10,"y":20}`))
		requireOK(t, err)
		click, ok := out.(ActResult)
		if !ok || !click.OK || click.Action != actionClick || click.TabID != tab.TabID {
			t.Fatalf("Click result = %+v", out)
		}
		_, err = m.Get(ctx, agent, tab.TabID)
		requireCloseReason(t, err, CloseByPage)
	})
	t.Run("Should keep the operator close reason for page calls that return after reopen", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		m, agent, operator, _ := loginService(t)
		started, interrupted := make(chan struct{}, 2), make(chan struct{}, 2)
		reply := make(chan struct{})
		release := sync.OnceFunc(func() { close(reply) })
		defer release()
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			base := &servicePage{}
			return mockPage{PageDriver: base, call: func(
				work context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				args, _ := params.(map[string]any)
				if method != "DOM.getDocument" && (method != cdpEvaluate || args[fieldExpression] != "pending()") {
					return base.Call(work, sid, epoch, method, params, result)
				}
				started <- struct{}{}
				<-work.Done()
				interrupted <- struct{}{}
				<-reply
				return cdp.ErrDisconnected
			}}, nil
		}
		tab, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		done := make(chan error, 2)
		call := func(op, body string) {
			_, err := m.Execute(ctx, agent, op, tab.TabID, []byte(body))
			done <- err
		}
		go call(opWait, `{"selector":"#pending"}`)
		go call(opEvaluate, `{"expression":"pending()"}`)
		both := func(events <-chan struct{}) {
			t.Helper()
			for range 2 {
				select {
				case <-events:
				case err := <-done:
					t.Fatalf("The call returned before the driver replied: %v", err)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
		}
		both(started)
		requireOK(t, m.Close(ctx, operator, tab.TabID))
		both(interrupted)
		_, next := m.Execute(ctx, agent, opGet, tab.TabID, nil)
		requireCloseReason(t, next, CloseByUser)
		_, err = m.Reopen(ctx, operator, tab.TabID, ReopenRequest{})
		requireOK(t, err)
		release()
		for range 2 {
			err := <-done
			requireCloseReason(t, err, CloseByUser)
			if err.Error() != next.Error() {
				t.Fatalf("Interrupted call = %v, next call = %v", err, next)
			}
		}
		_, err = m.Get(ctx, agent, tab.TabID)
		requireOK(t, err)
	})
	t.Run("Should restore a reused position and move sleeping and live peers on reopen", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		m, _, op, _ := loginService(t)
		events, err := m.CatalogStream(ctx, op, CatalogRequest{WorkspaceID: op.WorkspaceID})
		requireOK(t, err)
		first, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		closed, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		requireTabUpserts(ctx, t, events, first.TabID, closed.TabID)
		requireOK(t, m.Close(ctx, op, closed.TabID))
		sleeping, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.Sleep(ctx, op, sleeping.TabID))
		requireSleepingPage(t, m, op, sleeping.TabID)
		live, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		requireTabUpserts(ctx, t, events, sleeping.TabID, live.TabID)
		requireGroupPositions(t, m, op, first.TabID, sleeping.TabID, live.TabID)
		reopened, err := m.Reopen(ctx, op, closed.TabID, ReopenRequest{})
		requireOK(t, err)
		if reopened.Position != closed.Position || reopened.TabID != closed.TabID {
			t.Fatal("The reopened tab lost its position.")
		}
		ids := []string{first.TabID, closed.TabID, sleeping.TabID, live.TabID}
		requireGroupPositions(t, m, op, ids...)
		requireSleepingPage(t, m, op, sleeping.TabID)
		requireTabUpserts(ctx, t, events, closed.TabID, sleeping.TabID, live.TabID)
		db, _, err := m.storage(ctx, op)
		requireOK(t, err)
		for i, id := range ids {
			row, err := db.GetBrowserTab(ctx, op.ProfileID, id)
			requireOK(t, err)
			if row.Closed || row.Position != int64(i+1) {
				t.Fatalf("Stored tab %s is closed or at position %d, want %d.", id, row.Position, i+1)
			}
		}
	})
	t.Run("Should reopen the latest persistent tab in its group and close it while dormant", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		tab, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.Close(ctx, agent, tab.TabID))
		private, err := m.Open(ctx, agent, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		requireOK(t, m.Close(ctx, operator, private.TabID))
		_, err = m.Reopen(ctx, operator, private.TabID, ReopenRequest{})
		requireCode(t, err, ErrorCodeTabNotReopenable)
		page, err := m.List(ctx, agent, ListRequest{Mine: true, Closed: true})
		requireOK(t, err)
		if page.Total != 1 || len(page.Tabs) != 1 || page.Tabs[0].TabID != tab.TabID || page.Tabs[0].ClosedAt.IsZero() {
			t.Fatalf("Closed list = %+v", page)
		}
		next, err := m.Reopen(ctx, operator, "", ReopenRequest{SessionID: &tab.HomeSessionID})
		requireOK(t, err)
		if next.State != "dormant" || next.Group.Color == 0 || next.Group != tab.Group ||
			next.Position != tab.Position {
			t.Fatalf("Reopened placement = %+v, original = %+v", next, tab)
		}
		if next.TabID != tab.TabID || next.URL != tab.URL || next.Zoom != tab.Zoom || next.Viewport != tab.Viewport {
			t.Fatalf("Reopened tab = %+v, original = %+v", next, tab)
		}
		requireOK(t, m.Close(ctx, agent, tab.TabID))
		stale := fmt.Appendf(nil, `{"life":%d}`, tab.Life)
		_, err = m.executeCatalog(ctx, agent, opReopen, tab.TabID, stale)
		requireCode(t, err, ErrorCodeTabNotReopenable)
		current := fmt.Appendf(nil, `{"life":%d}`, next.Life)
		reopened, err := m.executeCatalog(ctx, agent, opReopen, tab.TabID, current)
		requireOK(t, err)
		next, ok := reopened.(TabSnapshot)
		if !ok || next.Life != tab.Life+4 {
			t.Fatalf("Tab life after two closes and reopens = %d", next.Life)
		}
	})
	t.Run("Should count the last fifty closes in each Browser before filtering by creator", func(t *testing.T) {
		t.Parallel()
		agent := Actor{Kind: ActorAgent, ID: "creator"}
		var catalog closedCatalog
		for i := range 52 {
			row := workspacedb.BrowserTab{ID: fmt.Sprintf("tab-%d", i), Closed: true,
				CreatorKind: string(ActorAgent), CreatorID: agent.ID, CloseReason: string(CloseByAgent)}
			row.ClosedAt.Int64, row.ClosedAt.Valid = int64(i+1), true
			if i == 1 {
				row.HomeSessionID.String, row.HomeSessionID.Valid = "other", true
			}
			if i > 2 {
				row.CreatorID = "teammate"
			}
			catalog.rows = append(catalog.rows, row)
		}
		catalog.rankByHome()
		_, err := catalog.selectTab(agent, "tab-0", nil, nil)
		requireCode(t, err, ErrorCodeTabNotReopenable)
		for _, id := range []string{"tab-1", "tab-2"} {
			_, err = catalog.selectTab(agent, id, nil, nil)
			requireOK(t, err)
		}
	})
	t.Run("Should never follow a new parent during a bulk close", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		dir := browserHomes(a)
		m.cfg.Sessions = dir
		root, next := "root", "next"
		_, err := m.Open(ctx, op, OpenRequest{SessionID: &root})
		requireOK(t, err)
		_, err = m.Open(ctx, op, OpenRequest{SessionID: &next})
		requireOK(t, err)
		dir.beforeReturn = func() {
			dir.beforeReturn = nil
			dir.homes[root] = next
			requireOK(t, m.refreshSessionTabs(ctx, dir.scope))
		}
		req := BulkCloseRequest{SessionID: &root}
		result, err := m.BulkClose(ctx, op, req)
		requireOK(t, err)
		if len(result.Closed) != 0 {
			t.Fatal(result)
		}
		_, err = m.BulkClose(ctx, op, req)
		requireCode(t, err, ErrorCodeInvalidRequest)
		page, err := m.List(ctx, op, ListRequest{SessionID: &next})
		requireOK(t, err)
		if page.Total != 2 {
			t.Fatal(page)
		}
	})
	t.Run("Should limit app close and reopen to tabs that the token created", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, operator, _ := loginService(t)
		app := Actor{Kind: ActorApp, ID: "app", ProfileID: operator.ProfileID,
			WorkspaceID: operator.WorkspaceID, AppAllowed: true}
		own, err := m.Open(ctx, app, OpenRequest{})
		requireOK(t, err)
		foreign, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		requireCode(t, m.Close(ctx, app, foreign.TabID), ErrorCodeTabNotFound)
		result, err := m.BulkClose(ctx, app, BulkCloseRequest{SessionID: &own.HomeSessionID})
		requireOK(t, err)
		if !slices.Equal(result.Closed, []string{own.TabID}) || len(result.Failed) != 0 {
			t.Fatalf("App selection = %+v", result)
		}
		requireOK(t, m.Close(ctx, operator, foreign.TabID))
		_, err = m.Reopen(ctx, app, foreign.TabID, ReopenRequest{})
		requireCode(t, err, ErrorCodeTabNotFound)
		back, err := m.Reopen(ctx, app, own.TabID, ReopenRequest{})
		requireOK(t, err)
		if back.TabID != own.TabID || back.Life <= own.Life {
			t.Fatalf("App reopen = %+v", back)
		}
	})
	t.Run("Should exclude an ineligible tab before it can return to the list", func(t *testing.T) {
		t.Parallel()
		agent := Actor{Kind: ActorAgent, ID: "creator"}
		c := closedCatalog{
			cutoff: time.Now().Add(-reopenWindow).UnixMilli(),
			profiles: map[string]int64{
				"default": 0,
				"cleared": 2,
			},
			homes: map[string]SessionFact{"archived": {Archived: true}},
		}
		base := workspacedb.BrowserTab{ID: "recent", BrowserProfile: "default", CreatedAt: 1,
			CreatorKind: string(agent.Kind), CreatorID: agent.ID, CloseReason: string(CloseByAgent), Closed: true}
		base.ClosedAt.Valid, base.ClosedAt.Int64 = true, time.Now().UnixMilli()
		requireOK(t, c.eligibility(agent, base))
		for _, change := range []func(*workspacedb.BrowserTab){
			func(r *workspacedb.BrowserTab) { r.BrowserProfile = "cleared" },
			func(r *workspacedb.BrowserTab) { r.BrowserProfile = "deleted" },
			func(r *workspacedb.BrowserTab) { r.HomeSessionID.String, r.HomeSessionID.Valid = "archived", true },
			func(r *workspacedb.BrowserTab) { r.HomeSessionID.String, r.HomeSessionID.Valid = "deleted", true },
			func(r *workspacedb.BrowserTab) { r.ClosedAt.Int64 = time.Now().Add(-8 * 24 * time.Hour).UnixMilli() },
		} {
			row := base
			change(&row)
			requireCode(t, c.eligibility(actor, row), ErrorCodeTabNotReopenable)
		}
		base.CloseReason = ""
		requireOK(t, c.eligibility(actor, base))
		requireCode(t, c.eligibility(agent, base), ErrorCodeTabNotReopenable)
	})
	t.Run("Should fence live popup input without fencing the opener again after detach", func(t *testing.T) {
		t.Parallel()
		page := &popupFencePage{}
		opener := &liveTab{driver: page, control: NewSessionControl(page)}
		child := &popupPage{PageDriver: page, opener: opener, sid: "child"}
		opener.popups = map[string]*popupPage{child.sid: child}
		requireOK(t, child.FenceTakeover(t.Context(), 2))
		if page.fences != 1 {
			t.Fatal("The live popup did not fence its input.")
		}
		opener.detachPopup(child)
		requireOK(t, child.FenceTakeover(t.Context(), 3))
		if page.fences != 1 {
			t.Fatal("Disconnecting the detached popup interrupted the opener.")
		}
	})
	t.Run("Should keep a pinned popup and its shared driver when the window closes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, operator, _ := loginService(t)
		view, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		opener, err := m.lookup(ctx, operator, view.TabID)
		requireOK(t, err)
		popup := &popupPage{
			PageDriver: opener.driver, opener: opener, sid: "child", target: "target",
			subs: make(map[chan CDPEvent]string),
		}
		requireOK(t, opener.registerPopup(ctx, popup))
		_, err = m.UpdateTab(ctx, operator, popup.tab.id, UpdateTabRequest{Pinned: new(true)})
		requireOK(t, err)
		result, err := m.closeLife(ctx, operator, view.TabID, view.Life, nil, closeWindow)
		requireOK(t, err)
		if result.Closed || result.Tab == nil || result.Tab.TabID != view.TabID {
			t.Fatal(result)
		}
		child, err := m.lookup(ctx, operator, popup.tab.id)
		requireOK(t, err)
		if child != popup.tab || !child.snapshot().Pinned {
			t.Fatal("The window did not preserve the pinned popup.")
		}
		requireOK(t, m.Close(ctx, operator, view.TabID))
		_, err = m.Get(ctx, operator, popup.tab.id)
		requireCloseReason(t, err, CloseByUser)
	})
	t.Run("Should keep a popup when its opener cannot close and identify a later page close", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		view, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		opener, err := m.lookup(ctx, operator, view.TabID)
		requireOK(t, err)
		popup := &popupPage{
			PageDriver: opener.driver, opener: opener, sid: "child", target: "target",
			subs: make(map[chan CDPEvent]string),
		}
		requireOK(t, opener.registerPopup(ctx, popup))
		failed, cancel := context.WithCancel(ctx)
		cancel()
		if err := m.closeTab(failed, opener, CloseByUser); !errors.Is(err, context.Canceled) {
			t.Fatalf("Canceled checkpoint = %v", err)
		}
		child, err := m.Get(ctx, operator, popup.tab.id)
		requireOK(t, err)
		if child.OpenerTabID != view.TabID || child.State != "ready" {
			t.Fatalf("Child after failed close = %+v", child)
		}
		opener.detachPopup(popup)
		m.cleanup.Wait()
		_, err = m.Get(ctx, operator, child.TabID)
		requireCloseReason(t, err, CloseByPage)
		parent, err := m.Get(ctx, operator, view.TabID)
		requireOK(t, err)
		if parent.State != "ready" {
			t.Fatalf("Opener after child closed = %+v", parent)
		}
	})
	testMetadataTakeover(t)
	t.Run("Should notify a paused viewer when navigation, history or the title changes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, out any) error {
			switch method {
			case getHistory:
				return json.Unmarshal([]byte(`{"currentIndex":1,"entries":[{},{},{}]}`), out)
			case cdpEvaluate:
				return json.Unmarshal(
					[]byte(`{"result":{"value":{"title":"Order","url":"https://example.test/order"}}}`),
					out,
				)
			default:
				return invalidAction()
			}
		}}
		stream := testInputStream(t, AttachRead, page)
		tab := stream.tab
		tab.manager = &Manager{}
		tab.hub.viewers[stream.viewer] = struct{}{}
		stream.window.Pause(true)
		notice := func(want string) {
			t.Helper()
			messages, err := stream.window.Flush(time.Now())
			requireOK(t, err)
			if len(messages) != 1 || string(messages[0].Data) != `{"type":"`+want+`"}` {
				t.Fatalf("Navigation notice = %+v, want %s", messages, want)
			}
		}
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameLoading}, pageEvent{}))
		notice("page_info")
		if !tab.snapshot().Loading {
			t.Fatal("The navigation notice preceded the loading state.")
		}
		event := pageEvent{}
		event.Frame.ID, event.Frame.URL = "root", "https://example.test/order"
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, event))
		notice("navigation")
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameStopped}, pageEvent{}))
		notice("page_info")
		tab.refreshCommittedPage(ctx)
		notice("page_info")
		got := tab.snapshot()
		if got.Loading || got.URL != event.Frame.URL || got.Title != "Order" || !got.CanGoBack || !got.CanGoForward {
			t.Fatalf("Committed page = %+v", got)
		}
		tab.refreshCommittedPage(ctx)
		messages, err := stream.window.Flush(time.Now())
		requireOK(t, err)
		if len(messages) != 0 {
			t.Fatal("An unchanged page triggered another refresh.")
		}
	})
	t.Run("Should stop only the current generation and ignore a stale failure", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, operator, _ := loginService(t)
		view, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, operator, view.TabID)
		requireOK(t, err)
		first, err := tab.beginNavigation(ctx)
		requireOK(t, err)
		second, err := tab.beginNavigation(ctx)
		requireOK(t, err)
		_, err = m.Navigate(ctx, operator, tab.id, NavigateRequest{Direction: "stop", NavigationID: first})
		requireCode(t, err, ErrorCodeStaleRef)
		_, err = tab.navigationResult(ctx, NavigateRequest{URL: "https://old.invalid"},
			NavigateResult{}, 0, first, &DesktopNavigationError{Code: "net_101"})
		requireOK(t, err)
		if state := tab.snapshot(); state.LoadError != nil || !state.Loading || state.NavigationID != second {
			t.Fatalf("A stale load changed its replacement: %+v", state)
		}
		_, err = m.Navigate(ctx, operator, tab.id, NavigateRequest{Direction: "stop", NavigationID: second})
		requireOK(t, err)
		page := tab.driver.(*servicePage)
		calls := page.recordedMethods()
		if len(calls) == 0 || calls[len(calls)-1] != "Page.stopLoading" || tab.snapshot().Loading {
			t.Fatalf("Stop calls = %v", calls)
		}
		finished, err := tab.beginNavigation(ctx)
		requireOK(t, err)
		tab.finishNavigation(finished, true)
		result, err := m.Navigate(ctx, operator, tab.id, NavigateRequest{Direction: "stop", NavigationID: finished})
		requireOK(t, err)
		if result.TabID != tab.id || len(page.recordedMethods()) != len(calls) {
			t.Fatalf("Stop after completion = %+v", result)
		}
	})
	t.Run("Should publish loading changes for page and operator navigation until the tab closes", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			m := NewService(&ServiceConfig{})
			op := Actor{Kind: ActorHuman, ID: "operator", IsOperator: true, ProfileID: "p", WorkspaceID: "ws"}
			tab := m.newLiveTab(op, "tab", OpenRequest{URL: blankURL, BrowserProfile: profileIncognito})
			tab.ready, tab.opening = true, false
			tab.driver = &servicePage{}
			tab.control = NewSessionControl(tab.driver)
			tab.logs = NewLogBuffers(tab.id, tab.values)
			tab.media.mainFrameID = "root"
			m.tabs[tab.id] = tab
			events, err := m.CatalogStream(ctx, op, CatalogRequest{WorkspaceID: op.WorkspaceID})
			requireOK(t, err)
			<-events
			frame := func(method string) {
				t.Helper()
				requireOK(
					t,
					tab.handle(ctx, &m.cfg, CDPEvent{Method: method, Params: json.RawMessage(`{"frameId":"root"}`)}),
				)
			}
			expectLoading := func(want bool) {
				t.Helper()
				time.Sleep(catalogMergeWindow)
				synctest.Wait()
				if len(events) != 1 {
					t.Fatalf("Catalog updates for loading=%t: got %d, want 1", want, len(events))
				}
				requireTabUpserts(ctx, t, events, tab.id)
				page, err := m.List(ctx, op, ListRequest{})
				requireOK(t, err)
				if len(page.Tabs) != 1 || page.Tabs[0].Loading != want {
					t.Fatalf("Expected loading=%t, got %+v", want, page.Tabs)
				}
			}

			frame(frameLoading)
			expectLoading(true)
			frame(frameStopped)
			expectLoading(false)
			frame(frameLoading)
			frame(frameStopped)
			expectLoading(false)

			frame(frameLoading)
			expectLoading(true)
			document := pageEvent{RequestID: "main", FrameID: "root", Type: resourceDocument}
			document.Request.URL = "https://example.test/slow"
			requireOK(t, tab.updatePageEvent(CDPEvent{Method: "Network.requestWillBeSent"}, document))
			document.ErrorText = "net::ERR_CONNECTION_TIMED_OUT"
			requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpNetworkLoadingFailed}, document))
			expectLoading(false)

			id, err := tab.beginNavigation(ctx)
			requireOK(t, err)
			expectLoading(true)
			_, err = m.Navigate(ctx, op, tab.id, NavigateRequest{Direction: "stop", NavigationID: id})
			requireOK(t, err)
			expectLoading(false)

			before := tab.blockedCount()
			id, err = tab.beginNavigation(ctx)
			requireOK(t, err)
			expectLoading(true)
			request := pageEvent{RequestID: "blocked", ResourceType: resourceDocument}
			request.Request.URL = "file:///blocked"
			requireOK(t, tab.continueRequest(ctx, &m.cfg, "", request))
			_, err = tab.navigationResult(
				ctx,
				NavigateRequest{Readiness: readinessNone},
				NavigateResult{},
				before,
				id,
				nil,
			)
			requireCode(t, err, ErrorCodeNavigationBlocked)
			expectLoading(false)

			frame(frameLoading)
			requireOK(t, m.closeTab(ctx, tab, CloseByUser))
			frame(frameStopped)
			time.Sleep(catalogMergeWindow)
			synctest.Wait()
			if len(events) != 2 || (<-events).Kind != "upserted" || (<-events).Kind != catalogRemoved {
				t.Fatal("The removal must follow the last pending load update.")
			}
			page, err := m.List(ctx, op, ListRequest{})
			requireOK(t, err)
			if len(page.Tabs) != 0 {
				t.Fatal("The late frame event restored a closed tab.")
			}
		})
	})
	t.Run("Should clear the tab strip loading state when a link starts a download", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			m := NewService(&ServiceConfig{})
			op := Actor{Kind: ActorHuman, ID: "operator", IsOperator: true, ProfileID: "p", WorkspaceID: "ws"}
			events, err := m.CatalogStream(ctx, op, CatalogRequest{WorkspaceID: op.WorkspaceID})
			requireOK(t, err)
			<-events
			tab := m.newLiveTab(op, "tab", OpenRequest{URL: "https://example.test/files"})
			tab.ready, tab.opening = true, false
			tab.control = NewSessionControl(fenceDriver{})
			tab.logs = NewLogBuffers(tab.id, tab.values)
			tab.media.mainFrameID = "root"
			m.tabs[tab.id] = tab
			requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameLoading}, pageEvent{}))
			for _, id := range []string{"old", "invoice"} {
				request := pageEvent{RequestID: id, FrameID: "root", Type: resourceDocument}
				request.Request.URL = "https://example.test/" + id
				requireOK(t, tab.updatePageEvent(CDPEvent{Method: "Network.requestWillBeSent"}, request))
			}
			abort := func(id string) {
				t.Helper()
				requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpNetworkLoadingFailed},
					pageEvent{RequestID: id, ErrorText: loadAborted}))
			}
			abort("old")
			if !tab.snapshot().Loading {
				t.Fatal("A previous request stopped the current navigation.")
			}
			abort("invoice")
			if v := tab.snapshot(); v.Loading || v.LoadError != nil || v.URL != "https://example.test/files" {
				t.Fatalf("Page after the download started = %+v", v)
			}
			requireTabUpserts(ctx, t, events, tab.id)
			requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameStopped}, pageEvent{}))
			time.Sleep(catalogMergeWindow)
			synctest.Wait()
			if len(events) != 0 {
				t.Fatal("The frame stop announced the download twice.")
			}
		})
	})
	t.Run("Should expose only the current main document failure after a link click", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, a, _ := loginService(t)
		view, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		tab.media.mainFrameID = "root"
		for _, request := range []struct{ id, frame string }{{"old", "root"}, {"active", "root"}, {"child", "sub"}} {
			event := pageEvent{RequestID: request.id, Type: resourceDocument, FrameID: request.frame}
			event.Request.URL = "https://site.test/" + request.id + "?order=45&token=secret#details"
			requireOK(t, tab.updatePageEvent(CDPEvent{Method: "Network.requestWillBeSent"}, event))
		}
		fail := func(id string) {
			t.Helper()
			requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpNetworkLoadingFailed},
				pageEvent{RequestID: id, ErrorText: "net::ERR_NAME_NOT_RESOLVED"}))
		}
		fail("child")
		fail("old")
		if tab.snapshot().LoadError != nil {
			t.Fatal("An unrelated request replaced the page.")
		}
		fail("active")
		load := tab.snapshot().LoadError
		if load == nil || load.Code != "net::ERR_NAME_NOT_RESOLVED" || load.URL != "https://site.test/active" {
			t.Fatalf("Link failure = %+v", load)
		}
		current, err := m.Get(ctx, a, tab.id)
		requireOK(t, err)
		if current.LoadError == nil ||
			current.LoadError.RetryURL != "https://site.test/active?order=45&token=[redacted]#details" {
			t.Fatalf("Local retry = %+v", current.LoadError)
		}
		saved, failed := tab.restoreState()
		if current.URL != view.URL || saved.URL != view.URL || failed {
			t.Fatal("A failed link replaced the current page address.")
		}
		if load.RetryURL != "" {
			t.Fatal("The local retry address reached a shared snapshot.")
		}
	})
	t.Run("Should expose only network codes and safe locations for failed navigations", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, operator, _ := loginService(t)
		view, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, operator, view.TabID)
		requireOK(t, err)
		for _, tc := range []struct {
			err  error
			code string
		}{
			{&headless.NavigationError{Code: "net::ERR_CONNECTION_REFUSED"}, "net::ERR_CONNECTION_REFUSED"},
			{&headless.NavigationError{Code: "net::ERR_FAILED?token=private"}, "load_failed"},
			{&headless.NavigationAborted{LoaderID: "other"}, "net::ERR_ABORTED"},
			{&DesktopNavigationError{Code: "net::ERR_CONNECTION_RESET"}, "net::ERR_CONNECTION_RESET"},
			{&DesktopNavigationError{Code: "net_101"}, "load_failed"},
			{&headless.NavigationError{Code: "net::ERR_UNKNOWN"}, "load_failed"},
		} {
			const location = "https://example.test/page"
			req := NavigateRequest{URL: location + "?token=private#section"}
			revision, err := tab.beginNavigation(ctx)
			requireOK(t, err)
			_, err = tab.navigationResult(ctx, req, NavigateResult{}, 0, revision, tc.err)
			requireOK(t, err)
			got := tab.snapshot().LoadError
			if got == nil || got.Code != tc.code || got.URL != location {
				t.Fatalf("Load error = %+v, want %s at %s", got, tc.code, location)
			}
		}
	})
	t.Run("Should keep a failed initial page and report the requested URL", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, a, _ := loginService(t)
		type remoteKey struct{}
		m.cfg.Runtime.Remote = func(ctx context.Context) bool { return ctx.Value(remoteKey{}) != nil }
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return &servicePage{fail: "Page.navigate"}, nil
		}
		const url = "http://127.0.0.1:8080/unreachable"
		const destination = url + "?order=42&token=[redacted]#details"
		view, err := m.Open(ctx, a, OpenRequest{URL: url + "?order=42&token=secret#details"})
		requireOK(t, err)
		got, err := m.Get(ctx, a, view.TabID)
		requireOK(t, err)
		if got.LoadError == nil || got.LoadError.URL != url || got.LoadError.Code != "load_failed" || got.Loading {
			t.Fatalf("Failed navigation = %+v", got)
		}
		if got.URL != destination || view.URL != destination || got.LoadError.RetryURL != destination ||
			view.LoadError == nil || view.LoadError.RetryURL != destination {
			t.Fatal("The local operator lost the failed URL parameters.")
		}
		for _, viewer := range []struct {
			ctx   context.Context
			actor Actor
		}{
			{ctx, agent},
			{context.WithValue(ctx, remoteKey{}, true), a},
		} {
			other, err := m.Get(viewer.ctx, viewer.actor, view.TabID)
			requireOK(t, err)
			if other.URL != url || other.LoadError == nil || other.LoadError.URL != url ||
				other.LoadError.RetryURL != "" {
				t.Fatalf("The viewer received an unsafe failure = %+v", other.LoadError)
			}
		}
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		db, _, err := m.storage(ctx, a)
		requireOK(t, err)
		row, err := db.GetBrowserTab(ctx, a.ProfileID, view.TabID)
		requireOK(t, err)
		if row.LastURL != destination {
			t.Fatal("The saved address lost a parameter or retained a secret.")
		}
		requireOK(t, m.RestoreWorkspace(ctx, a, map[string]bool{view.TabID: true}, nil))
		restored, err := m.Get(ctx, a, view.TabID)
		requireOK(t, err)
		if restored.URL != destination || restored.LoadError == nil || restored.LoadError.RetryURL != destination {
			t.Fatal("The restored page lost the query or fragment of its initial address.")
		}
	})
	t.Run("Should keep a failed background address private across a restart", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		other := agent
		other.ID = "another-agent"
		type remoteKey struct{}
		m.cfg.Runtime.Remote = func(ctx context.Context) bool { return ctx.Value(remoteKey{}) != nil }
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return &servicePage{fail: "Page.navigate"}, nil
		}
		const address = "http://127.0.0.1:8080/report"
		const destination = address + "?id=42#details"
		tab, err := m.Open(ctx, agent, OpenRequest{URL: destination})
		requireOK(t, err)
		if tab.LoadError == nil || tab.URL != address {
			t.Fatalf("Failed background tab = %+v", tab)
		}
		checkList := func(state TabState) {
			t.Helper()
			for _, viewer := range []struct {
				ctx   context.Context
				actor Actor
				want  string
			}{
				{ctx, other, address},
				{context.WithValue(ctx, remoteKey{}, true), operator, address},
				{ctx, operator, destination},
			} {
				page, err := m.List(viewer.ctx, viewer.actor, ListRequest{})
				requireOK(t, err)
				if len(page.Tabs) != 1 || page.Tabs[0].TabID != tab.TabID ||
					page.Tabs[0].State != state || page.Tabs[0].URL != viewer.want {
					t.Fatalf("Expected %s address %q, got %+v", state, viewer.want, page)
				}
			}
		}
		checkList("ready")
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.RestoreWorkspace(ctx, operator, nil, nil))
		checkList("dormant")

		var navigated string
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return mockPage{
				PageDriver: &servicePage{},
				call: func(_ context.Context, _ string, _ uint64, method string, input, out any) error {
					switch method {
					case "Page.navigate":
						params, ok := input.(map[string]string)
						if !ok {
							return invalidAction()
						}
						navigated = params[fieldURL]
					case cdpEvaluate:
						params, ok := input.(map[string]any)
						if !ok {
							return invalidAction()
						}
						expression, ok := params[fieldExpression].(string)
						if !ok {
							return invalidAction()
						}
						if expression == "document.readyState" {
							return json.Unmarshal([]byte(`{"result":{"value":"complete"}}`), out)
						}
						if !strings.Contains(expression, "location.href") {
							return invalidAction()
						}
						return json.Unmarshal([]byte(`{"result":{"value":{"url":"`+destination+`"}}}`), out)
					}
					return nil
				},
			}, nil
		}
		restored, err := m.Get(ctx, operator, tab.TabID)
		requireOK(t, err)
		if navigated != destination || restored.URL != destination || restored.LoadError != nil {
			t.Fatalf("Restored %q as %+v", navigated, restored)
		}
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.RestoreWorkspace(ctx, operator, nil, nil))
		page, err := m.List(ctx, other, ListRequest{})
		requireOK(t, err)
		if len(page.Tabs) != 1 || page.Tabs[0].URL != destination {
			t.Fatalf("A successful restore retained the failure marker = %+v", page)
		}
	})
	t.Run("Should reuse a failed tab only for the same full address", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, operator, _ := loginService(t)
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return &servicePage{fail: "Page.navigate"}, nil
		}
		const report = "http://127.0.0.1:8080/report"
		const destination = report + "?id=42"
		first, err := m.Open(ctx, operator, OpenRequest{URL: destination})
		requireOK(t, err)
		if first.LoadError == nil || first.LoadError.URL != report {
			t.Fatalf("Expected a failed report with a sanitized address, got %+v", first.LoadError)
		}
		same, err := m.Open(ctx, operator, OpenRequest{URL: destination, ReuseExisting: true})
		requireOK(t, err)
		if same.TabID != first.TabID {
			t.Fatal("The same address opened a second tab.")
		}
		other, err := m.Open(ctx, operator, OpenRequest{URL: report, ReuseExisting: true})
		requireOK(t, err)
		if other.TabID == first.TabID || other.URL != report {
			t.Fatal("The address without the query reused the failed report.")
		}
		requireOK(t, m.Sleep(ctx, operator, first.TabID))
		requireSleepingPage(t, m, operator, first.TabID)
		woke, err := m.Open(ctx, operator, OpenRequest{URL: destination, ReuseExisting: true})
		requireOK(t, err)
		if woke.TabID != first.TabID || woke.State != tabReady {
			t.Fatal("The full address did not wake the original tab.")
		}
	})
	t.Run("Should preserve the failed desktop address when switching runtimes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, desktop, _ := runtimeService(t)
		var binding DesktopTab
		desktop.onAttach = func(_ context.Context, tab DesktopTab) { binding = tab }
		var navigated string
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return mockPage{
				PageDriver: &runtimeTestPage{runtime: RuntimeHeadless},
				call: func(_ context.Context, _ string, _ uint64, method string, input, out any) error {
					switch method {
					case "Page.navigate":
						params, ok := input.(map[string]string)
						if !ok {
							return invalidAction()
						}
						navigated = params[fieldURL]
					case cdpEvaluate:
						// The error page cannot supply the address for the new runtime.
						return json.Unmarshal(
							[]byte(`{"result":{"value":{"url":"chrome-error://chromewebdata/"}}}`),
							out,
						)
					}
					return nil
				},
			}, nil
		}
		view, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		const address = "https://example.test/report"
		const destination = address + "?id=42#details"
		event := pageEvent{}
		event.Frame.ID, event.Frame.URL = "root", destination
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, event))
		binding.LoadFailed(destination, -105)
		if shared := tab.snapshot(); shared.LoadError == nil || shared.URL != address ||
			shared.LoadError.RetryURL != "" {
			t.Fatal("The shared snapshot exposed the failed address.")
		}
		_, err = m.SwitchRuntime(ctx, a, view.TabID, SwitchRuntimeRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		switched, err := m.Get(ctx, a, view.TabID)
		requireOK(t, err)
		if navigated != destination || switched.URL != destination {
			t.Fatalf("The new runtime opened %q and displayed %q.", navigated, switched.URL)
		}
	})
	t.Run("Should keep the tab and guard the next request after Chromium cancels a paused request", func(t *testing.T) {
		t.Parallel()
		local, peer := net.Pipe()
		client := cdp.New(local)
		t.Cleanup(func() { requireOK(t, errors.Join(client.Close(), peer.Close())) })
		reader := bufio.NewReader(peer)
		m, _, a, _ := loginService(t)
		page := &runtimeTestPage{events: make(chan CDPEvent, 2), runtime: RuntimeHeadless}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return mockPage{PageDriver: page, call: func(
				ctx context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				if method == "Fetch.continueRequest" || method == cdpFailRequest {
					return client.Call(ctx, sid, epoch, method, params, result)
				}
				return page.Call(ctx, sid, epoch, method, params, result)
			}}, nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		view, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		requireOK(t, peer.SetDeadline(time.Now().Add(5*time.Second)))
		const gone = `"error":{"code":-32602,"message":"Invalid InterceptionId."}`
		for _, tc := range []struct{ id, address, method, reply string }{
			{"old", "https://example.org/", "Fetch.continueRequest", gone},
			{"blocked", "file:///blocked", cdpFailRequest, gone},
			{"next", "https://example.org/next", "Fetch.continueRequest", `"result":{}`},
		} {
			params := fmt.Sprintf(`{"requestId":%q,"resourceType":"Document","request":{"url":%q}}`, tc.id, tc.address)
			page.events <- CDPEvent{Method: cdpFetchRequestPaused, Params: json.RawMessage(params)}
			raw, err := reader.ReadBytes(0)
			requireOK(t, err)
			var cmd struct {
				ID     uint64
				Method string
				Params struct{ RequestID string }
			}
			requireOK(t, json.Unmarshal(raw[:len(raw)-1], &cmd))
			if cmd.Method != tc.method || cmd.Params.RequestID != tc.id {
				t.Fatalf("Got %s for %s, want %s for %s", cmd.Method, cmd.Params.RequestID, tc.method, tc.id)
			}
			_, err = fmt.Fprintf(peer, `{"id":%d,%s}`+"\x00", cmd.ID, tc.reply)
			requireOK(t, err)
		}
		_, err = m.Get(ctx, a, view.TabID)
		requireOK(t, err)
		if tab.blockedCount() != 1 {
			t.Fatal("The tab lost the blocked navigation when Chromium canceled the request.")
		}
	})
	t.Run("Should keep the tab when a child target refuses a command or goes away", func(t *testing.T) {
		t.Parallel()
		local, peer := net.Pipe()
		client := cdp.New(local)
		t.Cleanup(func() { requireOK(t, errors.Join(client.Close(), peer.Close())) })
		sent := make(chan string, 64)
		go func() {
			reader := bufio.NewReader(peer)
			for {
				raw, err := reader.ReadBytes(0)
				if err != nil {
					return
				}
				var cmd struct {
					ID                uint64
					Method, SessionID string
				}
				if json.Unmarshal(raw[:len(raw)-1], &cmd) != nil {
					return
				}
				reply := fmt.Sprintf(`{"id":%d,"sessionId":%q,"result":{}}`, cmd.ID, cmd.SessionID)
				switch {
				case cmd.SessionID == "gone":
					// Chromium answers for an unknown session without the session ID.
					reply = fmt.Sprintf(`{"id":%d,"error":{"code":-32001}}`, cmd.ID)
				case cmd.SessionID != "service" && cmd.Method == "Fetch.enable":
					reply = fmt.Sprintf(`{"id":%d,"sessionId":%q,"error":{"code":-32601}}`, cmd.ID, cmd.SessionID)
				}
				sent <- cmd.SessionID + "/" + cmd.Method
				if _, err := peer.Write([]byte(reply + "\x00")); err != nil {
					return
				}
			}
		}()
		m, _, a, _ := loginService(t)
		page := &runtimeTestPage{events: make(chan CDPEvent, 8), runtime: RuntimeHeadless}
		continued := make(chan struct{}, 1)
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return mockPage{PageDriver: page, call: func(
				ctx context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				if sid != "" {
					return client.Call(ctx, sid, epoch, method, params, result)
				}
				if method == "Fetch.continueRequest" {
					continued <- struct{}{}
				}
				return page.Call(ctx, sid, epoch, method, params, result)
			}}, nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		view, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		for _, child := range []struct{ sid, kind string }{
			{"worker", "worker"}, {"service", "service_worker"}, {"refused", targetIFrame}, {"gone", targetIFrame},
		} {
			page.events <- CDPEvent{Method: targetAttached, Params: json.RawMessage(fmt.Sprintf(
				`{"sessionId":%q,"waitingForDebugger":true,"targetInfo":{"type":%q,"targetId":%q}}`,
				child.sid, child.kind, child.sid,
			))}
		}
		request := json.RawMessage(
			`{"requestId":"1","resourceType":"Script","request":{"url":"https://example.org/app.js"}}`)
		page.events <- CDPEvent{SessionID: "gone", Method: cdpFetchRequestPaused, Params: request}
		page.events <- CDPEvent{Method: cdpFetchRequestPaused, Params: request}
		select {
		case <-continued:
		case <-ctx.Done():
			t.Fatal("The page did not continue its own request.")
		}
		want := []string{
			"gone/Fetch.continueRequest", "gone/Fetch.enable",
			"refused/Fetch.enable",
			"service/Fetch.enable", "service/Runtime.runIfWaitingForDebugger", "service/Target.setAutoAttach",
			"worker/Runtime.runIfWaitingForDebugger", "worker/Target.setAutoAttach",
		}
		var got []string
		for range want {
			select {
			case command := <-sent:
				got = append(got, command)
			case <-ctx.Done():
				t.Fatalf("Child commands = %v, want %v", got, want)
			}
		}
		_, err = m.Get(ctx, a, view.TabID)
		requireOK(t, err)
		requireOK(t, m.Close(ctx, a, view.TabID))
		slices.Sort(got)
		if !slices.Equal(got, want) || len(sent) != 0 {
			t.Fatalf("Child commands = %v and %d more, want %v", got, len(sent), want)
		}
	})
	t.Run("Should show a renderer crash and reload the address in the history of Chromium", func(t *testing.T) {
		t.Parallel()
		const address = "https://example.org/report?token=private#totals"
		m, _, a, _ := loginService(t)
		page := &runtimeTestPage{events: make(chan CDPEvent, 8), runtime: RuntimeHeadless}
		continued := make(chan struct{}, 1)
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return mockPage{PageDriver: page, call: func(
				ctx context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				switch method {
				case "Fetch.continueRequest":
					continued <- struct{}{}
				case getHistory:
					return json.Unmarshal([]byte(`{"currentIndex":1,"entries":[{"id":1,"url":"https://example.org/"},`+
						`{"id":2,"url":"`+address+`"}]}`), result)
				}
				return page.Call(ctx, sid, epoch, method, params, result)
			}}, nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		view, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		for _, event := range []CDPEvent{
			{Method: cdpPageFrameNavigated, Params: json.RawMessage(
				`{"frame":{"id":"main","loaderId":"report","url":"` + address + `"}}`)},
			{Method: cdpNetworkRequestWillBeSent, Params: json.RawMessage(
				`{"requestId":"open","request":{"url":"https://example.org/events","method":"GET"}}`)},
			{SessionID: "frame", Method: rendererCrashed},
			{Method: rendererCrashed},
			{Method: cdpFetchRequestPaused, Params: json.RawMessage(
				`{"requestId":"2","resourceType":"Script","request":{"url":"https://example.org/app.js"}}`)},
		} {
			page.events <- event
		}
		select {
		case <-continued:
		case <-ctx.Done():
			t.Fatal("The page stopped its event worker after the crash.")
		}
		state := tab.snapshot()
		tab.mu.Lock()
		open := len(tab.requests)
		tab.mu.Unlock()
		if state.LoadError == nil || state.LoadError.Code != loadCrashed || state.Loading || open != 0 ||
			state.LoadError.URL != "https://example.org/report" {
			t.Fatalf("Crashed page = %+v with %d open requests", state.LoadError, open)
		}
		target, err := tab.navigationTarget(ctx, 1, NavigateRequest{Reload: true}, m.cfg.Guard)
		requireOK(t, err)
		if target.url != address || !target.reloadGET {
			t.Fatalf("Reload target = %+v", target)
		}
	})
	t.Run("Should guard every request of a burst in order while Chromium delays its replies", func(t *testing.T) {
		t.Parallel()
		m, _, a, _ := loginService(t)
		page := &runtimeTestPage{events: make(chan CDPEvent), runtime: RuntimeHeadless}
		release, continued := make(chan struct{}), make(chan string, 1000)
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return mockPage{PageDriver: page, call: func(
				ctx context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				if args, ok := params.(map[string]string); ok && method == "Fetch.continueRequest" {
					select {
					case <-release:
						continued <- args["requestId"]
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				return page.Call(ctx, sid, epoch, method, params, result)
			}}, nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		view, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		for i := range cap(continued) {
			params := fmt.Sprintf(
				`{"requestId":"%d","resourceType":"Fetch","request":{"url":"https://example.org/"}}`,
				i,
			)
			select {
			case page.events <- CDPEvent{Method: cdpFetchRequestPaused, Params: json.RawMessage(params)}:
			case <-ctx.Done():
				t.Fatalf("The page stopped after %d queued requests.", i)
			}
		}
		close(release)
		for i := range cap(continued) {
			select {
			case id := <-continued:
				if id != strconv.Itoa(i) {
					t.Fatalf("Request %s passed the guard before request %d.", id, i)
				}
			case <-ctx.Done():
				t.Fatalf("Request %d did not pass the guard.", i)
			}
		}
		_, err = m.Get(ctx, a, view.TabID)
		requireOK(t, err)
	})
	t.Run("Should let a hook check eight resources together and not hold the next document", func(t *testing.T) {
		t.Parallel()
		m, _, a, _ := loginService(t)
		page := &runtimeTestPage{events: make(chan CDPEvent), runtime: RuntimeHeadless}
		const resources = 10
		release, checked := make(chan struct{}), make(chan struct{}, resources)
		continued := make(chan string, resources)
		m.cfg.Runtime.Policy = func(string, string) (int64, NavigationHook) {
			return 1, NavigationHook{Name: "browser.pre_navigate"}
		}
		m.cfg.PreNavigate = func(ctx context.Context, req NavigationRequest, _ bool) error {
			if req.TopLevel {
				return nil
			}
			checked <- struct{}{}
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return mockPage{PageDriver: page, call: func(
				ctx context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				if args, ok := params.(map[string]string); ok && method == "Fetch.continueRequest" {
					continued <- args["requestId"]
					return nil
				}
				return page.Call(ctx, sid, epoch, method, params, result)
			}}, nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		view, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		send := func(id, kind string) {
			t.Helper()
			params := fmt.Sprintf(
				`{"requestId":%q,"resourceType":%q,"request":{"url":"https://example.org/"}}`, id, kind,
			)
			select {
			case page.events <- CDPEvent{Method: cdpFetchRequestPaused, Params: json.RawMessage(params)}:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		next := func() string {
			t.Helper()
			select {
			case id := <-continued:
				return id
			case <-ctx.Done():
				t.Fatal("A request did not pass the guard.")
				return ""
			}
		}
		pending := make(map[string]bool)
		for i := range resources {
			id := strconv.Itoa(i)
			pending[id] = true
			send(id, "Image")
		}
		for range 8 {
			select {
			case <-checked:
			case <-ctx.Done():
				t.Fatal("The hook checks did not run together.")
			}
		}
		send("document", resourceDocument)
		if id := next(); id != "document" || len(checked) != 0 {
			t.Fatalf("Request %s passed first, and %d more checks started.", id, len(checked))
		}
		close(release)
		for range resources {
			delete(pending, next())
		}
		if len(pending) != 0 {
			t.Fatalf("The requests %v did not pass the guard.", pending)
		}
		_, err = m.Get(ctx, a, view.TabID)
		requireOK(t, err)
	})
	t.Run("Should close only the tab whose event queue is full", func(t *testing.T) {
		t.Parallel()
		m, _, a, _ := loginService(t)
		var pages []*runtimeTestPage
		stalled := make(chan struct{}, 1)
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			page := &runtimeTestPage{events: make(chan CDPEvent), runtime: RuntimeHeadless}
			pages = append(pages, page)
			return mockPage{PageDriver: page, call: func(
				ctx context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				if method == "Fetch.continueRequest" {
					stalled <- struct{}{}
					<-ctx.Done()
					return ctx.Err()
				}
				return page.Call(ctx, sid, epoch, method, params, result)
			}}, nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		full, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, full.TabID)
		requireOK(t, err)
		other, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		event := CDPEvent{
			Method: cdpFetchRequestPaused,
			Params: json.RawMessage(
				`{"requestId":"1","resourceType":"Fetch","request":{"url":"https://example.org/"}}`,
			),
		}
		pages[0].events <- event
		<-stalled
		for i := range maxQueuedEvents + 1 {
			select {
			case pages[0].events <- event:
			case <-ctx.Done():
				t.Fatalf("The queue stopped after %d events.", i)
			}
		}
		select {
		case <-tab.watchDone:
		case <-ctx.Done():
			t.Fatal("The full queue did not stop the tab.")
		}
		m.cleanup.Wait()
		_, err = m.Get(ctx, a, full.TabID)
		requireCloseReason(t, err, CloseCrashed)
		_, err = m.Get(ctx, a, other.TabID)
		requireOK(t, err)
	})
	t.Run("Should reserve the same share of a smaller driver queue for required events", func(t *testing.T) {
		t.Parallel()
		q := eventQueue{capacity: 8}
		for range 8 {
			if !q.add(CDPEvent{Method: "Network.dataReceived"}, RuntimeDesktop) {
				t.Fatal("Telemetry stopped the page.")
			}
		}
		if !q.add(CDPEvent{Method: cdpFetchRequestPaused}, RuntimeDesktop) || len(q.pending) != 5 || q.dropped != 4 {
			t.Fatal("The queue did not keep the paused request after four telemetry events.")
		}
	})
	t.Run("Should refuse an event that takes the queue over its byte limit", func(t *testing.T) {
		t.Parallel()
		var q eventQueue
		for range driver.DefaultEventCapacity {
			if !q.add(CDPEvent{Method: cdpFetchRequestPaused}, RuntimeHeadless) {
				t.Fatal("The queue refused an event below the driver capacity.")
			}
		}
		event := CDPEvent{Method: cdpFetchRequestPaused, Params: make(json.RawMessage, maxQueuedEventBytes/2+1)}
		if !q.add(event, RuntimeHeadless) || q.add(event, RuntimeHeadless) || q.bytes != len(event.Params) {
			t.Fatalf("The queue keeps %d bytes, want %d.", q.bytes, len(event.Params))
		}
	})
	t.Run("Should retire an event worker after an invalid page event", func(t *testing.T) {
		t.Parallel()
		m, _, a, _ := loginService(t)
		journal := &serviceJournal{}
		m.cfg.Journal = journal
		page := &runtimeTestPage{events: make(chan CDPEvent, 1), runtime: RuntimeHeadless}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		view, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		page.events <- CDPEvent{Method: frameLoading, Params: json.RawMessage("{")}
		select {
		case <-tab.watchDone:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		m.cleanup.Wait()
		_, err = m.Get(ctx, a, tab.id)
		requireCloseReason(t, err, CloseCrashed)
		failure, _ := errors.AsType[*Error](err)
		if len(journal.operations) != 1 || failure.Cause == "" {
			t.Fatalf("The failed tab lost its cause: %+v, journal %+v", failure, journal.operations)
		}
		entry := journal.operations[0]
		if entry.Outcome != journalFailed || entry.ErrorCode != browserCloseFailed ||
			!strings.Contains(entry.Summary, failure.Cause) {
			t.Fatalf("Close entry of the failed tab = %+v", entry)
		}
		if !page.isClosed() {
			t.Fatal("The failed driver is still open.")
		}
	})
	t.Run("Should pin a public icon address and reject local and protected destinations", func(t *testing.T) {
		t.Parallel()
		u, err := url.Parse("https://cdn.test/icon.png")
		requireOK(t, err)
		guard := NavGuard{Origins: []string{"https://192.0.2.12"}}
		for _, tc := range []struct {
			ip      string
			allowed bool
		}{
			{"127.0.0.1", false}, {"::ffff:127.0.0.1", false}, {"169.254.169.254", false},
			{"10.0.1.2", false}, {"192.0.2.12", false}, {"192.0.2.20", true},
		} {
			guard.LookupIP = func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr(tc.ip)}, nil
			}
			got, ok := guard.iconAddress(t.Context(), u)
			if ok != tc.allowed || ok && got.String() != tc.ip+":443" {
				t.Fatalf("Icon target for %s = %v, allowed = %v", tc.ip, got, ok)
			}
		}
	})
	t.Run("Should select the largest PNG in a public ICO and reject invalid entries", func(t *testing.T) {
		t.Parallel()
		pngBody := func(size int, shade byte) []byte {
			img := image.NewGray(image.Rect(0, 0, size, size))
			for i := range img.Pix {
				img.Pix[i] = shade
			}
			var buf bytes.Buffer
			requireOK(t, png.Encode(&buf, img))
			return buf.Bytes()
		}
		small, large := pngBody(16, 0), pngBody(256, 255)
		ico := testPageICO([]byte{16, 0, 16}, small, large, small)
		if got := iconPNG(ico); safePageIcon(got) == "" || got != iconPNG(large) {
			t.Fatal("The favicon did not use the 256-pixel PNG.")
		}
		binary.LittleEndian.PutUint32(ico[6+16+12:], 0xffffffff)
		if iconPNG(ico) != iconPNG(small) {
			t.Fatal("An invalid offset hid a valid icon.")
		}
		invalidSize := testPageICO([]byte{16}, small)
		binary.LittleEndian.PutUint32(invalidSize[14:], 0xffffffff)
		svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)
		for _, data := range [][]byte{
			ico[:4], ico[:21], invalidSize, testPageICO([]byte{32}, small), testPageICO([]byte{16}, small[:32]),
			svg, testPageICO([]byte{16}, svg),
		} {
			if iconPNG(data) != "" {
				t.Fatal("The favicon decoder accepted an invalid image or SVG.")
			}
		}
	})
	t.Run("Should preserve ICO bitmap alpha and use the AND mask for opaque bitmaps", func(t *testing.T) {
		t.Parallel()
		// A bottom-up 2 × 2 DIB. The mask makes the top left pixel transparent.
		dib := make([]byte, 40+16+8)
		dib[0], dib[4], dib[8], dib[12], dib[14] = 40, 2, 4, 1, 32
		dib[60] = 0x80
		ico := testPageICO([]byte{2}, dib)
		if safePageIcon(iconPNG(ico)) == "" {
			t.Fatal("The bitmap did not produce a PNG.")
		}
		readAlpha := func(data []byte, x, y int) uint32 {
			t.Helper()
			img := decodeIcon(data)
			if img == nil {
				t.Fatal("The icon has no bitmap.")
			}
			_, _, _, a := img.At(x, y).RGBA()
			return a
		}
		if readAlpha(ico, 0, 0) != 0 || readAlpha(ico, 1, 0) != 65535 || readAlpha(ico, 0, 1) != 65535 {
			t.Fatal("The AND mask hid the wrong pixels.")
		}
		dib[51] = 128
		if readAlpha(testPageICO([]byte{2}, dib), 0, 0) != 128*257 {
			t.Fatal("The mask replaced the bitmap alpha channel.")
		}
		if iconPNG(testPageICO([]byte{2}, dib[:48])) != "" {
			t.Fatal("The decoder accepted a truncated bitmap.")
		}
	})
	t.Run("Should accept only a bounded PNG from the current main document", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, operator, _ := loginService(t)
		view, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, operator, view.TabID)
		requireOK(t, err)
		var buf bytes.Buffer
		requireOK(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 16, 16))))
		icon := iconPrefix + base64.StdEncoding.EncodeToString(buf.Bytes())
		if safePageIcon(iconPNG(buf.Bytes())) == "" || iconPNG([]byte("<html>")) != "" {
			t.Fatal("The icon decoder did not isolate image data.")
		}
		tab.media.mainFrameID = "main"
		tab.pageEvent(CDPEvent{Method: contextCreated, Params: json.RawMessage(
			`{"context":{"name":"compozy.page","id":9,"auxData":{"frameId":"main"}}}`)})
		send := func(id int, value string) {
			body, err := json.Marshal(pageMessage{Type: "icon", Text: value})
			requireOK(t, err)
			params, err := json.Marshal(
				map[string]any{"executionContextId": id, "name": pageBinding, "payload": string(body)},
			)
			requireOK(t, err)
			tab.pageEvent(CDPEvent{Method: pageBindingCalled, Params: params})
		}
		send(8, icon)
		if tab.snapshot().FaviconURL != "" {
			t.Fatal("A stale document supplied the icon.")
		}
		send(9, icon)
		if tab.snapshot().FaviconURL != icon {
			t.Fatal("The current document lost its icon.")
		}
		for _, value := range []string{"https://example.org/a.png", iconPrefix + "bad", iconPrefix + strings.Repeat("A", 20000)} {
			send(9, value)
			if tab.snapshot().FaviconURL != "" {
				t.Fatal("The tab accepted an unsafe icon.")
			}
		}
	})
	t.Run("Should preserve the origin and scope each close reason to its workspace and profile", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		tab, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		personal, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		j := &serviceJournal{}
		m.cfg.Journal = j
		requireOK(
			t,
			m.ReconcileWorkspace(ctx, operator, func() (map[string]bool, error) { return map[string]bool{}, nil }, nil),
		)
		page, err := m.List(ctx, operator, ListRequest{})
		requireOK(t, err)
		if len(page.Tabs) != 2 || len(j.operations) != 0 {
			t.Fatalf("Tabs after restart = %+v, journal = %+v", page, j.operations)
		}
		for _, saved := range page.Tabs {
			if saved.State != "dormant" || saved.Origin == nil || saved.Viewer == nil || !saved.Viewer.CanClose ||
				saved.Origin.Background != (saved.TabID == tab.TabID) {
				t.Fatalf("Saved tab = %+v", saved)
			}
		}
		_, err = m.Execute(ctx, operator, opClose, personal.TabID, nil)
		requireOK(t, err)
		_, err = m.Get(ctx, operator, personal.TabID)
		requireCloseReason(t, err, CloseByUser)
		j.requireClose(t, &personal, ActorHuman, CloseByUser)
		restored, err := m.Get(ctx, operator, tab.TabID)
		requireOK(t, err)
		if restored.Origin == nil || restored.Origin.CreatorKind != ActorAgent || !restored.Origin.Background {
			t.Fatalf("Restored origin = %+v", restored.Origin)
		}
		requireOK(t, m.Close(ctx, operator, tab.TabID))
		_, err = m.Get(ctx, agent, tab.TabID)
		requireCloseReason(t, err, CloseByUser)
		other := operator
		other.WorkspaceID = "different"
		_, err = m.Get(ctx, other, tab.TabID)
		requireCloseReason(t, err, "")
		other = operator
		other.ProfileID = "different"
		_, err = m.Get(ctx, other, tab.TabID)
		requireCloseReason(t, err, "")
	})
	t.Run("Should preview dormant foreground tabs without creating a profile or closing pages", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, operator, _, _ := runtimeService(t)
		preview, err := m.ProfileClear(ctx, operator, profileDefault, true)
		requireOK(t, err)
		rows, err := m.cfg.Runtime.state.store.Profiles(ctx, operator.ProfileID)
		requireOK(t, err)
		if len(rows) != 0 || preview.AffectedTabs != 0 || preview.Cleared {
			t.Fatal("The preview changed an empty profile store.")
		}
		tab, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.ReconcileWorkspace(ctx, operator, func() (map[string]bool, error) {
			return map[string]bool{tab.TabID: true}, nil
		}, nil))
		page, err := m.List(ctx, operator, ListRequest{})
		requireOK(t, err)
		if len(page.Tabs) != 1 || page.Tabs[0].TabID != tab.TabID || page.Tabs[0].State != "dormant" ||
			page.Tabs[0].Origin == nil || page.Tabs[0].Origin.Background {
			t.Fatalf("Saved foreground window = %+v", page)
		}
		preview, err = m.ProfileClear(ctx, operator, profileDefault, true)
		requireOK(t, err)
		ids, err := m.RestorableTabs(ctx, operator, nil)
		requireOK(t, err)
		if preview.AffectedTabs != 1 || preview.Cleared || preview.ClosedTabs != 0 || !ids[tab.TabID] {
			t.Fatalf("Dormant profile preview = %+v, restorable = %v", preview, ids)
		}
	})
	t.Run("Should retain background tabs after restart until the operator closes them", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		first, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		second, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.ReconcileWorkspace(ctx, operator, func() (map[string]bool, error) {
			return map[string]bool{}, nil
		}, nil))
		other := operator
		other.ProfileID = "another"
		page, err := m.List(ctx, other, ListRequest{})
		requireOK(t, err)
		if len(page.Tabs) != 0 {
			t.Fatal("A background tab crossed profiles.")
		}
		page, err = m.List(ctx, operator, ListRequest{Limit: 1})
		requireOK(t, err)
		if len(page.Tabs) != 1 || page.NextCursor != page.Tabs[0].TabID || page.Tabs[0].LastActivityAt.IsZero() {
			t.Fatalf("First background page = %+v", page)
		}
		next, err := m.List(ctx, operator, ListRequest{Cursor: page.NextCursor})
		requireOK(t, err)
		if len(next.Tabs) != 1 || next.Tabs[0].TabID <= page.NextCursor || next.NextCursor != "" {
			t.Fatalf("Second background page = %+v", next)
		}
		requireOK(t, m.Close(ctx, operator, first.TabID))
		requireOK(t, m.Sweep(ctx, time.Now().Add(time.Hour)))
		_, err = m.Get(ctx, operator, first.TabID)
		requireCloseReason(t, err, CloseByUser)
		page, err = m.List(ctx, operator, ListRequest{State: "asleep"})
		requireOK(t, err)
		if len(page.Tabs) != 1 || page.Tabs[0].TabID != second.TabID {
			t.Fatalf("Saved rows after idle time = %+v", page)
		}
		ids, err := m.RestorableTabs(ctx, agent, nil)
		requireOK(t, err)
		if len(ids) != 1 || !ids[second.TabID] {
			t.Fatalf("Restorable rows = %v", ids)
		}
	})
	t.Run("Should retire only stopped Loop tabs during restart and record each close once", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		agent.LoopRunID = "stopped"
		stopped, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		agent.LoopRunID = "running"
		running, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		j := &serviceJournal{}
		m.cfg.Journal = j
		unavailable := errors.New("cannot verify Loop ownership")
		err = m.ReconcileWorkspace(ctx, operator,
			func() (map[string]bool, error) { return nil, nil },
			func(string) (bool, error) { return false, unavailable },
		)
		if !errors.Is(err, unavailable) || len(j.operations) != 0 {
			t.Fatalf("Unverified runs = %v, journal = %+v", err, j.operations)
		}
		skipped, err := m.List(ctx, operator, ListRequest{})
		requireOK(t, err)
		if len(skipped.Tabs) != 0 {
			t.Fatalf("Unverified tabs = %+v", skipped.Tabs)
		}
		live := map[string]bool{agent.LoopRunID: true}
		requireOK(t, m.RestoreWorkspace(ctx, operator, nil, live))
		requireOK(t, m.RestoreWorkspace(ctx, operator, nil, live))
		requireOK(t, m.Sweep(ctx, time.Now().Add(time.Hour)))
		page, err := m.List(ctx, operator, ListRequest{})
		requireOK(t, err)
		if len(page.Tabs) != 1 || page.Tabs[0].TabID != running.TabID || page.Tabs[0].State != "dormant" {
			t.Fatalf("Saved Loop tabs = %+v", page)
		}
		_, err = m.Get(ctx, operator, stopped.TabID)
		requireCloseReason(t, err, CloseLoopCanceled)
		j.requireClose(t, &stopped, ActorSystem, CloseLoopCanceled)
	})
	t.Run("Should keep a visible desktop tab without claiming control or capturing frames", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, operator, _, _ := runtimeService(t)
		m.cfg.IdleTimeout = time.Minute
		tab, err := m.Open(ctx, operator, OpenRequest{Reveal: true, Runtime: RuntimeDesktop})
		requireOK(t, err)
		binding := AttachBinding{operator.ProfileID, operator.WorkspaceID, tab.TabID, AttachRead}
		ticket, err := m.MintAttachTicket(ctx, operator, binding)
		requireOK(t, err)
		window := wire.NewFrameWindow(nil)
		window.Pause(true)
		stream, err := m.Attach(ctx, operator, tab.TabID, ticket.Token, window)
		requireOK(t, err)
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"on_screen","client_id":"viewer","on_screen":true}`)))
		_, active, err := stream.CaptureDelay(ctx)
		requireOK(t, err)
		now := time.Now().Add(time.Hour)
		requireOK(t, m.Sweep(ctx, now))
		view, err := m.Get(ctx, operator, tab.TabID)
		requireOK(t, err)
		if active || view.Runtime != RuntimeDesktop || view.Control.Owner != Unclaimed ||
			view.Viewer == nil || !view.Viewer.CanDrive || view.Viewer.Driving {
			t.Fatalf("Paused desktop viewer = %+v, capture active = %v", view, active)
		}
		requireOK(t, stream.Close(ctx))
		requireOK(t, m.Sweep(ctx, now))
		requireSleepingPage(t, m, operator, tab.TabID)
	})
	t.Run("Should put an idle page to sleep despite metadata reads", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, _, _ := loginService(t)
		tab, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		view, err := m.Get(ctx, agent, tab.TabID)
		requireOK(t, err)
		if !view.LastActivityAt.Equal(tab.LastActivityAt) || view.LastActivityAt.IsZero() {
			t.Fatal("GET changed tab activity.")
		}
		j := new(serviceJournal)
		m.cfg.Journal = j
		requireOK(t, m.Sweep(ctx, tab.LastActivityAt.Add(time.Minute)))
		requireOK(t, m.Sweep(ctx, tab.LastActivityAt.Add(time.Hour)))
		requireSleepingPage(t, m, agent, tab.TabID)
		if len(j.operations) != 0 {
			t.Fatal(j.operations)
		}
		woke, err := m.Get(ctx, agent, tab.TabID)
		requireOK(t, err)
		if woke.State != tabReady || woke.Life != tab.Life {
			t.Fatal(woke)
		}
	})
	t.Run("Should close only the finished Loop tabs and record the saved page once", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		agent.LoopRunID = "finished"
		saved, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		live, err := m.lookup(ctx, agent, saved.TabID)
		requireOK(t, err)
		live.mu.Lock()
		live.info.URL = "https://example.com/report?token=private#part"
		live.info.Title = "Report"
		live.mu.Unlock()
		requireOK(t, m.persist(ctx, live, saveNavigation))
		j := new(serviceJournal)
		m.cfg.Journal = j
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.RestoreWorkspace(ctx, operator, nil, map[string]bool{agent.LoopRunID: true}))
		active, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		agent.LoopRunID = "running"
		other, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.CloseLoopRunTabs(ctx, "finished", CloseLoopEnded))
		requireOK(t, m.CloseLoopRunTabs(ctx, "finished", CloseLoopEnded))
		if len(j.operations) != 2 {
			t.Fatalf("Loop close entries = %+v", j.operations)
		}
		saved.URL, saved.Title = "https://example.com/report", "Report"
		for _, tab := range []TabSnapshot{saved, active} {
			_, err = m.Get(ctx, operator, tab.TabID)
			requireCloseReason(t, err, CloseLoopEnded)
			j.requireTabClose(t, &tab, ActorSystem, CloseLoopEnded)
		}
		_, err = m.Get(ctx, operator, other.TabID)
		requireOK(t, err)
	})
	t.Run("Should keep action details free of text and expressions", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ op, raw string }{
			{opAct, `{"action":"type","text":"sensitive"}`},
			{opAct, `{"action":"fill","text":"sensitive"}`},
			{"evaluate", `{"expression":"sensitive"}`},
		} {
			e := journalOperation(tc.op, []byte(tc.raw))
			data, err := json.Marshal(e)
			requireOK(t, err)
			if strings.Contains(string(data), "sensitive") || e.Summary == "" {
				t.Fatalf("entry = %s", data)
			}
		}
		field := journalOperation(opAct, []byte(`{"action":"fill","text":"sensitive"}`))
		var target axRecord
		requireOK(t, json.Unmarshal([]byte(`{
			"role":{"value":"textbox"}, "name":{"value":"Search sensitive"}, "value":{"value":"sensitive"}
		}`), &target))
		describeJournalTarget(&field, target, nil)
		if field.Detail.TargetRole != "textbox" || field.Detail.TargetName != "" ||
			strings.Contains(field.Summary, "sensitive") {
			t.Fatal("The journal copied a field value from its accessible name.")
		}
		e := journalOperation(opAct, []byte(`{"action":"click","selector":"sensitive"}`))
		journalResult(&e, nil, staleRef())
		if e.Kind != opAct || e.Outcome != journalFailed || e.ErrorCode == "" || e.Detail.Action != actionClick {
			t.Fatal(e)
		}
		if u := journalLocation(
			"https://user:secret@example.com/path?token=secret#secret",
			nil,
		); u != "https://example.com/path" {
			t.Fatal(u)
		}
	})
	t.Run("Should record one open, coalesced direct input and a committed navigation", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := loginService(t)
		ctx := t.Context()
		j := &serviceJournal{observed: make(chan observedJournalEntry, 4)}
		m.cfg.Journal = j
		first, err := m.Execute(ctx, a, opOpen, "", nil)
		requireOK(t, err)
		tab := first.(TabSnapshot)
		again, err := m.Execute(ctx, a, opOpen, "", []byte(`{"reuse_existing":true}`))
		requireOK(t, err)
		if again.(TabSnapshot).TabID != tab.TabID {
			t.Fatal("new tab on reuse")
		}
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		requireOK(t, live.control.Take(ctx, a))
		epoch := live.control.Observe().Epoch
		for range 2 {
			params := map[string]any{fieldType: "mousePressed"}
			if live.pauseStreamInput(epoch, cdpDispatchMouseEvent, params) {
				t.Fatal("input paused")
			}
			requireOK(t, live.dispatchInput(ctx, "", epoch, cdpDispatchMouseEvent, params))
		}
		live.observe(monitor.UntilURLMatch, "https://example.com/path?secret=value", 0)
		for _, kind := range []string{opOpen, opAct, opNavigate} {
			select {
			case entry := <-j.observed:
				if entry.Kind != kind || entry.SessionID != a.ID ||
					kind == opNavigate && entry.URL != "https://example.com/path" {
					t.Fatal(entry)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("Missing %s entry", kind)
			}
		}
	})
	t.Run("Should bound script navigation and coalesce input outside the page event worker", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			j := &serviceJournal{observed: make(chan observedJournalEntry)}
			page := new(servicePage)
			owner := Actor{
				Kind: ActorAgent, ID: "session", LoopRunID: "loop-run",
				ProfileID: actor.ProfileID, WorkspaceID: actor.WorkspaceID,
			}
			tab := &liveTab{
				manager: &Manager{cfg: ServiceConfig{Journal: j}}, ready: true, id: "tab",
				owner: owner, driver: page, control: NewSessionControl(page),
			}
			tab.initMedia(ctx, &tab.manager.cfg)
			defer func() {
				cancel()
				tab.workers.Wait()
				tab.control.Close()
			}()
			requireOK(t, tab.control.Take(ctx, actor))
			// A blocked insert must not delay the remaining page events.
			for range 100 {
				tab.observe(monitor.UntilURLMatch, "https://example.com/a?q=1", 0)
				tab.observe(monitor.UntilURLMatch, "https://example.com/b", 0)
			}
			if entry := <-j.observed; entry.URL != "https://example.com/a" || entry.ActorKind != ActorSystem ||
				entry.SessionID != "" || entry.loopRunID != owner.LoopRunID {
				t.Fatal(entry)
			}
			time.Sleep(time.Minute)
			tab.observe(monitor.UntilURLMatch, "https://example.com/a?q=2#new", 0)
			tab.observe(monitor.UntilURLMatch, "https://example.com/b", 0)
			if entry := <-j.observed; entry.URL != "https://example.com/b" || entry.ActorKind != ActorSystem {
				t.Fatal(entry)
			}
			input := func(method, event string) {
				t.Helper()
				requireOK(t, tab.control.takeInput(ctx, actor, nil))
				epoch := tab.control.Observe().Epoch
				params := map[string]any{fieldType: event}
				if tab.pauseStreamInput(epoch, method, params) {
					t.Fatal("input paused")
				}
				requireOK(t, tab.dispatchInput(ctx, "", epoch, method, params))
			}
			input(cdpDispatchKeyEvent, cdpKeyDown)
			if entry := <-j.observed; entry.Kind != opAct || entry.ActorKind != ActorHuman ||
				entry.SessionID != "" || entry.loopRunID != owner.LoopRunID {
				t.Fatal(entry)
			}
			assertCoalesced := func() {
				t.Helper()
				synctest.Wait()
				select {
				case entry := <-j.observed:
					t.Fatalf("Duplicate burst entry = %+v", entry)
				default:
				}
			}
			for range 12 {
				time.Sleep(time.Second)
				input(cdpDispatchKeyEvent, cdpKeyDown)
				assertCoalesced()
			}
			press := func() { input(cdpDispatchMouseEvent, cdpMousePressed) }
			time.Sleep(3 * time.Second)
			tab.observe(monitor.UntilURLMatch, "https://example.com/c", 0)
			press()
			assertCoalesced()
			time.Sleep(9 * time.Second)
			press()
			assertCoalesced()
			time.Sleep(10 * time.Second)
			press()
			if entry := <-j.observed; entry.Kind != opAct {
				t.Fatal(entry)
			}
			tab.mu.Lock()
			tab.media.document++
			tab.mu.Unlock()
			press()
			if entry := <-j.observed; entry.Kind != opAct {
				t.Fatal(entry)
			}
			time.Sleep(16 * time.Second)
			press()
			if entry := <-j.observed; entry.Kind != opAct {
				t.Fatal(entry)
			}
			requireOK(t, tab.control.Release(ctx, actor))
			tab.observe(monitor.UntilURLMatch, "https://example.com/d", 0)
			if entry := <-j.observed; entry.ActorKind != ActorSystem {
				t.Fatal(entry)
			}
		})
	})
	t.Run("Should keep popup and dialog attention flags in recorded action results", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			result    ActResult
			attention bool
			outcome   ActionOutcome
		}{
			{ActResult{OK: true}, false, journalOK},
			{ActResult{OK: true, HumanActionRequired: true}, true, journalOK},
			{ActResult{DialogPending: true, HumanActionRequired: true}, true, journalInterrupted},
		} {
			entry := journalOperation(opAct, []byte(`{"action":"click"}`))
			got := journalResult(&entry, tc.result, nil).(ActResult)
			if got.HumanActionRequired != tc.attention || got.Outcome != tc.outcome {
				t.Fatalf("action result = %+v", got)
			}
		}
	})
	t.Run("Should report a journal failure without repeating an applied action", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := loginService(t)
		page := new(servicePage)
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		j := &serviceJournal{err: errors.New("journal unavailable")}
		m.cfg.Journal = j
		page.resetMethods()
		raw := []byte(`{"action":"press","key":"Enter"}`)
		result, err := m.Execute(ctx, a, opAct, tab.TabID, raw)
		requireOK(t, err)
		data, err := json.Marshal(result)
		requireOK(t, err)
		var reply struct {
			ActResult
			Warning JournalWarning `json:"journal_warning"`
		}
		requireOK(t, json.Unmarshal(data, &reply))
		if !reply.OK || reply.Outcome != journalUnrecorded || reply.TabID != tab.TabID ||
			reply.Warning.Code != "applied_unrecorded" ||
			reply.Warning.Retryable {
			t.Fatalf("action result = %s", data)
		}
		methods := page.recordedMethods()
		if len(j.operations) != 1 || !slices.Equal(methods, []string{cdpDispatchKeyEvent, cdpDispatchKeyEvent}) {
			t.Fatalf("journal = %v, key events = %v", j.operations, methods)
		}
		page.failOn(cdpDispatchKeyEvent)
		_, err = m.Execute(ctx, a, opAct, tab.TabID, raw)
		if len(j.operations) != 2 || j.operations[1].Kind != opAct || j.operations[1].Outcome != journalFailed ||
			j.operations[1].Detail.Action != actionPress {
			t.Fatalf("failed action = %+v", j.operations)
		}
		if err == nil || errors.Is(err, j.err) {
			t.Fatalf("driver failure = %v", err)
		}
	})
	t.Run("Should record one explicit close with the agent identity and omit incognito tabs", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, _, _ := loginService(t)
		j := new(serviceJournal)
		m.cfg.Journal = j
		private, err := m.Open(ctx, agent, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		requireOK(t, m.Close(ctx, agent, private.TabID))
		tab, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		j.err = errors.New("journal unavailable")
		out, err := m.Execute(ctx, agent, opClose, tab.TabID, nil)
		requireOK(t, err)
		warning, ok := out.(UnrecordedResult)
		if !ok || warning.Warning.Retryable || warning.Result != (CloseResult{TabID: tab.TabID, Closed: true}) {
			t.Fatalf("Live close result = %+v", out)
		}
		j.requireClose(t, &tab, ActorAgent, CloseByAgent)
		if j.operations[0].SessionID != agent.ID {
			t.Fatalf("Closing session = %q", j.operations[0].SessionID)
		}
	})
	t.Run("Should report a journal failure after a dormant close without reopening the tab", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, operator, _ := loginService(t)
		tab, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		j := &serviceJournal{err: errors.New("journal unavailable")}
		m.cfg.Journal = j
		requireOK(t, m.RestoreWorkspace(ctx, operator, nil, nil))
		result, err := m.Execute(ctx, operator, opClose, tab.TabID, nil)
		requireOK(t, err)
		data, err := json.Marshal(result)
		requireOK(t, err)
		var reply struct {
			CloseResult
			Outcome ActionOutcome  `json:"outcome"`
			Warning JournalWarning `json:"journal_warning"`
		}
		requireOK(t, json.Unmarshal(data, &reply))
		if !reply.Closed || reply.TabID != tab.TabID || reply.Outcome != journalUnrecorded ||
			reply.Warning.Code != string(journalUnrecorded) || reply.Warning.Message == "" || reply.Warning.Retryable {
			t.Fatalf("Dormant close result = %s", data)
		}
		requireOK(t, m.RestoreWorkspace(ctx, operator, nil, nil))
		_, err = m.Get(ctx, operator, tab.TabID)
		requireCloseReason(t, err, CloseByUser)
		j.requireClose(t, &tab, ActorHuman, CloseByUser)
	})
	t.Run("Should omit passive display changes from the journal", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _, _ := loginService(t)
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		j := new(serviceJournal)
		m.cfg.Journal = j
		for _, raw := range []string{
			`{"action":"set_appearance","color_scheme":"dark"}`,
			`{"action":"resize","viewport":{"mode":"freeform","width":640,"height":480}}`,
		} {
			_, err := m.Execute(ctx, a, opAct, tab.TabID, []byte(raw))
			requireOK(t, err)
		}
		if len(j.operations) != 0 {
			t.Fatalf("passive display records = %v", j.operations)
		}
	})
	t.Run("Should let queued observers finish after control changes return", func(t *testing.T) {
		t.Parallel()
		m, a, operator, _ := loginService(t)
		var observed context.Context
		m.cfg.Observe = func(ctx context.Context, _ NavigationRequest, _ bool, kind string) error {
			if kind == opControl {
				observed = ctx
			}
			return nil
		}
		tab, err := m.Open(t.Context(), a, OpenRequest{})
		requireOK(t, err)
		_, err = m.SetControl(t.Context(), operator, tab.TabID, ControlTake)
		requireOK(t, err)
		if observed == nil {
			t.Fatal("The control change did not reach the observer.")
		}
		requireOK(t, observed.Err())
	})
	t.Run("Should recover project tabs without closing unknown tabs when the global desktop fails", func(t *testing.T) {
		t.Parallel()
		m, _, a, _ := loginService(t)
		ctx := t.Context()
		local, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		global, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		j := &serviceJournal{}
		m.cfg.Journal = j
		unavailable := errors.New("global desktop unavailable")
		err = m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) {
			return map[string]bool{local.TabID: true}, unavailable
		}, nil)
		if !errors.Is(err, unavailable) {
			t.Fatalf("global desktop error = %v", err)
		}
		later := time.Now().Add(time.Hour)
		requireOK(t, m.Sweep(ctx, later))
		ids, err := m.RestorableTabs(ctx, a, nil)
		requireOK(t, err)
		page, err := m.List(ctx, a, ListRequest{})
		requireOK(t, err)
		if !ids[global.TabID] || len(page.Tabs) != 2 || len(j.operations) != 0 {
			t.Fatalf("Partial layout = %+v, journal = %+v", page, j.operations)
		}
		requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) {
			return map[string]bool{local.TabID: true}, nil
		}, nil))
		requireOK(t, m.Sweep(ctx, later))
		page, err = m.List(ctx, a, ListRequest{State: "asleep"})
		requireOK(t, err)
		if page.Total != 2 || len(j.operations) != 0 {
			t.Fatalf("Complete layout = %+v, journal = %+v", page, j.operations)
		}
		_, err = m.Get(ctx, a, global.TabID)
		requireOK(t, err)
		_, err = m.Get(ctx, a, local.TabID)
		requireOK(t, err)
	})

	t.Run("Should join one restore across concurrent tab reads and viewer tickets", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := loginService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) {
			return map[string]bool{tab.TabID: true}, nil
		}, nil))
		started, release := make(chan struct{}), make(chan struct{})
		m.cfg.OpenPage = func(ctx context.Context, _ headless.Profile) (PageDriver, error) {
			close(started)
			select {
			case <-release:
				return &servicePage{}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		done := make(chan error, 1)
		go func() { _, err := m.Get(ctx, a, tab.TabID); done <- err }()
		select {
		case <-started:
		case err := <-done:
			t.Fatalf("restore ended before launch: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		page, err := m.List(ctx, a, ListRequest{})
		requireOK(t, err)
		if len(page.Tabs) != 1 || page.Tabs[0].TabID != tab.TabID || page.Tabs[0].State != "dormant" {
			t.Fatalf("The restore hid the saved tab = %+v", page)
		}
		binding := AttachBinding{a.ProfileID, a.WorkspaceID, tab.TabID, AttachRead}
		wait, stop := context.WithTimeout(ctx, 50*time.Millisecond)
		defer stop()
		if _, err := m.MintAttachTicket(wait, a, binding); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Ticket during page launch = %v", err)
		}
		ticketDone := make(chan error, 1)
		go func() { _, err := m.MintAttachTicket(ctx, a, binding); ticketDone <- err }()
		join, cancelJoin := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancelJoin()
		if _, err := m.Get(join, a, tab.TabID); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("A read did not wait for the active restore: %v", err)
		}
		reads := make(chan error, 5)
		for range cap(reads) {
			go func() { _, err := m.Get(ctx, a, tab.TabID); reads <- err }()
		}
		close(release)
		requireOK(t, <-done)
		requireOK(t, <-ticketDone)
		for range cap(reads) {
			requireOK(t, <-reads)
		}
		restored, err := m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		if restored.TabID != tab.TabID {
			t.Fatal("The restore changed the tab ID.")
		}
	})
	t.Run("Should allow manager access during persistent tab writes", func(t *testing.T) {
		t.Parallel()
		m, a, _, _ := loginService(t)
		ctx := t.Context()
		database := m.cfg.Database
		m.cfg.Database = func(ctx context.Context, ws string) (*workspacedb.DB, error) {
			if !m.mu.TryLock() {
				return nil, errors.New("the manager lock blocks storage")
			}
			m.mu.Unlock()
			return database(ctx, ws)
		}
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.Close(ctx, a, tab.TabID))
		a.LoopRunID = "run"
		tab, err = m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) {
			return map[string]bool{tab.TabID: true}, nil
		}, func(string) (bool, error) { return true, nil }))
		requireOK(t, m.CloseLoopRunTabs(ctx, a.LoopRunID, CloseLoopCanceled))
		db, err := database(ctx, a.WorkspaceID)
		requireOK(t, err)
		rows, err := db.ListOpenBrowserTabs(ctx, a.ProfileID)
		requireOK(t, err)
		if len(rows) != 0 {
			t.Fatal("A closed tab remains open.")
		}
	})
	t.Run("Should reach network idle when a child renderer completes the frame document", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			m := NewService(&ServiceConfig{})
			for _, tc := range []struct{ parent, response, completion string }{
				{"", "", "Network.loadingFinished"},
				{"nested", "child", cdpNetworkLoadingFailed},
			} {
				tab := m.newLiveTab(actor, "tab", OpenRequest{})
				tab.logs = NewLogBuffers(tab.id, tab.values)
				tab.frames["child"], tab.frames["sibling"] = "frame", "other"
				tab.frameParents = map[string]string{"child": tc.parent, "sibling": tc.parent}
				event := func(sid, method string, p pageEvent) {
					t.Helper()
					p.RequestID = "doc"
					requireOK(t, tab.updatePageEvent(CDPEvent{SessionID: sid, Method: method}, p))
				}
				doc := pageEvent{FrameID: "frame", Type: resourceDocument}
				doc.Request.Method, doc.Request.URL = "GET", "https://example.test/frame"
				event(tc.parent, cdpNetworkRequestWillBeSent, doc)
				event("sibling", "Network.loadingFinished", pageEvent{})
				doc.Response.Status, doc.Response.URL = 200, doc.Request.URL
				event(tc.response, cdpNetworkResponseReceived, doc)
				event("child", tc.completion, pageEvent{})
				time.Sleep(500 * time.Millisecond)
				logs, err := tab.logs.Read(LogsRequest{Kind: logNetwork})
				requireOK(t, err)
				if !tab.idle() || len(logs.Entries) != 1 || logs.Entries[0].Method != "GET" ||
					logs.Entries[0].Status != 200 || logs.Entries[0].Failed != (tc.completion == cdpNetworkLoadingFailed) {
					t.Fatalf("%s: pending = %v, network log = %+v", tc.completion, tab.requests, logs.Entries)
				}
			}
		})
	})
	t.Run("Should discard only requests from the detached frame", func(t *testing.T) {
		t.Parallel()
		tab := &liveTab{
			frames:       map[string]string{"a": "frame"},
			frameParents: map[string]string{"a": ""},
			requests: map[string]pendingRequest{
				"a/1": {}, "a/2": {}, "ab/1": {}, "/1": {documentFrame: "other"}, "/2": {documentFrame: "frame"},
			},
		}
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpTargetDetachedFromTarget}, pageEvent{SessionID: "a"}))
		_, root := tab.requests["/1"]
		_, sibling := tab.requests["ab/1"]
		if len(tab.requests) != 2 || !root || !sibling {
			t.Fatalf("remaining requests = %v", tab.requests)
		}
	})
	t.Run("Should reject an unknown readiness only on open", func(t *testing.T) {
		t.Parallel()
		m := NewService(&ServiceConfig{})
		defer func() { requireOK(t, m.Shutdown(t.Context())) }()
		_, err := m.Open(t.Context(), actor, OpenRequest{Readiness: "later", Ephemeral: true})
		requireCode(t, err, ErrorCodeInvalidRequest)
		if !(NavigateRequest{URL: "https://example.org/", Readiness: "later"}).validNavigation() {
			t.Fatal("Navigate rejected a previously accepted readiness value.")
		}
	})
	for _, readiness := range []string{"", "load", readinessDOM, readinessIdle, readinessNone} {
		t.Run(
			"Should keep the loading tab when the open deadline expires for "+readiness,
			func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					page := mockPage{
						PageDriver: &servicePage{},
						call: func(ctx context.Context, _ string, _ uint64, method string, params, out any) error {
							switch method {
							case "Page.navigate":
								if readiness == "load" || readiness == readinessIdle {
									return json.Unmarshal([]byte(`{"loaderId":"main"}`), out)
								}
								<-ctx.Done()
								return ctx.Err()
							case cdpEvaluate:
								if args, ok := params.(map[string]any); ok &&
									args[fieldExpression] == "document.readyState" {
									return json.Unmarshal([]byte(`{"result":{"value":"interactive"}}`), out)
								}
							}
							return nil
						},
					}
					m := NewService(
						&ServiceConfig{
							OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return page, nil },
						},
					)
					defer func() { requireOK(t, m.Shutdown(t.Context())) }()
					start := time.Now()
					req := OpenRequest{URL: "http://127.0.0.1:8081/", Readiness: readiness, Ephemeral: true}
					tab, err := m.Open(t.Context(), actor, req)
					requireOK(t, err)
					if time.Since(start) != 30*time.Second || !tab.Loading || tab.NavigationID == 0 ||
						tab.URL != req.URL ||
						tab.LoadError != nil {
						t.Fatalf("Open after %v = %+v", time.Since(start), tab)
					}
					current, err := m.Get(t.Context(), actor, tab.TabID)
					requireOK(t, err)
					if !current.Loading || current.NavigationID != tab.NavigationID || current.URL != req.URL {
						t.Fatalf("Pending page = %+v", current)
					}
					listed, err := m.List(t.Context(), actor, ListRequest{})
					requireOK(t, err)
					if len(listed.Tabs) != 1 || listed.Tabs[0].TabID != tab.TabID || !listed.Tabs[0].Loading ||
						listed.Tabs[0].NavigationID != tab.NavigationID || listed.Tabs[0].URL != req.URL {
						t.Fatalf("Listed pages = %+v", listed)
					}
				})
			},
		)
	}
	t.Run("Should discard the opening tab when its caller cancels", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		base := &servicePage{}
		page := mockPage{
			PageDriver: base,
			call: func(work context.Context, _ string, _ uint64, method string, _, _ any) error {
				if method == "Page.navigate" {
					cancel()
					return work.Err()
				}
				return nil
			},
		}
		m := NewService(
			&ServiceConfig{OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }},
		)
		defer func() { requireOK(t, m.Shutdown(t.Context())) }()
		req := OpenRequest{URL: "http://127.0.0.1:8081/", Ephemeral: true, Readiness: readinessNone}
		_, err := m.Open(ctx, actor, req)
		if !errors.Is(err, context.Canceled) || !base.isClosed() {
			t.Fatalf("Canceled open = %v, closed = %t", err, base.isClosed())
		}
		req.URL = "file:///blocked"
		_, err = m.Open(t.Context(), actor, req)
		requireCode(t, err, ErrorCodeNavigationBlocked)
	})
	t.Run("Should install guards before navigation and close partial pages on failure", func(t *testing.T) {
		t.Parallel()
		page := &servicePage{fail: "Network.enable"}
		m := NewService(
			&ServiceConfig{OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }},
		)
		defer func() { requireOK(t, m.Shutdown(t.Context())) }()
		_, err := m.Open(t.Context(), actor, OpenRequest{URL: "https://example.com", Ephemeral: true})
		methods := page.recordedMethods()
		if err == nil || !page.isClosed() || len(methods) == 0 || methods[0] != "Fetch.enable" {
			t.Fatalf("open failure = %v, calls %v", err, methods)
		}
		limits, err := json.Marshal(page.network)
		requireOK(t, err)
		if string(limits) != `{"maxPostDataSize":0,"maxResourceBufferSize":0,"maxTotalBufferSize":0}` {
			t.Fatalf("the page keeps response bodies: %s", limits)
		}
		list, err := m.List(t.Context(), actor, ListRequest{})
		requireOK(t, err)
		if len(list.Tabs) != 0 {
			t.Fatal("a failed tab is visible")
		}
	})
	t.Run("Should hide the profile tab count from apps without a workspace", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, operator, _, _ := runtimeService(t)
		_, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		app := Actor{Kind: ActorApp, ID: "app", ProfileID: operator.ProfileID, AppAllowed: true}
		unbound, err := m.engineResult(ctx, app, opStatus)
		requireOK(t, err)
		app.WorkspaceID = operator.WorkspaceID
		scoped, err := m.engineResult(ctx, app, opStatus)
		requireOK(t, err)
		operator.WorkspaceID = ""
		profile, err := m.engineResult(ctx, operator, opStatus)
		requireOK(t, err)
		if unbound.ActiveTabs != 0 || scoped.ActiveTabs != 1 || profile.ActiveTabs != 1 {
			t.Fatalf(
				"active tabs: app=%d scoped=%d operator=%d",
				unbound.ActiveTabs,
				scoped.ActiveTabs,
				profile.ActiveTabs,
			)
		}
	})
	t.Run("Should leave workspace removal available after a canceled request", func(t *testing.T) {
		t.Parallel()
		m := NewService(&ServiceConfig{})
		defer func() { requireOK(t, m.Shutdown(t.Context())) }()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := m.PrepareWorkspaceRemoval(ctx, actor.WorkspaceID); !errors.Is(err, context.Canceled) {
			t.Fatalf("removal error = %v, want context.Canceled", err)
		}
		handle, err := m.PrepareWorkspaceRemoval(t.Context(), actor.WorkspaceID)
		requireOK(t, err)
		requireOK(t, m.RollbackWorkspaceRemoval(t.Context(), handle))
	})
	t.Run("Should isolate private tabs and consume app tickets once", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := &servicePage{}
		m := NewService(
			&ServiceConfig{
				MaxTabs:  1,
				OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return page, nil },
			},
		)
		defer func() { requireOK(t, m.Shutdown(ctx)) }()
		tab, err := m.Open(ctx, actor, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		_, err = m.Open(ctx, actor, OpenRequest{Ephemeral: true})
		requireCode(t, err, ErrorCodeTabLimitReached)
		other := actor
		other.ProfileID = "other"
		_, err = m.Get(ctx, other, tab.TabID)
		requireCode(t, err, ErrorCodeTabNotFound)
		_, err = m.SaveScreenshot(ctx, actor, tab.TabID)
		requireCode(t, err, ErrorCodeIncognitoPersistenceDenied)
		app := actor
		app.Kind, app.ID, app.AppAllowed, app.IsOperator = ActorApp, "app", true, false
		binding := AttachBinding{app.ProfileID, app.WorkspaceID, tab.TabID, AttachOperate}
		_, err = m.MintAttachTicket(ctx, app, binding)
		requireCode(t, err, ErrorCodePermissionDenied)
		binding.Mode = AttachRead
		now := time.Now()
		m.tickets.now = func() time.Time { return now }
		first, err := m.MintAttachTicket(ctx, app, binding)
		requireOK(t, err)
		now = now.Add(30 * time.Second)
		_, err = m.Attach(ctx, app, tab.TabID, first.Token, wire.NewFrameWindow(nil))
		requireCode(t, err, ErrorCodePermissionDenied)
		ticket, err := m.MintAttachTicket(ctx, app, binding)
		requireOK(t, err)
		stream, err := m.Attach(ctx, app, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		_, err = m.Attach(ctx, app, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireCode(t, err, ErrorCodePermissionDenied)
		requireCode(t, stream.Handle(ctx, []byte(`{"type":"take_control"}`)), ErrorCodePermissionDenied)
		requireOK(t, stream.Close(ctx))
		h, err := m.PrepareWorkspaceRemoval(ctx, actor.WorkspaceID)
		requireOK(t, err)
		requireOK(t, m.RollbackWorkspaceRemoval(ctx, h))
		_, err = m.Get(ctx, actor, tab.TabID)
		requireOK(t, err)
		h, err = m.PrepareWorkspaceRemoval(ctx, actor.WorkspaceID)
		requireOK(t, err)
		requireOK(t, m.CommitWorkspaceRemoval(ctx, h))
		if !page.isClosed() {
			t.Fatal("the tab survived workspace removal")
		}
	})
	t.Run("Should pin the exact workspace tab and release its monitor once", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := &servicePage{}
		m := NewService(
			&ServiceConfig{
				IdleTimeout: time.Second,
				OpenPage:    func(context.Context, headless.Profile) (PageDriver, error) { return page, nil },
			},
		)
		defer func() { requireOK(t, m.Shutdown(ctx)) }()
		tab, err := m.Open(ctx, actor, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		spec := monitor.Spec{
			SessionID:    "session",
			BrowserTabID: tab.TabID,
			ProfileID:    actor.ProfileID,
			WorkspaceID:  "other",
			Until:        monitor.UntilHTTPError,
		}
		_, _, err = m.SubscribeBrowser(ctx, spec)
		requireCode(t, err, ErrorCodeTabNotFound)
		spec.WorkspaceID = actor.WorkspaceID
		events, release, err := m.SubscribeBrowser(ctx, spec)
		requireOK(t, err)
		defer release()
		list, err := m.List(ctx, actor, ListRequest{})
		requireOK(t, err)
		if len(list.Tabs) != 1 || !list.Tabs[0].MonitorPinned {
			t.Fatal("The tab list did not show the active monitor.")
		}
		requireOK(t, m.Sweep(ctx, time.Now().Add(time.Hour)))
		if page.isClosed() {
			t.Fatal("The monitor lost its idle pin")
		}
		live, err := m.lookup(ctx, actor, tab.TabID)
		requireOK(t, err)
		requireOK(
			t,
			live.handle(
				ctx,
				&m.cfg,
				CDPEvent{
					Method: "Network.responseReceived",
					Params: []byte(`{"requestId":"r","response":{"status":503,"url":"https://example.org/private"}}`),
				},
			),
		)
		select {
		case e := <-events:
			if e.Status != 503 || e.Value != "" || e.Condition != monitor.UntilHTTPError {
				t.Fatalf("Unexpected event: %+v", e)
			}
		default:
			t.Fatal("Missing HTTP error event")
		}
		release()
		release()
		view, err := m.Get(ctx, actor, tab.TabID)
		requireOK(t, err)
		if view.MonitorPinned {
			t.Fatal("The tab retained the released monitor.")
		}
		requireOK(t, m.Sweep(ctx, time.Now().Add(time.Hour)))
		if !page.isClosed() {
			t.Fatal("The idle tab retained the monitor pin")
		}
	})
	t.Run("Should run navigation hooks only after the URL guard accepts the request", func(t *testing.T) {
		t.Parallel()
		var calls []NavigationRequest
		cfg := ServiceConfig{
			PreNavigate: func(_ context.Context, req NavigationRequest, _ bool) error {
				calls = append(calls, req)
				return navigationBlocked()
			},
		}
		page := &servicePage{}
		tab := &liveTab{owner: actor, id: "brw_test", driver: page, control: NewSessionControl(page)}
		tab.info.URL = "https://source.example/path"
		controller := actor
		controller.ID = "other"
		requireOK(t, tab.control.Take(t.Context(), controller))
		for _, raw := range []string{
			`{"requestId":"1","resourceType":"Document","request":{"url":"file:///etc/hosts"}}`,
			`{"requestId":"2","resourceType":"Document","redirectedRequestId":"1",` +
				`"request":{"url":"https://example.org/"}}`,
		} {
			requireOK(t, tab.handle(t.Context(), &cfg, CDPEvent{Method: "Fetch.requestPaused", Params: []byte(raw)}))
		}
		methods := page.recordedMethods()
		if len(calls) != 1 || !slices.Equal(methods, []string{"Fetch.failRequest", "Fetch.failRequest"}) {
			t.Fatalf("Hooks = %v, calls = %v", calls, methods)
		}
		if got := calls[0]; !got.IsRedirect || got.FromURL != tab.info.URL || got.Actor != controller ||
			got.URL != "https://example.org/" || !got.TopLevel {
			t.Fatalf("Navigation = %+v", got)
		}
	})
}

func requireGroupPositions(t *testing.T, m *Manager, a Actor, ids ...string) {
	t.Helper()
	page, err := m.List(t.Context(), a, ListRequest{})
	requireOK(t, err)
	if len(page.Tabs) != len(ids) {
		t.Fatalf("Got %d tabs, want %d.", len(page.Tabs), len(ids))
	}
	for i := range page.Tabs {
		v := &page.Tabs[i]
		want := slices.Index(ids, v.TabID) + 1
		if want == 0 || v.Position != int64(want) || v.Group.Key != page.Tabs[0].Group.Key ||
			v.HomeSessionID != page.Tabs[0].HomeSessionID {
			t.Fatalf(
				"Unexpected group or position for %s. Got %s at %d, want %d.",
				v.TabID,
				v.Group.Key,
				v.Position,
				want,
			)
		}
	}
}

func requireTabUpserts(ctx context.Context, t *testing.T, events <-chan CatalogEvent, ids ...string) {
	t.Helper()
	for len(ids) > 0 {
		select {
		case e, ok := <-events:
			if !ok {
				t.Fatalf("The catalog closed before it announced %v.", ids)
			}
			if i := slices.Index(ids, e.TabID); i >= 0 && e.Kind == "upserted" {
				ids = slices.Delete(ids, i, i+1)
			}
		case <-ctx.Done():
			t.Fatalf("Missing catalog updates for %v.", ids)
		}
	}
}

func requireCloseReason(t *testing.T, err error, want CloseReason) {
	t.Helper()
	failure, ok := errors.AsType[*Error](err)
	if !ok || failure.Code != ErrorCodeTabNotFound || failure.Reason != want {
		t.Fatalf("Closed tab error = %#v, want reason %q", err, want)
	}
}

// A zero dimension in the directory represents 256 pixels.
func testPageICO(dimensions []byte, images ...[]byte) []byte {
	data := make([]byte, 6+16*len(images))
	data[2] = 1
	binary.LittleEndian.PutUint16(data[4:], uint16(len(images)))
	for i, img := range images {
		entry := data[6+16*i:]
		entry[0], entry[1] = dimensions[i], dimensions[i]
		entry[4], entry[6] = 1, 32
		binary.LittleEndian.PutUint32(entry[8:], uint32(len(img)))
		binary.LittleEndian.PutUint32(entry[12:], uint32(len(data)))
		data = append(data, img...)
	}
	return data
}

func requireSleepingPage(t *testing.T, m *Manager, a Actor, id string) {
	t.Helper()
	page, err := m.List(t.Context(), a, ListRequest{State: "asleep"})
	requireOK(t, err)
	for i := range page.Tabs {
		if page.Tabs[i].TabID == id && page.Tabs[i].Control.Owner == Unclaimed {
			return
		}
	}
	t.Fatalf("Tab %s is not asleep. List = %+v", id, page)
}

type sleepDriver struct {
	runtimeTestPage
	started, release, ended chan struct{}
	err                     error
}

func newSleepDriver() *sleepDriver {
	return &sleepDriver{
		runtime: RuntimeHeadless,
		started: make(chan struct{}),
		release: make(chan struct{}),
		ended:   make(chan struct{}),
	}
}

func (p *sleepDriver) ProcessDone() <-chan struct{} { return p.ended }

func (p *sleepDriver) Close(ctx context.Context) error {
	close(p.started)
	select {
	case <-p.release:
		return p.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Deliver the commit after the first refusal while the retry timer is pending.
func commitDuringPageRetry(t *testing.T, tab *liveTab, url string, command func() error) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- command() }()
	synctest.Wait()
	var commit pageEvent
	commit.Frame.ID, commit.Frame.URL, commit.Frame.LoaderID = "root", url, "new"
	requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
	requireOK(t, <-done)
}

func TestNavigationQueue(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                         string
		redirect, cached, popup, get bool
	}{
		{name: "Should load a POST result with GET while another GET waits", get: true},
		{name: "Should load a cached POST result with GET", cached: true, get: true},
		{name: "Should load a popup with GET when the first request preceded attachment", popup: true, get: true},
		{name: "Should reload the GET after a redirect despite a pending POST", redirect: true},
		{name: "Should reload a cached GET after a redirect", redirect: true, cached: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const address = "https://example.org/result?code=123"
			tab := NewService(&ServiceConfig{}).newLiveTab(Actor{}, "page", OpenRequest{Runtime: RuntimeHeadless})
			tab.media.mainFrameID = "root"
			request := func(frame, loader, method string) {
				t.Helper()
				event := pageEvent{FrameID: frame, LoaderID: loader, RequestID: loader, Type: resourceDocument}
				event.Request.Method = method
				requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpNetworkRequestWillBeSent}, event))
			}
			commit := func(frame, parent, loader, kind string) {
				t.Helper()
				event := pageEvent{Type: kind}
				event.Frame.ID, event.Frame.ParentID = frame, parent
				event.Frame.LoaderID, event.Frame.URL = loader, address
				requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, event))
			}
			if tc.popup {
				tab.info.OpenerTabID = "opener"
			} else {
				request("root", "result", "POST")
			}
			if tc.redirect {
				request("root", "result", "GET")
			}
			commit("root", "", "result", "")
			if tc.cached {
				request("root", "next", "GET")
				commit("root", "", "next", "")
				commit("root", "", "result", cacheRestore)
			}
			other := "GET"
			if tc.redirect {
				other = "POST"
			}
			request("child", "nested", other)
			commit("child", "root", "nested", "")
			request("root", "pending", other)
			var command string
			tab.driver = mockPage{
				call: func(_ context.Context, _ string, _ uint64, method string, params, out any) error {
					if method == cdpGetFrameTree {
						frame := `{"loaderId":"result","url":"` + address + `","urlFragment":"#sale"}`
						return json.Unmarshal([]byte(`{"frameTree":{"frame":`+frame+`}}`), out)
					}
					command = method
					args, _ := params.(map[string]string)
					if tc.get {
						if method != "Page.navigate" || args[fieldURL] != address+"#sale" {
							t.Fatalf("Expected a new GET, received %s %v", method, params)
						}
					} else if method != "Page.reload" || args["loaderId"] != "result" {
						t.Fatalf("Expected a reload of the committed GET, received %s %v", method, params)
					}
					commit("root", "", "fresh", "")
					return nil
				},
			}
			tab.control = NewSessionControl(fenceDriver{})
			defer tab.control.Close()
			work, err := tab.reserveNavigation(t.Context(), Actor{Kind: ActorHuman, ID: "viewer"}, false)
			requireOK(t, err)
			defer tab.completeAttempt(work)
			_, err = tab.navigate(work, 1, NavigateRequest{Reload: true, Readiness: readinessNone}, NavGuard{})
			requireOK(t, err)
			if command == "" {
				t.Fatal("Reload did not reach the driver.")
			}
		})
	}
	t.Run("Should repeat Stop when the page commits after a refusal", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			stops := 0
			page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, _ any) error {
				if method != "Page.stopLoading" {
					return invalidAction()
				}
				stops++
				if stops == 1 {
					return cdp.ErrInactivePage
				}
				return nil
			}}
			s := testInputStream(t, AttachOperate, page)
			tab := s.tab
			tab.info.NavigationID, tab.info.Loading = 1, true
			req := NavigateRequest{Direction: "stop", NavigationID: 1}
			commitDuringPageRetry(t, tab, "https://example.org/new", func() error {
				_, err := tab.stopNavigation(t.Context(), s.viewer.actor, req)
				return err
			})
			if stops != 2 || tab.snapshot().Loading || tab.nav.visitGeneration != 1 {
				t.Fatalf("Stop calls = %d, page = %+v", stops, tab.snapshot())
			}
		})
	})
	for _, change := range []string{"attempt", "life", "epoch"} {
		t.Run("Should not repeat Stop after a change of "+change, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				tab := &liveTab{control: NewSessionControl(fenceDriver{})}
				calls := 0
				tab.driver = mockPage{call: func(context.Context, string, uint64, string, any, any) error {
					calls++
					switch change {
					case "attempt":
						tab.nav.attempt = &navigationAttempt{}
					case "life":
						tab.info.Life++
					case "epoch":
						tab.control.state.Epoch++
					}
					return cdp.ErrInactivePage
				}}
				err := tab.callPage(t.Context(), "", 1, "Page.stopLoading", nil, nil)
				if change == "epoch" {
					requireCode(t, err, ErrorCodeControlLost)
				} else if !errors.Is(err, errReplacedNavigation) {
					t.Fatal(err)
				}
				if calls != 1 {
					t.Fatalf("Stop calls = %d", calls)
				}
			})
		})
	}
	t.Run("Should let Stop interrupt a request after the navigation deadline", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, a, _ := loginService(t)
		page := &servicePage{}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return mockPage{
				PageDriver: page,
				call: func(ctx context.Context, sid string, epoch uint64, method string, params, out any) error {
					if method == "Page.navigate" {
						return context.DeadlineExceeded
					}
					return page.Call(ctx, sid, epoch, method, params, out)
				},
			}, nil
		}
		v, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		_, err = m.Navigate(ctx, a, v.TabID, NavigateRequest{URL: "https://slow.test/"})
		requireCode(t, err, ErrorCodeTimeout)
		state, err := m.Get(ctx, a, v.TabID)
		requireOK(t, err)
		if !state.Loading || state.LoadError != nil || state.NavigationID == 0 {
			t.Fatalf("Page at the deadline = %+v", state)
		}
		_, err = m.Navigate(ctx, a, v.TabID, NavigateRequest{Direction: "stop", NavigationID: state.NavigationID})
		requireOK(t, err)
		state, err = m.Get(ctx, a, v.TabID)
		requireOK(t, err)
		if state.Loading || state.LoadError != nil || !slices.Contains(page.recordedMethods(), "Page.stopLoading") {
			t.Fatal("Stop did not reach the pending document.")
		}
	})
	t.Run("Should keep the next navigation pending when the previous document commits and stops", func(t *testing.T) {
		t.Parallel()
		s := testInputStream(t, AttachOperate, &servicePage{})
		tab := s.tab
		tab.media.mainFrameID = "root"
		tab.nav.loader = "A"
		tab.info.NavigationID, tab.info.Loading = 1, true
		_, err := tab.stopNavigation(t.Context(), s.viewer.actor, NavigateRequest{Direction: "stop", NavigationID: 1})
		requireOK(t, err)
		ctx, err := tab.reserveNavigation(t.Context(), s.viewer.actor, false)
		requireOK(t, err)
		defer tab.completeAttempt(ctx)
		id, err := tab.beginNavigation(ctx)
		requireOK(t, err)
		n := attemptFor(ctx)
		var commit pageEvent
		commit.Frame.ID, commit.Frame.URL, commit.Frame.LoaderID = "root", "https://a.test", "A"
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameStopped}, pageEvent{FrameID: "root"}))
		if n.committed || !tab.info.Loading || !tab.nav.awaitingStart || tab.info.URL != commit.Frame.URL {
			t.Fatal("The previous document ended the new navigation.")
		}
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameLoading}, pageEvent{FrameID: "root"}))
		commit.Frame.URL, commit.Frame.LoaderID = "https://b.test", "B"
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
		if !n.committed || n.loader != "B" || tab.info.NavigationID != id || tab.nav.committedID != id {
			t.Fatalf("The new document lost its navigation: %+v", n)
		}
	})
	t.Run("Should ignore replaceState while a new document waits for its server", func(t *testing.T) {
		t.Parallel()
		s := testInputStream(t, AttachOperate, &servicePage{})
		tab := s.tab
		tab.media.mainFrameID = "root"
		a := s.viewer.actor
		ctx, err := tab.reserveNavigation(t.Context(), a, false)
		requireOK(t, err)
		defer tab.completeAttempt(ctx)
		_, err = tab.beginNavigation(ctx)
		requireOK(t, err)
		n := attemptFor(ctx)
		requireOK(
			t,
			tab.updatePageEvent(
				CDPEvent{Method: cdpPageNavigatedWithinDocument},
				pageEvent{FrameID: "root", URL: "https://a.test/replaced"},
			),
		)
		select {
		case <-n.done:
			t.Fatal("A same-document change released the queue.")
		default:
		}
		var commit pageEvent
		commit.Frame.ID, commit.Frame.URL, commit.Frame.LoaderID = "root", "https://b.test", "B"
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
		if !n.committed || n.loader != "B" {
			t.Fatalf("Commit = %+v", n)
		}
	})
	for _, req := range []NavigateRequest{{URL: "https://first.test"}, {Reload: true}, {Direction: "back"}, {Direction: directionForward}} {
		t.Run("Should release a pending "+req.Direction+req.URL+" navigation on replacement", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			m, _, a, _ := loginService(t)
			started, stopped := make(chan struct{}), make(chan struct{})
			m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
				return mockPage{
					PageDriver: &servicePage{},
					call: func(ctx context.Context, _ string, _ uint64, method string, params, out any) error {
						switch method {
						case getHistory:
							return json.Unmarshal(
								[]byte(
									`{"currentIndex":1,"entries":[{"url":"https://back.test"},{},{"url":"https://forward.test"}]}`,
								),
								out,
							)
						case "Page.navigate":
							if params.(map[string]string)[fieldURL] == "https://second.test" {
								return json.Unmarshal([]byte(`{"isDownload":true}`), out)
							}
							fallthrough
						case "Page.reload", "Page.navigateToHistoryEntry":
							close(started)
							<-ctx.Done()
							return ctx.Err()
						case "Page.stopLoading":
							close(stopped)
						}
						return nil
					},
				}, nil
			}
			v, err := m.Open(ctx, a, OpenRequest{})
			requireOK(t, err)
			done := make(chan error, 1)
			go func() { _, err := m.Navigate(ctx, a, v.TabID, req); done <- err }()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			_, err = m.Navigate(ctx, a, v.TabID, NavigateRequest{URL: "https://second.test"})
			requireOK(t, err)
			requireOK(t, <-done)
			select {
			case <-stopped:
			default:
				t.Fatal("The replacement did not stop the pending request.")
			}
			got, err := m.Get(ctx, a, v.TabID)
			requireOK(t, err)
			if got.Loading || got.LoadError != nil || got.URL != v.URL {
				t.Fatalf("Download changed the document: %+v", got)
			}
		})
	}
	for _, outcome := range []string{"load", "replacement", "timeout", "metadata timeout"} {
		t.Run(
			"Should release the queue at commit before "+outcome,
			func(t *testing.T) {
				t.Parallel()
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				defer cancel()
				m, _, a, _ := loginService(t)
				waiting, loaded := make(chan struct{}), make(chan struct{})
				var tab *liveTab
				m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
					return mockPage{
						PageDriver: &servicePage{},
						call: func(ctx context.Context, _ string, _ uint64, method string, params, out any) error {
							switch method {
							case "Page.navigate":
								var p pageEvent
								if params.(map[string]string)[fieldURL] == "https://second.test" {
									return json.Unmarshal([]byte(`{"isDownload":true}`), out)
								}
								p.Frame.ID, p.Frame.URL, p.Frame.LoaderID = "main", "https://first.test", "loader"
								if err := tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, p); err != nil {
									return err
								}
								return json.Unmarshal([]byte(`{"loaderId":"loader"}`), out)
							case cdpEvaluate:
								if params.(map[string]any)[fieldExpression] == "document.readyState" {
									close(waiting)
									select {
									case <-loaded:
										if outcome == "timeout" {
											return context.DeadlineExceeded
										}
									case <-ctx.Done():
										return ctx.Err()
									}
									return json.Unmarshal([]byte(`{"result":{"value":"complete"}}`), out)
								}
								if outcome == "metadata timeout" && attemptFor(ctx) != nil {
									return context.DeadlineExceeded
								}
								if out != nil {
									return json.Unmarshal(
										[]byte(`{"result":{"value":{"url":"https://first.test"}}}`),
										out,
									)
								}
							}
							return nil
						},
					}, nil
				}
				view, err := m.Open(ctx, a, OpenRequest{})
				requireOK(t, err)
				tab, err = m.lookup(ctx, a, view.TabID)
				requireOK(t, err)
				done := make(chan error, 1)
				go func() {
					_, err := m.Navigate(ctx, a, tab.id, NavigateRequest{URL: "https://first.test", Readiness: "load"})
					done <- err
				}()
				select {
				case <-waiting:
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				requireOK(t, tab.mutatePage(ctx, a, func(context.Context, uint64) error { return nil }))
				select {
				case err := <-done:
					t.Fatalf("Premature readiness: %v", err)
				default:
				}
				if outcome == "replacement" {
					_, err = m.Navigate(ctx, a, tab.id, NavigateRequest{URL: "https://second.test"})
					requireOK(t, err)
				} else {
					close(loaded)
				}
				err = <-done
				if outcome == "load" || outcome == "replacement" {
					requireOK(t, err)
					return
				}
				requireCode(t, err, ErrorCodeTimeout)
				failure, ok := errors.AsType[*Error](err)
				if !ok || failure.EffectMayHaveCommitted == nil || !*failure.EffectMayHaveCommitted {
					t.Fatalf("Missing committed effect: %v", err)
				}
				if state := tab.snapshot(); !state.Loading || state.LoadError != nil ||
					state.URL != "https://first.test" {
					t.Fatalf("Page after the readiness deadline = %+v", state)
				}
				requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameStopped}, pageEvent{FrameID: "main"}))
				if tab.snapshot().Loading {
					t.Fatal("The page did not finish after the timeout.")
				}
			},
		)
	}
	t.Run("Should cancel a socket navigation before queued input reaches the worker", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s := testInputStream(t, AttachOperate, &servicePage{})
		requireOK(t, s.tab.control.Take(ctx, s.viewer.actor))
		raw := []byte(`{"type":"navigate","url":"https://first.test"}`)
		first, err := s.PrepareNavigation(ctx, raw)
		requireOK(t, err)
		next, err := s.PrepareNavigation(ctx, []byte(`{"type":"navigate","reload":true}`))
		requireOK(t, err)
		defer s.tab.completeAttempt(next)
		if !errors.Is(context.Cause(first), errReplacedNavigation) {
			t.Fatal("The socket reader did not supersede its pending command.")
		}
		requireOK(t, s.Handle(first, raw))
	})
}

func TestSavedPagePosition(t *testing.T) {
	t.Parallel()
	testLateOpeningScroll(t)
	testStoppedWake(t)
	t.Run("Should remove the farthest entries and keep the current one", func(t *testing.T) {
		t.Parallel()
		var p PagePosition
		for i := range 60 {
			p.Entries = append(p.Entries, HistoryEntry{URL: fmt.Sprintf("https://example.test/%d", i)})
		}
		for _, tc := range []struct{ index, want int }{{59, 49}, {3, 3}, {30, 24}} {
			p.Index = tc.index
			got := p.bounded()
			if len(got.Entries) != 50 || got.Index != tc.want || !got.current(p.Entries[p.Index].URL) {
				t.Fatalf("Saved history = %+v", got)
			}
		}
		for i := range p.Entries {
			p.Entries[i].Title = strings.Repeat("x", 8192)
		}
		got := p.bounded()
		if !got.current(p.Entries[p.Index].URL) || len(got.encode()) > 64<<10 || len(got.Entries) != 7 {
			t.Fatalf("Saved bytes = %d", len(got.encode()))
		}
	})
	for _, tc := range []struct {
		name                       string
		popup, explicit, earlyBack bool
	}{
		{name: "Should omit the startup blank from live and saved history"},
		{name: "Should refuse Back before the first metadata refresh", earlyBack: true},
		{name: "Should preserve an explicit blank tab", explicit: true},
		{name: "Should omit the temporary blank of a popup", popup: true},
		{name: "Should preserve an explicit blank popup", popup: true, explicit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const address = "https://example.org/first"
			start := address
			if tc.explicit {
				start = blankURL
			}
			history := `{"entries":[{"id":1,"url":"about:blank"}]}`
			page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, out any) error {
				if method != getHistory {
					t.Fatalf("Unexpected command %s", method)
				}
				return json.Unmarshal([]byte(history), out)
			}}
			tab := NewService(
				&ServiceConfig{},
			).newLiveTab(Actor{}, "tab", OpenRequest{Runtime: RuntimeHeadless, URL: start})
			tab.driver = page
			if tc.popup {
				tab.info.URL = blankURL
				tab.driver = &popupPage{PageDriver: page, window: windowOpen{address: start}}
			}
			tab.initHistory()
			if tc.popup && !tc.explicit {
				tab.refreshHistory(t.Context(), 0)
				if p := tab.savedPosition(); p != nil {
					t.Fatalf("Saved a popup placeholder: %+v", p)
				}
			}
			tab.info.URL = address
			history = `{"currentIndex":1,"entries":[{"id":1,"url":"about:blank"},{"id":2,"url":"` + address + `"}]}`
			if !tc.earlyBack {
				tab.refreshHistory(t.Context(), 0)
			}
			target, err := tab.historyEntry(t.Context(), 0, "back", NavGuard{})
			position := tab.savedPosition()
			if tc.explicit {
				requireOK(t, err)
				if target.id != 1 || target.url != blankURL || !tab.snapshot().CanGoBack ||
					position == nil || position.Index != 1 || position.Entries[0].URL != blankURL {
					t.Fatalf("Lost an intentional blank: target=%+v position=%+v", target, position)
				}
				return
			}
			requireCode(t, err, ErrorCodeInvalidRequest)
			if tab.snapshot().CanGoBack || position == nil || !position.current(address) || len(position.Entries) != 1 {
				t.Fatalf("First page = %+v, position = %+v", tab.snapshot(), position)
			}
			history = `{"currentIndex":1,"entries":[{"id":3,"url":"about:blank"},{"id":4,"url":"` + address + `"}]}`
			tab.refreshHistory(t.Context(), 0)
			target, err = tab.historyEntry(t.Context(), 0, "back", NavGuard{})
			requireOK(t, err)
			if target.id != 3 || target.url != blankURL {
				t.Fatalf("Lost a later blank entry: %+v", target)
			}
		})
	}
	t.Run("Should skip only the initial blank entry of a restored target", func(t *testing.T) {
		t.Parallel()
		const history = `{"currentIndex":1,"entries":[{"id":1,"url":"about:blank"},{"id":2,"url":"https://b.test"}]}`
		tab := &liveTab{
			driver: mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, out any) error {
				if method != getHistory {
					return errors.New("unexpected browser command")
				}
				return json.Unmarshal([]byte(history), out)
			}},
		}
		tab.info.URL = "https://b.test"
		tab.nav.history.restore(&PagePosition{
			Entries: []HistoryEntry{{URL: "https://a.test"}, {URL: tab.info.URL}, {URL: "https://c.test"}},
			Index:   1,
		})
		tab.refreshHistory(t.Context(), 0)
		for direction, want := range map[string]string{"back": "https://a.test", directionForward: "https://c.test"} {
			target, err := tab.historyEntry(t.Context(), 1, direction, NavGuard{})
			requireOK(t, err)
			if target.saved == nil || !target.saved.current(want) || len(target.saved.Entries) != 3 {
				t.Fatalf("Restored %s = %+v", direction, target)
			}
		}
		tab.nav.history = tabHistory{}
		target, err := tab.historyEntry(t.Context(), 1, "back", NavGuard{})
		requireOK(t, err)
		if target.id != 1 || target.url != blankURL {
			t.Fatal("A new tab lost a real blank entry.")
		}
	})
	t.Run("Should reset only after the controller commits a saved page", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			const one, two, three = "https://example.test/one", "https://example.test/two", "https://example.test/three"
			tab := &liveTab{control: NewSessionControl(fenceDriver{})}
			tab.info.URL = three
			tab.nav.history.restore(&PagePosition{
				Entries: []HistoryEntry{{URL: one}, {URL: two}, {URL: three}}, Index: 2,
			})
			type entry struct {
				ID  int
				URL string
			}
			live := []entry{{1, three}}
			var pending entry
			var inactive bool
			commit := func() {
				if pending.ID != 0 {
					live = append(live, pending)
					pending = entry{}
				}
			}
			tab.driver = mockPage{
				call: func(_ context.Context, _ string, _ uint64, method string, params, out any) error {
					switch method {
					case getHistory:
						if inactive {
							inactive = false
							return cdp.ErrInactivePage
						}
						// The browser still reports the previous entry on the first read after frameNavigated.
						raw, err := json.Marshal(map[string]any{"currentIndex": len(live) - 1, "entries": live})
						requireOK(t, err)
						commit()
						return json.Unmarshal(raw, out)
					case "Page.navigate":
						inactive = true
						pending = entry{live[len(live)-1].ID + 1, params.(map[string]string)[fieldURL]}
						var frame pageEvent
						frame.Frame.ID, frame.Frame.URL = "main", pending.URL
						frame.Frame.LoaderID = fmt.Sprint(pending.ID)
						requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, frame))
						return json.Unmarshal([]byte(fmt.Sprintf(`{"loaderId":%q}`, frame.Frame.LoaderID)), out)
					case "Page.resetNavigationHistory":
						// A reset keeps the last committed entry, even if a new one is pending.
						live = live[len(live)-1:]
						commit()
						return nil
					default:
						t.Fatalf("Unexpected history command %s with live entries %+v", method, live)
						return nil
					}
				},
			}
			for i, want := range []string{two, one, two, three} {
				direction := "back"
				if i >= 2 {
					direction = directionForward
				}
				ctx, err := tab.reserveNavigation(t.Context(), Actor{Kind: ActorHuman, ID: "operator"}, false)
				requireOK(t, err)
				got, err := tab.navigate(ctx, 1, NavigateRequest{Direction: direction}, NavGuard{})
				tab.completeAttempt(ctx)
				requireOK(t, err)
				tab.refreshHistory(t.Context(), tab.info.NavigationID)
				position := tab.savedPosition()
				if got.LoadError != "" || got.URL != want || position == nil ||
					!position.current(want) || len(position.Entries) != 3 {
					t.Fatalf("History step %d = %+v, position = %+v", i, got, position)
				}
			}
		})
	})
	t.Run("Should restore both sides of a page and truncate the forward branch on a new address", func(t *testing.T) {
		t.Parallel()
		tab := &liveTab{}
		tab.info.URL = "https://b.test"
		tab.nav.history.restore(
			&PagePosition{
				Entries: []HistoryEntry{{URL: "https://a.test"}, {URL: tab.info.URL}, {URL: "https://c.test"}},
				Index:   1,
			},
		)
		var h pageHistory
		requireOK(t, json.Unmarshal([]byte(`{"entries":[{"id":2,"url":"https://b.test"}]}`), &h))
		tab.applyHistoryLocked(&h)
		if !tab.info.CanGoBack || !tab.info.CanGoForward {
			t.Fatal("Missing saved range.")
		}
		tab.info.URL = "https://d.test"
		requireOK(
			t,
			json.Unmarshal(
				[]byte(
					`{"currentIndex":1,"entries":[{"id":2,"url":"https://b.test"},{"id":4,"url":"https://d.test"}]}`,
				),
				&h,
			),
		)
		tab.applyHistoryLocked(&h)
		p := tab.savedPosition()
		if p == nil || len(p.Entries) != 3 || !p.current(tab.info.URL) || tab.info.CanGoForward {
			t.Fatalf("New branch = %+v", p)
		}
	})
}

func TestLocalPageRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should resolve only loopback literals and localhost names without DNS", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			host      string
			addresses []string
		}{
			{"localhost", []string{"127.0.0.1:443", "[::1]:443"}}, {"app.localhost", []string{"127.0.0.1:443", "[::1]:443"}},
			{"127.0.0.2", []string{"127.0.0.2:443"}}, {"[::1]", []string{"[::1]:443"}},
			{"localhost.example.org", nil}, {"10.0.0.2", nil}, {"example.org", nil}, {"[::ffff:127.0.0.1]", nil},
		} {
			u, err := url.Parse("https://" + tc.host)
			requireOK(t, err)
			point, ok := loopbackEndpoint(u)
			if ok != (tc.addresses != nil) || !slices.Equal(point.addresses, tc.addresses) {
				t.Fatalf("%s resolved to %+v", tc.host, point)
			}
		}
	})
	for _, end := range []string{"stop", "sleep", "close", "replace", "timeout", "transfer", "public", "unclaimed"} {
		t.Run("Should fence a server retry on "+end, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				page := &servicePage{}
				m := NewService(
					&ServiceConfig{
						OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return page, nil },
					},
				)
				defer func() { requireOK(t, m.Shutdown(t.Context())) }()
				a := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "profile", WorkspaceID: "ws", IsOperator: true}
				opener := a
				var tab *liveTab
				guards := make(chan NavigationRequest, 2)
				if end == "unclaimed" {
					m.cfg.PreNavigate = func(_ context.Context, req NavigationRequest, _ bool) error {
						guards <- req
						return nil
					}
					m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
						return mockPage{
							PageDriver: page,
							call: func(ctx context.Context, sid string, epoch uint64, method string, params, out any) error {
								if method == "Page.navigate" {
									req := pageEvent{RequestID: "first", ResourceType: resourceDocument}
									req.Request.URL = "http://localhost:3000/"
									if err := tab.continueRequest(ctx, &m.cfg, "", req); err != nil {
										return err
									}
									req.RequestID, req.RedirectedRequestID = "second", "first"
									req.Request.URL += "welcome"
									if err := tab.continueRequest(ctx, &m.cfg, "", req); err != nil {
										return err
									}
								}
								return page.Call(ctx, sid, epoch, method, params, out)
							},
						}, nil
					}
					opener.Kind, opener.ID, opener.IsOperator = ActorAgent, "session", false
					opener.RunID, opener.RunGeneration = "run", 1
				}
				v, err := m.Open(ctx, opener, OpenRequest{Ephemeral: true, Runtime: RuntimeHeadless})
				requireOK(t, err)
				tab, err = m.lookup(ctx, a, v.TabID)
				requireOK(t, err)
				if end == "unclaimed" {
					requireOK(t, tab.control.Take(ctx, opener))
					requireOK(t, tab.control.Release(ctx, opener))
				}
				var probes atomic.Int32
				released := make(chan struct{})
				probe := func(ctx context.Context) bool {
					if probes.Add(1) == 1 || end == "timeout" {
						return false
					}
					if end != "transfer" {
						select {
						case <-ctx.Done():
							return false
						case <-released:
						}
					}
					return true
				}
				tab.mu.Lock()
				tab.info.NavigationID = 17
				tab.info.Loading = false
				tab.nav.retryURL = "http://localhost:3000/"
				if end == "public" {
					tab.nav.retryURL = "https://example.org/"
				}
				tab.info.LoadError = &TabLoadError{Code: "net::ERR_CONNECTION_REFUSED", URL: tab.nav.retryURL}
				tab.updateServerWaitLocked()
				w := tab.nav.wait
				if w != nil {
					w.probe = probe
				}
				tab.mu.Unlock()
				synctest.Wait()
				if end == "public" {
					if w != nil {
						t.Fatal("public wait")
					}
					return
				}
				if w == nil {
					t.Fatal("missing wait")
				}
				if end == "transfer" {
					tab.control.mu.Lock()
					holder := a
					holder.ID = "new-operator"
					tab.control.owner = holder
					tab.control.state.Owner = holder.OwnerKey()
					tab.control.state.DevTools = true
					tab.control.mu.Unlock()
				}
				time.Sleep(2100 * time.Millisecond)
				synctest.Wait()
				if got := probes.Load(); got != 2 {
					t.Fatalf("probes=%d", got)
				}
				switch end {
				case "stop":
					_, err = tab.stopNavigation(ctx, a, NavigateRequest{Direction: "stop", NavigationID: 17})
					requireOK(t, err)
				case "sleep", "close":
					tab.mu.Lock()
					tab.endServerWaitLocked(end)
					tab.mu.Unlock()
				case "replace":
					next, err := tab.reserveNavigation(ctx, a, false)
					requireOK(t, err)
					tab.completeAttempt(next)
				case "timeout":
					time.Sleep(10 * time.Minute)
				case "unclaimed":
					close(released)
					synctest.Wait()
					if !slices.Contains(page.recordedMethods(), "Page.navigate") ||
						tab.control.Observe().Owner != Unclaimed || tab.snapshot().WaitingForServer != nil {
						t.Fatal("The server retry failed or claimed the free tab.")
					}
					if len(guards) != 2 {
						t.Fatalf("Server retry guard count = %d", len(guards))
					}
					first, redirect := <-guards, <-guards
					if first.Actor != tab.systemActor() || first.IsRedirect || !redirect.IsRedirect ||
						redirect.Actor != first.Actor {
						t.Fatalf("Server retry hooks = %+v, %+v", first, redirect)
					}
					return
				case "transfer":
					if tab.snapshot().WaitingForServer == nil ||
						slices.Contains(page.recordedMethods(), "Page.navigate") {
						t.Fatal("temporary refusal ended the wait")
					}
					tab.control.mu.Lock()
					tab.control.state.DevTools = false
					tab.control.mu.Unlock()
					time.Sleep(time.Second)
					synctest.Wait()
					if !slices.Contains(page.recordedMethods(), "Page.navigate") {
						t.Fatal("missing retry")
					}
					return
				}
				close(released)
				synctest.Wait()
				if tab.snapshot().WaitingForServer != nil || slices.Contains(page.recordedMethods(), "Page.navigate") {
					t.Fatalf("late retry on %s", end)
				}
			})
		})
	}
}

type certificateRetryPage struct{ mockPage }

func (certificateRetryPage) Supports(name string) bool { return name == certificateCapability }
func (certificateRetryPage) TrustCertificate(_ context.Context, id string, key TrustedCertificate) error {
	if id != "initial" || key.Fingerprint != "first" {
		return changedCertificate()
	}
	return nil
}

func TestBrowserCertificateEvents(t *testing.T) {
	t.Parallel()
	t.Run("Should report the certificate failure of the requested document", testCertificateNavigation)
	for _, tc := range []struct{ name, fingerprint, code string }{
		{"a replacement certificate", "second", loadAborted},
		{"a failed grant write", "first", loadAborted},
		{"a certificate error before the notice", "", "net::ERR_CERT_AUTHORITY_INVALID"},
		{"an unrelated network error", "", "net::ERR_CONNECTION_RESET"},
	} {
		t.Run("Should report the native trust result after "+tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, creator, operator, _ := loginService(t)
			const address = "https://example.org/"
			tab := m.newLiveTab(creator, "brw_test", OpenRequest{
				Runtime: RuntimeDesktop, BrowserProfile: profileIncognito, URL: address,
			})
			tab.ready, tab.opening = true, false
			tab.info.NavigationID = 1
			m.tabs[tab.id] = tab
			var actors []Actor
			m.cfg.PreNavigate = func(_ context.Context, req NavigationRequest, _ bool) error {
				actors = append(actors, req.Actor)
				return nil
			}
			challenge := DesktopCertificate{
				RequestID: "initial", Origin: "https://example.org", URL: address,
				ErrorCode: "net::ERR_CERT_AUTHORITY_INVALID", Details: CertificateDetails{Fingerprint: "first"},
			}
			guard := m.desktopGuard(tab)
			tab.driver = certificateRetryPage{mockPage{
				PageDriver: &servicePage{},
				call: func(ctx context.Context, _ string, _ uint64, method string, _, _ any) error {
					if method != "Page.navigate" {
						return nil
					}
					if err := guard(ctx, address, resourceDocument, true, false); err != nil {
						return err
					}
					if tc.fingerprint != "" {
						challenge.RequestID = "next"
						challenge.Details.Fingerprint = tc.fingerprint
						tab.desktopCertificate(challenge)
					}
					return &DesktopNavigationError{Code: tc.code}
				},
			}}
			tab.control = NewSessionControl(tab.driver)
			tab.desktopCertificate(challenge)
			id := tab.snapshot().LoadError.Certificate.ChallengeID
			body, err := json.Marshal(TrustCertificateRequest{ChallengeID: id})
			requireOK(t, err)
			result, err := m.Execute(ctx, operator, "certificate-trust", tab.id, body)
			if tc.code == "net::ERR_CONNECTION_RESET" {
				requireOK(t, err)
				if result == nil {
					t.Fatal("The unrelated network failure lost the grant.")
				}
			} else {
				requireCode(t, err, ErrorCodeControlLost)
				if result != nil {
					t.Fatal("The failed certificate retry reported a grant.")
				}
			}
			requireOK(t, guard(ctx, address, resourceDocument, true, false))
			if !slices.Equal(actors, []Actor{operator, creator}) || tab.control.Observe().Owner != Unclaimed {
				t.Fatalf("Native guard actors = %+v", actors)
			}
		})
	}
	t.Run("Should preserve the certificate error when the denied request aborts", func(t *testing.T) {
		t.Parallel()
		const address = "https://untrusted.example.test/"
		const code = "net::ERR_CERT_AUTHORITY_INVALID"
		tab := &liveTab{values: &RedactedValues{}, requests: make(map[string]pendingRequest)}
		tab.info.NavigationID, tab.info.Life, tab.info.Loading = 1, 1, true
		tab.info.Runtime = RuntimeHeadless
		tab.info.URL = "https://example.test/home"
		tab.media.mainFrameID = "root"
		tab.logs = NewLogBuffers("test", tab.values)
		tab.nav.attempt = &navigationAttempt{revision: tab.info.NavigationID, done: make(chan struct{})}
		var action any
		tab.driver = mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
			if method == "Security.handleCertificateError" {
				action = params.(map[string]any)["action"]
			}
			return nil
		}}
		deny := func(id int) {
			t.Helper()
			action = nil
			raw := fmt.Sprintf(`{"eventId":%d,"errorType":"ERR_CERT_AUTHORITY_INVALID","requestURL":%q}`, id, address)
			requireOK(t, tab.certificateEvent(t.Context(), CDPEvent{Params: json.RawMessage(raw)}))
			tab.workers.Wait()
			if action != "cancel" {
				t.Fatalf("Unknown certificate action = %v", action)
			}
		}
		// Before the root request, the same URL can belong to a subresource of the previous page.
		deny(1)
		request := pageEvent{RequestID: "first", FrameID: "root", Type: resourceDocument}
		request.Request.Method, request.Request.URL = "GET", address
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpNetworkRequestWillBeSent}, request))
		if !tab.info.Loading || tab.info.LoadError != nil || tab.nav.certificates.challenge != nil {
			t.Fatal("An earlier certificate event changed the main document.")
		}
		deny(2)
		request.ErrorText = loadAborted
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpNetworkLoadingFailed}, request))
		failure := tab.info.LoadError
		if tab.info.Loading || failure == nil || failure.Code != code || failure.URL != address ||
			failure.Certificate != nil {
			t.Fatalf("Denied certificate = %+v", failure)
		}
	})
	t.Run("Should process later events during a stalled TLS handshake", func(t *testing.T) {
		t.Parallel()
		listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", "127.0.0.1:0")
		requireOK(t, err)
		defer listener.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		p := &servicePage{}
		tab := &liveTab{driver: p, profile: headless.Profile{Ephemeral: true}}
		tab.info.Runtime = RuntimeHeadless
		tab.media.mainFrameID = "main"
		raw := fmt.Sprintf(
			`{"eventId":1,"errorType":"net::ERR_CERT_AUTHORITY_INVALID","requestURL":"https://%s/image"}`,
			listener.Addr(),
		)
		requireOK(
			t,
			tab.handle(ctx, &ServiceConfig{}, CDPEvent{Method: "Security.certificateError", Params: []byte(raw)}),
		)
		requireOK(t, listener.(*net.TCPListener).SetDeadline(time.Now().Add(time.Second)))
		conn, err := listener.Accept()
		requireOK(t, err)
		defer conn.Close()
		requireOK(
			t,
			tab.handle(ctx, &ServiceConfig{}, CDPEvent{Method: frameLoading, Params: []byte(`{"frameId":"main"}`)}),
		)
		if !tab.snapshot().Loading || len(p.recordedMethods()) != 0 {
			t.Fatal("the TLS read delayed a page event")
		}
		cancel()
		tab.workers.Wait()
	})
	t.Run("Should omit the raw retry address from a desktop certificate failure", func(t *testing.T) {
		t.Parallel()
		tab := &liveTab{values: &RedactedValues{}}
		tab.info.Runtime = RuntimeDesktop
		tab.info.Loading = true
		tab.desktopCertificate(
			DesktopCertificate{
				URL:       "https://example.org/?token=fixture",
				Origin:    "https://example.org",
				ErrorCode: "net::ERR_CERT_AUTHORITY_INVALID",
				RequestID: "id",
				Details:   CertificateDetails{Fingerprint: "test"},
			},
		)
		if strings.Contains(tab.nav.retryURL, "fixture") || tab.nav.certificates.challenge == nil ||
			!tab.nav.certificates.challenge.currentLocked(tab, tab.info.LoadError.Certificate.ChallengeID) {
			t.Fatal("unsafe or missing challenge")
		}
	})
	t.Run("Should offer Back only while a blocked link hides the first page", func(t *testing.T) {
		t.Parallel()
		const source = "https://example.org/source"
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, out any) error {
			switch method {
			case getHistory:
				const history = `{"currentIndex":0,"entries":[{"id":5,"url":"https://example.org/source"}]}`
				return json.Unmarshal([]byte(history), out)
			case "Page.stopLoading", cdpFailRequest:
				return nil
			}
			return invalidAction()
		}}
		tab := testInputStream(t, AttachOperate, page).tab
		tab.media.mainFrameID = "main"
		tab.info.URL = source
		tab.refreshHistory(t.Context(), 0)
		cfg := &ServiceConfig{
			PreNavigate: func(context.Context, NavigationRequest, bool) error { return navigationBlocked() },
		}
		block := func() {
			t.Helper()
			req := pageEvent{ResourceType: resourceDocument, FrameID: "main"}
			req.Request.URL = "https://example.org/blocked"
			requireOK(t, tab.continueRequest(t.Context(), cfg, "", req))
			if !tab.snapshotForViewer(true).CanGoBack || !tab.nav.published.back {
				t.Fatal("The blocked link hid Back on the first page.")
			}
		}
		checkSource := func() {
			t.Helper()
			view := tab.snapshot()
			if view.CanGoBack || tab.nav.published.back || view.LoadError != nil || view.URL != source {
				t.Fatalf("Unexpected first page state: %+v", view)
			}
		}
		checkSource()
		block()
		got, err := tab.navigate(t.Context(), 1, NavigateRequest{Direction: "back"}, NavGuard{})
		requireOK(t, err)
		if got.URL != source || got.LoadError != "" {
			t.Fatalf("Back left the source page: %+v", got)
		}
		checkSource()
		block()
		_, err = tab.beginNavigation(t.Context())
		requireOK(t, err)
		checkSource()
		block()
		var commit pageEvent
		commit.Frame.ID, commit.Frame.URL = "main", "https://example.org/next"
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
		if view := tab.snapshot(); view.CanGoBack || tab.nav.published.back || view.LoadError != nil {
			t.Fatalf("The commit kept the blocked link: %+v", view)
		}
	})
	t.Run("Should dismiss a blocked link when Chromium kept the source entry", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			stops := 0
			page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, out any) error {
				switch method {
				case "Page.stopLoading":
					stops++
					if stops == 1 {
						return cdp.ErrInactivePage
					}
					return nil
				case getHistory:
					return json.Unmarshal([]byte(`{"currentIndex":1,"entries":[
						{"id":4,"url":"https://example.org/first"},{"id":5,"url":"https://example.org/source"}]}`), out)
				}
				return invalidAction()
			}}
			s := testInputStream(t, AttachOperate, page)
			tab := s.tab
			tab.values = &RedactedValues{}
			tab.info.URL = "https://example.org/source"
			tab.info.NavigationID = 7
			tab.nav.history.lastID = 5
			tab.nav.retryURL = "https://example.org/blocked"
			tab.info.LoadError = &TabLoadError{Code: loadBlocked, URL: tab.nav.retryURL}
			ctx, err := tab.reserveNavigation(t.Context(), s.viewer.actor, false)
			requireOK(t, err)
			defer tab.completeAttempt(ctx)
			var got NavigateResult
			commitDuringPageRetry(t, tab, "chrome-error://chromewebdata/", func() error {
				got, err = tab.navigate(ctx, 1, NavigateRequest{Direction: "back"}, NavGuard{})
				return err
			})
			if stops != 2 || got.URL != "https://example.org/source" || tab.snapshot().LoadError != nil ||
				tab.nav.retryURL != "" || attemptFor(ctx).revision != 7 {
				t.Fatalf("Back did not keep the source page: %+v", got)
			}
		})
	})
	t.Run("Should identify a refused main document without replacing it for a subframe", func(t *testing.T) {
		t.Parallel()
		tab := &liveTab{values: &RedactedValues{}, driver: &servicePage{}, control: NewSessionControl(fenceDriver{})}
		tab.media.mainFrameID = "main"
		tab.info.URL = "https://example.org/main"
		cfg := &ServiceConfig{
			PreNavigate: func(context.Context, NavigationRequest, bool) error { return navigationBlocked() },
		}
		for _, frame := range []string{"main", "child"} {
			e := pageEvent{ResourceType: resourceDocument, FrameID: frame}
			e.Request.URL = "https://example.org/" + frame
			requireOK(t, tab.continueRequest(t.Context(), cfg, "", e))
		}
		if f := tab.snapshot().LoadError; f == nil || f.Code != loadBlocked || f.URL != "https://example.org/main" {
			t.Fatal(f)
		}
		if tab.snapshot().CanGoBack || tab.nav.published.back {
			t.Fatal("The blocked first address has no source page.")
		}
		image := pageEvent{ResourceType: "Image", FrameID: "main"}
		image.Request.URL = "chrome-extension://probe/icon.png"
		requireOK(t, tab.continueRequest(t.Context(), cfg, "", image))
		requireOK(t, tab.continueRequest(t.Context(), cfg, "worker", pageEvent{ResourceType: resourceDocument}))
		if tab.blockedCount() != 1 {
			t.Fatalf("Denied requests of the page counted as %d navigations.", tab.blockedCount())
		}
	})
	t.Run("Should return the value of a script that lost a request or a navigation", func(t *testing.T) {
		t.Parallel()
		const probe = "probe()"
		m, a, _, _ := loginService(t)
		page := &servicePage{}
		var tab *liveTab
		var frame string
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return mockPage{PageDriver: page, call: func(
				ctx context.Context, sid string, epoch uint64, method string, params, result any,
			) error {
				input, ok := params.(map[string]any)
				if !ok || input[fieldExpression] != probe {
					return page.Call(ctx, sid, epoch, method, params, result)
				}
				denied := pageEvent{ResourceType: resourceDocument, FrameID: frame}
				denied.Request.URL = "chrome-extension://probe/" + frame
				if err := tab.continueRequest(ctx, &m.cfg, "", denied); err != nil {
					return err
				}
				return json.Unmarshal([]byte(`{"result":{"value":7}}`), result)
			}}, nil
		}
		ctx := t.Context()
		view, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		tab, err = m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		tab.mu.Lock()
		tab.media.mainFrameID = "main"
		tab.mu.Unlock()
		for _, frame = range []string{"child", "main"} {
			out, err := m.Evaluate(ctx, a, view.TabID, EvaluateRequest{Expression: probe})
			requireOK(t, err)
			if string(out.Value) != "7" || (out.LoadError != nil) != (frame == "main") {
				t.Fatalf("Script result for the %s frame = %+v", frame, out)
			}
			if out.LoadError != nil && out.LoadError.Code != loadBlocked {
				t.Fatalf("Navigation of the script = %+v", out.LoadError)
			}
		}
	})
}
