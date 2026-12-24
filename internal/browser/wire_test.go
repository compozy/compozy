package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
)

// viewerBuffer accepts concurrent messages, as wire.FrameWindow does.
type viewerBuffer struct {
	mu   sync.Mutex
	last string
}

func (w *viewerBuffer) Control(data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.last = string(data)
	return nil
}

func (w *viewerBuffer) PageNotice(string, *slog.Logger) error {
	return w.Control([]byte(`{"type":"navigation"}`))
}
func (w *viewerBuffer) message() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last
}

func (*viewerBuffer) Pause(bool)                          {}
func (*viewerBuffer) Probe() error                        { return nil }
func (*viewerBuffer) Ack(time.Time)                       {}
func (*viewerBuffer) Offer([]byte, bool, time.Time) error { return nil }
func (*viewerBuffer) DiscardFrames()                      {}
func (*viewerBuffer) CheckBuffer(int) error               { return nil }

type heldReleaseWindow struct {
	*wire.FrameWindow
	entered, resume chan struct{}
}

func (w *heldReleaseWindow) Control(data []byte) error {
	if bytes.Contains(data, []byte(`"owner":"unclaimed"`)) {
		close(w.entered)
		<-w.resume
	}
	return w.FrameWindow.Control(data)
}

func requireStreamDriving(t *testing.T, s *Stream, state ControlState, want bool) {
	t.Helper()
	messages, err := s.window.Flush(time.Now())
	requireOK(t, err)
	for _, msg := range messages {
		var event struct {
			Type string
			ControlState
			Driving *bool
		}
		requireOK(t, json.Unmarshal(msg.Data, &event))
		if event.Type != opControl {
			continue
		}
		if event.ControlState != state || event.Driving == nil || *event.Driving != want {
			t.Fatalf("The %s viewer received %s, want %+v with driving=%t.", s.viewer.mode, msg.Data, state, want)
		}
		return
	}
	t.Fatalf("The %s viewer received no control event for epoch %d.", s.viewer.mode, state.Epoch)
}

