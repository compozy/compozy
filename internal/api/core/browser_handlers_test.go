package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type browserHandlerStub struct {
	BrowserService
	actor browser.Actor
}

func (s *browserHandlerStub) Execute(_ context.Context, a browser.Actor, _, id string, _ []byte) (any, error) {
	s.actor = a
	return browser.TabSnapshot{TabID: id}, nil
}

type clearProfileStub struct {
	BrowserService
	calls int
}

func (s *clearProfileStub) ProfileClear(
	_ context.Context,
	_ browser.Actor,
	id string,
	preview bool,
) (browser.ProfileClearResult, error) {
	s.calls++
	return browser.ProfileClearResult{ID: id, AffectedTabs: 2, Cleared: !preview}, nil
}

func TestBrowserHandlers(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the input lease flags on HTTP and UDS conflicts", func(t *testing.T) {
		t.Parallel()
		for _, effect := range []bool{false, true} {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			browserError(
				c,
				&browser.Error{
					Code:                   browser.ErrorCodeOperatorTyping,
					Retryable:              new(!effect),
					EffectMayHaveCommitted: &effect,
				},
			)
			var got browser.Error
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if w.Code != 409 || got.Code != browser.ErrorCodeOperatorTyping || got.Retryable == nil ||
				*got.Retryable == effect ||
				got.EffectMayHaveCommitted == nil ||
				*got.EffectMayHaveCommitted != effect {
				t.Fatal(got)
			}
		}
	})
	t.Run(
		"Should return the covered target and explicit flags through the shared HTTP and UDS handler",
		func(t *testing.T) {
			t.Parallel()
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			cover := &browser.TargetCover{Ref: "2:5", Role: "dialog", Name: "Preferences"}
			browserError(
				c,
				&browser.Error{
					Code:                   browser.ErrorCodeStaleRef,
					Phase:                  "execute",
					Cause:                  "target_covered",
					Cover:                  cover,
					Retryable:              new(true),
					EffectMayHaveCommitted: new(false),
				},
			)
			var e browser.Error
			if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
				t.Fatal(err)
			}
			if w.Code != 409 || e.Code != browser.ErrorCodeStaleRef || e.Phase != "execute" ||
				e.Cause != "target_covered" ||
				e.Cover == nil ||
				*e.Cover != *cover ||
				e.Retryable == nil ||
				!*e.Retryable ||
				e.EffectMayHaveCommitted == nil ||
				*e.EffectMayHaveCommitted {
				t.Fatal(e)
			}
		},
	)
	t.Run("Should preview profile data on GET and clear it only on POST", func(t *testing.T) {
		t.Parallel()
		h := NewBaseHandlers(&BaseHandlerConfig{TransportName: "httpapi"})
		stub := new(clearProfileStub)
		h.Browser = stub
		router := gin.New()
		const path = "/workspaces/:workspace_id/browser-profiles/:id/clear"
		router.GET(path+"-preview", h.BrowserOperation("profile-clear"))
		router.POST(path, h.BrowserOperation("profile-clear"))
		router.GET("/browser-profiles/:id/clear-preview", h.BrowserOperation("profile-clear"))
		router.POST("/browser-profiles/:id/clear", h.BrowserOperation("profile-clear"))
		const target = "/workspaces/ws/browser-profiles/work/clear"
		for i, tc := range []struct {
			method, path string
			cleared      bool
		}{
			{http.MethodGet, target + "-preview", false},
			{http.MethodPost, target, true},
			{http.MethodGet, "/browser-profiles/work/clear-preview", false},
			{http.MethodPost, "/browser-profiles/work/clear", true},
		} {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, http.NoBody))
			deprecation := rec.Header().Get("Deprecation")
			warning := rec.Header().Get("Warning")
			if i < 2 {
				want := "/api" + strings.TrimPrefix(tc.path, "/workspaces/ws")
				if deprecation != "true" || !strings.Contains(warning, want+" ") {
					t.Fatalf("deprecation headers for %s: %v", tc.path, rec.Header())
				}
			} else if deprecation != "" || warning != "" {
				t.Fatalf("unexpected deprecation headers for %s: %v", tc.path, rec.Header())
			}
			var result browser.ProfileClearResult
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != http.StatusOK ||
				result.ID != "work" || result.Cleared != tc.cleared || result.AffectedTabs != 2 || stub.calls != i+1 {
				t.Fatalf("%s %s returned %d, body %s, error %v", tc.method, tc.path, rec.Code, rec.Body, err)
			}
		}
	})
	t.Run("Should preserve the journal filters when the handler decodes the query", func(t *testing.T) {
		t.Parallel()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet,
			"/browser-journal?actor_kind=extension&outcome=failed&q=A%2BB+%26+C", nil)
		raw, err := browserInput(c)
		if err != nil {
			t.Fatal(err)
		}
		var req browser.JournalListRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatal(err)
		}
		if req.ActorKind != browser.ActorExtension || req.Outcome != "failed" || req.Q != "A+B & C" {
			t.Fatalf("Journal filters = %+v", req)
		}
	})
	t.Run("Should use the download ID from the path when the body names another file", func(t *testing.T) {
		t.Parallel()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Params = gin.Params{{Key: "download_id", Value: "selected"}}
		raw, err := browserPathInput(c, []byte(`{"download_id":"other"}`))
		if err != nil {
			t.Fatal(err)
		}
		var req browser.DownloadInfo
		if err := json.Unmarshal(raw, &req); err != nil || req.DownloadID != "selected" {
			t.Fatalf("Download selection = %s, error = %v", raw, err)
		}
	})
	t.Run("Should enforce app access with and without an Origin header", func(t *testing.T) {
		t.Parallel()
		h := NewBaseHandlers(&BaseHandlerConfig{TransportName: "httpapi"})
		stub := new(browserHandlerStub)
		h.Browser = stub
		router := gin.New()
		allowed := []string{"get", "list", "close", "bulk-close", "reopen", "reopen-latest", "update"}
		operations := slices.Concat(allowed, []string{
			"catalog-stream", "login-list", "find", "control", "evaluate", "install", "vault-put", "login-resolve",
			"profile-import", "runtime", "annotation-start", "relay-ticket",
			"journal-facets", "recent-visits", "downloads", "download-dismiss",
		})
		for _, op := range operations {
			router.POST("/workspaces/:workspace_id/browsers/:tab_id/"+op, h.BrowserOperation(op))
		}
		for _, origin := range []string{"", "https://client.example"} {
			for _, op := range operations {
				stub.actor = browser.Actor{}
				ctx := ContextWithAppToken(t.Context(), apptoken.Token{ID: "app-1"})
				req := httptest.NewRequestWithContext(ctx, "POST", "/workspaces/ws/browsers/tab/"+op, http.NoBody)
				req.Header.Set("Origin", origin)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if slices.Contains(allowed, op) {
					if rec.Code != 200 || !stub.actor.AppAllowed || stub.actor.Kind != browser.ActorApp ||
						stub.actor.IsOperator {
						t.Fatalf("app %s = %d %+v", op, rec.Code, stub.actor)
					}
				} else if rec.Code != 403 || stub.actor.ID != "" ||
					op == "install" && !strings.Contains(rec.Body.String(), "browser_operator_only") {
					t.Fatalf("%s = %d %s", op, rec.Code, rec.Body)
				}
			}
		}
	})
	t.Run("Should reject foreign stream origins before upgrade or ticket consumption", func(t *testing.T) {
		t.Parallel()
		h := NewBaseHandlers(&BaseHandlerConfig{TransportName: "httpapi"})
		h.Browser = new(browserHandlerStub)
		router := gin.New()
		router.GET("/stream", h.StreamBrowser)
		req := httptest.NewRequestWithContext(t.Context(), "GET", "http://127.0.0.1/stream", http.NoBody)
		req.Header.Set("Origin", "https://untrusted.example")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Fatalf("upgrade = %d", rec.Code)
		}
	})
}

