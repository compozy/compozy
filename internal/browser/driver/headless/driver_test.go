package headless

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
	"github.com/compozy/compozy/internal/browser/driver"
)

type command struct {
	ID      uint64         `json:"id"`
	Method  string         `json:"method"`
	Session string         `json:"sessionId"`
	Params  map[string]any `json:"params"`
}

type step struct{ method, result string }

func pagePipe(t *testing.T) (*process, net.Conn) {
	t.Helper()
	a, b := net.Pipe()
	if err := b.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	proc := &process{client: cdp.New(a)}
	t.Cleanup(func() {
		if err := errors.Join(proc.client.Close(), b.Close()); err != nil {
			t.Errorf("close: %v", err)
		}
		proc.workers.Wait()
	})
	return proc, b
}

func scriptedPage(t *testing.T, steps []step) (*Driver, <-chan []command) {
	t.Helper()
	d, calls, _ := scriptedPagePipe(t, steps)
	return d, calls
}

func scriptedPagePipe(t *testing.T, steps []step) (*Driver, <-chan []command, net.Conn) {
	t.Helper()
	proc, b := pagePipe(t)
	d := &Driver{
		proc:      proc,
		control:   proc.client.NewSession("root"),
		root:      "root",
		sessions:  map[string]string{"root": "page"},
		documents: map[string]document{},
	}
	calls := make(chan []command, 1)
	proc.workers.Go(func() {
		var seen []command
		defer func() { calls <- seen }()
		r := bufio.NewReader(b)
		for _, s := range steps {
			data, err := r.ReadBytes(0)
			if err != nil {
				t.Errorf("read %s: %v", s.method, err)
				return
			}
			var cmd command
			if err := json.Unmarshal(data[:len(data)-1], &cmd); err != nil {
				t.Errorf("decode command: %v", err)
				return
			}
			seen = append(seen, cmd)
			if cmd.Method != s.method {
				t.Errorf("got %s, want %s", cmd.Method, s.method)
			}
			if s.result == "stall" {
				continue
			}
			if _, err := fmt.Fprintf(
				b,
				"{\"id\":%d,\"sessionId\":%q,\"result\":%s}\x00",
				cmd.ID,
				cmd.Session,
				s.result,
			); err != nil {
				t.Errorf("write reply: %v", err)
				return
			}
		}
	})
	return d, calls, b
}

func TestNavigate(t *testing.T) {
	for _, tc := range []struct{ name, code string }{
		{"Should preserve a DNS failure", "net::ERR_NAME_NOT_RESOLVED"},
		{"Should preserve a refused connection", "net::ERR_CONNECTION_REFUSED"},
		{"Should preserve a TLS failure", "net::ERR_CERT_AUTHORITY_INVALID"},
		{"Should preserve an offline failure", "net::ERR_INTERNET_DISCONNECTED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reply := fmt.Sprintf(`{"loaderId":"main","errorText":%q}`, tc.code)
			d, _ := scriptedPage(t, []step{{"Page.navigate", reply}})
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			err := d.Navigate(ctx, "", 1, "https://example.test")
			nav, ok := errors.AsType[*NavigationError](err)
			if !ok || nav.Code != tc.code || nav.LoaderID != "main" {
				t.Fatalf("got %#v, want navigation code %q for the main loader", err, tc.code)
			}
		})
	}
	t.Run("Should keep the loader of an aborted navigation for document capture", func(t *testing.T) {
		t.Parallel()
		d, _ := scriptedPage(t, []step{{"Page.navigate", `{"loaderId":"capture","errorText":"net::ERR_ABORTED"}`}})
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		err := d.Navigate(ctx, "", 1, "https://example.test")
		abort, ok := errors.AsType[*NavigationAborted](err)
		if !ok || abort.LoaderID != "capture" {
			t.Fatalf("got %#v, want an abort for the capture loader", err)
		}
	})
	t.Run("Should terminate synchronous JavaScript after a one second probe", func(t *testing.T) {
		t.Parallel()
		d, calls := scriptedPage(
			t,
			[]step{{"Page.navigate", "{}"}, {"Runtime.evaluate", "stall"}, {"Runtime.terminateExecution", "{}"}},
		)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		if err := d.Navigate(ctx, "", 1, "https://example.test"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		seen := <-calls
		if len(seen) != 3 || seen[2].Session != "root" {
			t.Fatal(seen)
		}
	})
}