func TestStreamHub(t *testing.T) {
	t.Parallel()
	actor := Actor{Kind: ActorHuman, ID: "a", ProfileID: "p", WorkspaceID: "ws"}
	b := AttachBinding{"p", "ws", "tab", AttachOperate}
	t.Run("Should consume a scoped ticket once before the thirty second deadline", func(t *testing.T) {
		t.Parallel()
		r := NewAttachTickets()
		now := time.Unix(1, 0)
		r.now = func() time.Time { return now }
		ticket, err := r.Mint(actor, b, false, 0)
		requireOK(t, err)
		wrong := b
		wrong.Mode = AttachRead
		_, err = r.Claim(ticket.Token, wrong, 0)
		requireCode(t, err, ErrorCodePermissionDenied)
		claimed, err := r.Claim(ticket.Token, b, 0)
		requireOK(t, err)
		if claimed.Token != "" || claimed.Actor != actor {
			t.Fatal("wrong binding")
		}
		_, err = r.Claim(ticket.Token, b, 0)
		requireCode(t, err, ErrorCodePermissionDenied)
		ticket, err = r.Mint(actor, b, false, 0)
		requireOK(t, err)
		now = now.Add(30 * time.Second)
		_, err = r.Claim(ticket.Token, b, 0)
		requireCode(t, err, ErrorCodePermissionDenied)
		app := actor
		app.Kind = ActorApp
		app.AppAllowed = true
		_, err = r.Mint(app, b, false, 0)
		requireCode(t, err, ErrorCodePermissionDenied)
	})
	t.Run("Should revoke only the retired hub's tickets when the new hub reuses the tab ID", func(t *testing.T) {
		t.Parallel()
		tickets := NewAttachTickets()
		old := NewStreamHub("p", "ws", "tab", tickets, NewSessionControl(fenceDriver{}))
		next := NewStreamHub("p", "ws", "tab", tickets, NewSessionControl(fenceDriver{}))
		old.incarnation, next.incarnation = 1, 2
		concurrent, err := next.mintTicket(actor, b, false)
		requireOK(t, err)
		before, err := old.mintTicket(actor, b, false)
		requireOK(t, err)
		_, err = next.Attach(before.Token, b.Mode, &viewerBuffer{})
		requireCode(t, err, ErrorCodePermissionDenied)
		old.retire()
		_, err = tickets.Claim(concurrent.Token, b, next.incarnation)
		requireOK(t, err)
		_, err = next.Attach(before.Token, b.Mode, &viewerBuffer{})
		requireCode(t, err, ErrorCodePermissionDenied)
		stale, err := old.mintTicket(actor, b, false)
		requireCode(t, err, ErrorCodeTabNotFound)
		if stale.Token != "" {
			t.Fatal("The retired hub issued a ticket.")
		}
		fresh, err := next.mintTicket(actor, b, false)
		requireOK(t, err)
		_, err = old.Attach(fresh.Token, b.Mode, &viewerBuffer{})
		requireCode(t, err, ErrorCodeTabNotFound)
		requireOK(t, old.Close(t.Context()))
		_, err = next.Attach(fresh.Token, b.Mode, &viewerBuffer{})
		requireOK(t, err)
		requireOK(t, next.Close(t.Context()))
	})
	t.Run("Should report the first press and release to each stream of the same operator", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		tab, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		attach := func(mode string) *Stream {
			t.Helper()
			ticket, err := m.MintAttachTicket(ctx, op, AttachBinding{op.ProfileID, op.WorkspaceID, tab.TabID, mode})
			requireOK(t, err)
			s, err := m.Attach(ctx, op, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
			requireOK(t, err)
			return s
		}
		driver, reader := attach(AttachOperate), attach(AttachRead)
		requireStreamDriving(t, driver, tab.Control, false)
		requireStreamDriving(t, reader, tab.Control, false)

		press := []byte(`{"type":"mouse","action":"mousePressed","button":"left","buttons":1}`)
		requireOK(t, driver.Handle(ctx, press))
		claimed := driver.tab.control.Observe()
		if claimed.Owner != op.OwnerKey() || claimed.Epoch != tab.Control.Epoch+1 {
			t.Fatalf("The first press did not claim the free page: %+v", claimed)
		}
		requireStreamDriving(t, driver, claimed, true)
		requireStreamDriving(t, reader, claimed, false)
		requireCode(t, reader.Handle(ctx, press), ErrorCodePermissionDenied)

		requireOK(t, driver.Handle(ctx, []byte(`{"type":"release_control"}`)))
		released := ControlState{Owner: Unclaimed, Epoch: claimed.Epoch + 1}
		requireStreamDriving(t, driver, released, false)
		requireStreamDriving(t, reader, released, false)
		requireOK(t, reader.Close(ctx))
		requireOK(t, driver.Close(ctx))
	})
	t.Run("Should move an operate viewer only on request and preserve control and Fill", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		tab, err := m.Open(ctx, op, OpenRequest{Viewport: Viewport{Mode: viewportFill}})
		requireOK(t, err)
		mint := func(body string) string {
			t.Helper()
			result, err := m.Execute(ctx, op, "attach-ticket", tab.TabID, []byte(body))
			requireOK(t, err)
			return result.(TicketResult).Ticket
		}
		attach := func(token string) (*Stream, error) {
			return m.Attach(ctx, op, tab.TabID, token, wire.NewFrameWindow(nil))
		}
		const operate = `{"mode":"operate"}`
		racing := mint(operate)
		first, err := attach(mint(operate))
		requireOK(t, err)
		requireOK(t, first.Handle(ctx, []byte(`{"type":"take_control"}`)))
		requireOK(t, first.setDisplay(ctx, displayRequest{CSSWidth: 820, CSSHeight: 610, DPR: 2}))
		control := first.tab.control.Observe()
		viewport, revision := first.tab.media.viewport.Current()
		_, err = attach(racing)
		requireCode(t, err, ErrorCodeTabShownElsewhere)
		_, err = m.Execute(ctx, op, "attach-ticket", tab.TabID, []byte(operate))
		requireCode(t, err, ErrorCodeTabShownElsewhere)
		_, err = m.Execute(ctx, op, "attach-ticket", tab.TabID, []byte(`{"mode":"read","takeover":true}`))
		requireCode(t, err, ErrorCodePermissionDenied)
		reader, err := attach(mint(`{"mode":"read"}`))
		requireOK(t, err)
		requireStreamDriving(t, reader, control, false)
		token := mint(`{"mode":"operate","takeover":true}`)
		requireOK(t, first.Handle(ctx, []byte(`{"type":"ack"}`)))
		next, err := attach(token)
		requireOK(t, err)
		requireStreamDriving(t, next, control, true)
		select {
		case <-first.Replaced():
		default:
			t.Fatal("The old window did not receive the handover.")
		}
		requireCode(t, first.Handle(ctx, []byte(`{"type":"release_control"}`)), ErrorCodeTabShownElsewhere)
		requireOK(t, reader.Handle(ctx, []byte(`{"type":"ack"}`)))
		requireOK(t, first.Close(ctx))
		if got, rev := next.tab.media.viewport.Current(); got != viewport || rev != revision ||
			next.tab.snapshot().Scale != 2 {
			t.Fatalf("The handover changed the display to %+v at revision %d.", got, rev)
		}
		requireOK(t, next.setDisplay(ctx, displayRequest{CSSWidth: 950, CSSHeight: 700, DPR: 1}))
		if got, rev := next.tab.media.viewport.Current(); got.Width != 950 || got.Height != 700 || rev != revision+1 {
			t.Fatalf("Fill used %+v at revision %d.", got, rev)
		}
		if got := next.tab.control.Observe(); got != control || got.Owner != op.OwnerKey() {
			t.Fatalf("The handover changed control from %+v to %+v.", control, got)
		}
		requireOK(t, reader.Close(ctx))
		requireOK(t, next.Close(ctx))
	})
	t.Run("Should release held input and discard an old queued click without changing control", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			held, clicked := false, false
			var released uint64
			control := NewSessionControl(fenceDriver{fence: func(_ context.Context, epoch uint64) error {
				if held {
					released = epoch
					held = false
				}
				return nil
			}})
			h := NewStreamHub("p", "ws", "tab", NewAttachTickets(), control)
			ticket, err := h.mintTicket(actor, b, false)
			requireOK(t, err)
			first, err := h.Attach(ticket.Token, b.Mode, &viewerBuffer{})
			requireOK(t, err)
			requireOK(t, first.Handle(ctx, fieldKey, time.Now(), func(context.Context, uint64) error {
				held = true
				return nil
			}))
			before := control.Observe()
			resume := make(chan struct{})
			active, queued := make(chan error, 1), make(chan error, 1)
			go func() {
				active <- control.Mutate(ctx, actor, func(context.Context, uint64) error {
					<-resume
					return nil
				})
			}()
			synctest.Wait()
			go func() {
				queued <- first.Handle(ctx, inputMouse, time.Now(), func(context.Context, uint64) error {
					clicked = true
					return nil
				})
			}()
			synctest.Wait()
			ticket, err = h.mintTicket(actor, b, true)
			requireOK(t, err)
			_, err = h.Attach(ticket.Token, b.Mode, &viewerBuffer{})
			close(resume)
			requireOK(t, err)
			requireOK(t, <-active)
			requireCode(t, <-queued, ErrorCodeTabShownElsewhere)
			if held || clicked || released != before.Epoch || control.Observe() != before {
				t.Fatalf(
					"Held = %t, clicked = %t, release epoch = %d, control = %+v",
					held,
					clicked,
					released,
					control.Observe(),
				)
			}
			requireOK(t, h.Close(ctx))
		})
	})
	t.Run("Should discard a replaced viewer resize blocked on capture metrics", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			stream, agent := newAgentFillStream(t)
			tab := stream.tab
			stream.viewer.replaced = make(chan struct{})
			requireOK(t, tab.control.Release(ctx, agent))
			state := &tab.media.viewport
			before, revision := state.Current()
			state.metricsMu.Lock()
			done := make(chan error, 1)
			go func() {
				done <- stream.setDisplay(ctx, displayRequest{CSSWidth: 1200, CSSHeight: 710, DPR: 1})
			}()
			synctest.Wait()
			h := tab.hub
			binding := AttachBinding{h.profileID, h.workspaceID, h.tabID, AttachOperate}
			ticket, err := h.mintTicket(stream.viewer.actor, binding, true)
			requireOK(t, err)
			_, err = h.Attach(ticket.Token, binding.Mode, wire.NewFrameWindow(nil))
			state.metricsMu.Unlock()
			requireOK(t, err)
			requireOK(t, <-done)
			if got, rev := state.Current(); got != before || rev != revision {
				t.Fatalf("The old viewer published %+v at revision %d.", got, rev)
			}
			requireOK(t, h.Close(ctx))
		})
	})
	t.Run("Should gate every mutation and release held keys on owner disconnect", func(t *testing.T) {
		t.Parallel()
		held := false
		c := NewSessionControl(fenceDriver{fence: func(context.Context, uint64) error { held = false; return nil }})
		r := NewAttachTickets()
		h := NewStreamHub("p", "ws", "tab", r, c)
		attach := func(id, mode string, w *viewerBuffer) *Viewer {
			t.Helper()
			a := actor
			a.ID = id
			binding := b
			binding.Mode = mode
			ticket, err := r.Mint(a, binding, false, 0)
			requireOK(t, err)
			v, err := h.Attach(ticket.Token, mode, w)
			requireOK(t, err)
			return v
		}
		buffer := &viewerBuffer{}
		reader := attach("reader", AttachRead, buffer)
		first := attach("first", AttachOperate, &viewerBuffer{})
		second := attach("second", AttachOperate, &viewerBuffer{})
		calls := 0
		send := func(v *Viewer, kind string) error {
			return v.Handle(t.Context(), kind, time.Time{}, func(context.Context, uint64) error {
				calls++
				if kind == "key" {
					held = true
				}
				return nil
			})
		}
		for _, kind := range []string{
			"take_control",
			"release_control",
			"mouse",
			"wheel",
			"key",
			"text",
			"resize",
			"navigate",
			"dialog",
			inputSelectMenu,
		} {
			requireCode(t, send(reader, kind), ErrorCodePermissionDenied)
		}
		if calls != 0 || c.Observe().Owner != Unclaimed || !strings.Contains(buffer.message(), "permission_denied") {
			t.Fatal("read ticket mutated the tab")
		}
		requireOK(t, send(first, "key"))
		requireOK(t, send(first, "resize"))
		requireCode(t, send(second, "resize"), ErrorCodePermissionDenied)
		requireCode(t, send(second, "mouse"), ErrorCodePermissionDenied)
		requireCode(t, send(second, "release_control"), ErrorCodePermissionDenied)
		if !held || calls != 2 {
			t.Fatal("lost active input")
		}
		requireOK(t, first.Disconnect(t.Context()))
		if held || c.Observe().Owner != Unclaimed {
			t.Fatal("stranded held key")
		}
		requireOK(t, send(second, "take_control"))
		requireOK(t, send(second, "resize"))
		requireOK(t, h.Close(t.Context()))
		if len(h.Viewers()) != 0 {
			t.Fatal("retained viewers")
		}
	})
	t.Run("Should notify attached viewers when the agent turn or session ends", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		tab, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		for _, mode := range []string{AttachRead, AttachOperate} {
			owner, err := m.SetControl(ctx, agent, tab.TabID, ControlTake)
			requireOK(t, err)
			binding := AttachBinding{agent.ProfileID, agent.WorkspaceID, tab.TabID, mode}
			ticket, err := m.MintAttachTicket(ctx, operator, binding)
			requireOK(t, err)
			window := wire.NewFrameWindow(nil)
			stream, err := m.Attach(ctx, operator, tab.TabID, ticket.Token, window)
			requireOK(t, err)
			_, err = window.Flush(time.Now())
			requireOK(t, err)
			if mode == AttachRead {
				requireOK(t, m.TurnSettled(ctx, agent))
			} else {
				requireOK(t, m.SessionStopped(ctx, agent.ID))
			}
			messages, err := window.Flush(time.Now())
			requireOK(t, err)
			var event struct {
				Type string
				ControlState
			}
			if len(messages) != 1 {
				t.Fatalf("The %s viewer received %d messages after release.", mode, len(messages))
			}
			requireOK(t, json.Unmarshal(messages[0].Data, &event))
			if event.Type != opControl || event.Owner != Unclaimed || event.Epoch != owner.Epoch+1 || event.Draining {
				t.Fatalf("The %s viewer received the wrong control state: %+v", mode, event)
			}
			requireOK(t, stream.Close(ctx))
		}
	})
	t.Run("Should deliver a same-epoch claim after a delayed idle release to every viewer", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			stream, next := newAgentFillStream(t)
			hub := stream.tab.hub
			reader := &heldReleaseWindow{wire.NewFrameWindow(nil), make(chan struct{}), make(chan struct{})}
			binding := AttachBinding{hub.profileID, hub.workspaceID, hub.tabID, AttachRead}
			ticket, err := hub.mintTicket(stream.viewer.actor, binding, false)
			requireOK(t, err)
			_, err = hub.Attach(ticket.Token, AttachRead, reader)
			requireOK(t, err)
			_, err = stream.window.Flush(time.Now())
			requireOK(t, err)

			// Let the idle timer snapshot the release, but hold its enqueue.
			<-reader.entered
			epoch := hub.control.Observe().Epoch
			next.ID = "next"
			claimed, published := make(chan error, 1), make(chan error, 1)
			go func() {
				claimed <- hub.control.Take(ctx, next)
				published <- hub.BroadcastControl()
			}()
			err = <-claimed
			close(reader.resume)
			requireOK(t, err)
			requireOK(t, <-published)
			synctest.Wait()
			for _, window := range []*wire.FrameWindow{stream.window, reader.FrameWindow} {
				messages, err := window.Flush(time.Now())
				requireOK(t, err)
				if len(messages) != 1 {
					t.Fatalf("Expected one control message, got %d", len(messages))
				}
				var state ControlState
				requireOK(t, json.Unmarshal(messages[0].Data, &state))
				if state.Owner != next.OwnerKey() || state.Epoch != epoch || state.Draining {
					t.Fatalf("A delayed release replaced the new owner: %+v", state)
				}
			}
		})
	})
	t.Run("Should cancel blocked input when the viewer disconnects", func(t *testing.T) {
		t.Parallel()
		tickets := NewAttachTickets()
		ticket, err := tickets.Mint(actor, b, false, 0)
		requireOK(t, err)
		control := NewSessionControl(fenceDriver{})
		hub := NewStreamHub("p", "ws", "tab", tickets, control)
		viewer, err := hub.Attach(ticket.Token, b.Mode, &viewerBuffer{})
		requireOK(t, err)
		started := make(chan struct{})
		result := make(chan error, 1)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		go func() {
			result <- viewer.Handle(ctx, "mouse", time.Time{}, func(work context.Context, _ uint64) error {
				close(started)
				<-work.Done()
				return work.Err()
			})
		}()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		requireOK(t, viewer.Disconnect(ctx))
		requireCode(t, <-result, ErrorCodeControlLost)
		if control.Observe().Owner != Unclaimed {
			t.Fatal(control.Observe())
		}
	})
}