func TestBrowserStream(t *testing.T) {
	t.Run("Should answer HTTP sign-in while a wheel waits for navigation", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) { testQueuedSignIn(t, false) })
	})
	t.Run("Should take control and answer HTTP sign-in while a wheel waits for agent navigation", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) { testQueuedSignIn(t, true) })
	})
	t.Run("Should keep the annotation stream open when a late pointer move arrives", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			moves := 0
			page := &probePage{mouse: func(p map[string]any) {
				if p["type"] == "mouseMoved" {
					moves++
				}
			}}
			m, actor, id := newProbeTab(t, page)
			ticket, err := m.MintAttachTicket(ctx, actor, browser.AttachBinding{
				ProfileID: actor.ProfileID, WorkspaceID: actor.WorkspaceID, TabID: id, Mode: browser.AttachOperate,
			})
			if err != nil {
				t.Fatal(err)
			}
			w := wire.NewFrameWindow(nil)
			stream, err := m.Attach(ctx, actor, id, ticket.Token, w)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := stream.Close(t.Context()); err != nil {
					t.Error(err)
				}
			}()
			q := newBrowserInputQueue(ctx)
			stop := q.start(ctx, stream, cancel)
			defer stop()
			send := func(data string) {
				t.Helper()
				if err := q.receive(stream, w, []byte(data), time.Now()); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
			}
			send(`{"type":"mouse","action":"mousePressed","button":"left","buttons":1,"x":20,"y":20}`)
			send(`{"type":"key","action":"rawKeyDown","key":"Shift","code":"ShiftLeft"}`)
			if !page.held.Load() || !page.shift.Load() {
				t.Fatal("The page did not receive both presses.")
			}
			var session browser.AnnotationSession
			start := make(chan error, 1)
			go func() {
				var startErr error
				session, startErr = m.StartAnnotation(ctx, actor, id)
				start <- startErr
			}()
			synctest.Wait()
			send(`{"type":"mouse","action":"mouseReleased","button":"left","buttons":0,"x":20,"y":20}`)
			if len(start) != 0 || page.held.Load() {
				t.Fatal("The annotation must wait for Shift after the mouse release.")
			}
			send(`{"type":"key","action":"keyUp","key":"Shift","code":"ShiftLeft"}`)
			if err := <-start; err != nil || page.shift.Load() {
				t.Fatal("The page must receive the key release before annotation.", err)
			}
			const move = `{"type":"mouse","action":"mouseMoved","x":20,"y":20}`
			send(move)
			tab, err := m.Get(ctx, actor, id)
			if err != nil || ctx.Err() != nil || !tab.Control.Annotating || moves != 0 {
				t.Fatalf("Late move during annotation: %v, stream = %v, moves = %d", err, ctx.Err(), moves)
			}
			if err := m.CancelAnnotation(ctx, actor, id, session.ID); err != nil {
				t.Fatal(err)
			}
			send(move)
			if moves != 1 {
				t.Fatalf("Moves after cancel = %d, want 1", moves)
			}
		})
	})
	t.Run("Should send a pointer exit only after the drag ends", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var events []map[string]any
		m, actor, id := newProbeTab(t, &probePage{mouse: func(args map[string]any) { events = append(events, args) }})
		ticket, err := m.MintAttachTicket(
			ctx,
			actor,
			browser.AttachBinding{
				ProfileID:   actor.ProfileID,
				WorkspaceID: actor.WorkspaceID,
				TabID:       id,
				Mode:        browser.AttachOperate,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		w := wire.NewFrameWindow(nil)
		s, err := m.Attach(ctx, actor, id, ticket.Token, w)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := s.Close(ctx); err != nil {
				t.Error(err)
			}
		}()
		q := newBrowserInputQueue(ctx)
		defer q.stop()
		for _, raw := range []string{
			`{"type":"take_control"}`,
			`{"type":"mouse","action":"mousePressed","button":"left","buttons":1,"x":20,"y":20}`,
			`{"type":"mouse","action":"mouseMoved","left":true,"button":"none","buttons":0,"x":22,"y":20}`,
			`{"type":"mouse","action":"mouseReleased","button":"left","buttons":0,"x":24,"y":20}`,
		} {
			if err := q.receive(s, w, []byte(raw), time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		for item, ok := q.next(); ok; item, ok = q.next() {
			if err := s.HandleOrdered(item.ctx, item.data, item.received); err != nil {
				t.Fatal(err)
			}
		}
		if len(events) != 3 || events[0]["type"] != "mousePressed" || events[1]["type"] != "mouseReleased" ||
			events[1]["x"] != float64(24) ||
			events[2]["type"] != "mouseMoved" ||
			events[2]["x"] != float64(-1) {
			t.Fatal(events)
		}
	})
	t.Run("Should fence held input on overflow and disconnect", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := &probePage{}
		m, actor, id := newProbeTab(t, page)
		ticket, err := m.MintAttachTicket(
			ctx,
			actor,
			browser.AttachBinding{
				ProfileID:   actor.ProfileID,
				WorkspaceID: actor.WorkspaceID,
				TabID:       id,
				Mode:        browser.AttachOperate,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		w := wire.NewFrameWindow(nil)
		s, err := m.Attach(ctx, actor, id, ticket.Token, w)
		if err != nil {
			t.Fatal(err)
		}
		press := func() {
			t.Helper()
			if err := s.Handle(
				ctx,
				[]byte(`{"type":"mouse","action":"mousePressed","button":"left","buttons":1}`),
			); err != nil ||
				!page.held.Load() {
				t.Fatal("No held input.", err)
			}
		}
		press()
		q := newBrowserInputQueue(ctx)
		defer func() { q.stop() }()
		for i := range 300 {
			delta := 100
			if i%2 != 0 {
				delta = -40
			}
			if err := q.receive(s, w, fmt.Appendf(nil, `{"type":"wheel","deltaY":%d}`, delta), time.Now()); err != nil {
				t.Fatal(err)
			}
			if len(q.items) > browser.MaxWaitingInputs {
				t.Fatal("Socket queue exceeded its limit.")
			}
		}
		item, ok := q.next()
		if !ok || item.data != nil {
			t.Fatal("Expected the release fence before new input.")
		}
		if err := q.dispatch(ctx, s, item); err != nil || page.held.Load() {
			t.Fatal("Overflow left the button down.", err)
		}
		press()
		q.stop()
		if err := s.Close(ctx); err != nil || page.held.Load() {
			t.Fatal("Disconnect left the button down.", err)
		}
	})
	t.Run("Should combine waiting wheel steps while Chromium handles the first step", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := &probePage{}
		m, actor, id := newProbeTab(t, page)
		ticket, err := m.MintAttachTicket(ctx, actor, browser.AttachBinding{
			ProfileID: actor.ProfileID, WorkspaceID: actor.WorkspaceID, TabID: id, Mode: browser.AttachOperate,
		})
		if err != nil {
			t.Fatal(err)
		}
		w := wire.NewFrameWindow(nil)
		s, err := m.Attach(ctx, actor, id, ticket.Token, w)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := s.Close(ctx); err != nil {
				t.Error(err)
			}
		}()
		q := newBrowserInputQueue(ctx)
		defer q.stop()
		for _, kind := range []string{"wheel", "passive_action"} {
			send := func(x, dy int) {
				t.Helper()
				const step = `{"type":%q,"action":"wheel","x":%d,"y":20,"deltaX":1,"deltaY":%d}`
				if err := q.receive(s, w, fmt.Appendf(nil, step, kind, x, dy), time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			var events []map[string]any
			page.mouse = func(args map[string]any) {
				events = append(events, args)
				if len(events) == 1 {
					for i := range 100 {
						send(i, 1)
					}
					send(100, -40)
				}
			}
			send(0, 10)
			for item, ok := q.next(); ok; item, ok = q.next() {
				if err := q.dispatch(ctx, s, item); err != nil {
					t.Fatal(err)
				}
			}
			if len(events) != 3 || events[0]["deltaY"] != float64(10) ||
				events[1]["deltaX"] != float64(100) || events[1]["deltaY"] != float64(100) ||
				events[1]["x"] != float64(99) || events[2]["deltaY"] != float64(-40) {
				t.Fatalf("%s dispatches = %v", kind, events)
			}
		}
	})
	t.Run("Should keep wheel changes in separate queue entries", func(t *testing.T) {
		t.Parallel()
		q := newBrowserInputQueue(t.Context())
		defer q.stop()
		for _, step := range []string{
			`{"type":"wheel","deltaX":1,"deltaY":2}`,
			`{"type":"wheel","deltaX":-1,"deltaY":2}`,
			`{"type":"wheel","deltaY":2,"buttons":1}`,
			`{"type":"wheel","deltaY":2,"buttons":1,"modifiers":2}`,
			`{"type":"wheel","deltaY":2,"buttons":1,"modifiers":2,"revision":0}`,
			`{"type":"wheel","deltaY":2,"buttons":1,"modifiers":2,"revision":1}`,
			`{"type":"wheel","deltaY":2,"buttons":1,"modifiers":2,"revision":1,"generation":1}`,
		} {
			if err := q.receive(nil, nil, []byte(step), time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if len(q.items) != 7 {
			t.Fatalf("Wheel boundaries left %d events", len(q.items))
		}
	})
	t.Run("Should merge only adjacent moves while acknowledgments bypass input", func(t *testing.T) {
		t.Parallel()
		q := newBrowserInputQueue(t.Context())
		defer func() { q.stop() }()
		w := wire.NewFrameWindow(nil)
		now := time.Now()
		for range 6 {
			if err := w.Probe(); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := w.Flush(now); err != nil || w.CanCapture(now) {
			t.Fatal("Expected a full window.", err)
		}
		send := func(raw string) {
			t.Helper()
			if err := q.receive(nil, w, []byte(raw), now); err != nil {
				t.Fatal(err)
			}
		}
		for i := range 200 {
			send(string(fmt.Appendf(nil, `{"type":"mouse","action":"mouseMoved","x":%d}`, i)))
		}
		send(`{"type":"ack"}`)
		if len(q.items) != 1 || !bytes.Contains(q.items[0].data, []byte("199")) || !w.CanCapture(now) {
			t.Fatal("A move or an ACK waited behind input.")
		}
		for _, raw := range []string{`{"type":"mouse","action":"mousePressed"}`, `{"type":"mouse","action":"mouseMoved","buttons":1}`, `{"type":"mouse","action":"mouseMoved","buttons":2}`, `{"type":"mouse","action":"mouseReleased"}`, `{"type":"wheel","deltaY":100}`, `{"type":"wheel","deltaY":-40}`} {
			send(raw)
		}
		if len(q.items) != 7 || !bytes.Contains(q.items[6].data, []byte("-40")) {
			t.Fatal("The queue lost an input boundary.")
		}
		alternate := func(n int) {
			for i := range n {
				if i%2 == 0 {
					send(`{"type":"wheel","deltaY":1}`)
				} else {
					send(`{"type":"wheel","deltaY":-1}`)
				}
			}
		}
		alternate(250)
		if len(q.items) != 256 || q.items[0].move {
			t.Fatal("The oldest move survived overflow.")
		}
		old := q.work
		alternate(300)
		if old.Err() == nil || len(q.items) > 256 || q.items[0].data != nil {
			t.Fatal("Overflow did not fence the worker.")
		}
	})
	t.Parallel()
	t.Run("Should keep the owner and stream after a failed handover upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, owner, id := newProbeTab(t, &probePage{frame: probeJPEG(t, 8, 0)})
		before, err := m.SetControl(ctx, owner, id, browser.ControlTake)
		if err != nil {
			t.Fatal(err)
		}
		ticket, err := m.MintAttachTicket(ctx, owner, browser.AttachBinding{
			WorkspaceID: owner.WorkspaceID, ProfileID: owner.ProfileID, TabID: id, Mode: browser.AttachOperate,
		})
		if err != nil {
			t.Fatal(err)
		}
		first := dialProbeSocket(t, m, owner, id, ticket.Token)
		if err := first.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var control browser.ControlState
		if err := first.ReadJSON(&control); err != nil || control != before {
			t.Fatalf("Initial control = %+v, error = %v", control, err)
		}
		result, err := m.Execute(ctx, owner, "attach-ticket", id, []byte(`{"mode":"operate","takeover":true}`))
		if err != nil {
			t.Fatal(err)
		}
		h := NewBaseHandlers(nil)
		h.Browser = m
		router := gin.New()
		router.GET("/:workspace_id/:tab_id", h.StreamBrowser)
		rec := httptest.NewRecorder()
		url := "/ws/" + id + "?ticket=" + result.(browser.TicketResult).Ticket
		router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("Invalid upgrade returned %d.", rec.Code)
		}
		tab, err := m.Get(ctx, owner, id)
		if err != nil || tab.Control != before {
			t.Fatalf("Control after failure = %+v, error = %v", tab.Control, err)
		}
		if err := first.WriteMessage(websocket.TextMessage, []byte(`{"type":"probe"}`)); err != nil {
			t.Fatal(err)
		}
		for {
			kind, data, err := first.ReadMessage()
			if err != nil {
				t.Fatal(err)
			}
			if kind == websocket.BinaryMessage && len(data) == 0 {
				break
			}
		}
	})
	t.Run("Should tell the previous window why its WebSocket closed", func(t *testing.T) {
		t.Parallel()
		m, owner, id := newProbeTab(t, &probePage{frame: probeJPEG(t, 8, 0)})
		connect := func(body string) *websocket.Conn {
			t.Helper()
			result, err := m.Execute(t.Context(), owner, "attach-ticket", id, []byte(body))
			if err != nil {
				t.Fatal(err)
			}
			return dialProbeSocket(t, m, owner, id, result.(browser.TicketResult).Ticket)
		}
		first := connect(`{"mode":"operate"}`)
		if err := first.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := first.ReadMessage(); err != nil {
			t.Fatal(err)
		}
		connect(`{"mode":"operate","takeover":true}`)
		for {
			_, _, err := first.ReadMessage()
			if err == nil {
				continue
			}
			closed, ok := errors.AsType[*websocket.CloseError](err)
			if !ok || closed.Code != websocket.CloseNormalClosure ||
				closed.Text != string(browser.ErrorCodeTabShownElsewhere) {
				t.Fatalf("Unexpected browser handover close: %v", err)
			}
			break
		}
	})
	t.Run("Should use current remote caps for each viewer and fail closed on a settings error", func(t *testing.T) {
		t.Parallel()
		h := NewBaseHandlers(nil)
		h.Config.Browser.Remote = config.DefaultBrowserConfig().Remote
		settings := &activeProviderSettings{}
		h.Settings = settings
		for _, want := range []config.BrowserRemoteConfig{
			{Enabled: true, MaxWidth: 800, MaxQuality: 50, MaxFPS: 8},
			{Enabled: false, MaxWidth: 640, MaxQuality: 40, MaxFPS: 4},
		} {
			settings.config.Browser.Remote = want
			got, err := h.browserRemoteLimits(t.Context())
			if err != nil || got != want {
				t.Fatalf("remote limits = %+v, %v, want %+v", got, err, want)
			}
		}
		settings.err = errors.New("active settings unavailable")
		got, err := h.browserRemoteLimits(t.Context())
		if !errors.Is(err, settings.err) || got.Enabled {
			t.Fatalf("settings failure returned %+v, %v", got, err)
		}
	})
	t.Run("Should keep a moving picture sharp and stop the cast while hidden", func(t *testing.T) {
		t.Parallel()
		page := &probePage{
			frame: probeJPEG(t, 8, 0), events: make(chan browser.CDPEvent, 1), stopped: make(chan struct{}, 2),
		}
		conn := openProbeSocket(t, page)
		if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		send := func(message string) {
			t.Helper()
			if err := conn.WriteMessage(websocket.TextMessage, []byte(message)); err != nil {
				t.Fatal(err)
			}
		}
		read := func(width int) {
			t.Helper()
			for {
				kind, data, err := conn.ReadMessage()
				if err != nil {
					t.Fatal(err)
				}
				if kind != websocket.BinaryMessage {
					continue
				}
				send(`{"type":"ack"}`)
				if len(data) == 0 {
					continue
				}
				cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
				if err != nil || cfg.Width != width {
					t.Fatalf("width = %d, want %d, %v", cfg.Width, width, err)
				}
				return
			}
		}
		read(8)
		send(`{"type":"frame_cap","max_fps":1}`)
		read(8)
		page.events <- browser.CDPEvent{Method: "Page.screencastFrame", Params: probeJPEG(t, 24, 1)}
		read(24)
		if page.shots.Load() != 2 {
			t.Fatal("A moving picture caused an extra screenshot.")
		}
		send(`{"type":"pause"}`)
		select {
		case <-page.stopped:
		case <-time.After(3 * time.Second):
			t.Fatal("the last hidden pane did not stop the screencast")
		}
		if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatal(err)
		}
		send(`{"type":"resume"}`)
		read(8)
		if page.starts.Load() != 2 || page.shots.Load() != 3 {
			t.Fatal("resume did not start one fresh capture")
		}
	})
	t.Run("Should send empty probe frames with a JPEG in flight and keep the socket open", func(t *testing.T) {
		t.Parallel()
		page := &probePage{frame: probeJPEG(t, 8, 0)}
		conn := openProbeSocket(t, page)
		deadline := time.Now().Add(5 * time.Second)
		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		if err := conn.SetWriteDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"control", "viewport"} {
			kind, data, err := conn.ReadMessage()
			var msg struct{ Type string }
			if err != nil || kind != websocket.TextMessage || json.Unmarshal(data, &msg) != nil || msg.Type != want {
				t.Fatalf("expected %s before any frame, got %s, %v", want, msg.Type, err)
			}
		}
		// Leave the initial probe and JPEG in flight while the viewer pauses.
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				t.Fatal(err)
			}
			if kind == websocket.BinaryMessage && len(data) > 0 {
				break
			}
		}
		for _, msg := range []string{`{"type":"pause"}`, `{"type":"frame_cap","max_fps":1}`} {
			if err := conn.WriteMessage(websocket.TextMessage, []byte(msg)); err != nil {
				t.Fatal(err)
			}
		}
		invalid := []byte(`{"type":"display","css_width":640,"css_height":480,"dpr":0}`)
		if err := conn.WriteMessage(websocket.TextMessage, invalid); err != nil {
			t.Fatal(err)
		}
		kind, data, err := conn.ReadMessage()
		var reply struct{ Type, Code string }
		if err != nil || kind != websocket.TextMessage || json.Unmarshal(data, &reply) != nil ||
			reply.Type != "error" || reply.Code != "invalid_request" {
			t.Fatalf("display reply = %s, error = %v", data, err)
		}
		for range 2 {
			if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"probe"}`)); err != nil {
				t.Fatal(err)
			}
			kind, data, err := conn.ReadMessage()
			if err != nil || kind != websocket.BinaryMessage || len(data) != 0 {
				t.Fatalf("probe type = %d, bytes = %d, error = %v", kind, len(data), err)
			}
		}
		if got := page.shots.Load(); got != 1 {
			t.Fatalf("captures while paused or out of credit: %d", got)
		}
	})
}

func testQueuedSignIn(t *testing.T, takeover bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	page := &probePage{pageEvents: make(chan browser.CDPEvent, 2), auth: make(chan string)}
	m, operator, id := newProbeTab(t, page)
	operator.IsOperator = true
	owner := operator
	if takeover {
		owner.Kind, owner.ID, owner.IsOperator = browser.ActorAgent, "agent", false
		owner.RunID, owner.RunGeneration = "run", 1
	}
	if _, err := m.SetControl(ctx, owner, id, browser.ControlTake); err != nil {
		t.Fatal(err)
	}
	ticket, err := m.MintAttachTicket(ctx, operator, browser.AttachBinding{
		ProfileID: operator.ProfileID, WorkspaceID: operator.WorkspaceID, TabID: id, Mode: browser.AttachOperate,
	})
	if err != nil {
		t.Fatal(err)
	}
	w := wire.NewFrameWindow(nil)
	s, err := m.Attach(ctx, operator, id, ticket.Token, w)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	q := newBrowserInputQueue(ctx)
	stop := q.start(ctx, s, cancel)
	defer stop()
	navigation := make(chan error, 1)
	go func() {
		_, err := m.Navigate(ctx, owner, id, browser.NavigateRequest{Reload: true, Readiness: "none"})
		navigation <- err
	}()
	synctest.Wait()
	page.pageEvents <- browser.CDPEvent{Method: "Fetch.authRequired", Params: []byte(`{"requestId":"challenge"}`)}
	synctest.Wait()
	tab, err := m.Get(ctx, operator, id)
	if err != nil || !tab.Loading || tab.PendingDialog == nil {
		t.Fatal("Expected sign-in during navigation.", err)
	}
	send := func(raw string) {
		t.Helper()
		if err := q.receive(s, w, []byte(raw), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"type":"wheel","deltaY":100}`)
	synctest.Wait()
	if !q.active || len(q.items) != 0 {
		t.Fatal("The wheel did not wait for navigation.")
	}
	if takeover {
		send(`{"type":"take_control"}`)
	}
	dialog := tab.PendingDialog
	const answer = `{"type":"dialog","dialog_id":%q,"document_gen":%d,"accept":true,"username":"user","password":"pass"}`
	send(fmt.Sprintf(answer, dialog.DialogID, dialog.DocumentGen))
	synctest.Wait()
	checkBlockedSignIn(t, w, send, page.auth)
	page.pageEvents <- browser.CDPEvent{
		Method: "Page.frameNavigated",
		Params: []byte(`{"frame":{"id":"main","loaderId":"next","url":"https://example.test/"}}`),
	}
	synctest.Wait()
	select {
	case err := <-navigation:
		if takeover && !errors.Is(err, &browser.Error{Code: browser.ErrorCodeControlLost}) || !takeover && err != nil {
			t.Fatal("Unexpected navigation result.", err)
		}
	default:
		t.Fatal("Navigation did not finish after sign-in.")
	}
	if ctx.Err() != nil || q.active || q.answering {
		t.Fatal("The input workers did not resume.", ctx.Err())
	}
}

