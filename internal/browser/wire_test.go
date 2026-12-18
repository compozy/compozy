package browser

import (
	"context"
	"strings"
	"testing"
	"time"
)

type viewerBuffer struct{ message string }

func (w *viewerBuffer) Control(data []byte) error         { w.message = string(data); return nil }
func (*viewerBuffer) Pause(bool)                          {}
func (*viewerBuffer) Ack(time.Time)                       {}
func (*viewerBuffer) Offer([]byte, bool, time.Time) error { return nil }
func (*viewerBuffer) CheckBuffer(int) error               { return nil }

func TestStreamHub(t *testing.T) {
	t.Parallel()
	actor := Actor{Kind: ActorHuman, ID: "a", ProfileID: "p", WorkspaceID: "ws"}
	b := AttachBinding{"p", "ws", "tab", AttachOperate}
	t.Run("Should consume a scoped ticket once before the thirty second deadline", func(t *testing.T) {
		t.Parallel()
		r := NewAttachTickets()
		now := time.Unix(1, 0)
		r.now = func() time.Time { return now }
		ticket, err := r.Mint(actor, b)
		requireOK(t, err)
		wrong := b
		wrong.Mode = AttachRead
		_, err = r.Claim(ticket.Token, wrong)
		requireCode(t, err, ErrorCodePermissionDenied)
		claimed, err := r.Claim(ticket.Token, b)
		requireOK(t, err)
		if claimed.Token != "" || claimed.Actor != actor {
			t.Fatal("wrong binding")
		}
		_, err = r.Claim(ticket.Token, b)
		requireCode(t, err, ErrorCodePermissionDenied)
		ticket, err = r.Mint(actor, b)
		requireOK(t, err)
		now = now.Add(30 * time.Second)
		_, err = r.Claim(ticket.Token, b)
		requireCode(t, err, ErrorCodePermissionDenied)
		app := actor
		app.Kind = ActorApp
		app.AppAllowed = true
		_, err = r.Mint(app, b)
		requireCode(t, err, ErrorCodePermissionDenied)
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
			ticket, err := r.Mint(a, binding)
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
			"select_menu",
		} {
			requireCode(t, send(reader, kind), ErrorCodePermissionDenied)
		}
		if calls != 0 || c.Observe().Owner != Unclaimed || !strings.Contains(buffer.message, "permission_denied") {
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
	t.Run("Should cancel blocked input when the viewer disconnects", func(t *testing.T) {
		t.Parallel()
		tickets := NewAttachTickets()
		ticket, err := tickets.Mint(actor, b)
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
