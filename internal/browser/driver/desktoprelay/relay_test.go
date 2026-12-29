package desktoprelay

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/cdp"
)

type testSocket struct {
	frames chan Envelope
	closed bool
}

func (s *testSocket) Send(ctx context.Context, line []byte) error {
	if line[len(line)-1] != '\n' {
		return errors.New("missing newline")
	}
	var e Envelope
	if err := json.Unmarshal(line, &e); err != nil {
		return err
	}
	select {
	case s.frames <- e:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *testSocket) Close() error { s.closed = true; return nil }
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func send(t *testing.T, r *Relay, e *Envelope) error {
	t.Helper()
	raw, err := json.Marshal(e)
	must(t, err)
	return r.Handle(t.Context(), raw)
}
func connect(t *testing.T, h *Hub) (*Relay, *testSocket) {
	t.Helper()
	s := &testSocket{frames: make(chan Envelope, 24)}
	policy := Policy{Version: 1, Hooks: []browser.NavigationHook{{Timeout: time.Second, Required: true}}}
	r, err := h.Connect(
		t.Context(),
		"p",
		"client",
		false,
		s,
		Callbacks{Guard: func(context.Context, *Envelope) error { return nil }},
		policy,
		nil,
	)
	must(t, err)
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	e := <-s.frames
	if e.Type != "nav_guard_policy" || e.TimeoutMS != 2000 || e.Required == nil || !*e.Required {
		t.Fatal(e)
	}
	return r, s
}
func attach(t *testing.T, r *Relay, s *testSocket) *Driver {
	t.Helper()
	must(t, r.Register(TabBinding{"tab", "jar", 7, 1}, false))
	must(t, send(t, r, &Envelope{Type: "authorize_tab_req", TabID: "tab", ProductWCID: 7}))
	a := <-s.frames
	must(
		t,
		send(t, r, &Envelope{Type: "attached", TabID: "tab", DriverGen: 1, GuestWCID: 8, AttachNonce: a.AttachNonce}),
	)
	d, err := r.Driver("tab")
	must(t, err)
	return d
}

func TestRelay(t *testing.T) {
	t.Parallel()
	t.Run("Should bound a desktop checkpoint and keep the relay reader available", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			r, s := connect(t, &Hub{})
			r.callbacks.Checkpoint = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
			req := Envelope{Type: "cookie_checkpoint_req", RequestID: "quit"}
			if err := send(t, r, &req); !errors.Is(err, &browser.Error{Code: browser.ErrorCodePermissionDenied}) {
				t.Fatalf("An old connection requested a checkpoint: %v", err)
			}
			r.callbacks.Capabilities = []string{"cookie_checkpoint"}
			must(t, send(t, r, &req))
			synctest.Wait()
			if len(s.frames) != 0 {
				t.Fatal("The relay answered before the deadline.")
			}
			reply := <-s.frames
			if reply.Type != "cookie_checkpoint_res" || reply.RequestID != req.RequestID || reply.OK == nil ||
				*reply.OK {
				t.Fatal("The app did not receive a checkpoint failure.")
			}
		})
	})
	t.Run("Should wait for the guest debugger before the cookie export", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			r, s := connect(t, &Hub{})
			d := attach(t, r, s)
			event := Envelope{Type: "devtools", TabID: "tab", DriverGen: 1, Open: new(true)}
			must(t, send(t, r, &event))
			if err := d.CloseDevTools(t.Context()); err == nil || len(s.frames) != 0 {
				t.Fatal("The old app received close_devtools")
			}
			r.callbacks.Capabilities = []string{CapabilityPageDialogs}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if err := d.CloseDevTools(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			if e := <-s.frames; e.Type != "close_devtools" || e.TabID != "tab" || e.DriverGen != 1 {
				t.Fatal(e)
			}
			done := make(chan error, 1)
			go func() { done <- d.CloseDevTools(t.Context()) }()
			<-s.frames
			must(t, send(t, r, &event))
			synctest.Wait()
			select {
			case err := <-done:
				t.Fatalf("The wait ended while DevTools was open: %v", err)
			default:
			}
			event.Open = new(false)
			must(t, send(t, r, &event))
			must(t, <-done)
			must(t, d.CloseDevTools(t.Context()))
			if len(s.frames) != 0 {
				t.Fatal("The app received another request after the debugger returned")
			}
		})
	})
	t.Run("Should await the matching native close only with page dialogs", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		d := attach(t, r, s)
		closed := make(chan struct{})
		if err := d.RequestPageClose(t.Context(), closed); err == nil || len(s.frames) != 0 {
			t.Fatal("The old app received close_page")
		}
		r.callbacks.Capabilities = []string{CapabilityPageDialogs}
		must(t, d.RequestPageClose(t.Context(), closed))
		if e := <-s.frames; e.Type != "close_page" || e.TabID != "tab" || e.DriverGen != 1 {
			t.Fatal(e)
		}
		d.CancelPageClose()
		next := make(chan struct{})
		must(t, d.RequestPageClose(t.Context(), next))
		<-s.frames
		must(t, send(t, r, &Envelope{Type: "detached", TabID: "tab", DriverGen: 1, Reason: "closed"}))
		select {
		case <-next:
		default:
			t.Fatal("The close did not complete")
		}
		select {
		case <-closed:
			t.Fatal("The app completed a canceled close")
		default:
		}
		// The last viewer drops control before the manager releases the shell stage.
		err := d.FenceTakeover(t.Context(), 2)
		if !errors.Is(err, &browser.Error{Code: browser.ErrorCodeControlLost}) || len(s.frames) != 0 {
			t.Fatalf("Drain after the guest closed = %v, frames = %d", err, len(s.frames))
		}
		must(t, d.Close(t.Context()))
		must(t, d.Close(t.Context()))
		if !d.PageClosed() || len(s.frames) != 1 {
			t.Fatal("The shell must receive one release")
		}
		if frame := <-s.frames; frame.Type != envelopeRelease || frame.TabID != "tab" || frame.DriverGen != 1 {
			t.Fatal(frame)
		}
	})
	t.Run("Should require the matching certificate answer and flag a lost reply", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		d := attach(t, r, s)
		key := browser.TrustedCertificate{
			TabID:       "tab",
			Origin:      "https://localhost",
			ErrorCode:   "net::ERR_CERT_AUTHORITY_INVALID",
			Fingerprint: "fixture",
		}
		done := make(chan error, 1)
		for _, lostAnswer := range []bool{false, true} {
			go func() { done <- d.TrustCertificate(t.Context(), "app-id", key) }()
			req := <-s.frames
			if req.Type != CertificateTrustRequest || req.ChallengeID != "app-id" || req.Origin != key.Origin ||
				req.Fingerprint != key.Fingerprint ||
				req.ErrorCode != key.ErrorCode {
				t.Fatal(req)
			}
			if lostAnswer {
				must(t, r.Close())
				e, ok := errors.AsType[*browser.Error](<-done)
				if !ok || e.Code != browser.ErrorCodeDesktopUnavailable || e.EffectMayHaveCommitted == nil ||
					!*e.EffectMayHaveCommitted {
					t.Fatal(e)
				}
				return
			}
			reply := Envelope{
				TabID:     req.TabID,
				DriverGen: req.DriverGen,
				RequestID: req.RequestID,
				Type:      envelopeCDPReply,
				OK:        new(true),
			}
			if err := send(t, r, &reply); err == nil {
				t.Fatal("CDP reply completed a trust decision")
			}
			reply.Type = CertificateTrustResponse
			must(t, send(t, r, &reply))
			must(t, <-done)
		}
	})
	t.Run("Should isolate a slow destination check and deny its late success", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			r, s := connect(t, &Hub{})
			attach(t, r, s)
			must(t, r.Register(TabBinding{"other", "jar", 7, 1}, false))
			must(t, send(t, r, &Envelope{Type: "authorize_tab_req", TabID: "other", ProductWCID: 7}))
			grant := <-s.frames
			grant.Type, grant.GuestWCID = "attached", 9
			must(t, send(t, r, &grant))
			r.callbacks.Preflight = func(ctx context.Context, e *Envelope) error {
				if e.TabID == "tab" {
					<-ctx.Done()
				}
				return nil
			}
			start := time.Now()
			for _, tab := range []string{"tab", "other"} {
				must(
					t,
					send(
						t,
						r,
						&Envelope{Type: "nav_guard_req", TabID: tab, DriverGen: 1, RequestID: tab, PolicyVersion: 1},
					),
				)
				synctest.Wait()
			}
			if f := <-s.frames; f.TabID != "other" || f.Allow == nil || !*f.Allow || time.Since(start) != 0 {
				t.Fatal(f)
			}
			if f := <-s.frames; f.TabID != "tab" || f.Allow == nil || *f.Allow ||
				time.Since(start) != preflightTimeout {
				t.Fatal(f)
			}
		})
	})
	t.Run("Should deny excess guard requests without disconnecting the relay", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			r, s := connect(t, &Hub{})
			attach(t, r, s)
			r.callbacks.Preflight = func(ctx context.Context, _ *Envelope) error { <-ctx.Done(); return ctx.Err() }
			req := Envelope{Type: "nav_guard_req", TabID: "tab", DriverGen: 1, RequestID: "active", PolicyVersion: 1}
			must(t, send(t, r, &req))
			for i := range maxWaitingGuards {
				req.RequestID = strconv.Itoa(i)
				must(t, send(t, r, &req))
			}
			req.RequestID = "excess"
			must(t, send(t, r, &req))
			if f := <-s.frames; f.RequestID != "excess" || f.Allow == nil || *f.Allow || s.closed {
				t.Fatal(f)
			}
			if _, err := r.Driver("tab"); err != nil {
				t.Fatal(err)
			}
			must(t, r.Close())
		})
	})
	t.Run("Should send saved entries only in a negotiated restore after attach", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		p := &browser.PagePosition{Entries: []browser.HistoryEntry{{URL: "https://example.test"}}, ScrollY: 800}
		d := attach(t, r, s)
		if err := d.RestorePage(t.Context(), p); err == nil || len(s.frames) != 0 {
			t.Fatal("Restore requires page_position")
		}
		must(t, r.Register(TabBinding{"old", "jar", 7, 1}, true))
		must(t, send(t, r, &Envelope{Type: "authorize_tab_req", TabID: "old", ProductWCID: 7}))
		if old := <-s.frames; old.Restores || old.Position != nil {
			t.Fatal("The old app received a restore hint")
		}
		r.callbacks.Capabilities = []string{CapabilityPagePosition}
		must(t, r.Register(TabBinding{TabID: "new", Partition: "jar", ProductWCID: 7, DriverGen: 2}, true))
		must(t, send(t, r, &Envelope{Type: "authorize_tab_req", TabID: "new", ProductWCID: 7}))
		grant := <-s.frames
		if !grant.Restores || grant.Position != nil {
			t.Fatal("The grant must not start navigation")
		}
		grant.Type, grant.GuestWCID = "attached", 9
		must(t, send(t, r, &grant))
		current, err := r.Driver("new")
		must(t, err)
		must(t, current.RestorePage(t.Context(), p))
		frame := <-s.frames
		if frame.Type != RestorePageRequest || frame.TabID != "new" || frame.DriverGen != 2 ||
			!reflect.DeepEqual(frame.Position, p) {
			t.Fatal(frame)
		}
	})

	t.Run("Should distinguish the inactive guest from other command failures", func(t *testing.T) {
		t.Parallel()
		for _, code := range []string{"browser_page_inactive", "Browser command failed."} {
			r, s := connect(t, &Hub{})
			driver := attach(t, r, s)
			done := make(chan error, 1)
			go func() { done <- driver.Call(t.Context(), "", 1, "Page.stopLoading", nil, nil) }()
			frame := <-s.frames
			frame.Type = envelopeCDPReply
			frame.Error = json.RawMessage(strconv.Quote(code))
			must(t, send(t, r, &frame))
			if err := <-done; err == nil || err.Error() != "desktop CDP call failed" ||
				errors.Is(err, cdp.ErrInactivePage) != (code == "browser_page_inactive") {
				t.Fatalf("Unexpected desktop refusal for %s: %v", code, err)
			}
		}
	})
	t.Run("Should use the original CDP path without negotiated capabilities", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		driver := attach(t, r, s)
		events, err := driver.SubscribeEvents(t.Context())
		must(t, err)
		err = send(t, r, &Envelope{Type: envelopeCDPEvent, TabID: "tab", DriverGen: 1, Method: "Fetch.authRequired"})
		if !errors.Is(err, ErrStaleGuest) || len(events) != 0 {
			t.Fatal("An unnegotiated sign-in reached the page.")
		}
		done := make(chan error, 1)
		go func() {
			done <- driver.WithInputLease(t.Context(), 1, func(ctx context.Context) error {
				return driver.Call(ctx, "", 1, "Input.insertText", nil, nil)
			})
		}()
		frame := <-s.frames
		if frame.Type != "cdp_call" {
			t.Fatal(frame.Type)
		}
		frame.Type = envelopeCDPReply
		must(t, send(t, r, &frame))
		must(t, <-done)
		if len(s.frames) != 0 || s.closed {
			t.Fatal("The old app received an extra message or lost its relay.")
		}
	})
	t.Run("Should stop input before dispatch or between commands when the lease ends", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, first string
			code        browser.ErrorCode
		}{
			{"refusal", "", browser.ErrorCodeOperatorTyping},
			{"fill", "Runtime.evaluate", browser.ErrorCodeOperatorTyping},
			{"press", "Input.dispatchKeyEvent", browser.ErrorCodeOperatorTyping},
			{"expiry", "Input.dispatchKeyEvent", browser.ErrorCodeTimeout},
		} {
			t.Run(tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					r, s := connect(t, &Hub{})
					r.callbacks.Capabilities = []string{CapabilityInputLease}
					driver := attach(t, r, s)
					done := make(chan error, 1)
					go func() {
						done <- driver.WithInputLease(t.Context(), 1, func(ctx context.Context) error {
							if err := driver.Call(ctx, "", 1, tc.first, nil, nil); err != nil {
								return err
							}
							<-ctx.Done()
							return driver.Call(ctx, "", 1, "Input.insertText", nil, nil)
						})
					}()
					request := <-s.frames
					if request.Type != InputLeaseRequest || request.RequestID == "" || request.LeaseTimeoutMS <= 0 {
						t.Fatal(request)
					}
					granted := tc.first != ""
					request.Type, request.OK = InputLeaseResponse, &granted
					if !granted {
						request.Reason = "operator_typing"
					}
					must(t, send(t, r, &request))
					if granted {
						first := <-s.frames
						if first.Method != tc.first {
							t.Fatal(first.Method)
						}
						first.Type = envelopeCDPReply
						must(t, send(t, r, &first))
						synctest.Wait()
						if tc.name == "expiry" {
							time.Sleep(5 * time.Second)
						} else {
							request.Type, request.Reason = InputLeaseLost, "operator_typing"
							must(t, send(t, r, &request))
						}
					}
					failure, ok := errors.AsType[*browser.Error](<-done)
					if !ok || failure.Code != tc.code || failure.Retryable == nil || *failure.Retryable == granted ||
						failure.EffectMayHaveCommitted == nil ||
						*failure.EffectMayHaveCommitted != granted {
						t.Fatal(failure)
					}
					if end := <-s.frames; end.Type != InputLeaseEnd || end.RequestID != request.RequestID ||
						len(s.frames) != 0 {
						t.Fatal(end)
					}
				})
			})
		}
	})
	t.Run("Should cancel a lease wait on transfer, tab close or cancellation", func(t *testing.T) {
		t.Parallel()
		for _, reason := range []string{"transfer", "close", "cancel"} {
			t.Run(reason, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					r, s := connect(t, &Hub{})
					r.callbacks.Capabilities = []string{CapabilityInputLease}
					driver := attach(t, r, s)
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					done := make(chan error, 1)
					go func() { done <- driver.WithInputLease(ctx, 1, func(context.Context) error { return nil }) }()
					if request := <-s.frames; request.Type != InputLeaseRequest {
						t.Fatal(request.Type)
					}
					switch reason {
					case "cancel":
						cancel()
					case "close":
						must(t, driver.Close(ctx))
					case "transfer":
						drained := make(chan error, 1)
						go func() { drained <- driver.FenceTakeover(ctx, 2) }()
						frame := <-s.frames
						if frame.Type == InputLeaseEnd {
							frame = <-s.frames
						}
						if frame.Type != "fence_drain" {
							t.Fatal(frame.Type)
						}
						frame.Type = envelopeFenceDrained
						must(t, send(t, r, &frame))
						must(t, <-drained)
					}
					if err := <-done; err == nil {
						t.Fatal("The lease was granted.")
					}
				})
			})
		}
	})
	t.Run("Should bind one HTTP sign-in answer to its native challenge", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		r.callbacks.Capabilities = []string{CapabilityHTTPAuth}
		driver := attach(t, r, s)
		events, err := driver.SubscribeEvents(t.Context())
		must(t, err)
		request := Envelope{
			Type:      HTTPAuthRequest,
			TabID:     "tab",
			DriverGen: 1,
			RequestID: "auth",
			URL:       "https://example.org",
		}
		must(t, send(t, r, &request))
		must(t, send(t, r, &request))
		if event := <-events; event.Method != "Fetch.authRequired" || len(events) != 0 {
			t.Fatal(event.Method)
		}
		params := map[string]any{
			"requestId": "auth",
			"authChallengeResponse": map[string]string{
				"response": "ProvideCredentials",
				"username": "test",
				"password": "fixture",
			},
		}
		must(t, driver.Call(t.Context(), "", 1, "Fetch.continueWithAuth", params, nil))
		if reply := <-s.frames; reply.Type != HTTPAuthResponse || reply.RequestID != "auth" || reply.Accept == nil ||
			!*reply.Accept ||
			reply.Username != "test" ||
			reply.Password != "fixture" {
			t.Fatal("The answer did not match the challenge.")
		}
		err = driver.Call(t.Context(), "", 1, "Fetch.continueWithAuth", params, nil)
		if !errors.Is(err, &browser.Error{Code: browser.ErrorCodeStaleRef}) || len(s.frames) != 0 {
			t.Fatal("The relay reused the answer.")
		}
	})
	t.Run("Should release only the expired or replaced native challenge", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		r, s := connect(t, &Hub{})
		r.callbacks.Capabilities = []string{CapabilityHTTPAuth}
		driver := attach(t, r, s)
		events, err := driver.SubscribeEvents(ctx)
		must(t, err)
		request := Envelope{
			Type:      HTTPAuthRequest,
			TabID:     "tab",
			DriverGen: 1,
			URL:       "https://example.org",
			RequestID: "a",
		}
		must(t, send(t, r, &request))
		<-events
		request.RequestID = "b"
		must(t, send(t, r, &request))
		if f := <-s.frames; f.RequestID != "b" || f.Accept == nil || *f.Accept || len(events) != 0 {
			t.Fatal("A simultaneous challenge replaced the first one")
		}
		end := Envelope{Type: HTTPAuthEnd, TabID: "tab", DriverGen: 1, RequestID: "a"}
		must(t, send(t, r, &end))
		if event := <-events; event.Method != browser.DesktopAuthEnded || string(event.Params) != `{"requestId":"a"}` {
			t.Fatal(event)
		}
		request.RequestID = "c"
		must(t, send(t, r, &request))
		if e := <-events; e.Method != "Fetch.authRequired" {
			t.Fatal(e)
		}
		if !errors.Is(send(t, r, &end), ErrStaleGuest) || len(events) != 0 {
			t.Fatal("A late expiry affected a different challenge")
		}
		answer := func(id string) error {
			return driver.Call(ctx, "", 1, "Fetch.continueWithAuth", map[string]any{
				"requestId": id, "authChallengeResponse": map[string]string{"response": "ProvideCredentials"},
			}, nil)
		}
		if !errors.Is(answer("a"), &browser.Error{Code: browser.ErrorCodeStaleRef}) || len(s.frames) != 0 {
			t.Fatal("The relay answered an expired challenge")
		}
		must(t, answer("c"))
		if f := <-s.frames; f.RequestID != "c" || f.Accept == nil || !*f.Accept {
			t.Fatal("The relay refused the new challenge")
		}
		frame := Envelope{Type: envelopeCDPEvent, TabID: "tab", DriverGen: 1, Method: "Page.frameNavigated"}
		frame.Params = json.RawMessage(`{"frame":{"id":"main","loaderId":"first"}}`)
		must(t, send(t, r, &frame))
		<-events
		request.RequestID = "d"
		must(t, send(t, r, &request))
		<-events
		must(t, send(t, r, &frame))
		if event := <-events; event.Method != frame.Method || len(s.frames) != 0 {
			t.Fatal("Debugger reattachment canceled the challenge or lost the frame report")
		}
		frame.Params = json.RawMessage(`{"frame":{"id":"child","parentId":"main"}}`)
		must(t, send(t, r, &frame))
		if len(s.frames) != 0 {
			t.Fatal("A child navigation canceled the main prompt")
		}
		frame.Params = json.RawMessage(`{"frame":{"id":"main","loaderId":"second"}}`)
		must(t, send(t, r, &frame))
		if f := <-s.frames; f.RequestID != "d" || f.Accept == nil || *f.Accept {
			t.Fatal("The main document did not cancel its challenge")
		}
		request.RequestID = "e"
		must(t, send(t, r, &request))
		frame.Params = json.RawMessage(`{"frame":{"id":"main"}}`)
		must(t, send(t, r, &frame))
		if f := <-s.frames; f.RequestID != "e" || f.Accept == nil || *f.Accept {
			t.Fatal("The relay kept a challenge without a known loader")
		}
		request.RequestID = "f"
		must(t, send(t, r, &request))
		must(t, answer("f"))
	})

	t.Run("Should preserve optional relay fields and explicit negative answers", func(t *testing.T) {
		t.Parallel()
		no := false
		for _, frame := range []Envelope{
			{Type: InputLeaseRequest, LeaseTimeoutMS: 123, ExpectedEpoch: 4},
			{Type: InputLeaseResponse, OK: &no, Reason: "operator_typing"},
			{Type: InputLeaseEnd}, {Type: InputLeaseLost, Reason: leaseCanceled},
			{Type: HTTPAuthRequest, URL: "https://example.org", Realm: "test", Proxy: true},
			{Type: HTTPAuthResponse, Accept: &no},
			{Type: HTTPAuthResponse, Accept: new(true), Username: "sample", Password: "fixture"},
			{Type: envelopeCDPReply, Result: json.RawMessage(`{"leave":"repeat_action"}`)},
			{Type: "nav_guard_policy", HookWorkspaces: []string{}},
			{Type: "authorize_tab_res", WorkspaceID: "ws"},
		} {
			frame.TabID, frame.DriverGen, frame.RequestID = "tab", 2, "request"
			raw, err := json.Marshal(frame)
			must(t, err)
			var got Envelope
			must(t, json.Unmarshal(raw, &got))
			if !reflect.DeepEqual(frame, got) {
				t.Fatalf("lost fields in %s", frame.Type)
			}
		}
	})
	t.Run("Should keep the new guest when an earlier incarnation retires", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		old := attach(t, r, s)
		next := TabBinding{TabID: "tab", Partition: "jar", ProductWCID: 7, DriverGen: 2}
		must(t, r.Register(next, false))
		must(t, send(t, r, &Envelope{Type: "authorize_tab_req", TabID: "tab", ProductWCID: 7, DriverGen: 2}))
		grant := <-s.frames
		must(
			t,
			send(
				t,
				r,
				&Envelope{Type: "attached", TabID: "tab", DriverGen: 2, GuestWCID: 9, AttachNonce: grant.AttachNonce},
			),
		)
		must(t, old.Close(t.Context()))
		select {
		case <-old.ProcessDone():
			t.Fatal("Retiring a guest ended the shared relay.")
		default:
		}
		if release := <-s.frames; release.Type != "release" || release.DriverGen != 1 {
			t.Fatal(release)
		}
		current, err := r.BoundDriver(next)
		must(t, err)
		if current.DriverGeneration() != 2 {
			t.Fatal("An old release changed the active generation.")
		}
		if current.ProcessDone() != old.ProcessDone() {
			t.Fatal("Sibling drivers do not share the relay lifetime.")
		}
		if err := send(
			t,
			r,
			&Envelope{
				Type:      "input_activity",
				TabID:     "tab",
				DriverGen: 1,
				Epoch:     1,
				Activity:  &Activity{Typed: new(true)},
			},
		); !errors.Is(
			err,
			ErrStaleGuest,
		) {
			t.Fatalf("Stale activity error = %v", err)
		}
		must(t, current.PrepareUnload(t.Context(), "request"))
		if msg := <-s.frames; msg.Type != "prepare_unload" || msg.DriverGen != 2 || msg.RequestID != "request" {
			t.Fatal(msg)
		}
		must(
			t,
			send(
				t,
				r,
				&Envelope{
					Type:      "input_activity",
					TabID:     "tab",
					DriverGen: 2,
					Epoch:     1,
					Activity:  &Activity{Document: "doc", Typed: new(false)},
					RequestID: "request",
				},
			),
		)
	})
	t.Run("Should read the Chrome files only through an app that declares them", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			h := &Hub{}
			_, err := h.ChromeFiles(t.Context(), "", ChromeFilesProfiles, "")
			if !errors.Is(err, ErrChromeFilesUnavailable) || errors.Is(err, ErrChromeFilesOutdated) {
				t.Fatalf("error without an app = %v", err)
			}
			r, s := connect(t, h)
			_, err = h.ChromeFiles(t.Context(), "", ChromeFilesProfiles, "")
			if !errors.Is(err, ErrChromeFilesOutdated) {
				t.Fatalf("error with an old app = %v", err)
			}
			r.callbacks.Capabilities = []string{CapabilityChromeFiles}
			_, err = h.ChromeFiles(t.Context(), ChromeFilesDia, ChromeFilesProfiles, "")
			if !errors.Is(err, ErrChromeFilesOutdated) {
				t.Fatalf("error of Dia with an app that knows only Chrome = %v", err)
			}
			type result struct {
				files *ChromeFiles
				err   error
			}
			results := make(chan result, 1)
			ask := func(source string) Envelope {
				go func() {
					files, err := h.ChromeFiles(t.Context(), source, ChromeFilesCopy, "Default")
					results <- result{files, err}
				}()
				return <-s.frames
			}
			first := ask("")
			if first.Type != ChromeFilesRequest || first.ChromeFiles == nil || first.ChromeFiles.Source != "" ||
				first.ChromeFiles.Operation != ChromeFilesCopy || first.ChromeFiles.Profile != "Default" {
				t.Fatalf("request = %+v", first)
			}
			answer := Envelope{Type: ChromeFilesResponse, RequestID: first.RequestID, ChromeFiles: &ChromeFiles{
				Version: "7", Files: map[string][]byte{"Cookies": {0, 255}},
			}}
			must(t, send(t, r, &answer))
			got := <-results
			must(t, got.err)
			if !reflect.DeepEqual(got.files, answer.ChromeFiles) {
				t.Fatalf("answer = %+v, want %+v", got.files, answer.ChromeFiles)
			}

			late := ask("")
			if got = <-results; !errors.Is(got.err, context.DeadlineExceeded) {
				t.Fatalf("error of a silent app = %v", got.err)
			}
			answer.RequestID = late.RequestID
			must(t, send(t, r, &answer))

			r.callbacks.Capabilities = []string{CapabilityDiaFiles}
			if dia := ask(ChromeFilesDia); dia.ChromeFiles.Source != ChromeFilesDia {
				t.Fatalf("request for Dia = %+v", dia.ChromeFiles)
			}
			must(t, r.Close())
			if got = <-results; !errors.Is(got.err, ErrChromeFilesUnavailable) {
				t.Fatalf("error of a lost app = %v", got.err)
			}
		})
	})
	t.Run("Should signal the end of a closed relay once", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		d := attach(t, r, s)
		must(t, r.Close())
		select {
		case <-d.ProcessDone():
		default:
			t.Fatal("The closed relay retained its slots.")
		}
		must(t, r.Close())
	})
	t.Run("Should keep a burst of page requests in order until the subscriber runs", func(t *testing.T) {
		t.Parallel()
		r, socket := connect(t, &Hub{})
		d := attach(t, r, socket)
		events, err := d.SubscribeEvents(t.Context())
		must(t, err)
		methods := []string{"Network.requestWillBeSent", "Network.responseReceived", "Network.loadingFinished"}
		payload := func(i int) json.RawMessage { return json.RawMessage(`{"requestId":"` + strconv.Itoa(i) + `"}`) }
		for i := range 50 {
			for _, method := range methods {
				must(
					t,
					send(
						t,
						r,
						&Envelope{Type: "cdp_event", TabID: "tab", DriverGen: 1, Method: method, Params: payload(i)},
					),
				)
			}
		}
		if got := len(events); got != 50*len(methods) {
			t.Fatalf("received %d events for 50 page requests", got)
		}
		for i := range 50 {
			for _, method := range methods {
				if event := <-events; event.Method != method || string(event.Params) != string(payload(i)) {
					t.Fatalf("received %s %s, want %s %s", event.Method, event.Params, method, payload(i))
				}
			}
		}
	})
	t.Run("Should reserve event capacity and isolate a stalled subscriber", func(t *testing.T) {
		t.Parallel()
		hub := &Hub{EventCapacity: 48}
		r, s := connect(t, hub)
		d := attach(t, r, s)
		events, err := d.SubscribeEvents(t.Context())
		must(t, err)
		if cap(events) != hub.EventCapacity {
			t.Fatalf("Subscriber capacity = %d, want %d.", cap(events), hub.EventCapacity)
		}
		event := Envelope{Type: "cdp_event", TabID: "tab", DriverGen: 1, Method: "Network.dataReceived"}
		for range 2 * cap(events) {
			must(t, send(t, r, &event))
		}
		event.Method = "Page.frameNavigated"
		must(t, send(t, r, &event))
		if len(events) != cap(events)/2+1 || d.droppedTelemetry != uint64(cap(events)*3/2) {
			t.Fatal("document change lost")
		}
		for range cap(events) / 2 {
			must(t, send(t, r, &event))
		}
		if release := <-s.frames; release.Type != "release" || s.closed {
			t.Fatal("event overflow closed the relay")
		}
		must(t, r.Register(TabBinding{"sibling", "jar", 7, 2}, false))
	})
	t.Run("Should decode a failed desktop navigation even without a result destination", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		d := attach(t, r, s)
		done := make(chan error, 1)
		go func() { done <- d.Call(t.Context(), "", 1, "Page.navigate", nil, nil) }()
		e := <-s.frames
		e.Type = "cdp_reply"
		e.Result = json.RawMessage(`{"errorText":"net::ERR_FAILED","loaderId":"main"}`)
		must(t, send(t, r, &e))
		if nav, ok := errors.AsType[*browser.DesktopNavigationError](
			<-done,
		); !ok || nav.LoaderID != "main" ||
			nav.Code != "net::ERR_FAILED" {
			t.Fatal("navigation failure was discarded")
		}
	})
	t.Run("Should match a guest load failure to the pending main document", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		d := attach(t, r, s)
		done := make(chan error, 1)
		const url = "https://unavailable.invalid"
		go func() { done <- d.Call(t.Context(), "", 1, "Page.navigate", map[string]string{"url": url}, nil) }()
		<-s.frames
		failed := Envelope{Type: "load_failed", TabID: "tab", DriverGen: 1, URL: "https://old.invalid", Code: -101}
		must(t, send(t, r, &failed))
		failed.URL = url
		failed.Code = -102
		must(t, send(t, r, &failed))
		nav, ok := errors.AsType[*browser.DesktopNavigationError](<-done)
		if !ok || nav.Code != "net::ERR_CONNECTION_REFUSED" {
			t.Fatalf("wrong navigation failure: %v", nav)
		}
	})
	t.Run("Should encode the focused receiver for the desktop guest", func(t *testing.T) {
		t.Parallel()
		frame, err := json.Marshal(Envelope{Type: "cdp_call", Binding: &browser.FocusedReceiverBinding{
			FrameID: "child", Origin: "https://form.invalid", DocumentGen: 1, BackendNodeID: 42,
		}})
		must(t, err)
		var guest struct {
			Binding struct {
				FrameID       string `json:"frame_id"`
				Origin        string `json:"origin"`
				DocumentGen   uint64 `json:"document_gen"`
				BackendNodeID int64  `json:"backend_node_id"`
			} `json:"binding"`
		}
		must(t, json.Unmarshal(frame, &guest))
		b := guest.Binding
		if b.FrameID != "child" || b.Origin != "https://form.invalid" || b.DocumentGen != 1 || b.BackendNodeID != 42 {
			t.Fatalf("guest receiver = %+v", b)
		}
	})
	t.Run("Should allow replacement only from the same registered client", func(t *testing.T) {
		t.Parallel()
		h := &Hub{}
		r, s := connect(t, h)
		d := attach(t, r, s)
		for _, id := range []string{"other", "client"} {
			_, err := h.Connect(t.Context(), "p", id, id == "other", s, Callbacks{}, Policy{Version: 1}, nil)
			if !errors.Is(err, &browser.Error{Code: browser.ErrorCodeRelayAlreadyConnected}) {
				t.Fatal(err)
			}
		}
		next, err := h.Connect(
			t.Context(),
			"p",
			"client",
			true,
			&testSocket{frames: make(chan Envelope, 1)},
			Callbacks{},
			Policy{Version: 2},
			nil,
		)
		must(t, err)
		if !s.closed || d.DriverGeneration() != 2 {
			t.Fatal("old connection survived")
		}
		select {
		case <-d.ProcessDone():
		default:
			t.Fatal("The replaced relay retained its slots.")
		}
		must(t, next.Close())
	})
	t.Run("Should keep the cookie encryption answer of the app that connected last", func(t *testing.T) {
		t.Parallel()
		h := &Hub{}
		check := func(wantEncrypted, wantKnown bool) {
			t.Helper()
			if encrypted, known := h.CookieEncryption(); encrypted != wantEncrypted || known != wantKnown {
				t.Fatalf("CookieEncryption() = %t, %t, want %t, %t", encrypted, known, wantEncrypted, wantKnown)
			}
		}
		report := func(capabilities []string, wantEncrypted, wantChanged bool) {
			t.Helper()
			encrypted, changed := h.ReportApp(capabilities)
			if encrypted != wantEncrypted || changed != wantChanged {
				t.Fatalf("ReportApp(%v) = %t, %t", capabilities, encrypted, changed)
			}
			check(wantEncrypted, true)
		}
		check(false, false)
		h.RestoreApp(true)
		check(true, true)
		r, _ := connect(t, h)
		report([]string{"input_activity", CapabilityCookieEncryption}, true, false)
		must(t, r.Close())
		check(true, true)
		// An app from before the capability connects, and then no stored answer can hide it.
		report(nil, false, true)
		h.RestoreApp(true)
		check(false, true)
	})
	t.Run("Should retry a failed partition purge until the desktop confirms it", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			r, s := connect(t, &Hub{})
			must(t, r.PendingPurges(t.Context(), []Purge{{"1", "jar", "pending"}}))
			<-s.frames
			ack := Envelope{Type: "purge_ack", PurgeID: "1", OK: new(false)}
			must(t, send(t, r, &ack))
			if retry := <-s.frames; len(retry.Purges) != 1 || retry.Purges[0].ID != "1" {
				t.Fatal(retry)
			}
			ack.OK = new(true)
			must(t, send(t, r, &ack))
			must(t, r.Close())
		})
	})
	t.Run("Should cancel retries after acknowledgment and join an active retry on close", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			r, s := connect(t, &Hub{PurgeRetryDelay: time.Millisecond, PurgeSendTimeout: time.Minute})
			first := []Purge{{"1", "jar", "pending"}}
			must(t, r.PendingPurges(t.Context(), first))
			<-s.frames
			ack := Envelope{Type: "purge_ack", PurgeID: "1", OK: new(false)}
			must(t, send(t, r, &ack))
			ack.OK = new(true)
			must(t, send(t, r, &ack))
			must(t, r.PendingPurges(t.Context(), first))
			time.Sleep(2 * time.Millisecond)
			synctest.Wait()
			if len(s.frames) != 0 {
				t.Fatal("resent a completed purge")
			}
			must(t, r.PendingPurges(t.Context(), []Purge{{"2", "jar", "pending"}}))
			<-s.frames
			s.frames = make(chan Envelope)
			must(t, send(t, r, &Envelope{Type: "purge_ack", PurgeID: "2", OK: new(false)}))
			time.Sleep(2 * time.Millisecond)
			synctest.Wait()
			before := time.Now()
			must(t, r.Close())
			if time.Since(before) != 0 {
				t.Fatal("close waited for the retry deadline")
			}
		})
	})
	t.Run("Should fence pending purges and bind a single nonce to each exact guest", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		for _, tab := range []string{"a", "b"} {
			must(t, r.Register(TabBinding{tab, "jar", 7, 3}, false))
		}
		must(t, r.PendingPurges(t.Context(), []Purge{{"1", "jar", "pending"}, {"2", "other", "staged"}}))
		if e := <-s.frames; len(e.Purges) != 1 || e.Purges[0].ID != "1" {
			t.Fatal(e)
		}
		req := Envelope{Type: "authorize_tab_req", TabID: "a", ProductWCID: 7}
		ok := false
		ack := Envelope{Type: "purge_ack", PurgeID: "1", OK: &ok}
		must(t, send(t, r, &ack))
		if send(t, r, &req) == nil {
			t.Fatal("unacknowledged purge")
		}
		ok = true
		must(t, send(t, r, &ack))
		must(t, send(t, r, &ack))
		must(t, send(t, r, &req))
		a := <-s.frames
		e := Envelope{Type: "attached", TabID: "b", GuestWCID: 9, DriverGen: 3, AttachNonce: a.AttachNonce}
		if send(t, r, &e) == nil {
			t.Fatal("cross-tab attachment")
		}
		e.TabID = "a"
		e.ProductWCID = 8
		if send(t, r, &e) == nil {
			t.Fatal("wrong window")
		}
		e.ProductWCID = 7
		must(t, send(t, r, &e))
		if send(t, r, &e) == nil {
			t.Fatal("nonce replay")
		}
		if err := send(t, r, &Envelope{Type: "detached", TabID: "a", DriverGen: 2}); !errors.Is(err, ErrStaleGuest) {
			t.Fatalf("stale detach returned %v", err)
		}
		wrongGuest := Envelope{Type: "cdp_event", TabID: "a", DriverGen: 3, GuestWCID: 10}
		if err := send(t, r, &wrongGuest); !errors.Is(err, &browser.Error{Code: browser.ErrorCodePermissionDenied}) {
			t.Fatalf("mismatched guest returned %v", err)
		}
	})
	t.Run("Should multiplex calls and retain web request guards during DevTools", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		d := attach(t, r, s)
		open := true
		e := Envelope{Type: "devtools", TabID: "tab", DriverGen: 1, Open: &open}
		must(t, send(t, r, &e))
		if err := d.Call(
			t.Context(),
			"",
			0,
			"DOM.getDocument",
			nil,
			nil,
		); !errors.Is(
			err,
			&browser.Error{Code: browser.ErrorCodeDevToolsOpen},
		) {
			t.Fatal(err)
		}
		must(t, send(t, r, &Envelope{Type: "nav_guard_req", TabID: "tab", DriverGen: 1, PolicyVersion: 1}))
		if e := <-s.frames; e.Allow == nil || !*e.Allow {
			t.Fatal(e)
		}
		open = false
		must(t, send(t, r, &e))
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		events, err := d.SubscribeEvents(ctx)
		must(t, err)
		done := make(chan error, 1)
		var out string
		go func() { done <- d.Call(ctx, "child", 1, "Input.insertText", map[string]string{"text": "test"}, &out) }()
		var call Envelope
		select {
		case call = <-s.frames:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if call.SessionID != "child" || call.ExpectedEpoch != 1 {
			t.Fatal(call)
		}
		must(
			t,
			send(
				t,
				r,
				&Envelope{
					Type:      "cdp_event",
					TabID:     "tab",
					DriverGen: 1,
					SessionID: "other",
					Method:    "Page.frameNavigated",
				},
			),
		)
		if event := <-events; event.SessionID != "other" {
			t.Fatal(event)
		}
		must(
			t,
			send(
				t,
				r,
				&Envelope{
					Type:      "cdp_reply",
					RequestID: call.RequestID,
					TabID:     "tab",
					DriverGen: 1,
					Result:    json.RawMessage(`"ok"`),
				},
			),
		)
		must(t, <-done)
		if out != "ok" {
			t.Fatal(out)
		}
	})
	t.Run("Should send pointer coordinates to the desktop viewer", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		d := attach(t, r, s)
		must(t, d.NotifyPointer(t.Context(), browser.PointerEvent{X: 0, Y: 32, Owner: "agent:review", Epoch: 3}))
		frame := <-s.frames
		var point map[string]any
		must(t, json.Unmarshal(frame.Params, &point))
		if frame.Type != "pointer" || frame.TabID != "tab" || point["x"] != float64(0) || point["y"] != float64(32) ||
			point["epoch"] != float64(3) ||
			point["owner"] != "agent:review" {
			t.Fatalf("Unexpected desktop pointer: %+v", frame)
		}
	})
	t.Run("Should ignore a stale desktop press without fencing the active agent", func(t *testing.T) {
		t.Parallel()
		r, s := connect(t, &Hub{})
		d := attach(t, r, s)
		must(t, d.SetWriter(t.Context(), true, false))
		<-s.frames
		press := Envelope{Type: "human_input", TabID: "tab", DriverGen: 1, Epoch: 2, DesktopInputSeq: 1}
		if err := send(t, r, &press); !errors.Is(err, ErrStaleGuest) {
			t.Fatalf("Agent input interruption = %v", err)
		}
		must(t, d.FenceTakeover(t.Context(), 1))
		must(t, d.SetWriter(t.Context(), false, false))
		if frame := <-s.frames; frame.Type != "turn" || frame.Active == nil || *frame.Active {
			t.Fatalf("Unexpected frame after the agent released control = %+v", frame)
		}
		// The next agent takes control before the first CDP command updates the relay.
		control := browser.NewSessionControl(d)
		t.Cleanup(control.Close)
		agent := browser.Actor{Kind: browser.ActorAgent, ID: "agent", RunID: "run", RunGeneration: 1}
		must(t, control.Take(t.Context(), agent))
		var notice Envelope
		r.callbacks.Notify = func(e *Envelope) { notice = *e }
		must(t, send(t, r, &press))
		if notice.Type != press.Type || notice.Epoch != 2 || notice.DriverGen != 1 {
			t.Fatalf("Input request = %+v", notice)
		}
		done := make(chan error, 1)
		go func() {
			done <- control.Mutate(t.Context(), agent, func(ctx context.Context, epoch uint64) error {
				return d.Call(ctx, "", epoch, "Input.dispatchKeyEvent", nil, nil)
			})
		}()
		select {
		case err := <-done:
			t.Fatalf("Agent command ended before dispatch: %v", err)
		case call := <-s.frames:
			if call.Type != "cdp_call" || call.ExpectedEpoch != 1 {
				t.Fatalf("Agent command after a rejected press = %+v", call)
			}
			call.Type = "cdp_reply"
			must(t, send(t, r, &call))
		}
		must(t, <-done)
	})
	t.Run("Should fence dispatched input until a late acknowledgment without replacing the guest", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			r, s := connect(t, &Hub{})
			d := attach(t, r, s)
			done := make(chan error, 1)
			go func() { done <- d.Call(t.Context(), "", 1, "Page.navigate", nil, nil) }()
			<-s.frames
			var notice Envelope
			r.callbacks.Notify = func(e *Envelope) { notice = *e }
			must(
				t,
				send(t, r, &Envelope{Type: "human_input", TabID: "tab", DriverGen: 1, Epoch: 2, DesktopInputSeq: 1}),
			)
			if notice.Type != "human_input" || notice.Epoch != 2 {
				t.Fatalf("First press on the free page = %+v", notice)
			}
			fenced := make(chan error, 1)
			go func(epoch uint64) { fenced <- d.FenceTakeover(t.Context(), epoch) }(notice.Epoch)
			if err := <-done; !errors.Is(err, &browser.Error{Code: browser.ErrorCodeControlLost}) {
				t.Fatal(err)
			}
			if e := <-s.frames; e.Type != "fence_drain" || e.Epoch != 2 {
				t.Fatal(e)
			}
			if d.Call(t.Context(), "", 2, "Runtime.evaluate", nil, nil) == nil {
				t.Fatal("unguarded input")
			}
			must(t, send(t, r, &Envelope{Type: "fence_drained", TabID: "tab", DriverGen: 1, Epoch: 2}))
			must(t, <-fenced)
			must(t, d.FenceTakeover(t.Context(), 2))
			if d.Call(t.Context(), "", 1, "DOM.setFileInputFiles", nil, nil) == nil {
				t.Fatal("stale epoch")
			}
			start := time.Now()
			if d.FenceTakeover(t.Context(), 3) == nil || d.DriverGeneration() != 1 ||
				time.Since(start) != browser.DrainTimeout {
				t.Fatal("dirty driver admitted")
			}
			if e := <-s.frames; e.Type != "fence_drain" || e.Epoch != 3 {
				t.Fatal(e)
			}
			if d.Call(t.Context(), "", 3, "Runtime.evaluate", nil, nil) == nil {
				t.Fatal("late drain admitted a mutation")
			}
			must(t, send(t, r, &Envelope{Type: "fence_drained", TabID: "tab", DriverGen: 1, Epoch: 3}))
			must(t, d.FenceTakeover(t.Context(), 3))

			// A guest can close before a pending drain replies.
			r.callbacks.Capabilities = []string{CapabilityPageDialogs}
			must(t, d.RequestPageClose(t.Context(), make(chan struct{})))
			<-s.frames
			start = time.Now()
			go func() { fenced <- d.FenceWriter(t.Context(), 4, browser.ActorHuman) }()
			if frame := <-s.frames; frame.Type != "fence_drain" || frame.Epoch != 4 {
				t.Fatal(frame)
			}
			must(t, send(t, r, &Envelope{Type: "detached", TabID: "tab", DriverGen: 1, Reason: "closed"}))
			if err := <-fenced; !errors.Is(err, &browser.Error{Code: browser.ErrorCodeControlLost}) ||
				time.Since(start) != 0 {
				t.Fatalf("Drain during close = %v after %s", err, time.Since(start))
			}
		})
	})
	t.Run("Should wait for a slow guest until the deadline of the caller", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			r, s := connect(t, &Hub{})
			d := attach(t, r, s)
			ctx, cancel := context.WithTimeout(t.Context(), 4*browser.DrainTimeout)
			defer cancel()
			fenced := make(chan error, 1)
			go func() { fenced <- d.FenceTakeover(ctx, 2) }()
			if e := <-s.frames; e.Type != "fence_drain" || e.Epoch != 2 {
				t.Fatal(e)
			}
			time.Sleep(2 * browser.DrainTimeout)
			must(t, send(t, r, &Envelope{Type: "fence_drained", TabID: "tab", DriverGen: 1, Epoch: 2}))
			must(t, <-fenced)
		})
	})
	t.Run("Should preserve cookie partitions and replace the target jar before import", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			r, s := connect(t, &Hub{})
			d := attach(t, r, s)
			reply := func(method, body string) {
				t.Helper()
				frame := <-s.frames
				if frame.Method != method {
					t.Fatal(frame.Method)
				}
				if method == "Network.setCookies" &&
					!strings.Contains(string(frame.Params), `"hasCrossSiteAncestor":true`) {
					t.Fatal("lost partition key")
				}
				must(
					t,
					send(
						t,
						r,
						&Envelope{
							Type:      "cdp_reply",
							TabID:     "tab",
							DriverGen: 1,
							RequestID: frame.RequestID,
							Result:    json.RawMessage(body),
						},
					),
				)
			}
			done := make(chan error, 1)
			go func() {
				cookies, err := d.ExportCookies(t.Context())
				if err == nil {
					_, err = d.ImportCookies(t.Context(), cookies)
				}
				done <- err
			}()
			reply(
				"Network.getAllCookies",
				`{"cookies":[{"name":"sid","partitionKey":{"topLevelSite":"https://example.org","hasCrossSiteAncestor":true}}]}`,
			)
			reply("Network.clearBrowserCookies", "{}")
			reply("Network.setCookies", "{}")
			must(t, <-done)
		})
	})
	// UT-012: the desktop app encrypts its cookie file, so each cookie keeps its real expiry.
	for _, tc := range []struct {
		name string
		use  func(*Driver, context.Context, []browser.Cookie, []string) error
	}{
		{"Should merge an imported login with its expiry and without a clear", (*Driver).MergeCookies},
		{"Should replace a login of the operator with its expiry and without a clear", (*Driver).ReplaceCookies},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				r, s := connect(t, &Hub{})
				d := attach(t, r, s)
				done := make(chan error, 1)
				go func() {
					cookie := browser.Cookie{Name: "a", Value: "b", Domain: "example.test", Path: "/", Expires: 4e9}
					done <- tc.use(d, t.Context(), []browser.Cookie{cookie}, nil)
				}()
				for _, step := range []struct{ method, params, result string }{
					{"Network.getAllCookies", "", `{"cookies":[]}`},
					{"Network.setCookies", `"expires":4000000000`, "{}"},
				} {
					call := <-s.frames
					if call.Method != step.method || !strings.Contains(string(call.Params), step.params) {
						t.Fatalf("The %s command is not correct.", call.Method)
					}
					call.Type = "cdp_reply"
					call.Result = json.RawMessage(step.result)
					must(t, send(t, r, &call))
				}
				must(t, <-done)
			})
		})
	}
}