func checkBlockedSignIn(t *testing.T, w *wire.FrameWindow, send func(string), auth <-chan string) {
	t.Helper()
	for range 6 {
		send(`{"type":"probe"}`)
	}
	now := time.Now()
	if _, err := w.Flush(now); err != nil || w.CanCapture(now) {
		t.Fatal("Expected a full frame window.", err)
	}
	send(`{"type":"dialog","dialog_id":"old","document_gen":1,"accept":false}`)
	send(`{"type":"ack"}`)
	synctest.Wait()
	if !w.CanCapture(now) {
		t.Fatal("The pending sign-in blocked the acknowledgment.")
	}
	if notices, err := w.Flush(now); err != nil || len(notices) != 0 {
		t.Fatal("The stale answer overtook the first answer.", err)
	}
	select {
	case request := <-auth:
		if request != "challenge" {
			t.Fatal("Wrong sign-in request.", request)
		}
	default:
		t.Fatal("The sign-in answer waited behind the wheel.")
	}
	synctest.Wait()
	notices, err := w.Flush(now)
	if err != nil || !slices.ContainsFunc(notices, func(m wire.Message) bool {
		return bytes.Contains(m.Data, []byte(browser.ErrorCodeStaleRef))
	}) {
		t.Fatal("The stream did not reject the stale answer after sign-in.", err)
	}
}

