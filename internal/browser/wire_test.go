package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/wire"
)

type viewerBuffer struct{ message string }

func (w *viewerBuffer) Control(data []byte) error         { w.message = string(data); return nil }
func (*viewerBuffer) Pause(bool)                          {}
func (*viewerBuffer) Probe() error                        { return nil }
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
			inputSelectMenu,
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

func testInputStream(t *testing.T, mode string, page PageDriver) *Stream {
	t.Helper()
	w := wire.NewFrameWindow(nil)
	control := NewSessionControl(fenceDriver{})
	a := Actor{Kind: ActorHuman, ID: "viewer", ProfileID: "profile", WorkspaceID: "ws"}
	hub := NewStreamHub(a.ProfileID, a.WorkspaceID, "tab", NewAttachTickets(), control)
	viewer := &Viewer{mode: mode, actor: a, window: w, hub: hub}
	tab := &liveTab{driver: page, control: control, hub: hub, vault: &VaultFill{}}
	tab.info.Viewport = Viewport{Width: 1280, Height: 800}
	s := &Stream{viewer: viewer, window: w, tab: tab}
	s.SetCaptureLimits(960, 60, 8)
	return s
}

func TestStreamInput(t *testing.T) {
	t.Parallel()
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
}

func testStreamFrameCap(t *testing.T) {
	t.Helper()
	t.Parallel()
	var buf bytes.Buffer
	requireOK(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil))
	frame := []byte(`{"data":"` + base64.StdEncoding.EncodeToString(buf.Bytes()) + `"}`)
	var shots int
	page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, result any) error {
		shots++
		args, ok := params.(map[string]any)
		if !ok || method != "Page.captureScreenshot" || args["quality"] != 45 {
			t.Fatalf("capture = %s %+v", method, params)
		}
		clip, ok := args["clip"].(map[string]any)
		if !ok || clip["scale"] != 0.5 {
			t.Fatalf("capture clip = %+v", clip)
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
	if shots != 2 {
		t.Fatalf("captures = %d, want 2", shots)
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