func testInputStream(t *testing.T, mode string, page PageDriver) *Stream {
	t.Helper()
	w := wire.NewFrameWindow(nil)
	control := NewSessionControl(fenceDriver{})
	a := Actor{Kind: ActorHuman, ID: "viewer", ProfileID: "profile", WorkspaceID: "ws"}
	hub := NewStreamHub(a.ProfileID, a.WorkspaceID, "tab", NewAttachTickets(), control)
	viewer := &Viewer{mode: mode, actor: a, window: w, hub: hub}
	tab := &liveTab{driver: page, control: control, hub: hub, vault: &VaultFill{}}
	tab.media.life = t.Context()
	tab.info.Viewport = Viewport{Width: 1280, Height: 800}
	s := &Stream{viewer: viewer, window: w, tab: tab}
	s.SetCaptureLimits(960, 60, 8)
	return s
}

func TestStreamInput(t *testing.T) {
	t.Parallel()
	t.Run("Should send only the marked key result to its focused viewer once", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var sent, observations int
		var duringKey func()
		var unavailable, missing bool
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, out any) error {
			switch method {
			case cdpCreateWorld:
				observations++
				if unavailable {
					return errors.New("no isolated world")
				}
				return json.Unmarshal([]byte(`{"executionContextId":11}`), out)
			case cdpEvaluate:
				expr := params.(map[string]any)[fieldExpression].(string)
				switch expr {
				case focusedChildFrame:
					return json.Unmarshal([]byte(`{"result":{"type":"object","subtype":"null"}}`), out)
				case readShortcutScript:
					if missing {
						return json.Unmarshal([]byte(`{"result":{"value":null}}`), out)
					}
					return json.Unmarshal([]byte(`{"result":{"value":false}}`), out)
				default:
					if !strings.HasPrefix(expr, armShortcutScript) || strings.Contains(expr, "id-") {
						t.Fatal("The isolated listener received the client ID or an unexpected script.")
					}
					return json.Unmarshal([]byte(`{"result":{"value":true}}`), out)
				}
			case cdpDispatchKeyEvent:
				sent++
				p := params.(map[string]any)
				if p["shortcut_id"] != nil || p["code"] != "KeyK" {
					t.Fatal("The page received a report ID or lost the key.")
				}
				if duringKey != nil {
					duringKey()
				}
			}
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		c := s.tab.control
		defer c.Close()
		c.bindPage(s.tab)
		s.tab.info.Runtime = RuntimeHeadless
		s.tab.media.mainFrameID = "main"
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"web","on_screen":true,"focused":true}`)))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"take_control"}`)))
		other := wire.NewFrameWindow(nil)
		s.tab.hub.viewers[&Viewer{mode: AttachRead, actor: s.viewer.actor, window: other, hub: s.tab.hub}] = struct{}{}
		press := func(id string, action string, wantReport bool) {
			t.Helper()
			input := map[string]any{
				fieldType:      fieldKey,
				"action":       action,
				fieldKey:       "k",
				"code":         "KeyK",
				fieldModifiers: 2,
			}
			if id != "" {
				input["shortcut_id"] = id
			}
			raw, err := json.Marshal(input)
			requireOK(t, err)
			before := sent
			requireOK(t, s.Handle(ctx, raw))
			if sent != before+1 {
				t.Fatal("The page did not receive the key exactly once.")
			}
			items, err := s.window.Flush(time.Now())
			requireOK(t, err)
			if !wantReport {
				if len(items) != 0 {
					t.Fatal("An ineligible key produced a report.")
				}
				return
			}
			var fields map[string]any
			if len(items) != 1 || json.Unmarshal(items[0].Data, &fields) != nil || len(fields) != 3 ||
				fields[fieldType] != eventKeyReport || fields["shortcut_id"] != id || fields["used"] != false {
				t.Fatal("Expected one report with only the input ID and the boolean result.")
			}
		}
		press("", cdpRawKeyDown, false)
		press("id-up", cdpKeyUp, false)
		press("id-down", cdpKeyDown, false)
		press(strings.Repeat("a", 65), cdpRawKeyDown, false)
		if observations != 0 {
			t.Fatal("The daemon observed an unmarked or invalid key.")
		}
		press("id-once", cdpRawKeyDown, true)
		press("id-once", cdpRawKeyDown, false)
		login := LoginReceipt{ID: "sign-in", Requester: s.viewer.actor}
		requireOK(t, s.tab.pinLogin(ctx, login))
		press("id-login", cdpRawKeyDown, true)
		requireOK(t, s.tab.finishLogin(ctx, login.ID))
		unavailable = true
		press("id-observer", cdpRawKeyDown, false)
		unavailable = false
		missing = true
		press("id-silent", cdpRawKeyDown, false)
		missing = false
		duringKey = func() { c.documentChanged("new") }
		press("id-navigate", cdpRawKeyDown, false)
		duringKey = func() {
			c.invalidateFrameInput(CDPEvent{Method: cdpPageNavigatedWithinDocument}, pageEvent{FrameID: "main"})
		}
		press("id-fragment", cdpRawKeyDown, false)
		duringKey = func() {
			requireOK(
				t,
				s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"web","on_screen":true,"focused":false}`)),
			)
		}
		press("id-blur", cdpRawKeyDown, false)
		duringKey = nil
		beforeBlurred := observations
		press("id-unfocused", cdpRawKeyDown, false)
		if observations != beforeBlurred {
			t.Fatal("The daemon observed a key from a viewer without focus.")
		}
		items, err := other.Flush(time.Now())
		requireOK(t, err)
		if len(items) != 0 {
			t.Fatal("A second viewer received a key report.")
		}
	})
	t.Run("Should clear only the departing stream from the page visibility hold", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s := testInputStream(t, AttachOperate, mockPage{})
		s.window.Pause(true)
		s.tab.hub.viewers[s.viewer] = struct{}{}
		other := &Viewer{mode: AttachRead, actor: s.viewer.actor, window: &viewerBuffer{}, hub: s.tab.hub}
		other.actor.ID = "other"
		s.tab.hub.viewers[other] = struct{}{}
		second := &Stream{viewer: other, tab: s.tab}
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"viewer","on_screen":true}`)))
		requireOK(t, second.Handle(ctx, []byte(`{"type":"on_screen","client_id":"other","on_screen":true}`)))
		requireCode(
			t,
			second.Handle(ctx, []byte(`{"type":"on_screen","client_id":"viewer","on_screen":false}`)),
			ErrorCodePermissionDenied,
		)
		requireOK(t, other.Disconnect(ctx))
		if !s.tab.control.sleepHeld() {
			t.Fatal("A paused desktop viewer lost its hold.")
		}
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"viewer","on_screen":false}`)))
		if s.tab.control.sleepHeld() {
			t.Fatal("A hidden page kept its hold.")
		}
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"viewer","on_screen":true}`)))
		requireOK(t, s.viewer.Disconnect(ctx))
		if s.tab.control.sleepHeld() {
			t.Fatal("A disconnected viewer kept its hold.")
		}
	})
	t.Run("Should bind credentials to the current challenge and document", func(t *testing.T) {
		t.Parallel()
		calls := 0
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
			calls++
			args, ok := params.(map[string]any)
			if !ok || method != "Fetch.continueWithAuth" || args[fieldRequestID] != "challenge" {
				t.Fatalf("unexpected auth request %s", method)
			}
			reply, ok := args["authChallengeResponse"].(map[string]string)
			if !ok || reply[fieldResponse] != "ProvideCredentials" || reply["username"] != "user" ||
				reply["password"] != "pass" {
				t.Fatal("Expected credentials for the current challenge.")
			}
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		ctx := t.Context()
		s.viewer.actor.IsOperator = true
		requireOK(t, s.tab.control.Take(ctx, s.viewer.actor))
		s.tab.values = &RedactedValues{}
		current := &Dialog{Type: "http_auth", DialogID: "current", DocumentGen: 2}
		s.tab.info.PendingDialog = current
		s.tab.media.authRequest = "challenge"
		observer := wire.NewFrameWindow(nil)
		s.tab.hub.viewers[&Viewer{mode: AttachRead, window: observer}] = struct{}{}
		reject := func(input []byte) {
			t.Helper()
			requireOK(t, s.Handle(ctx, input))
			messages, err := s.window.Flush(time.Time{})
			requireOK(t, err)
			if len(messages) != 1 || messages[0].Binary {
				t.Fatalf("Expected one error control message, got %d messages.", len(messages))
			}
			var notice struct {
				Type, Message string
				Code          ErrorCode
			}
			requireOK(t, json.Unmarshal(messages[0].Data, &notice))
			if notice.Type != eventError || notice.Code != ErrorCodeStaleRef || notice.Message == "" {
				t.Fatal("Expected a stale dialog error for the sender.")
			}
		}
		const credentials = `"accept":true,"username":"user","password":"pass"}`
		for _, identity := range []string{
			``,
			`"dialog_id":"current",`,
			`"document_gen":2,`,
			`"dialog_id":"previous","document_gen":2,`,
			`"dialog_id":"current","document_gen":1,`,
		} {
			reject([]byte(`{"type":"dialog",` + identity + credentials))
		}
		reject([]byte(`{"type":"dialog","accept":false}`))
		messages, err := observer.Flush(time.Time{})
		requireOK(t, err)
		if len(messages) != 0 {
			t.Fatal("Another viewer received a dialog error.")
		}
		if calls != 0 || s.tab.info.PendingDialog != current {
			t.Fatal("A stale answer reached the current challenge.")
		}
		input := []byte(`{"type":"dialog","dialog_id":"current","document_gen":2,` + credentials)
		requireOK(t, s.Handle(ctx, input))
		if calls != 1 || s.tab.info.PendingDialog != nil {
			t.Fatal("Expected one answer to close the current challenge.")
		}
	})
	t.Run("Should keep input from the initial popup viewport across the first resize", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := &servicePage{}
		s := testInputStream(t, AttachOperate, page)
		control := s.tab.control
		defer control.Close()
		requireOK(t, control.Take(ctx, s.viewer.actor))
		s.tab.commitStreamLocked(pageEvent{})
		inputs := []struct {
			frame        string
			acrossResize bool
		}{
			{`{"type":"mouse","action":"mousePressed","button":"left","buttons":1,"revision":0,"generation":1}`, false},
			{`{"type":"mouse","action":"mouseReleased","button":"left","revision":0,"generation":1}`, true},
			{`{"type":"key","action":"keyDown","key":"a","revision":0,"generation":1}`, true},
			{`{"type":"text","text":"boxes","revision":0,"generation":1}`, true},
			{`{"type":"wheel","deltaY":10,"revision":0,"generation":1}`, false},
		}
		for _, input := range inputs {
			requireOK(t, s.Handle(ctx, []byte(input.frame)))
		}
		missing := []byte(`{"type":"key","action":"keyDown","key":"a","generation":1}`)
		requireCode(t, s.Handle(ctx, missing), ErrorCodePermissionDenied)
		requireOK(t, s.Handle(ctx, []byte(`{"type":"resize","width":800,"height":600}`)))
		for _, input := range inputs {
			err := s.Handle(ctx, []byte(input.frame))
			if input.acrossResize {
				requireOK(t, err)
			} else {
				requireCode(t, err, ErrorCodePermissionDenied)
			}
		}
		requireCode(t, s.Handle(ctx, missing), ErrorCodePermissionDenied)
		s.tab.commitStreamLocked(pageEvent{})
		for _, input := range inputs {
			requireCode(t, s.Handle(ctx, []byte(input.frame)), ErrorCodePermissionDenied)
		}
		want := []string{
			cdpDispatchMouseEvent,
			cdpDispatchMouseEvent,
			cdpDispatchKeyEvent,
			cdpInsertText,
			cdpDispatchMouseEvent,
			"Emulation.setDeviceMetricsOverride",
			cdpDispatchMouseEvent,
			cdpDispatchKeyEvent,
			cdpInsertText,
		}
		if got := page.recordedMethods(); !slices.Equal(got, want) {
			t.Fatalf("First viewport input = %v, want %v", got, want)
		}
	})
	t.Run("Should keep keys and text in order across a resize only for the same document", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := &servicePage{}
		var points []cursorPoint
		s := testInputStream(t, AttachOperate, mockPage{
			PageDriver: page,
			call: func(ctx context.Context, sid string, epoch uint64, method string, params, out any) error {
				if method == cdpDispatchMouseEvent {
					fields, ok := params.(map[string]any)
					if !ok {
						t.Fatalf("Unexpected mouse parameters: %v", params)
					}
					if fields[fieldType] != cdpMouseReleased {
						x, xOK := fields["x"].(float64)
						y, yOK := fields["y"].(float64)
						if !xOK || !yOK {
							t.Fatalf("Missing mouse point: %v", fields)
						}
						points = append(points, cursorPoint{x, y})
					}
				}
				return page.Call(ctx, sid, epoch, method, params, out)
			},
		})
		control := s.tab.control
		defer control.Close()
		requireOK(t, control.Take(ctx, s.viewer.actor))
		s.tab.commitStreamLocked(pageEvent{})
		requireOK(t, s.Handle(ctx, []byte(`{"type":"resize","width":800,"height":600}`)))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"resize","width":640,"height":480}`)))
		page.resetMethods()

		key := []byte(`{"type":"key","action":"keyDown","key":"a","revision":1,"generation":1}`)
		text := []byte(`{"type":"text","text":"boxes","revision":1,"generation":1}`)
		requireOK(t, s.Handle(ctx, key))
		requireOK(t, s.Handle(ctx, text))
		for _, input := range []string{
			`{"type":"mouse","action":"mouseReleased","button":"left","revision":0,"generation":1}`,
			`{"type":"key","action":"keyDown","key":"a","revision":0,"generation":1}`,
			`{"type":"mouse","action":"mouseMoved","x":400,"y":300,"revision":1,"generation":1}`,
			`{"type":"wheel","deltaY":10,"x":200,"y":150,"revision":1,"generation":1}`,
		} {
			requireOK(t, s.Handle(ctx, []byte(input)))
		}
		for _, input := range []string{
			`{"type":"mouse","action":"mousePressed","button":"left","buttons":1,"revision":1,"generation":1}`,
			`{"type":"select_menu","index":0,"revision":1,"generation":1}`,
			`{"type":"wheel","deltaY":10,"revision":0,"generation":1}`,
			`{"type":"text","text":"boxes","generation":1}`,
			`{"type":"key","action":"keyDown","key":"a","revision":3,"generation":1}`,
		} {
			requireCode(t, s.Handle(ctx, []byte(input)), ErrorCodePermissionDenied)
		}
		s.tab.commitStreamLocked(pageEvent{})
		requireCode(t, s.Handle(ctx, key), ErrorCodePermissionDenied)
		requireCode(t, s.Handle(ctx, text), ErrorCodePermissionDenied)
		if !slices.Equal(points, []cursorPoint{{320, 240}, {160, 120}}) {
			t.Fatalf("Mapped hover and wheel = %v", points)
		}
		want := []string{
			cdpDispatchKeyEvent, cdpInsertText, cdpDispatchMouseEvent, cdpDispatchKeyEvent,
			cdpDispatchMouseEvent, cdpDispatchMouseEvent,
		}
		if got := page.recordedMethods(); !slices.Equal(got, want) {
			t.Fatalf("Unexpected input across a resize and a document change: %v", got)
		}
	})
	t.Run("Should reject a key from an old viewport if control or the document changes", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			page := &servicePage{}
			s := testInputStream(t, AttachOperate, page)
			control := s.tab.control
			defer control.Close()
			requireOK(t, control.Take(ctx, s.viewer.actor))
			requireOK(t, s.Handle(ctx, []byte(`{"type":"resize","width":800,"height":600}`)))
			requireOK(t, s.Handle(ctx, []byte(`{"type":"resize","width":640,"height":480}`)))
			page.resetMethods()
			key := []byte(`{"type":"key","action":"keyDown","key":"a","revision":1,"generation":0}`)

			// The same operator takes control again after the first frame check.
			var msg streamInput
			requireOK(t, json.Unmarshal(key, &msg))
			requireOK(t, s.validateFrame(fieldKey, &msg))
			requireOK(t, control.Release(ctx, s.viewer.actor))
			requireOK(t, control.Take(ctx, s.viewer.actor))
			requireCode(t, s.handleInput(ctx, fieldKey, msg), ErrorCodePermissionDenied)

			// The document changes while the admitted key waits for its turn.
			result := make(chan error, 1)
			s.viewer.input.Lock()
			go func() { result <- s.Handle(ctx, key) }()
			synctest.Wait()
			s.tab.mu.Lock()
			s.tab.commitStreamLocked(pageEvent{})
			s.tab.mu.Unlock()
			s.viewer.input.Unlock()
			requireCode(t, <-result, ErrorCodePermissionDenied)
			if got := page.recordedMethods(); len(got) != 0 {
				t.Fatalf("An obsolete key reached the page: %v", got)
			}
		})
	})
	t.Run("Should release held input across a resize without reclaiming control", func(t *testing.T) {
		t.Parallel()
		var actions []string
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
			if method == "Emulation.setDeviceMetricsOverride" {
				return nil
			}
			args, ok := params.(map[string]any)
			action, valid := args[fieldType].(string)
			if !ok || !valid || method != cdpDispatchMouseEvent && method != cdpDispatchKeyEvent {
				t.Fatalf("unexpected input %s %+v", method, params)
			}
			actions = append(actions, action)
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		ctx := t.Context()
		control := s.tab.control
		requireOK(t, control.Take(ctx, s.viewer.actor))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"resize","width":800,"height":600}`)))
		press := []byte(`{"type":"mouse","action":"mousePressed","button":"left","buttons":1,"revision":1}`)
		release := []byte(`{"type":"mouse","action":"mouseReleased","button":"left","revision":1}`)
		requireOK(t, s.Handle(ctx, press))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"key","action":"rawKeyDown","key":"Shift","revision":1}`)))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"resize","width":640,"height":480}`)))
		requireCode(t, s.Handle(ctx, press), ErrorCodePermissionDenied)
		otherDoc := []byte(`{"type":"mouse","action":"mouseReleased","button":"left","revision":1,"generation":1}`)
		requireCode(t, s.Handle(ctx, otherDoc), ErrorCodePermissionDenied)
		requireOK(t, s.Handle(ctx, release))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"key","action":"keyUp","key":"Shift","revision":1}`)))
		requireOK(t, control.Release(ctx, s.viewer.actor))
		key := []byte(`{"type":"key","action":"keyDown","key":"a","revision":1}`)
		text := []byte(`{"type":"text","text":"a","revision":1}`)
		requireCode(t, s.Handle(ctx, key), ErrorCodePermissionDenied)
		requireCode(t, s.Handle(ctx, text), ErrorCodePermissionDenied)
		if control.Observe().Owner != Unclaimed {
			t.Fatal("Input from the old viewport claimed the free page.")
		}
		agent := Actor{
			Kind:          ActorAgent,
			ID:            "agent",
			RunID:         "run",
			RunGeneration: 1,
			ProfileID:     "profile",
			WorkspaceID:   "ws",
		}
		requireOK(t, control.Take(ctx, agent))
		requireCode(t, s.Handle(ctx, release), ErrorCodePermissionDenied)
		requireCode(t, s.Handle(ctx, key), ErrorCodePermissionDenied)
		requireCode(t, s.Handle(ctx, text), ErrorCodePermissionDenied)
		requireOK(t, control.Release(ctx, agent))
		want := []string{cdpMousePressed, cdpRawKeyDown, cdpMouseReleased, cdpKeyUp}
		if !slices.Equal(actions, want) {
			t.Fatalf("actions = %v, want %v", actions, want)
		}
	})
	t.Run("Should reject a click that waits for Fill and allow releases from the old frame", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			ack := make(chan struct{})
			var actions []string
			s := testInputStream(t, AttachOperate, mockPage{
				call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
					args, _ := params.(map[string]any)
					switch method {
					case "Emulation.setDeviceMetricsOverride":
						if args[fieldWidth] == 900 {
							<-ack
						}
					case cdpDispatchMouseEvent, cdpDispatchKeyEvent:
						action, _ := args[fieldType].(string)
						actions = append(actions, action)
					}
					return nil
				},
			})
			tab := s.tab
			tab.hub.viewers[s.viewer] = struct{}{}
			requireOK(t, tab.control.Take(ctx, s.viewer.actor))
			epoch := tab.control.Observe().Epoch
			requireOK(t, tab.resizeMedia(ctx, epoch, Viewport{Mode: viewportFill, Width: 800, Height: 600}))
			press := []byte(
				`{"type":"mouse","action":"mousePressed","button":"left","buttons":1,"x":40,"y":60,"revision":1}`,
			)
			requireOK(t, s.Handle(ctx, press))
			requireOK(t, s.Handle(ctx, []byte(`{"type":"key","action":"rawKeyDown","key":"Shift","revision":1}`)))
			err := s.setDisplay(ctx, displayRequest{CSSWidth: 900, CSSHeight: 600, DPR: 2})
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Expected a display timeout, got %v", err)
			}
			result := make(chan error, 1)
			go func() { result <- s.Handle(ctx, press) }()
			synctest.Wait()
			select {
			case err := <-result:
				t.Fatalf("The press did not wait for Fill: %v", err)
			default:
			}
			close(ack)
			requireCode(t, <-result, ErrorCodePermissionDenied)
			if _, revision := tab.media.viewport.Current(); revision != 2 || len(actions) != 2 {
				t.Fatalf("The stale press reached CDP: revision=%d, actions=%v", revision, actions)
			}
			requireOK(
				t,
				s.Handle(ctx, []byte(`{"type":"mouse","action":"mouseReleased","button":"left","revision":1}`)),
			)
			requireOK(t, s.Handle(ctx, []byte(`{"type":"key","action":"keyUp","key":"Shift","revision":1}`)))
			if !slices.Equal(actions, []string{cdpMousePressed, cdpRawKeyDown, cdpMouseReleased, cdpKeyUp}) {
				t.Fatalf("Unexpected input across Fill: %v", actions)
			}
		})
	})
	t.Run("Should keep the shared cast when a larger viewer leaves during restart", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			socket, disconnect := context.WithCancel(ctx)
			defer disconnect()
			starts := 0
			page := mockPage{
				PageDriver: &servicePage{},
				call: func(work context.Context, _ string, _ uint64, method string, _, _ any) error {
					if method == "Page.startScreencast" {
						starts++
						if starts == 2 {
							disconnect()
						}
					}
					return work.Err()
				},
			}
			existing := testInputStream(t, AttachOperate, page)
			joining := testInputStream(t, AttachOperate, page)
			joining.tab = existing.tab
			joining.SetCaptureLimits(1280, 60, 8)
			requireOK(t, existing.setCasting(ctx, true))
			defer func() { requireOK(t, existing.setCasting(ctx, false)) }()
			requireOK(t, joining.setCasting(socket, true))
			if socket.Err() == nil || existing.castFailed.Load() {
				t.Fatal("The other viewer lost its stream or the restart did not run.")
			}
			requireOK(t, joining.setCasting(socket, false))
			done := make(chan error, 1)
			go func() {
				done <- existing.tab.deliverCast(ctx, CDPEvent{Params: []byte(`{"data":"image","sessionId":3}`)})
			}()
			synctest.Wait()
			if existing.takePicture(time.Now()) == nil || existing.castFailed.Load() {
				t.Fatal("The remaining viewer did not receive the next picture.")
			}
			requireOK(t, <-done)
		})
	})
	t.Run("Should drain events and stop casting while disconnect waits for a late Fill reply", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			ack := make(chan struct{})
			frameACK := make(chan struct{})
			frames := 0
			page := mockPage{
				call: func(_ context.Context, _ string, _ uint64, method string, _, _ any) error {
					switch method {
					case "Emulation.setDeviceMetricsOverride":
						<-ack
					case "Page.screencastFrameAck":
						frames++
						<-frameACK
					}
					return nil
				},
			}
			popup := &popupPage{
				PageDriver: page,
				opener:     &liveTab{control: NewSessionControl(fenceDriver{})},
				sid:        "popup",
				subs:       make(map[chan CDPEvent]string),
			}
			s := testInputStream(t, AttachOperate, popup)
			tab := s.tab
			tab.hub.viewers[s.viewer] = struct{}{}
			tab.info.Viewport.Mode = viewportFill
			requireOK(t, tab.control.Take(ctx, s.viewer.actor))
			requireOK(t, s.setCasting(ctx, true))
			err := s.setDisplay(ctx, displayRequest{DPR: 2, CSSWidth: 900, CSSHeight: 600})
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Expected a display timeout, got %v", err)
			}
			if _, rev := tab.media.viewport.Current(); rev != 0 {
				t.Error("Fill published before the reply.")
			}
			frame := CDPEvent{
				SessionID: popup.sid, Method: headless.ScreencastFrameEvent,
				Params: []byte(`{"data":"image","sessionId":1}`),
			}
			popup.send(frame)
			synctest.Wait()
			if frames != 1 {
				t.Fatal("The first frame did not reach the ACK handler.")
			}
			for range 257 {
				popup.send(CDPEvent{SessionID: popup.sid, Method: "Page.loadEventFired"})
			}
			popup.send(frame)
			close(frameACK)
			time.Sleep(time.Second / 8)
			synctest.Wait()
			if frames != 2 || s.latest.Load() != nil || s.castFailed.Load() {
				t.Error("The subscriber must acknowledge and discard frames during Fill.")
			}
			requireOK(t, s.setCasting(ctx, false))
			disconnected := make(chan error, 1)
			go func() { disconnected <- s.viewer.Disconnect(ctx) }()
			synctest.Wait()
			if state := tab.control.Observe(); state.Draining || state.Owner != s.viewer.actor.OwnerKey() {
				t.Errorf("Disconnect fenced a pending resize: %+v", state)
			}
			close(ack)
			requireOK(t, <-disconnected)
			if view := tab.snapshot(); view.Viewport.Width != 900 || view.Control.Owner != Unclaimed ||
				view.Control.Draining {
				t.Fatalf("Disconnect lost the resized page: %+v", view)
			}
		})
	})
	t.Run("Should expire navigation before a stalled screenshot without marking the page loading", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			ack := make(chan struct{})
			started := make(chan struct{})
			s := testInputStream(t, AttachOperate, mockPage{
				call: func(_ context.Context, _ string, _ uint64, method string, _, out any) error {
					if method != "Page.captureScreenshot" {
						t.Errorf("Unexpected command after the navigation deadline: %s", method)
						return nil
					}
					close(started)
					<-ack
					return json.Unmarshal([]byte(`{"data":"image"}`), out)
				},
			})
			tab := s.tab
			before := tab.snapshot()
			captured := make(chan error, 1)
			go func() {
				_, _, err := tab.captureScreenshot(ctx, nil, captureSurface, &before.NavigationID)
				captured <- err
			}()
			<-started
			start := time.Now()
			_, err := tab.navigate(ctx, before.Control.Epoch, NavigateRequest{Reload: true, TimeoutMS: 25}, NavGuard{})
			requireCode(t, err, ErrorCodeTimeout)
			if time.Since(start) != 25*time.Millisecond || !tab.nav.command.TryLock() {
				t.Fatal("The stalled capture blocked navigation commands.")
			}
			tab.nav.command.Unlock()
			close(ack)
			requireOK(t, <-captured)
			if view := tab.snapshot(); view.Loading || view.NavigationID != before.NavigationID ||
				view.LoadError != nil {
				t.Fatalf("An expired navigation changed the page: %+v", view)
			}
		})
	})
	t.Run("Should keep an attached viewer live through take, click, navigation and another click", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		m, _, operator, _ := loginService(t)
		frame := []byte(`{"data":"` + base64.StdEncoding.EncodeToString(testStreamJPEG(t)) + `"}`)
		var stream *Stream
		now := time.Now()
		captures := 0
		page := mockPage{PageDriver: &servicePage{}, call: func(
			ctx context.Context, _ string, _ uint64, method string, params, out any,
		) error {
			switch method {
			case "Page.navigate":
				// A timer armed before navigation can fire after the loading notice.
				_, active, err := stream.CaptureDelay(ctx)
				if err != nil || active {
					t.Errorf("The outgoing page scheduled a capture: active=%t, err=%v", active, err)
				}
				now = now.Add(time.Second)
				_, err = stream.Next(ctx, now)
				if captures != 1 {
					t.Error("A pending timer captured the outgoing page.")
				}
				return err
			case "Page.captureScreenshot":
				captures++
				return json.Unmarshal(frame, out)
			case cdpEvaluate:
				args, _ := params.(map[string]any)
				if args[fieldExpression] == "document.readyState" {
					return json.Unmarshal([]byte(`{"result":{"value":"complete"}}`), out)
				}
				if out != nil {
					return json.Unmarshal([]byte(`{"result":{"value":{"url":"https://example.test/form"}}}`), out)
				}
			}
			return nil
		}}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }
		tab, err := m.Open(ctx, operator, OpenRequest{Viewport: Viewport{Mode: viewportFill}})
		requireOK(t, err)
		binding := AttachBinding{operator.ProfileID, operator.WorkspaceID, tab.TabID, AttachOperate}
		ticket, err := m.MintAttachTicket(ctx, operator, binding)
		requireOK(t, err)
		stream, err = m.Attach(ctx, operator, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, stream.Close(ctx)) }()
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"display","css_width":640,"css_height":480,"dpr":2}`)))
		paint := func() {
			t.Helper()
			_, active, err := stream.CaptureDelay(ctx)
			requireOK(t, err)
			if !active {
				t.Fatal("No frame was scheduled.")
			}
			now = now.Add(time.Second)
			messages, err := stream.Next(ctx, now)
			requireOK(t, err)
			if len(messages) == 0 || !messages[len(messages)-1].Binary || len(messages[len(messages)-1].Data) == 0 {
				t.Fatal("The viewer did not receive a page image.")
			}
			for _, msg := range messages {
				if msg.Binary {
					stream.window.Ack(now)
				}
			}
		}
		paint()
		_, err = m.SetControl(ctx, operator, tab.TabID, ControlTake)
		requireOK(t, err)
		x, y := 20.0, 30.0
		click := ActRequest{Action: "click", X: &x, Y: &y}
		_, err = m.Act(ctx, operator, tab.TabID, click)
		requireOK(t, err)
		const destination = "https://example.test/form"
		result, err := m.Navigate(ctx, operator, tab.TabID, NavigateRequest{URL: destination})
		requireOK(t, err)
		paint()
		act, err := m.Act(ctx, operator, tab.TabID, click)
		requireOK(t, err)
		live, err := m.Get(ctx, operator, tab.TabID)
		requireOK(t, err)
		if result.URL != destination || captures != 2 || !act.OK || live.State != "ready" || live.Control.Draining {
			t.Fatalf("The destination lost the live viewer: captures=%d, tab=%+v", captures, live)
		}
	})
	t.Run("Should capture the new static page without waiting for input or a screencast event", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		frame := testStreamJPEG(t)
		encoded := []byte(`{"data":"` + base64.StdEncoding.EncodeToString(frame) + `"}`)
		captures := 0
		s := testInputStream(t, AttachOperate, mockPage{
			PageDriver: &servicePage{},
			call: func(_ context.Context, _ string, _ uint64, method string, _, out any) error {
				if method == "Page.captureScreenshot" {
					captures++
					return json.Unmarshal(encoded, out)
				}
				return nil
			},
		})
		s.tab.hub.viewers[s.viewer] = struct{}{}
		s.SetCaptureLimits(0, 92, 30)
		defer func() { requireOK(t, s.setCasting(ctx, false)) }()
		now := time.Now()
		sendFrame := func() {
			t.Helper()
			delay, active, err := s.CaptureDelay(ctx)
			requireOK(t, err)
			if !active || delay > 200*time.Millisecond {
				t.Fatalf("The static page has no prompt capture: active=%t, delay=%v", active, delay)
			}
			messages, err := s.Next(ctx, now)
			requireOK(t, err)
			if len(messages) == 0 || !bytes.Equal(messages[len(messages)-1].Data, frame) {
				t.Fatal("The static page did not receive a sharp frame.")
			}
			for _, message := range messages {
				if message.Binary {
					s.window.Ack(now)
				}
			}
			_, active, err = s.CaptureDelay(ctx)
			requireOK(t, err)
			if active {
				t.Fatal("Capture continued after the static frame.")
			}
		}
		sendFrame()
		s.tab.info.URL = "https://example.test/form"
		s.tab.notifyNavigation()
		now = now.Add(100 * time.Millisecond)
		sendFrame()
		if captures != 2 {
			t.Fatalf("Expected one capture per document, got %d.", captures)
		}
	})
	checkPendingScreenshot := func(t *testing.T, cancelViewer bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		capture, stop := context.WithCancel(ctx)
		defer stop()
		started := make(chan struct{})
		display := make(chan struct{})
		restored := make(chan struct{})
		frame := []byte(`{"data":"` + base64.StdEncoding.EncodeToString(testStreamJPEG(t)) + `"}`)
		page := mockPage{call: func(ctx context.Context, _ string, _ uint64, method string, _, result any) error {
			switch method {
			case "Page.captureScreenshot":
				close(started)
				defer close(restored)
				select {
				case <-ctx.Done():
					t.Error("The viewer canceled Chromium's pending screenshot.")
					return ctx.Err()
				case <-display:
					if ctx.Err() != nil {
						t.Error("The screenshot lost its reply before the display changed.")
					}
					return json.Unmarshal(frame, result)
				}
			case "Emulation.setEmulatedMedia":
				// The theme and metrics arrive in the same display request.
				close(display)
			case "Emulation.setDeviceMetricsOverride":
				select {
				case <-restored:
				default:
					t.Error("The screenshot can overwrite the new device metrics.")
				}
			}
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		s.tab.hub.viewers[s.viewer] = struct{}{}
		s.tab.info.Viewport.Mode = viewportFill
		s.tab.info.Scale = 1
		s.tab.info.ColorScheme = systemColorScheme
		s.SetCaptureLimits(0, 92, 30)
		done := make(chan error, 1)
		go func() {
			_, err := s.Next(capture, time.Now())
			done <- err
		}()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if cancelViewer {
			stop()
		}
		requireOK(
			t,
			s.Handle(ctx, []byte(`{"type":"display","dpr":2,"css_width":1379,"css_height":728,"theme":"dark"}`)),
		)
		if err := <-done; !cancelViewer {
			requireOK(t, err)
		} else if !errors.Is(err, context.Canceled) {
			t.Fatalf("The viewer received a canceled screenshot: %v", err)
		}
		if s.tab.snapshot().Scale != 2 || !s.window.NeedsFrame() {
			t.Fatal("The stream did not request a new frame at 2×.")
		}
	}
	t.Run("Should apply new metrics after a pending screenshot restores the old display", func(t *testing.T) {
		t.Parallel()
		checkPendingScreenshot(t, false)
	})
	t.Run("Should wait for Chromium to restore metrics after a viewer cancels a screenshot", func(t *testing.T) {
		t.Parallel()
		checkPendingScreenshot(t, true)
	})
	t.Run("Should use the published DPR for an agent screenshot during a density change", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			ack := make(chan struct{})
			page := mockPage{
				call: func(_ context.Context, _ string, _ uint64, method string, params, result any) error {
					switch method {
					case "Emulation.setDeviceMetricsOverride":
						<-ack
					case "Page.captureScreenshot":
						args, ok := params.(map[string]any)
						if !ok {
							t.Errorf("Unexpected screenshot parameters: %v", params)
						}
						clip, ok := args["clip"].(map[string]any)
						if !ok || clip[fieldScale] != 0.5 || clip[fieldWidth] != 900 || clip[fieldHeight] != 600 {
							t.Errorf("The agent requested the wrong CSS clip: %v", clip)
						}
						return json.Unmarshal([]byte(`{"data":"AQID"}`), result)
					}
					return nil
				},
			}
			s := testInputStream(t, AttachOperate, page)
			s.tab.hub.viewers[s.viewer] = struct{}{}
			s.tab.info.Viewport.Mode = viewportFill
			s.tab.info.Scale = 1
			display := make(chan error, 1)
			go func() { display <- s.setDisplay(ctx, displayRequest{CSSWidth: 900, CSSHeight: 600, DPR: 2}) }()
			synctest.Wait()
			captured := make(chan error, 1)
			go func() {
				_, err := s.tab.capture(ctx, captureCSS)
				captured <- err
			}()
			synctest.Wait()
			close(ack)
			requireOK(t, <-display)
			requireOK(t, <-captured)
		})
	})
	t.Run("Should wait for a late screenshot reply before applying new metrics", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ack := make(chan struct{})
			applied := make(chan struct{})
			s := testInputStream(t, AttachOperate, mockPage{
				call: func(ctx context.Context, _ string, _ uint64, method string, _, out any) error {
					switch method {
					case "Page.captureScreenshot":
						select {
						case <-ack:
							return json.Unmarshal([]byte(`{"data":"AQID"}`), out)
						case <-ctx.Done():
							return ctx.Err()
						}
					case "Emulation.setDeviceMetricsOverride":
						close(applied)
					}
					return nil
				},
			})
			_, err := s.tab.capture(t.Context(), captureCSS)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("The screenshot did not expire: %v", err)
			}
			box := Viewport{Mode: viewportFill, Width: 900, Height: 600}
			resized := make(chan error, 1)
			go func() { resized <- s.tab.resizeMedia(t.Context(), 1, box) }()
			synctest.Wait()
			select {
			case <-applied:
				t.Error("The resize preceded the screenshot reply.")
			default:
			}
			close(ack)
			requireOK(t, <-resized)
			if got := s.tab.snapshot(); got.Viewport != box || got.Control.Draining {
				t.Fatalf("The late reply did not preserve a usable tab: %+v", got)
			}
		})
	})
	t.Run("Should report the display timeout and publish the late reply on the same stream", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ack := make(chan struct{})
			s := testInputStream(t, AttachOperate, mockPage{
				call: func(ctx context.Context, _ string, _ uint64, _ string, _, _ any) error {
					select {
					case <-ack:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				},
			})
			s.tab.info.Viewport.Mode = viewportFill
			s.tab.hub.viewers[s.viewer] = struct{}{}
			request := []byte(`{"type":"display","css_width":900,"css_height":600,"dpr":2}`)
			requireOK(t, s.Handle(t.Context(), request))
			messages, err := s.window.Flush(time.Now())
			requireOK(t, err)
			if len(messages) != 1 || !bytes.Contains(messages[0].Data, []byte(`"browser_display_failed"`)) {
				t.Errorf("The viewer did not receive the timeout error: %v", messages)
			}
			close(ack)
			synctest.Wait()
			box := Viewport{Mode: viewportFill, Width: 900, Height: 600}
			if info := s.tab.snapshot(); info.Viewport != box || info.Scale != 2 || info.Control.Draining {
				t.Fatalf("The late display reply did not update the live tab: %+v", info)
			}
			requireOK(t, s.Handle(t.Context(), request))
			requireViewportEvent(t, s, viewportMessage{
				Type: fieldViewport, Viewport: box, Width: 900, Height: 600, Scale: 2, Revision: 1,
			})
		})
	})
	t.Run("Should keep the last display and accept a later update after a driver failure", func(t *testing.T) {
		t.Parallel()
		var theme string
		reject := true
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
			switch method {
			case "Emulation.setEmulatedMedia":
				args, ok := params.(map[string]any)
				if !ok {
					t.Fatal(params)
				}
				features, ok := args["features"].([]map[string]string)
				if !ok || len(features) != 1 {
					t.Fatal(params)
				}
				theme = features[0][fieldValue]
			case "Emulation.setDeviceMetricsOverride":
				if reject {
					return errors.New("private driver detail")
				}
			default:
				t.Fatalf("unexpected display method %s", method)
			}
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		s.tab.hub.viewers[s.viewer] = struct{}{}
		s.tab.info.Viewport.Mode = viewportFill
		s.tab.info.Scale = 1
		s.tab.info.ColorScheme = systemColorScheme
		ctx := t.Context()
		first := []byte(`{"type":"display","css_width":1280,"css_height":800,"dpr":1,"theme":"dark"}`)
		next := []byte(`{"type":"display","css_width":640,"css_height":480,"dpr":2,"theme":"light"}`)
		// Both displays request the same raster width. The cap stays unchanged.
		capMessage := []byte(`{"type":"frame_cap","max_width":1280}`)
		frame := testStreamJPEG(t)
		sendStaticFrame := func() {
			t.Helper()
			now := time.Unix(1, 0)
			if !s.window.NeedsFrame() {
				t.Fatal("The display request did not schedule a fresh frame.")
			}
			requireOK(t, s.window.Offer(frame, false, now))
			messages, err := s.window.Next(now)
			requireOK(t, err)
			if len(messages) == 0 || !bytes.Equal(messages[len(messages)-1].Data, frame) {
				t.Fatal("The viewer did not receive the static frame.")
			}
			for _, message := range messages {
				if message.Binary {
					s.window.Ack(now)
				}
			}
		}
		requireOK(t, s.Handle(ctx, first))
		requireOK(t, s.Handle(ctx, capMessage))
		sendStaticFrame()
		previous := s.viewer.display
		requireOK(t, s.Handle(ctx, next))
		requireOK(t, s.Handle(ctx, capMessage))
		if s.viewer.display != previous || s.tab.info.Scale != 1 || s.tab.info.Viewport.Width != 1280 ||
			theme != "dark" {
			t.Fatalf("display = %+v, viewport = %+v, theme = %s", s.viewer.display, s.tab.info.Viewport, theme)
		}
		messages, err := s.window.Flush(time.Time{})
		requireOK(t, err)
		if len(messages) != 1 || strings.Contains(string(messages[0].Data), "private driver detail") {
			t.Fatalf("display messages = %+v", messages)
		}
		var failure struct{ Type, Code, Message string }
		requireOK(t, json.Unmarshal(messages[0].Data, &failure))
		if failure.Type != eventError || failure.Code != "browser_display_failed" || failure.Message == "" {
			t.Fatalf("display error = %+v", failure)
		}
		sendStaticFrame()
		requireOK(t, s.Handle(ctx, []byte(`{"type":"display","css_width":1280,"css_height":0,"dpr":1}`)))
		if s.viewer.display != previous {
			t.Fatalf("invalid height changed the display to %+v", s.viewer.display)
		}
		sendStaticFrame()
		reject = false
		requireOK(t, s.Handle(ctx, next))
		if s.tab.info.Scale != 2 || s.tab.info.Viewport.Width != 640 || theme != "light" {
			t.Fatalf("retry display = %+v, viewport = %+v, theme = %s", s.viewer.display, s.tab.info.Viewport, theme)
		}
	})
	t.Run("Should scroll a free viewport in CSS coordinates without taking control", func(t *testing.T) {
		t.Parallel()
		var events []map[string]any
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
			event, ok := params.(map[string]any)
			if !ok || method != cdpDispatchMouseEvent {
				t.Fatalf("unexpected input %s %+v", method, params)
			}
			events = append(events, event)
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		s.tab.info.Scale = 2
		s.tab.hub.viewers[s.viewer] = struct{}{}
		ctx := t.Context()
		requireOK(t, s.Handle(ctx, []byte(`{"type":"mouse","action":"mouseMoved","x":5,"y":10}`)))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"key","action":"keyUp","key":"Shift"}`)))
		if len(events) != 0 || s.tab.control.Observe().Owner != Unclaimed {
			t.Fatal("Passive input claimed the viewport.")
		}
		requireOK(t, s.Handle(ctx, []byte(`{"type":"wheel","x":5,"y":10,"deltaX":-3,"deltaY":12}`)))
		if len(events) != 1 || events[0][fieldType] != "mouseWheel" || events[0]["x"] != 5.0 ||
			events[0]["y"] != 10.0 || events[0]["deltaX"] != -3.0 || events[0]["deltaY"] != 12.0 {
			t.Fatalf("wheel events = %+v", events)
		}
		messages, err := s.window.Flush(time.Time{})
		requireOK(t, err)
		if state := s.tab.control.Observe(); len(messages) != 0 || state.Owner != Unclaimed || state.Epoch != 1 {
			t.Fatalf("Control after scroll = %+v, messages = %+v", state, messages)
		}
	})
	t.Run("Should sample the latest viewport cursor without delaying a press", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var mu sync.Mutex
			var lookups []string
			var lookupErr error
			observed := func() ([]string, error) {
				mu.Lock()
				defer mu.Unlock()
				return slices.Clone(lookups), lookupErr
			}
			var pressed bool
			release := make(chan struct{}, 1)
			page := mockPage{
				call: func(ctx context.Context, _ string, _ uint64, method string, params, result any) error {
					args, ok := params.(map[string]any)
					if !ok {
						return invalidAction()
					}
					if method == cdpDispatchMouseEvent {
						pressed = pressed || args[fieldType] == cdpMousePressed
						return nil
					}
					expr, ok := args[fieldExpression].(string)
					if !ok || method != cdpEvaluate {
						return invalidAction()
					}
					mu.Lock()
					lookups = append(lookups, expr)
					mu.Unlock()
					select {
					case <-ctx.Done():
						mu.Lock()
						lookupErr = ctx.Err()
						mu.Unlock()
						return ctx.Err()
					case <-release:
						return json.Unmarshal([]byte(`{"result":{"value":"pointer"}}`), result)
					}
				},
			}
			s := testInputStream(t, AttachOperate, page)
			ctx := t.Context()
			requireOK(t, s.tab.control.Take(ctx, s.viewer.actor))
			s.startCursor(ctx)
			defer s.stopCursor()
			send := func(raw string) {
				t.Helper()
				requireOK(t, s.Handle(ctx, []byte(raw)))
				synctest.Wait()
			}
			send(`{"type":"mouse","action":"mouseMoved","x":1,"y":2}`)
			send(`{"type":"mouse","action":"mouseMoved","x":3,"y":4}`)
			send(`{"type":"mouse","action":"mouseMoved","x":5,"y":6}`)
			send(`{"type":"mouse","action":"mousePressed","x":5,"y":6,"button":"left"}`)
			if queries, stopped := observed(); !pressed || len(queries) != 1 || stopped != nil {
				t.Fatalf("press = %v, queries = %d, error = %v", pressed, len(queries), stopped)
			}
			release <- struct{}{}
			time.Sleep(99 * time.Millisecond)
			synctest.Wait()
			messages, err := s.window.Flush(time.Time{})
			requireOK(t, err)
			if queries, _ := observed(); len(queries) != 1 || len(messages) != 1 {
				t.Fatalf("queries = %d, cursor messages = %+v", len(queries), messages)
			}
			var cursor struct{ Type, CSS string }
			requireOK(t, json.Unmarshal(messages[0].Data, &cursor))
			if cursor.Type != "cursor" || cursor.CSS != "pointer" {
				t.Fatalf("cursor message = %+v", cursor)
			}
			time.Sleep(time.Millisecond)
			synctest.Wait()
			queries, _ := observed()
			if len(queries) != 2 || !strings.Contains(queries[1], "elementFromPoint(5.000000,6.000000)") {
				t.Fatalf("cursor queries = %v", queries)
			}
			send(`{"type":"mouse","action":"mouseMoved","x":7,"y":8}`)
			time.Sleep(100 * time.Millisecond)
			synctest.Wait()
			requireOK(t, s.Close(ctx))
			if queries, stopped := observed(); len(queries) != 2 || !errors.Is(stopped, context.Canceled) {
				t.Fatalf("queries = %d, lookup error on close = %v", len(queries), stopped)
			}
		})
	})
	t.Run("Should restrict menu selection to the active human and pass the current epoch", func(t *testing.T) {
		t.Parallel()
		var epochs []uint64
		page := mockPage{
			call: func(_ context.Context, _ string, epoch uint64, method string, params, result any) error {
				if method != cdpEvaluate {
					t.Fatalf("method = %s", method)
				}
				epochs = append(epochs, epoch)
				args, ok := params.(map[string]any)
				if !ok || args[fieldReturnByValue] != true {
					t.Fatalf("menu parameters = %+v", params)
				}
				return json.Unmarshal([]byte(`{"result":{"value":true}}`), result)
			},
		}
		s := testInputStream(t, AttachOperate, page)
		ctx := t.Context()
		input := []byte(`{"type":"select_menu","index":0,"selector":"#choice","value":""}`)
		requireCode(t, s.Handle(ctx, input), ErrorCodePermissionDenied)
		requireOK(t, s.Handle(ctx, []byte(`{"type":"take_control"}`)))
		requireCode(t, s.Handle(ctx, []byte(`{"type":"select_menu","index":-1}`)), ErrorCodeInvalidRequest)
		requireOK(t, s.Handle(ctx, input))
		want := s.tab.control.Observe().Epoch
		requireOK(t, s.Handle(ctx, []byte(`{"type":"release_control"}`)))
		requireCode(t, s.Handle(ctx, input), ErrorCodePermissionDenied)
		if len(epochs) != 1 || epochs[0] != want || want == 0 {
			t.Fatalf("menu epochs = %v, want [%d]", epochs, want)
		}
	})
	t.Run("Should answer a probe without a capture or control while paused", func(t *testing.T) {
		t.Parallel()
		s := testInputStream(t, AttachRead, &servicePage{})
		requireOK(t, s.Handle(t.Context(), []byte(`{"type":"pause"}`)))
		requireOK(t, s.Handle(t.Context(), []byte(`{"type":"probe"}`)))
		now := time.Unix(1, 0)
		got, err := s.Next(t.Context(), now)
		requireOK(t, err)
		if len(got) != 1 || !got[0].Binary || len(got[0].Data) != 0 {
			t.Fatalf("probe messages = %+v", got)
		}
		requireOK(t, s.Handle(t.Context(), []byte(`{"type":"ack"}`)))
		requireOK(t, s.Handle(t.Context(), []byte(`{"type":"resume"}`)))
		got, err = s.window.Next(now)
		requireOK(t, err)
		if len(got) != 0 || s.tab.control.Observe().Owner != Unclaimed {
			t.Fatal("The probe repeated or changed control.")
		}
	})
	t.Run("Should cap each viewer at the negotiated capture limits", testStreamFrameCap)
	t.Run("Should keep each viewer connected while a page alert holds a screenshot", testStreamDialog)
}

func testStreamDialog(t *testing.T) {
	t.Helper()
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		frame := testStreamJPEG(t)
		encoded := []byte(`{"data":"` + base64.StdEncoding.EncodeToString(frame) + `"}`)
		started, answered := make(chan struct{}), make(chan struct{})
		captures := 0
		s := newDialogDisplayStream(t, mockPage{PageDriver: &servicePage{}, call: func(
			life context.Context, _ string, _ uint64, method string, _, out any,
		) error {
			switch method {
			case "Page.captureScreenshot":
				captures++
				if captures == 2 {
					close(started)
					select {
					case <-answered:
					case <-life.Done():
						return life.Err()
					}
				}
				return json.Unmarshal(encoded, out)
			case "Page.handleJavaScriptDialog":
				close(answered)
			}
			return nil
		}})
		tab, actor := s.tab, s.viewer.actor
		tab.hub.tickets = tab.manager.tickets
		s.SetCaptureLimits(0, 92, 30)
		attach := func() *Stream {
			t.Helper()
			binding := AttachBinding{actor.ProfileID, actor.WorkspaceID, tab.id, AttachRead}
			ticket, err := tab.manager.MintAttachTicket(ctx, actor, binding)
			requireOK(t, err)
			stream, err := tab.manager.Attach(ctx, actor, tab.id, ticket.Token, wire.NewFrameWindow(nil))
			requireOK(t, err)
			return stream
		}
		now := time.Now()
		paint := func(stream *Stream) {
			t.Helper()
			_, active, err := stream.CaptureDelay(ctx)
			requireOK(t, err)
			if !active {
				t.Fatal("No capture for the static page.")
			}
			messages, err := stream.Next(ctx, now)
			requireOK(t, err)
			if len(messages) == 0 || !bytes.Equal(messages[len(messages)-1].Data, frame) {
				t.Fatal("The viewer did not receive the page image.")
			}
			for _, msg := range messages {
				if msg.Binary {
					stream.window.Ack(now)
				}
			}
			_, active, err = stream.CaptureDelay(ctx)
			requireOK(t, err)
			if active {
				t.Fatal("The static page scheduled a second image.")
			}
		}
		defer func() { requireOK(t, s.setCasting(ctx, false)) }()
		paint(s)
		pending := attach()
		defer func() { requireOK(t, pending.Close(ctx)) }()
		var interrupted []wire.Message
		result := make(chan error, 1)
		go func() {
			work, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			var err error
			interrupted, err = pending.Next(work, now)
			result <- err
		}()
		<-started
		setPageAlert(t, tab, true)
		requireOK(t, <-result)
		requireOK(t, tab.hub.BroadcastControl())
		late := attach()
		defer func() { requireOK(t, late.Close(ctx)) }()
		viewers := []*Stream{s, pending, late}
		now = now.Add(time.Second)
		for _, stream := range viewers {
			_, active, err := stream.CaptureDelay(ctx)
			requireOK(t, err)
			if active {
				t.Fatal("The open alert scheduled a capture.")
			}
			// A timer armed before the alert can still fire.
			messages, err := stream.Next(ctx, now)
			requireOK(t, err)
			if stream == pending {
				messages = slices.Concat(interrupted, messages)
			}
			var control, dialog bool
			for _, msg := range messages {
				if msg.Binary {
					t.Fatal("The viewer received an image during the alert.")
				}
				control = control || bytes.Contains(msg.Data, []byte(`"type":"control"`))
				dialog = dialog || bytes.Contains(msg.Data, []byte(tab.info.PendingDialog.DialogID))
			}
			if !control || !dialog {
				t.Fatalf("Missing viewer state: control=%t dialog=%t", control, dialog)
			}
			<-stream.window.WriterReady()
		}
		requireOK(t, tab.answerDialog(ctx, actor, tab.control.Observe().Epoch, DialogAnswer{Accept: true}))
		now = now.Add(time.Second)
		for _, stream := range viewers {
			select {
			case <-stream.window.WriterReady():
			default:
				t.Fatal("The answer did not wake the socket writer.")
			}
			paint(stream)
		}
		if captures != 5 {
			t.Fatalf("Expected two initial captures and one per viewer after the answer, got %d.", captures)
		}
	})
}

func testStreamJPEG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	requireOK(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil))
	return buf.Bytes()
}

func testStreamFrameCap(t *testing.T) {
	t.Helper()
	t.Parallel()
	frame := []byte(`{"data":"` + base64.StdEncoding.EncodeToString(testStreamJPEG(t)) + `"}`)
	var shots, reads int
	page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, result any) error {
		if method == "Page.getLayoutMetrics" {
			reads++
			if reads == 1 {
				return json.Unmarshal([]byte(`{"cssVisualViewport":{"pageX":20,"pageY":120}}`), result)
			}
			return json.Unmarshal([]byte(`{"cssVisualViewport":{"pageX":40,"pageY":240}}`), result)
		}
		shots++
		args, ok := params.(map[string]any)
		if !ok || method != "Page.captureScreenshot" || args["quality"] != 45 {
			t.Errorf("capture = %s %+v", method, params)
		}
		if _, ok := args["clip"]; ok {
			t.Error("Stream still changed the page scale.")
		}
		return json.Unmarshal(frame, result)
	}}
	s := testInputStream(t, AttachRead, page)
	ctx := t.Context()
	requireOK(t, s.Handle(ctx, []byte(`{"type":"frame_cap","max_width":640,"max_fps":4}`)))
	requireOK(t, s.Handle(ctx, []byte(`{"type":"frame_cap","max_quality":45}`)))
	now := time.Unix(5, 0)
	for _, offset := range []time.Duration{0, 249 * time.Millisecond, 250 * time.Millisecond} {
		_, err := s.Next(ctx, now.Add(offset))
		requireOK(t, err)
	}
	if shots != 2 || reads != 0 {
		t.Fatalf("captures = %d, origins = %d, want two captures without origin reads", shots, reads)
	}
	for _, msg := range []string{
		`{"type":"frame_cap","max_width":4096,"max_quality":99,"max_fps":120}`,
		`{"type":"frame_cap","max_width":0,"max_quality":-1,"max_fps":0}`,
	} {
		requireOK(t, s.Handle(ctx, []byte(msg)))
		if s.limits != (captureLimits{960, 60, 8}) || s.tab.control.Observe().Owner != Unclaimed {
			t.Fatalf("limits = %+v, owner = %s", s.limits, s.tab.control.Observe().Owner)
		}
	}
}