type probePage struct {
	pageEvents          chan browser.CDPEvent
	auth                chan string
	held, shift         atomic.Bool
	mouse               func(map[string]any)
	shots, starts, acks atomic.Int32
	stopped             chan struct{}
	browser.PageDriver
	frame         []byte
	events        chan browser.CDPEvent
	subscriptions int
}

func (*probePage) DriverGeneration() uint64                      { return 1 }
func (p *probePage) FenceTakeover(context.Context, uint64) error { p.held.Store(false); return nil }
func (p *probePage) SubscribeEvents(context.Context) (<-chan browser.CDPEvent, error) {
	p.subscriptions++
	if p.subscriptions == 1 {
		return p.pageEvents, nil
	}
	return p.events, nil
}
func (*probePage) Close(context.Context) error { return nil }
func (p *probePage) Call(ctx context.Context, _ string, _ uint64, method string, params any, result any) error {
	switch method {
	case "Fetch.continueWithAuth":
		select {
		case p.auth <- params.(map[string]any)["requestId"].(string):
		case <-ctx.Done():
			return ctx.Err()
		}
	case "Input.dispatchKeyEvent":
		key := params.(map[string]any)
		if key["code"] == "ShiftLeft" {
			p.shift.Store(key["type"] != "keyUp")
		}
	case "Input.dispatchMouseEvent":
		switch params.(map[string]any)["type"] {
		case "mousePressed":
			p.held.Store(true)
		case "mouseReleased":
			p.held.Store(false)
		}
		if p.mouse != nil {
			p.mouse(params.(map[string]any))
		}
	case "Page.startScreencast":
		p.starts.Add(1)
	case "Page.screencastFrameAck":
		p.acks.Add(1)
	case "Page.stopScreencast":
		if p.stopped != nil {
			p.stopped <- struct{}{}
		}
	case "Page.captureScreenshot":
		p.shots.Add(1)
		return json.Unmarshal(p.frame, result)
	}
	return nil
}