func TestFillFocusedIfMatched(t *testing.T) {
	for _, tc := range []struct {
		name   string
		node   int64
		gen    uint64
		origin string
		match  bool
	}{
		{"Should abort on node drift", 9, 1, "https://example.test", false},
		{"Should abort on document drift", 8, 2, "https://example.test", false},
		{"Should abort on origin drift", 8, 1, "https://other.test", false},
		{"Should deliver only to a matching receiver", 8, 1, "https://example.test", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			steps := []step{
				{
					"Page.getFrameTree",
					`{"frameTree":{"frame":{"id":"f","loaderId":"l","securityOrigin":"https://example.test"}}}`,
				},
				{"Page.createIsolatedWorld", `{"executionContextId":51}`},
				{"Runtime.evaluate", `{"result":{"objectId":"node"}}`},
				{"DOM.describeNode", `{"node":{"backendNodeId":8}}`},
			}
			if tc.match {
				steps = append(steps, step{"Input.insertText", "{}"})
			}
			steps = append(steps, step{"Runtime.releaseObject", "{}"})
			d, calls := scriptedPage(t, steps)
			binding := FocusedReceiverBinding{"f", tc.origin, tc.node, tc.gen}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			err := d.FillFocusedIfMatched(ctx, "", 2, binding, "fixture")
			if tc.match && err != nil || !tc.match && !errors.Is(err, ErrReceiverChanged) {
				t.Fatal(err)
			}
			seen := <-calls
			if len(seen) != len(steps) {
				t.Fatalf("got %d calls", len(seen))
			}
			if tc.match && seen[4].Params["text"] != "fixture" {
				t.Fatal("missing input")
			}
		})
	}
}

func TestCookies(t *testing.T) {
	const stored = `{"cookies":[{"name":"a","value":"b","domain":"example.test","path":"/","session":true,` +
		`"expires":-1,"partitionKey":{"topLevelSite":"https://example.test","hasCrossSiteAncestor":false}}]}`
	run := func(t *testing.T, steps []step, use func(context.Context, *Jar) error) []command {
		t.Helper()
		d, calls := scriptedPage(t, steps)
		d.contextID = "private"
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		jar, err := d.Jar()
		if err != nil {
			t.Fatal(err)
		}
		if err := use(ctx, jar); err != nil {
			t.Fatal(err)
		}
		seen := <-calls
		for _, cmd := range seen {
			if cmd.Session != "" || cmd.Params["browserContextId"] != "private" {
				t.Fatalf("wrong context for %s", cmd.Method)
			}
		}
		return seen
	}
	params := func(t *testing.T, cmd command) map[string]any {
		t.Helper()
		cookies, ok := cmd.Params["cookies"].([]any)
		if !ok || len(cookies) != 1 {
			t.Fatalf("%s has no single cookie", cmd.Method)
		}
		return cookies[0].(map[string]any)
	}
	t.Run("Should clear only the selected browser context before a restore", func(t *testing.T) {
		t.Parallel()
		seen := run(t, []step{
			{"Storage.getCookies", stored},
			{"Storage.clearCookies", "{}"},
			{"Storage.setCookies", "{}"},
			{"Storage.clearCookies", "{}"},
		}, func(ctx context.Context, jar *Jar) error {
			cookies, err := jar.ExportCookies(ctx)
			if err != nil || len(cookies) != 1 {
				return errors.Join(err, fmt.Errorf("got %d cookies", len(cookies)))
			}
			return errors.Join(jar.ImportCookies(ctx, cookies), jar.ImportCookies(ctx, nil))
		})
		if set := params(t, seen[2]); set["expires"] != nil || set["partitionKey"] == nil {
			t.Fatal("incorrect session or partition")
		}
	})
	// UT-012: an imported login stays in the memory of the browser. A login of the operator keeps its expiry.
	for _, tc := range []struct {
		name    string
		use     func(*Jar, context.Context, []driver.Cookie, []string) error
		expires bool
	}{
		{"Should merge an imported login without an expiry and without a clear", (*Jar).MergeCookies, false},
		{"Should replace a login of the operator with its expiry and without a clear", (*Jar).ReplaceCookies, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			seen := run(t, []step{
				{"Storage.getCookies", `{"cookies":[]}`},
				{"Storage.setCookies", "{}"},
			}, func(ctx context.Context, jar *Jar) error {
				cookie := driver.Cookie{Name: "a", Value: "b", Domain: "example.test", Path: "/", Expires: 4e9}
				return tc.use(jar, ctx, []driver.Cookie{cookie}, nil)
			})
			if set := params(t, seen[1]); (set["expires"] != nil) != tc.expires {
				t.Fatalf("The write has an expiry = %t, want %t", set["expires"] != nil, tc.expires)
			}
		})
	}
}