func probeJPEG(t *testing.T, width, session int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, 8)), nil); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(struct {
		Data    []byte `json:"data"`
		Session int    `json:"sessionId,omitempty"`
	}{Data: buf.Bytes(), Session: session})
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func newProbeTab(t *testing.T, page *probePage) (*browser.Manager, browser.Actor, string) {
	t.Helper()
	m := browser.NewService(&browser.ServiceConfig{
		OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) { return page, nil },
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancel()
		if err := m.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	owner := browser.Actor{
		Kind: browser.ActorHuman, ID: "operator", ProfileID: store.DefaultProfileID, WorkspaceID: "ws",
	}
	tab, err := m.Open(t.Context(), owner, browser.OpenRequest{Ephemeral: true})
	if err != nil {
		t.Fatal(err)
	}
	return m, owner, tab.TabID
}

func openProbeSocket(t *testing.T, page *probePage) *websocket.Conn {
	t.Helper()
	m, app, id := newProbeTab(t, page)
	app.Kind, app.ID, app.AppAllowed = browser.ActorApp, "probe-client", true
	ticket, err := m.MintAttachTicket(t.Context(), app, browser.AttachBinding{
		WorkspaceID: app.WorkspaceID, ProfileID: app.ProfileID, TabID: id, Mode: browser.AttachRead,
	})
	if err != nil {
		t.Fatal(err)
	}
	return dialProbeSocket(t, m, app, id, ticket.Token)
}

func dialProbeSocket(t *testing.T, m *browser.Manager, actor browser.Actor, id, ticket string) *websocket.Conn {
	t.Helper()
	h := NewBaseHandlers(nil)
	h.Browser = m
	router := gin.New()
	done := make(chan struct{})
	router.GET("/:workspace_id/:tab_id", func(c *gin.Context) {
		defer close(done)
		if actor.Kind == browser.ActorApp {
			ctx := ContextWithAppToken(c.Request.Context(), apptoken.Token{ID: actor.ID})
			c.Request = c.Request.WithContext(ctx)
		}
		h.StreamBrowser(c)
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws/" + id + "?ticket=" + ticket
	conn, resp, err := websocket.DefaultDialer.DialContext(t.Context(), url, nil)
	if resp != nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("The stream did not close.")
		}
	})
	return conn
}

func TestBrowserCatalogFrames(t *testing.T) {
	t.Parallel()
	t.Run("Should keep an empty previous home and omit the reveal id and page data", func(t *testing.T) {
		t.Parallel()
		event := browser.CatalogEvent{
			Kind: "upserted", ProfileID: "p", WorkspaceID: "ws", TabID: "tab", HomeSessionID: "session",
			EventID: "id", Cursor: browser.CatalogCursor{Epoch: "epoch", Seq: 1}, HomeChanged: true,
		}
		move := browserCatalogMessage(event)
		event.Reveal = &browser.RevealEvent{TurnAge: 41200 * time.Millisecond, ExpiresIn: 10 * time.Second}
		reveal := browserCatalogMessage(event)
		for _, frame := range []SSEMessage{move, reveal} {
			raw, err := json.Marshal(frame.Data)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			if fields["url"] != nil || fields["title"] != nil || fields["tab_id"] != "tab" {
				t.Fatal(fields)
			}
			switch frame.Name {
			case "browser_catalog_changed":
				if frame.ID != "id" || fields["previous_home_session_id"] != "" || fields["kind"] != "upserted" {
					t.Fatal(frame)
				}
			case "browser_reveal":
				if frame.ID != "" || fields["turn_age_ms"] != float64(41200) ||
					fields["expires_in_ms"] != float64(10000) ||
					fields["catalog"] != nil {
					t.Fatal(frame)
				}
			default:
				t.Fatal(frame)
			}
		}
	})
}