func TestDriverEvents(t *testing.T) {
	t.Run("Should send the binary version and only the Chromium brand before a popup resumes", func(t *testing.T) {
		t.Parallel()
		version := browserVersion{
			Product:   "HeadlessChrome/149.1.2.3",
			UserAgent: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) CompozyOS/1 HeadlessChrome/149.0.0.0 Electron/32 Safari/537.36",
		}
		d, calls := scriptedPage(t, []step{{overrideUserAgent, "{}"}, {resumeDebugger, "{}"}})
		identity, err := version.identity()
		if err != nil {
			t.Fatal(err)
		}
		d.identity = identity
		if !d.route(
			cdp.Event{
				SessionID: "root",
				Method:    targetAttachedEvent,
				Params:    json.RawMessage(`{"sessionId":"child","targetInfo":{"targetId":"next","type":"page"}}`),
			},
		) {
			t.Fatal("The popup did not attach.")
		}
		if err := d.Call(t.Context(), "child", 0, resumeDebugger, nil, nil); err != nil {
			t.Fatal(err)
		}
		got := <-calls
		if len(got) != 2 || got[0].Session != "child" || got[1].Session != "child" {
			t.Fatal(got)
		}
		raw, err := json.Marshal(got[0].Params)
		if err != nil {
			t.Fatal(err)
		}
		for _, token := range []string{"Compozy", "Electron", "HeadlessChrome", "Google Chrome", "149.0.0.0"} {
			if strings.Contains(string(raw), token) {
				t.Fatal(token)
			}
		}
		hints := got[0].Params["userAgentMetadata"].(map[string]any)
		if hints["fullVersion"] != "149.1.2.3" || hints["platform"] == "" ||
			!strings.Contains(got[0].Params["userAgent"].(string), " Chrome/149.1.2.3 ") {
			t.Fatal(hints)
		}
		for field, want := range map[string]string{"brands": "149", "fullVersionList": "149.1.2.3"} {
			entries := hints[field].([]any)
			brand := entries[0].(map[string]any)
			if len(entries) != 1 || brand["brand"] != "Chromium" || brand["version"] != want {
				t.Fatal(entries)
			}
		}
	})
	t.Run("Should isolate a stalled picture reader from three active readers", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		proc, peer := pagePipe(t)
		d := &Driver{proc: proc, root: "root", sessions: map[string]string{"root": "target"}}
		ordered, err := proc.client.SubscribeEvents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var subs [4]<-chan cdp.Event
		for i := range subs {
			frames, err := d.SubscribeScreencast(ctx)
			if err != nil {
				t.Fatal(err)
			}
			subs[i] = frames
		}
		for i := range 300 {
			want := fmt.Sprintf(`{"n":%d}`, i)
			if _, err := fmt.Fprintf(
				peer,
				`{"sessionId":"root","method":"Page.screencastFrame","params":%s}`+"\x00",
				want,
			); err != nil {
				t.Fatal(err)
			}
			for _, frames := range subs[1:] {
				select {
				case got := <-frames:
					if string(got.Params) != want {
						t.Fatalf("Expected %s, received %s", want, got.Params)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
		}
		if _, err := fmt.Fprint(peer, `{"sessionId":"root","method":"Page.loadEventFired"}`+"\x00"); err != nil {
			t.Fatal(err)
		}
		select {
		case e := <-ordered:
			if e.Method != "Page.loadEventFired" {
				t.Fatal(e.Method)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if len(subs[0]) != 1 || string((<-subs[0]).Params) != `{"n":299}` {
			t.Fatal("The stopped reader lost the latest picture.")
		}
	})
	t.Run("Should use the still policy when launch density is unavailable", func(t *testing.T) {
		t.Parallel()
		proc := &process{density: 2}
		d := &Driver{proc: proc}
		if d.DensityUnavailable(2) || !d.DensityUnavailable(1) || !d.DensityUnavailable(1) {
			t.Fatal("Wrong fallback policy.")
		}
		proc.densityWarning.Do(func() { t.Error("The process did not report the fallback.") })
	})
	t.Run("Should drain CDP events during page creation and four stalled closes", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, testPageObserverBacklog)
	})
	t.Run("Should close only the paused page that no driver owns", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		d, calls := scriptedPage(t, []step{
			{"Fetch.enable", "{}"},
			{"Emulation.setScriptExecutionDisabled", "{}"},
			{"Runtime.runIfWaitingForDebugger", "{}"},
			{"Page.stopLoading", "{}"},
			{"Target.closeTarget", "{}"},
		})
		d.proc.pages.begin()
		d.proc.pages.begin()
		first := d.proc.pages.finish("one")
		second := d.proc.pages.finish("two")
		events := make(chan cdp.Event, 4)
		for _, params := range []string{
			`{"sessionId":"b","targetInfo":{"type":"page","targetId":"two"}}`,
			`{"sessionId":"a","targetInfo":{"type":"page","targetId":"one"}}`,
			`{"sessionId":"popup","targetInfo":{"type":"page","targetId":"child","openerId":"two"}}`,
			`{"sessionId":"orphan","waitingForDebugger":true,"targetInfo":{"type":"page","targetId":"unclaimed"}}`,
		} {
			events <- cdp.Event{Method: targetAttachedEvent, Params: json.RawMessage(params)}
		}
		close(events)
		d.proc.observePages(ctx, events)
		d.proc.workers.Wait()
		if first.session != "a" || second.session != "b" {
			t.Fatal("An attachment went to the wrong driver.")
		}
		seen := <-calls
		if len(seen) != 5 || seen[0].Session != "orphan" || seen[1].Session != "orphan" ||
			seen[2].Session != "orphan" || seen[3].Session != "orphan" ||
			seen[4].Session != "" || seen[4].Params["targetId"] != "unclaimed" {
			t.Fatalf("Unexpected target cleanup: %v", seen)
		}
	})
	t.Run("Should dispose the private context without closing individual targets", func(t *testing.T) {
		t.Parallel()
		d, calls := scriptedPage(t, []step{{"Target.disposeBrowserContext", "{}"}})
		d.contextID = "private"
		d.target = "page"
		d.sessions["popup"] = "child"
		if err := d.dispose(t.Context()); err != nil {
			t.Fatal(err)
		}
		if seen := <-calls; len(seen) != 1 || seen[0].Params["browserContextId"] != "private" {
			t.Fatalf("unexpected context disposal: %v", seen)
		}
	})
	t.Run("Should skip a closed popup before Chromium sends its detach event", func(t *testing.T) {
		t.Parallel()
		d, calls := scriptedPage(t, []step{{"Target.closeTarget", "{}"}, {"Target.closeTarget", "{}"}})
		d.target = "page"
		d.sessions["popup"] = "child"
		if d.ClosePopup(t.Context(), "popup", "other") == nil || d.ClosePopup(t.Context(), "root", "page") == nil {
			t.Fatal("The popup close accepted an unrelated target.")
		}
		if err := d.ClosePopup(t.Context(), "popup", "child"); err != nil {
			t.Fatal(err)
		}
		if _, err := d.session("popup"); err != nil {
			t.Fatal("The debugger release lost its session before detach.")
		}
		if err := d.dispose(t.Context()); err != nil {
			t.Fatal(err)
		}
		if seen := <-calls; len(seen) != 2 || seen[0].Session != "" || seen[0].Params["targetId"] != "child" ||
			seen[1].Params["targetId"] != "page" {
			t.Fatalf("Expected one browser command per target, got %v", seen)
		}
	})
	t.Run("Should close a popup before the root and release the process once", func(t *testing.T) {
		t.Parallel()
		d, calls := scriptedPage(t, []step{{"Target.closeTarget", "{}"}, {"Target.closeTarget", "{}"}})
		d.target = "page"
		d.sessions["popup"] = "child"
		d.eventsDone = make(chan struct{})
		close(d.eventsDone)
		d.cancel = func() {}
		releases := 0
		d.release = func() error { releases++; return nil }
		for range 2 {
			if err := d.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		seen := <-calls
		if len(seen) != 2 || seen[0].Params["targetId"] != "child" || seen[1].Params["targetId"] != "page" ||
			releases != 1 {
			t.Fatalf("calls = %v, releases = %d", seen, releases)
		}
	})
	t.Run("Should route page events while Chromium delays the screencast ACK", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		d, calls, peer := scriptedPagePipe(t, []step{{"Page.screencastFrameAck", "stall"}})
		d.subscribers = make(map[chan cdp.Event]struct{})
		d.sessions["child"] = "iframe"
		events, err := d.SubscribeEvents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		frames, err := d.SubscribeScreencast(ctx)
		if err != nil {
			t.Fatal(err)
		}
		route := func(event cdp.Event) {
			t.Helper()
			if !d.route(event) {
				t.Fatalf("The driver closed during %s", event.Method)
			}
			select {
			case got := <-events:
				if got.Method != event.Method {
					t.Fatalf("Unexpected event: %s", got.Method)
				}
			default:
				t.Fatalf("The page missed %s", event.Method)
			}
		}
		send := func(sid string) {
			t.Helper()
			if _, err := fmt.Fprintf(
				peer,
				`{"sessionId":%q,"method":"Page.screencastFrame","params":{"sessionId":42,"data":"image"}}`+"\x00",
				sid,
			); err != nil {
				t.Fatal(err)
			}
		}
		send("root")
		var params json.RawMessage
		select {
		case f := <-frames:
			params = f.Params
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		work, stop := context.WithCancel(ctx)
		defer stop()
		done := make(chan error, 1)
		go func() {
			frame, err := DecodeScreencastFrame(params)
			if err == nil {
				err = AckScreencastFrame(work, d, frame.Session)
			}
			done <- err
		}()
		select {
		case <-calls:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		for range cap(events) + 1 {
			route(cdp.Event{SessionID: "root", Method: "Page.loadEventFired"})
		}
		send("child")
		send("root")
		select {
		case f := <-frames:
			if f.SessionID != "root" {
				t.Fatal("An unrelated picture reached the viewer.")
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		stop()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("Expected the pending ACK to stop with the viewer, got %v", err)
		}
	})
	t.Run("Should route paused frames and popups only to their owner", func(t *testing.T) {
		t.Parallel()
		d := &Driver{
			root:          "r",
			eventCapacity: 48,
			sessions:      map[string]string{"r": "page"},
			subscribers:   make(map[chan cdp.Event]struct{}),
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		events, err := d.SubscribeEvents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if cap(events) != d.eventCapacity {
			t.Fatalf("Subscriber capacity = %d, want %d.", cap(events), d.eventCapacity)
		}
		for _, e := range []cdp.Event{
			{SessionID: "unrelated", Method: "Network.responseReceived"},
			{Method: "Target.attachedToTarget", Params: json.RawMessage(`{"sessionId":"foreign","targetInfo":{"targetId":"other","openerId":"unrelated"}}`)},
			{Method: "Target.attachedToTarget", Params: json.RawMessage(`{"sessionId":"popup","targetInfo":{"targetId":"p","openerId":"page"}}`)},
			{SessionID: "r", Method: "Target.attachedToTarget", Params: json.RawMessage(`{"sessionId":"child","targetInfo":{"targetId":"f"}}`)},
			{SessionID: "child", Method: "Fetch.requestPaused"},
		} {
			if !d.route(e) {
				t.Fatal("failed to route event")
			}
		}
		if len(events) != 3 {
			t.Fatalf("received %d events", len(events))
		}
		for _, session := range []string{"", "", "child"} {
			if got := (<-events).SessionID; got != session {
				t.Fatalf("session = %q, want %q", got, session)
			}
		}
		for range 2 * cap(events) {
			if !d.route(cdp.Event{SessionID: "r", Method: "Network.dataReceived"}) {
				t.Fatal("telemetry stopped the page")
			}
		}
		if !d.route(cdp.Event{SessionID: "r", Method: "Fetch.requestPaused"}) || len(events) != cap(events)/2+1 ||
			d.droppedTelemetry != uint64(cap(events)*3/2) {
			t.Fatal("telemetry displaced a guard decision")
		}
		if _, err := d.session("foreign"); err == nil {
			t.Fatal("foreign session admitted")
		}
		if _, err := d.session("popup"); err != nil {
			t.Fatal(err)
		}
		if !d.route(cdp.Event{
			SessionID: "r", Method: targetDetachedEvent, Params: json.RawMessage(`{"sessionId":"child"}`),
		}) {
			t.Fatal("A frame that went away stopped the page.")
		}
		if _, err := d.session("child"); !errors.Is(err, cdp.ErrTargetDetached) {
			t.Fatalf("Session of the detached frame = %v", err)
		}
		d.closed = true
		if _, err := d.session("child"); !errors.Is(err, os.ErrClosed) || errors.Is(err, cdp.ErrTargetDetached) {
			t.Fatalf("Session of the closed page = %v", err)
		}
	})
}

func testPageObserverBacklog(t *testing.T) {
	t.Helper()
	p, peer := pagePipe(t)
	ctx := t.Context()
	if err := p.watchPages(ctx); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(peer)
	next := func() command {
		t.Helper()
		data, err := reader.ReadBytes(0)
		if err != nil {
			t.Fatal(err)
		}
		var cmd command
		if err := json.Unmarshal(data[:len(data)-1], &cmd); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	send := func(data string) {
		t.Helper()
		if _, err := peer.Write([]byte(data + "\x00")); err != nil {
			t.Fatal(err)
		}
	}
	attach := func(id string) {
		send(
			fmt.Sprintf(
				`{"method":"Target.attachedToTarget","params":{"sessionId":%q,"targetInfo":{"type":"page","targetId":%q}}}`,
				id,
				id,
			),
		)
	}
	burst := func() {
		t.Helper()
		// More than a full subscriber buffer. Let the reader and observer
		// drain each batch without advancing the command deadlines.
		for range 5 {
			send(strings.Repeat(`{"method":"Network.dataReceived","sessionId":"root"}`+"\x00", 63) +
				`{"method":"Page.loadEventFired","sessionId":"root"}`)
			synctest.Wait()
		}
		select {
		case <-p.client.Done():
			t.Fatal("A pending target command disconnected the browser.")
		default:
		}
	}
	var driver *Driver
	created := make(chan error, 1)
	go func() {
		var err error
		driver, err = openDriver(ctx, p, false)
		created <- err
	}()
	create := next()
	if create.Method != "Target.createTarget" {
		t.Fatalf("Unexpected first command: %s", create.Method)
	}
	attach("orphan-0")
	attach("root")
	burst()
	send(fmt.Sprintf(`{"id":%d,"result":{"targetId":"root"}}`, create.ID))
	// Once the reply identifies the root, its setup and the orphan close can race.
	var held [4]command
	for _, method := range []string{"Browser.getVersion", "Target.setAutoAttach", "Page.enable", overrideUserAgent, "Runtime.runIfWaitingForDebugger"} {
		cmd := next()
		if cmd.Method == "Target.closeTarget" && held[0].ID == 0 {
			held[0] = cmd
			cmd = next()
		}
		if method == "Browser.getVersion" {
			if cmd.Method != method || cmd.Session != "" {
				t.Fatal(cmd.Method, cmd.Session)
			}
			send(
				fmt.Sprintf(
					`{"id":%d,"result":{"product":"HeadlessChrome/150.2.3.4","userAgent":"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/150.0.0.0 Safari/537.36"}}`,
					cmd.ID,
				),
			)
			continue
		}
		if cmd.Method != method || cmd.Session != "root" {
			t.Fatalf("Got %s/%s, want root/%s", cmd.Session, cmd.Method, method)
		}
		if method == overrideUserAgent &&
			cmd.Params["userAgent"] != "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/150.2.3.4 Safari/537.36" {
			t.Fatal(cmd.Params)
		}
		send(fmt.Sprintf(`{"id":%d,"sessionId":"root","result":{}}`, cmd.ID))
	}
	if err := <-created; err != nil {
		t.Fatal(err)
	}
	defer func() {
		driver.cancel()
		<-driver.eventsDone
	}()
	if held[0].ID == 0 {
		held[0] = next()
	}
	if held[0].Method != "Target.closeTarget" || held[0].Params["targetId"] != "orphan-0" {
		t.Fatalf("Unexpected cleanup after the create reply: %+v", held[0])
	}
	for i := 1; i < 5; i++ {
		attach(fmt.Sprintf("orphan-%d", i))
	}
	for i := 1; i < len(held); i++ {
		held[i] = next()
	}
	burst()
	remaining := map[string]bool{"orphan-0": true, "orphan-1": true, "orphan-2": true, "orphan-3": true}
	for _, cmd := range held {
		id, _ := cmd.Params["targetId"].(string)
		if cmd.Method != "Target.closeTarget" || !remaining[id] {
			t.Fatalf("Unexpected or duplicate close: %+v", cmd)
		}
		delete(remaining, id)
		send(fmt.Sprintf(`{"id":%d,"result":{}}`, cmd.ID))
	}
	last := next()
	if last.Method != "Target.closeTarget" || last.Params["targetId"] != "orphan-4" {
		t.Fatalf("Unexpected deferred close: %v", last.Params)
	}
	send(fmt.Sprintf(`{"id":%d,"result":{}}`, last.ID))
}

func TestPoolAcquire(t *testing.T) {
	for _, tc := range []struct {
		name, profile string
		limit         int
		waits         bool
	}{
		{"Should open another profile while the browser of a profile stops", "b", 2, false},
		{"Should open a profile again only after its browser leaves the folder", "a", 2, true},
		{"Should wait for the slot of a browser that stops", "b", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				p := NewPool(Config{ProfileRoot: t.TempDir(), MaxBrowserProcesses: tc.limit})
				cfg := p.launchConfig()
				launched := make(chan *process, 2)
				for range cap(launched) {
					proc, _ := pagePipe(t)
					exit := make(chan error)
					close(exit)
					proc.done = exit
					launched <- proc
				}
				p.launch = func(context.Context, string, string, bool, int) (*process, error) { return <-launched, nil }
				t.Cleanup(func() {
					if err := p.Close(); err != nil {
						t.Error(err)
					}
				})
				first := Profile{ProfileID: "a"}.key()
				slow, err := p.acquire(t.Context(), first, "", cfg)
				if err != nil {
					t.Fatal(err)
				}
				leave := make(chan struct{})
				slow.workers.Go(func() {
					select {
					case <-leave:
					case <-t.Context().Done():
					}
				})
				if err := p.release(first, slow, false); err != nil {
					t.Fatal(err)
				}
				reaped, removed, opened := make(chan error, 1), make(chan error, 1), make(chan error, 1)
				go func() { reaped <- p.ReapIdle(time.Now().Add(time.Hour)) }()
				synctest.Wait()
				go func() { removed <- p.CloseIdleProcess(first) }()
				go func() {
					_, err := p.acquire(t.Context(), Profile{ProfileID: tc.profile}.key(), "", cfg)
					opened <- err
				}()
				synctest.Wait()
				if len(reaped) != 0 || len(removed) != 0 {
					t.Fatal("The browser did not hold its folder.")
				}
				if waits := len(opened) == 0; waits != tc.waits {
					t.Fatalf("The open waits = %t, want %t", waits, tc.waits)
				}
				close(leave)
				if err := errors.Join(<-reaped, <-removed, <-opened); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
	t.Run("Should reserve a process slot without blocking other profiles during launch", func(t *testing.T) {
		t.Parallel()
		p := NewPool(Config{ProfileRoot: t.TempDir(), MaxBrowserProcesses: 1})
		cfg := p.launchConfig()
		t.Cleanup(func() {
			if err := p.Close(); err != nil {
				t.Error(err)
			}
		})
		started := make(chan struct{})
		release := make(chan struct{})
		p.launch = func(ctx context.Context, _, _ string, _ bool, _ int) (*process, error) {
			close(started)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-release:
				return nil, context.Canceled
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		result := make(chan error, 1)
		go func() { _, err := p.acquire(ctx, Profile{ProfileID: "a"}, "", cfg); result <- err }()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		_, err := p.acquire(ctx, Profile{ProfileID: "b"}, "", cfg)
		close(release)
		if got := <-result; !errors.Is(got, context.Canceled) || !errors.Is(err, ErrProcessLimitReached) {
			t.Fatalf("launch = %v, second profile = %v", got, err)
		}
	})
}

func TestPoolReconcileSingletonLocks(t *testing.T) {
	t.Run("Should clean the other profiles when one profile folder cannot be read", func(t *testing.T) {
		t.Parallel()
		if os.Geteuid() <= 0 {
			t.Skip("folder permissions do not apply to this user")
		}
		p := NewPool(Config{ProfileRoot: t.TempDir()})
		t.Cleanup(func() {
			if err := p.Close(); err != nil {
				t.Error(err)
			}
		})
		host, err := os.Hostname()
		if err != nil {
			t.Fatal(err)
		}
		dirs := []string{p.ProfileDir(Profile{ProfileID: "a"}), p.ProfileDir(Profile{ProfileID: "b"})}
		slices.Sort(dirs)
		for _, dir := range dirs {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(host+"-2147483647", filepath.Join(dir, "SingletonLock")); err != nil {
				t.Fatal(err)
			}
		}
		unreadable, healthy := dirs[0], dirs[1]
		if err := os.Chmod(unreadable, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(unreadable, 0o700); err != nil {
				t.Error(err)
			}
		})
		if err := p.ReconcileSingletonLocks(t.Context()); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("ReconcileSingletonLocks() error = %v, want the unreadable folder", err)
		}
		if _, err := os.Lstat(filepath.Join(healthy, "SingletonLock")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stale lock of the healthy profile remains: %v", err)
		}
	})
}