func TestBrowserWaitControlAvailable(t *testing.T) {
	t.Parallel()
	for _, transport := range []string{"httpapi", "udsapi"} {
		t.Run(transport, func(t *testing.T) {
			t.Parallel()
			m, _, id := newProbeTab(t, &probePage{})
			h := NewBaseHandlers(&BaseHandlerConfig{TransportName: transport})
			h.Browser = m
			router := gin.New()
			router.POST("/workspaces/:workspace_id/browsers/:tab_id/wait", h.BrowserOperation("wait"))
			path := "/workspaces/ws/browsers/" + id + "/wait"
			for _, tc := range []struct {
				payload string
				status  int
			}{
				{`{"control_available":true,"timeout_ms":100}`, http.StatusOK},
				{`{"control_available":true,"text":"hello"}`, http.StatusBadRequest},
			} {
				rec := httptest.NewRecorder()
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(tc.payload))
				req.Header.Set("Content-Type", "application/json")
				router.ServeHTTP(rec, req)
				if rec.Code != tc.status {
					t.Fatalf("Wait status = %d, body = %s", rec.Code, rec.Body)
				}
				if tc.status != http.StatusOK {
					continue
				}
				var result browser.WaitResult
				if err := json.Unmarshal(
					rec.Body.Bytes(),
					&result,
				); err != nil || result.TabID != id || !result.Matched ||
					result.Condition != "control_available" {
					t.Fatalf("Wait result = %+v, error = %v", result, err)
				}
			}
		})
	}
}
