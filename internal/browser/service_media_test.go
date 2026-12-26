package browser

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
)

type mediaPage struct {
	servicePage
	body          string
	closedStreams int
	resolved      chan string
	onCapture     func()
}

func (p *mediaPage) Call(ctx context.Context, sid string, epoch uint64, method string, params, out any) error {
	switch method {
	case "Page.captureScreenshot":
		if p.onCapture != nil {
			p.onCapture()
		}
		return json.Unmarshal([]byte(`{"data":"cG5n"}`), out)
	case "Page.getFrameTree":
		return json.Unmarshal([]byte(`{"frameTree":{"frame":{"id":"main"}}}`), out)
	case "Fetch.takeResponseBodyAsStream":
		return json.Unmarshal([]byte(`{"stream":"handle"}`), out)
	case "IO.read":
		return json.Unmarshal(
			[]byte(`{"base64Encoded":true,"eof":true,"data":"`+base64.StdEncoding.EncodeToString([]byte(p.body))+`"}`),
			out,
		)
	case "IO.close":
		p.closedStreams++
	case "Fetch.fulfillRequest", "Fetch.failRequest":
		if p.resolved != nil {
			p.resolved <- method
			return nil
		}
	}
	return p.servicePage.Call(ctx, sid, epoch, method, params, out)
}

func requireBlockedPopups(t *testing.T, window *wire.FrameWindow, opener string, want ...string) {
	t.Helper()
	msgs, err := window.Flush(time.Now())
	requireOK(t, err)
	var got []string
	for _, msg := range msgs {
		if msg.Binary {
			continue
		}
		var event struct {
			Type, URL           string
			Blocked, Foreground bool
			Opener              string `json:"opener_tab_id"`
			Tab                 string `json:"tab_id"`
			Client              string `json:"client_id"`
		}
		requireOK(t, json.Unmarshal(msg.Data, &event))
		if event.Type != "popup" {
			continue
		}
		if !event.Blocked || event.Opener != opener || event.Tab != "" || event.Foreground || event.Client != "" {
			t.Fatal("The blocked popup message identified a new tab, a client or a different opener.")
		}
		got = append(got, event.URL)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Unexpected blocked popup addresses or order. Got %d entries, want %d.", len(got), len(want))
	}
}

func testLateViewerCast(t *testing.T, shared, missing bool) {
	t.Helper()
	ctx := t.Context()
	full := testStreamJPEG(t)
	small, err := wire.FitJPEG(full, 4, 4, jpeg.DefaultQuality, false)
	requireOK(t, err)
	var starts []headless.ScreencastOptions
	page := mockPage{
		PageDriver: &servicePage{},
		call: func(_ context.Context, _ string, _ uint64, method string, params, out any) error {
			switch method {
			case "Page.startScreencast":
				p := params.(map[string]any)
				starts = append(starts, headless.ScreencastOptions{
					MaxWidth: p["maxWidth"].(int), MaxHeight: p["maxHeight"].(int), Quality: p["quality"].(int),
				})
			case "Page.captureScreenshot":
				return json.Unmarshal([]byte(`{"data":"`+base64.StdEncoding.EncodeToString(full)+`"}`), out)
			}
			return nil
		},
	}
	s := testInputStream(t, AttachOperate, page)
	tab := s.tab
	tab.nav.document = 1
	tab.info.Runtime, tab.info.Zoom, tab.info.Scale = RuntimeHeadless, 1, 2
	tab.info.Viewport = Viewport{Mode: viewportFill, Width: 4, Height: 4}
	viewers := []*Stream{s}
	if shared {
		fast := testInputStream(t, AttachRead, page)
		fast.tab = tab
		viewers = append(viewers, fast)
	}
	defer func() {
		for _, v := range viewers {
			requireOK(t, v.setCasting(ctx, false))
		}
	}()
	for _, v := range viewers {
		v.viewer.display = displayRequest{CSSWidth: 4, CSSHeight: 4, DPR: 2}
		v.SetCaptureLimits(0, DefaultStreamQuality, 5)
		requireOK(t, v.setCasting(ctx, true))
	}
	read := func(v *Stream, messages []wire.Message, want []byte) {
		t.Helper()
		var got []byte
		for _, msg := range messages {
			if msg.Binary {
				v.window.Ack(time.Now())
				if len(msg.Data) > 0 {
					got = msg.Data
				}
			} else if bytes.Contains(msg.Data, []byte(`"viewport"`)) {
				t.Fatal("A cast resize changed the page viewport.")
			}
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("Unexpected JPEG, got %d bytes, want %d.", len(got), len(want))
		}
	}
	deliver := func(data, want []byte) {
		t.Helper()
		event := CDPEvent{
			Params: fmt.Appendf(
				nil,
				`{"sessionId":%d,"data":"%s"}`,
				len(starts),
				base64.StdEncoding.EncodeToString(data),
			),
		}
		done := make(chan error, 1)
		go func() { done <- tab.deliverCast(ctx, event) }()
		synctest.Wait()
		for _, v := range viewers {
			messages, err := v.Next(ctx, time.Now())
			requireOK(t, err)
			if v == s {
				read(v, messages, want)
			} else {
				read(v, messages, full)
			}
		}
		requireOK(t, <-done)
	}
	for range 6 {
		requireOK(t, s.window.Probe())
	}
	probes, err := s.window.Flush(time.Now())
	requireOK(t, err)
	s.window.Picture(time.Now())
	time.Sleep(160 * time.Millisecond)
	read(s, probes, nil)
	for range 2 {
		requireOK(t, s.setCasting(ctx, true))
	}
	sharp := headless.ScreencastOptions{MaxWidth: 8, MaxHeight: 8, Quality: DefaultStreamQuality}
	reduced := headless.ScreencastOptions{MaxWidth: 4, MaxHeight: 4, Quality: jpeg.DefaultQuality}
	if got := tab.hub.cast.subscribers[s]; got != reduced {
		t.Fatalf("The late viewer requested %+v, want %+v", got, reduced)
	}
	expected := []headless.ScreencastOptions{sharp}
	idle := time.Now().Add(200 * time.Millisecond)
	if shared {
		deliver(full, small)
	} else {
		expected = append(expected, reduced)
		// A restart repeats the current picture without a new page change.
		time.Sleep(40 * time.Millisecond)
		deliver(small, small)
	}
	if !slices.Equal(starts, expected) || !s.window.Backlogged(time.Now()) {
		t.Fatalf("The cast lost the viewer delay or changed target twice. Starts = %+v", starts)
	}
	at, ok := s.window.StillAt()
	if !ok || !at.Equal(idle) {
		t.Fatalf("Wrong idle deadline after the cast change. Delay = %s, armed = %t", time.Until(at), ok)
	}
	if missing {
		// Capture can see PendingDialog before the opening notice discards the queued frames.
		tab.hub.viewers[s.viewer] = struct{}{}
		tab.mu.Lock()
		tab.info.PendingDialog = &Dialog{Type: "alert"}
		tab.mu.Unlock()
		if _, active, err := s.CaptureDelay(ctx); err != nil || active {
			t.Fatalf("The open dialog scheduled a capture. Active = %t, err = %v", active, err)
		}
	}
	time.Sleep(time.Until(at))
	messages, err := s.window.Next(time.Now())
	requireOK(t, err)
	if missing {
		if _, armed := s.window.StillAt(); armed {
			t.Fatal("An expired deadline kept the writer active during the dialog.")
		}
		// Consume any wake from the last picture before testing the close notice.
		select {
		case <-s.window.WriterReady():
		default:
		}
		tab.finishDialogAnswer(tab.info.PendingDialog)
		synctest.Wait()
		select {
		case <-s.window.WriterReady():
		default:
			t.Fatal("The dialog close did not wake the writer on the static page.")
		}
	}
	delay, active, err := s.CaptureDelay(ctx)
	requireOK(t, err)
	if shared {
		read(s, messages, full)
	} else {
		read(s, messages, nil)
		expected = append(expected, sharp)
		if !active || delay != 250*time.Millisecond {
			t.Fatalf("Full-size recovery = %s, active = %t", delay, active)
		}
		if missing {
			time.Sleep(delay)
			messages, err = s.Next(ctx, time.Now())
			requireOK(t, err)
			read(s, messages, full)
		} else {
			time.Sleep(50 * time.Millisecond)
			deliver(full, full)
		}
	}
	for range 2 {
		time.Sleep(time.Second)
		if _, active, err := s.CaptureDelay(ctx); err != nil || active {
			t.Fatalf("The static page scheduled another capture. Active = %t, err = %v", active, err)
		}
		if _, armed := s.window.StillAt(); armed {
			t.Fatal("A restart picture armed another still.")
		}
	}
	if !slices.Equal(starts, expected) || tab.nav.document != 1 || tab.info.Scale != 2 {
		t.Fatalf("Unexpected cast history or page metrics. Starts = %+v", starts)
	}
}

type densityPage struct{ servicePage }

func (*densityPage) RenderDensity() int { return 2 }

func takePacedFrame(t *testing.T, s *Stream, wait bool) bool {
	t.Helper()
	delay, active, err := s.CaptureDelay(t.Context())
	requireOK(t, err)
	if !active {
		t.Fatal("The viewer did not schedule the pending picture.")
	}
	if wait {
		time.Sleep(delay)
	}
	messages, err := s.Next(t.Context(), time.Now())
	requireOK(t, err)
	picture := false
	for _, msg := range messages {
		if msg.Binary {
			s.window.Ack(time.Now())
			picture = picture || len(msg.Data) > 0
		}
	}
	if picture != (wait || delay == 0) {
		t.Fatalf("Capture delay = %s, received a picture = %t", delay, picture)
	}
	return picture
}

func testCastPacing(t *testing.T, shared bool) {
	t.Helper()
	ctx := t.Context()
	page := &mediaPage{}
	fast := testInputStream(t, AttachOperate, page)
	fast.SetCaptureLimits(0, DefaultStreamQuality, 30)
	requireOK(t, fast.setCasting(ctx, true))
	defer func() { requireOK(t, fast.setCasting(ctx, false)) }()
	var slow *Stream
	if shared {
		slow = testInputStream(t, AttachRead, page)
		slow.tab = fast.tab
		slow.SetRemote(true)
		slow.SetCaptureLimits(0, DefaultStreamQuality, 15)
		requireOK(t, slow.setCasting(ctx, true))
		defer func() { requireOK(t, slow.setCasting(ctx, false)) }()
	}
	data := append(testStreamJPEG(t), 0)
	var start time.Time
	var local, remote [2]int
	// The first two pictures establish the interval between ACKs.
	for i := range 62 {
		if i == 2 {
			start = time.Now()
		}
		time.Sleep(5 * time.Millisecond)
		arrived := time.Now()
		data[len(data)-1] = byte(i)
		encoded := base64.StdEncoding.EncodeToString(data)
		event := CDPEvent{Params: fmt.Appendf(nil, `{"sessionId":1,"data":"%s"}`, encoded)}
		done := make(chan error, 1)
		go func() { done <- fast.tab.deliverCast(ctx, event) }()
		synctest.Wait()
		takePacedFrame(t, fast, true)
		if i >= 2 && !time.Now().Equal(arrived) {
			t.Fatalf("Picture %d waited %s after arrival", i, time.Since(arrived))
		}
		tookSlow := slow != nil && takePacedFrame(t, slow, false)
		if i >= 2 {
			second := time.Since(start) / time.Second
			if second >= 2 {
				t.Fatal("The cast took more than two seconds for 60 pictures.")
			}
			local[second]++
			if tookSlow {
				remote[second]++
			}
		}
		requireOK(t, <-done)
	}
	if local != [2]int{30, 30} || shared && remote != [2]int{15, 15} {
		t.Fatalf("Pictures per second: local %v, remote %v", local, remote)
	}
}

func testSkippedCastSlot(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	s := testInputStream(t, AttachOperate, &mediaPage{})
	s.SetCaptureLimits(0, DefaultStreamQuality, 1)
	requireOK(t, s.setCasting(ctx, true))
	defer func() { requireOK(t, s.setCasting(ctx, false)) }()
	c := &s.tab.hub.cast
	first := testStreamJPEG(t)
	c.publish(&castFrame{received: time.Now(), data: base64.StdEncoding.EncodeToString(first)})
	takePacedFrame(t, s, true)
	time.Sleep(5 * time.Millisecond)

	// Stop Next after it plans a paced take but before it reads the picture.
	c.publish(&castFrame{received: time.Now(), ackInterval: time.Second})
	viewport := &s.tab.media.viewport
	viewport.mu.Lock()
	done := make(chan error, 1)
	go func() {
		_, err := s.Next(ctx, time.Now())
		done <- err
	}()
	synctest.Wait()
	c.mu.Lock()
	err := s.tab.restartCastLocked(c.options)
	c.mu.Unlock()
	viewport.mu.Unlock()
	requireOK(t, err)
	requireOK(t, <-done)

	// A stale picture must also leave the original deadline intact.
	c.publish(&castFrame{received: time.Now(), ackInterval: time.Second, revision: 1})
	_, err = s.Next(ctx, time.Now())
	requireOK(t, err)
	if s.latest.Load() != nil {
		t.Fatal("The skipped picture occupied the next capture slot.")
	}
	second := base64.StdEncoding.EncodeToString(append(first, 1))
	c.publish(&castFrame{received: time.Now(), data: second})
	delay, active, err := s.CaptureDelay(ctx)
	requireOK(t, err)
	if !active || delay != 995*time.Millisecond {
		t.Fatalf("Delay after the restart = %s, active = %t", delay, active)
	}
	takePacedFrame(t, s, true)
}

func TestBrowserMediaEvents(t *testing.T) {
	t.Run("Should keep the last picture across viewport reads but discard it during a resize", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s := testInputStream(t, AttachRead, &mediaPage{})
			requireOK(t, s.setCasting(ctx, true))
			defer func() { requireOK(t, s.setCasting(ctx, false)) }()
			state := &s.tab.media.viewport
			frame := CDPEvent{Params: []byte(`{"sessionId":1,"data":"picture"}`)}
			deliver := func() *castFrame {
				t.Helper()
				done := make(chan error, 1)
				go func() { done <- s.tab.deliverCast(ctx, frame) }()
				synctest.Wait()
				got := s.takePicture(time.Now())
				requireOK(t, <-done)
				return got
			}

			// The socket writer reads the viewport while the next picture arrives.
			state.mu.Lock()
			visible := deliver()
			state.mu.Unlock()
			if visible == nil || visible.data != "picture" || visible.revision != state.revision {
				t.Fatalf("picture during viewport read = %+v", visible)
			}

			// A sent resize can release the read lock before Chromium acknowledges it.
			state.writer.Lock()
			stale := deliver()
			state.writer.Unlock()
			if stale != nil {
				t.Fatalf("picture during resize = %+v", stale)
			}
		})
	})
	t.Run("Should keep the original deadline when a restart or a stale picture skips a capture", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, testSkippedCastSlot)
	})
	t.Run("Should take each paced picture on arrival at 30 fps", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) { testCastPacing(t, false) })
	})
	t.Run("Should keep a remote viewer at 15 fps beside a local viewer at 30 fps", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) { testCastPacing(t, true) })
	})
	t.Run("Should restore one sharp cast after a late viewer stops scrolling", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) { testLateViewerCast(t, false, false) })
	})
	t.Run(
		"Should consume the idle deadline during a dialog and recover a sharp picture after close",
		func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) { testLateViewerCast(t, false, true) })
		},
	)
	t.Run("Should reduce only in Go while a second viewer needs the full cast", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) { testLateViewerCast(t, true, false) })
	})
	t.Run("Should pace acknowledgments by the fastest ready viewer and follow live limits", func(t *testing.T) {
		t.Parallel()
		page := &mediaPage{}
		fast := testInputStream(t, AttachOperate, page)
		slow := testInputStream(t, AttachRead, page)
		slow.tab = fast.tab
		fps := 30
		fast.tab.manager = &Manager{
			cfg: ServiceConfig{LiveConfig: func() LiveConfig { return LiveConfig{StreamMaxFPS: fps} }},
		}
		fast.SetCaptureLimits(0, DefaultStreamQuality, DefaultStreamFPS)
		c := &fast.tab.hub.cast
		c.subscribers = map[*Stream]headless.ScreencastOptions{fast: {}, slow: {}}
		start := time.Now()
		c.lastAck = start
		count := 0
		for i := 1; i <= 60; i++ {
			now := start.Add(time.Duration(i) * time.Second / 60)
			c.pending = &castFrame{received: now}
			c.publish(c.pending)
			if _, _, ok := c.ackDelay(now); ok {
				t.Fatal("Acknowledged before either viewer took the picture.")
			}
			if fast.takePicture(now) != c.pending {
				t.Fatal("Lost a picture for the ready viewer.")
			}
			delay, _, ok := c.ackDelay(now)
			if !ok {
				t.Fatal("A slow viewer stalled the cast.")
			}
			if delay == 0 {
				if now.Sub(c.lastAck) < time.Second/30 {
					t.Fatal("Acknowledged too soon.")
				}
				c.lastAck = now
				count++
			}
		}
		if count != 30 || len(page.recordedMethods()) != 0 {
			t.Fatalf("Acknowledgments = %d, calls = %v", count, page.recordedMethods())
		}
		fps = 60
		if delay, _, ok := c.ackDelay(c.lastAck); !ok || delay != time.Second/60 {
			t.Fatalf("New delay = %s", delay)
		}
	})
	t.Run("Should stop and restart the cast with the last visible viewer", func(t *testing.T) {
		t.Parallel()
		page := &mediaPage{}
		s := testInputStream(t, AttachOperate, page)
		ctx := t.Context()
		defer func() { requireOK(t, s.setCasting(ctx, false)) }()
		for _, paused := range []bool{false, true, false} {
			s.window.Pause(paused)
			_, _, err := s.CaptureDelay(ctx)
			requireOK(t, err)
		}
		if got := page.recordedMethods(); !slices.Equal(
			got,
			[]string{"Page.startScreencast", "Page.stopScreencast", "Page.startScreencast"},
		) {
			t.Fatalf("Cast calls = %v", got)
		}
	})
	t.Run("Should reduce only the viewer without credit at each rate", func(t *testing.T) {
		t.Parallel()
		for _, fps := range []int{5, 30} {
			fast, slow := wire.NewFrameWindow(nil), wire.NewFrameWindow(nil)
			slow.ResetCapture(60)
			now := time.Now()
			data := testStreamJPEG(t)
			for i := range 6 {
				requireOK(t, slow.Offer(append(bytes.Clone(data), byte(i)), false, now))
				_, err := slow.Next(now)
				requireOK(t, err)
			}
			slow.DiscardFrames()
			for _, w := range []*wire.FrameWindow{fast, slow} {
				w.Picture(now)
				at := now.Add(max(160*time.Millisecond, time.Second/time.Duration(fps)))
				w.TakePicture(at)
				w.CastAck(at, false)
				for range 6 {
					w.Ack(at)
				}
				requireOK(t, w.Offer(data, true, at))
				out, err := w.Next(at)
				requireOK(t, err)
				cfg, err := jpeg.DecodeConfig(bytes.NewReader(out[len(out)-1].Data))
				requireOK(t, err)
				if w == slow && cfg.Width != 4 || w == fast && cfg.Width != 8 {
					t.Fatalf("Unexpected width %d at %d fps", cfg.Width, fps)
				}
			}
		}
	})
	t.Run("Should use launch density before and after the first viewer", func(t *testing.T) {
		t.Parallel()
		p := &densityPage{}
		s := testInputStream(t, AttachOperate, p)
		s.tab.info.Viewport = Viewport{Mode: viewportFill, Width: 1440, Height: 860}
		s.SetCaptureLimits(0, DefaultStreamQuality, 30)
		if s.tab.displayScale(s.tab.info.Viewport, 1) != 2 {
			t.Fatal("The page started at the wrong density.")
		}
		s.viewer.display = displayRequest{CSSWidth: 1440, CSSHeight: 860, DPR: 2}
		s.tab.hub.viewers[s.viewer] = struct{}{}
		if s.tab.displayScale(s.tab.info.Viewport, 1) != 2 || s.castOptions().MaxWidth != 2880 ||
			len(p.recordedMethods()) != 0 {
			t.Fatal("The viewer changed page metrics.")
		}
	})
	t.Run("Should share the highest quality without a restart on a quality decrease", func(t *testing.T) {
		t.Parallel()
		for _, first := range []int{60, 85} {
			a, b := &Stream{}, &Stream{}
			c := tabCast{subscribers: map[*Stream]headless.ScreencastOptions{a: {MaxWidth: 1440, Quality: first}}}
			c.options = c.target()
			c.cancel = func() {}
			c.subscribers[b] = headless.ScreencastOptions{MaxWidth: 1440, Quality: 145 - first}
			if c.target().Quality != 85 || c.needsStart(c.target()) != (first == 60) {
				t.Fatal("Wrong cast quality.")
			}
			c.options = c.target()
			delete(c.subscribers, b)
			if c.needsStart(c.target()) {
				t.Fatal("Lower quality restarted the cast.")
			}
		}
	})
	t.Run("Should report the last five seconds of sent pictures", func(t *testing.T) {
		t.Parallel()
		v := &Viewer{}
		s := &Stream{viewer: v, window: wire.NewFrameWindow(nil)}
		v.stream = s
		h := &StreamHub{viewers: map[*Viewer]struct{}{v: {}}}
		now := time.Now()
		data := testStreamJPEG(t)
		s.metrics.cssWidth = 4
		for i := range 150 {
			s.RecordSent(data, now.Add(-time.Duration(i)*time.Second/30))
		}
		s.metrics.dropped.Add(3)
		got := h.stats(now)
		if got == nil || got.FPS != 30 || got.FramesDropped != 3 || got.Density != 2 || got.Viewers != 1 {
			t.Fatalf("stats = %+v", got)
		}
		s.window.Pause(true)
		if h.stats(now) != nil {
			t.Fatal("A paused viewer contributed metrics.")
		}
	})
	t.Parallel()
	t.Run("Should bind a context action to one visible viewer and the current page", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var pasted string
		var navigateDuringLookup func()
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, out any) error {
			switch method {
			case cdpCreateWorld:
				return json.Unmarshal([]byte(`{"executionContextId":11}`), out)
			case cdpEvaluate:
				expr := params.(map[string]any)[fieldExpression].(string)
				if strings.HasPrefix(expr, menuFrameAtPoint) {
					if navigateDuringLookup != nil {
						navigateDuringLookup()
					}
					return json.Unmarshal([]byte(`{"result":{"type":"object","subtype":"null"}}`), out)
				}
				if expr == "globalThis.compozyMenu.read()" {
					return json.Unmarshal(
						[]byte(
							`{"result":{"value":{"target":"field","x":20,"y":30,"selected":true,"text":"selection"}}}`,
						),
						out,
					)
				}
				return json.Unmarshal([]byte(`{"result":{"value":true}}`), out)
			case cdpDispatchMouseEvent:
				if navigateDuringLookup != nil {
					t.Fatal("The click reached a new document after the frame lookup.")
				}
			case cdpInsertText:
				pasted = params.(map[string]any)[fieldText].(string)
			}
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		c := s.tab.control
		defer c.Close()
		c.bindPage(s.tab)
		s.tab.info.Runtime = RuntimeHeadless
		s.tab.media.mainFrameID = "main"
		requireOK(t, s.tab.hub.sendControl(s.viewer))
		initial, err := s.window.Flush(time.Now())
		requireOK(t, err)
		var control struct {
			Type     string
			Features []string
		}
		if len(initial) != 1 || json.Unmarshal(initial[0].Data, &control) != nil || control.Type != opControl {
			t.Fatal("The stream did not send its initial control event.")
		}
		for _, feature := range []string{eventContextMenu, eventKeyReport, "resize_keys"} {
			if !slices.Contains(control.Features, feature) {
				t.Fatalf("The control event did not include %q.", feature)
			}
		}
		otherWindow := wire.NewFrameWindow(nil)
		other := &Viewer{mode: AttachOperate, actor: s.viewer.actor, hub: s.tab.hub, window: otherWindow}
		s.tab.hub.viewers[other] = struct{}{}
		s.tab.hub.viewers[s.viewer] = struct{}{}
		second := &Stream{viewer: other, tab: s.tab, window: otherWindow}
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"first","on_screen":true,"focused":true}`)))
		requireOK(
			t,
			second.Handle(ctx, []byte(`{"type":"on_screen","client_id":"other","on_screen":true,"focused":true}`)),
		)
		open := func() string {
			t.Helper()
			before := c.Observe()
			requireOK(
				t,
				s.Handle(ctx, []byte(`{"type":"mouse","action":"mousePressed","button":"right","x":20,"y":30}`)),
			)
			requireOK(
				t,
				s.Handle(ctx, []byte(`{"type":"mouse","action":"mouseReleased","button":"right","x":20,"y":30}`)),
			)
			items, err := s.window.Flush(time.Now())
			requireOK(t, err)
			var report menuReport
			if len(items) != 1 || json.Unmarshal(items[0].Data, &report) != nil || report.ID == "" ||
				report.Type != eventContextMenu || !report.Selected || report.Text != "selection" || c.Observe() != before {
				t.Fatal("The menu took control or lost its selection.")
			}
			return report.ID
		}
		attempt := func(client *Stream, id string) {
			t.Helper()
			raw, err := json.Marshal(
				map[string]string{
					fieldType: inputContextAction,
					"menu_id": id,
					"action":  menuPaste,
					fieldText: "insert",
				},
			)
			requireOK(t, err)
			requireOK(t, client.Handle(ctx, raw))
		}
		stale := func(client *Stream, id string) {
			t.Helper()
			before := c.Observe()
			attempt(client, id)
			items, err := client.window.Flush(time.Now())
			requireOK(t, err)
			var event struct{ Code ErrorCode }
			if len(items) != 1 || json.Unmarshal(items[0].Data, &event) != nil || event.Code != ErrorCodeStaleRef ||
				before != c.Observe() || pasted != "" {
				t.Fatal("A stale or foreign action reached the page.")
			}
		}
		first := open()
		items, err := second.window.Flush(time.Now())
		requireOK(t, err)
		if len(items) != 0 {
			t.Fatal("Another viewer received the menu.")
		}
		stale(second, first)
		next := open()
		stale(s, first)
		c.documentChanged("new")
		stale(s, next)
		next = open()
		requireOK(
			t,
			c.Take(
				ctx,
				Actor{
					Kind:          ActorAgent,
					ID:            "agent",
					RunID:         "one",
					RunGeneration: 1,
					WorkspaceID:   "ws",
					ProfileID:     "profile",
				},
			),
		)
		stale(s, next)
		requireOK(t, c.SessionStopped(ctx, "agent"))
		next = open()
		attempt(s, next)
		if pasted != "insert" || c.Observe().Owner != s.viewer.actor.OwnerKey() {
			t.Fatal("Paste did not acquire control and insert the text.")
		}
		pasted = ""
		stale(s, next)
		navigateDuringLookup = func() {
			c.invalidateFrameInput(CDPEvent{Method: cdpPageFrameNavigated}, pageEvent{FrameID: "child"})
		}
		requireOK(t, s.Handle(ctx, []byte(`{"type":"mouse","action":"mousePressed","button":"right","x":20,"y":30}`)))
	})
	t.Run("Should bound and scrub the menu target and refuse a client image address", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s := testInputStream(t, AttachOperate, mockPage{})
		defer s.tab.control.Close()
		report := menuReport{
			Target: "link",
			URL:    "https://user:pass@example.test/",
			Text:   strings.Repeat("x", menuTextLimit),
		}
		if !s.tab.prepareMenuReport(ctx, inputFrame{frame: "main"}, &report) || report.URL != "" ||
			report.Target != "page" {
			t.Fatal("An unsafe address reached the client.")
		}
		report.Text += "x"
		if s.tab.prepareMenuReport(ctx, inputFrame{frame: "main"}, &report) {
			t.Fatal("An oversized selection reached the client.")
		}
		for _, raw := range []string{
			`{"type":"context_action","action":"save_image","menu_id":"m","url":"https://example.test/other.png"}`,
			`{"type":"context_action","action":"select_all","menu_id":"m","text":"other"}`,
			`{"type":"context_action","action":"paste","menu_id":"m","text":"` + report.Text + `"}`,
		} {
			requireCode(t, s.Handle(ctx, []byte(raw)), ErrorCodeInvalidRequest)
		}
	})
	t.Run("Should offer save only for a bounded cached image from this page", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, out any) error {
			if method != "Page.getResourceTree" {
				t.Fatalf("Unexpected method %s", method)
			}
			return json.Unmarshal([]byte(`{"frameTree":{"frame":{"id":"main"},"resources":[
				{"url":"https://e.test/one","type":"Image","mimeType":"image/png","contentSize":8388608},
				{"url":"https://e.test/two","type":"Image","mimeType":"image/png","contentSize":8388609},
				{"url":"https://e.test/three","type":"Image","mimeType":"image/png"},
				{"url":"https://e.test/four","type":"Document","mimeType":"text/html","contentSize":1234}
			]}}`), out)
		}}
		s := testInputStream(t, AttachOperate, page)
		defer s.tab.control.Close()
		for _, url := range []string{"one", "two", "three", "four", "missing"} {
			report := menuReport{URL: "https://e.test/" + url, Target: "image"}
			if !s.tab.prepareMenuReport(ctx, inputFrame{frame: "main"}, &report) ||
				slices.Contains(report.Actions, menuSaveImage) != (url == "one") {
				t.Fatalf("Image %s actions = %v", url, report.Actions)
			}
		}
	})
	t.Run("Should spend each gesture once and prefer an agent cause in the current document", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s := testInputStream(t, AttachOperate, &mediaPage{})
			c := s.tab.control
			defer c.Close()
			c.bindPage(s.tab)
			c.documentChanged("first")
			requireOK(
				t,
				s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"web","on_screen":true,"focused":true}`)),
			)
			if c.backgroundLink() != nil || c.effect(effectPage, nil) != nil {
				t.Fatal("An unsolicited page received a cause.")
			}
			for _, tc := range []struct {
				button     string
				modifiers  int
				foreground bool
			}{
				{"left", 0, true}, {"middle", 0, false}, {"left", 2, false}, {"left", 4, false},
			} {
				data, err := json.Marshal(
					map[string]any{
						fieldType:      inputMouse,
						"action":       cdpMousePressed,
						"button":       tc.button,
						fieldModifiers: tc.modifiers,
					},
				)
				requireOK(t, err)
				requireOK(t, s.Handle(ctx, data))
				first := c.backgroundLink()
				if tc.foreground {
					if first != nil {
						t.Fatal("A background link consumed a foreground click.")
					}
					first = c.effect(effectPage, nil)
				}
				if first == nil || first.foreground != tc.foreground || first.client != "web" || first.id == "" {
					t.Fatalf("Page cause = %+v", first)
				}
				if c.effect(effectPage, nil) != nil {
					t.Fatal("A second page used one gesture.")
				}
				for _, effect := range []pageEffect{effectCopy, effectDownload, effectShortcut} {
					cause := c.effect(effect, nil)
					if cause == nil || cause.id != first.id || c.effect(effect, nil) != nil {
						t.Fatalf("Invalid use count for effect %d", effect)
					}
				}
			}
			click := []byte(`{"type":"mouse","action":"mousePressed","button":"left"}`)
			requireOK(t, s.Handle(ctx, click))
			time.Sleep(gestureLifetime)
			if c.effect(effectPage, nil) != nil {
				t.Fatal("An expired click opened a page.")
			}
			requireOK(t, c.Release(ctx, s.viewer.actor))
			agent := Actor{
				Kind:          ActorAgent,
				ID:            "worker",
				RunID:         "run",
				RunGeneration: 1,
				ProfileID:     s.viewer.actor.ProfileID,
				WorkspaceID:   s.viewer.actor.WorkspaceID,
			}
			requireOK(t, c.Mutate(ctx, agent, func(context.Context, uint64) error { return nil }))
			requireOK(t, c.Take(ctx, s.viewer.actor))
			requireOK(t, s.Handle(ctx, []byte(`{"type":"mouse","action":"mousePressed","button":"middle"}`)))
			if c.backgroundLink() != nil {
				t.Fatal("A background link used an operator click during an agent action.")
			}
			cause := c.effect(effectPage, nil)
			if cause == nil || cause.actor.Kind != ActorAgent || cause.foreground || c.effect(effectPage, nil) != nil {
				t.Fatalf("Concurrent causes = %+v", cause)
			}
			time.Sleep(gestureLifetime)
			requireOK(t, s.Handle(ctx, click))
			if c.effect(effectDownload, nil) != nil {
				t.Fatal("A delayed agent download used an operator click.")
			}
			c.documentChanged("second")
			if c.effect(effectCopy, nil) != nil {
				t.Fatal("A copy crossed the document boundary.")
			}
			requireOK(t, s.Handle(ctx, click))
			if c.effect(effectDownload, nil) == nil {
				t.Fatal("A new document inherited the agent flag.")
			}
		})
	})
	t.Run("Should replay only the first 20 distinct blocked addresses in the current document", func(t *testing.T) {
		t.Parallel()
		s := testInputStream(t, AttachRead, &mediaPage{})
		tab := s.tab
		defer tab.control.Close()
		tab.id, tab.profile.Ephemeral = "source", true
		tab.media.document = 1
		notice := func(address, id string) {
			tab.popupNotice(windowOpen{address: address, document: 1}, id)
		}
		replay := func(want ...string) {
			t.Helper()
			window := wire.NewFrameWindow(nil)
			requireOK(t, tab.replayMedia(&Viewer{window: window}))
			requireBlockedPopups(t, window, tab.id, want...)
		}
		notice(blankURL, "")
		notice("https://example.com/open", "child")
		notice("https://example.com/?token=hidden", "")
		notice("https://viewer@example.com/private", "")
		notice("file:///private", "")
		var want []string
		for i := range 21 {
			address := fmt.Sprintf("https://example.com/item/%d", i)
			notice(address, "")
			notice(address, "")
			if i < 20 {
				want = append(want, address)
			}
		}
		replay(want...)
		navigate := func(method, params string) {
			t.Helper()
			_, err := tab.invalidateMedia(t.Context(), CDPEvent{Method: method, Params: json.RawMessage(params)})
			requireOK(t, err)
		}
		navigate(cdpPageNavigatedWithinDocument, `{"frameId":"root","url":"https://example.com/#section"}`)
		navigate(cdpPageFrameNavigated, `{"frame":{"id":"child","parentId":"root"}}`)
		replay(want...)
		navigate(cdpPageFrameNavigated, `{"frame":{"id":"root","loaderId":"new"}}`)
		notice("https://example.com/late", "")
		replay()
	})
	t.Run("Should check popup privacy again on each attach and emit one notice per attempt", func(t *testing.T) {
		t.Parallel()
		s := testInputStream(t, AttachRead, &mediaPage{})
		tab := s.tab
		defer tab.control.Close()
		tab.id, tab.profile.Ephemeral = "source", true
		tab.values = &RedactedValues{}
		tab.hub.viewers[s.viewer] = struct{}{}
		const address = "https://example.com/personal"
		tab.expectPopup(json.RawMessage(`{"url":"https://example.com/personal"}`))
		tab.resolvePopup(&popupPage{window: tab.popupWindow(pageEvent{})}, "")
		requireBlockedPopups(t, s.window, tab.id, address)
		replay := func(want ...string) {
			t.Helper()
			requireOK(t, tab.replayMedia(s.viewer))
			requireBlockedPopups(t, s.window, tab.id, want...)
		}
		replay(address)
		tab.info.VaultTainted = true
		tab.expectPopup(json.RawMessage(`{"url":"https://example.com/vault"}`))
		replay()
		tab.info.VaultTainted = false
		tab.control.state.LoginReqID = "login"
		tab.expectPopup(json.RawMessage(`{"url":"https://example.com/login"}`))
		replay()
		tab.control.state.LoginReqID = ""
		replay(address)
		tab.values.Register("personal")
		replay()
	})
	t.Run("Should notify the opener once when the guard closes a private popup", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, operator, _ := loginService(t)
		journal := &serviceJournal{}
		m.cfg.Journal = journal
		m.cfg.Guard.Origins = []string{"https://example.com"}
		view, err := m.Open(ctx, operator, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		opener, err := m.lookup(ctx, operator, view.TabID)
		requireOK(t, err)
		binding := AttachBinding{operator.ProfileID, operator.WorkspaceID, view.TabID, AttachRead}
		ticket, err := m.MintAttachTicket(ctx, operator, binding)
		requireOK(t, err)
		window := wire.NewFrameWindow(nil)
		stream, err := m.Attach(ctx, operator, view.TabID, ticket.Token, window)
		requireOK(t, err)

		block := func(address string) {
			t.Helper()
			tab, err := m.openFromOpener(ctx, operator, opener, OpenRequest{URL: blankURL})
			requireOK(t, err)
			child, err := m.lookup(ctx, operator, tab.TabID)
			requireOK(t, err)
			event := pageEvent{ResourceType: resourceDocument, RequestID: "popup"}
			event.Request.URL = address
			requireOK(t, child.continueRequest(ctx, &m.cfg, "", event))
			event.RequestID = "repeated"
			requireOK(t, child.continueRequest(ctx, &m.cfg, "", event))
			m.cleanup.Wait()
			_, err = m.Get(ctx, operator, tab.TabID)
			if failure, ok := errors.AsType[*Error](err); !ok || failure.Reason != CloseBlocked {
				t.Fatalf("Expected a blocked popup, got %v", err)
			}
		}
		const address = "https://example.com/checkout"
		block(address)
		requireBlockedPopups(t, window, view.TabID, address)
		block(address + "?token=hidden")
		requireBlockedPopups(t, window, view.TabID)
		requireOK(t, opener.replayMedia(stream.viewer))
		requireBlockedPopups(t, window, view.TabID, address)
		_, err = m.openFromOpener(ctx, operator, opener, OpenRequest{URL: address})
		requireCode(t, err, ErrorCodeNavigationBlocked)
		requireOK(t, stream.Close(ctx))
		if len(journal.operations) != 0 {
			t.Fatal("A private popup wrote a journal entry.")
		}
	})
	t.Run("Should retain a POST target and open an independent link from that popup", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		view, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		opener, err := m.lookup(ctx, operator, view.TabID)
		requireOK(t, err)
		binding := AttachBinding{operator.ProfileID, operator.WorkspaceID, view.TabID, AttachRead}
		ticket, err := m.MintAttachTicket(ctx, operator, binding)
		requireOK(t, err)
		stream, err := m.Attach(ctx, operator, view.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"on_screen","client_id":"web","on_screen":true}`)))
		act := func(tab *liveTab) {
			t.Helper()
			requireOK(t, tab.control.Mutate(ctx, agent, func(context.Context, uint64) error { return nil }))
		}
		act(opener)
		opener.expectPopup(json.RawMessage(`{"url":"https://example.com/pay"}`))
		target := pageEvent{SessionID: "child"}
		target.TargetInfo.Type = targetPage
		target.TargetInfo.TargetID = "checkout"
		requireOK(t, opener.attachPopup(ctx, target))
		paused := CDPEvent{SessionID: "child", Method: cdpFetchRequestPaused, Params: json.RawMessage(
			`{"requestId":"form","resourceType":"Document","request":{"url":"https://example.com/pay","method":"POST"}}`,
		)}
		if !opener.routePopup(paused) {
			t.Fatal("The form request escaped its original target.")
		}
		child := opener.popups["child"]
		if child == nil || child.tab == nil || child.tab.driver != child || child.tab.owner.Kind != ActorAgent {
			t.Fatal("A POST lost its original target or the actor of the click.")
		}
		act(child.tab)
		link, err := m.OpenFromPage(ctx, agent, child.tab.id, child.tab.incarnation, OpenRequest{URL: blankURL})
		requireOK(t, err)
		independent, err := m.lookup(ctx, agent, link.TabID)
		requireOK(t, err)
		if _, dependent := independent.driver.(*popupPage); dependent || link.OpenerTabID != child.tab.id ||
			link.Group.Key != "agent:"+agent.ID {
			t.Fatal("A link in a popup did not receive a separate driver and creator.")
		}
		_, err = m.OpenFromPage(ctx, agent, child.tab.id, child.tab.incarnation, OpenRequest{URL: blankURL})
		requireCode(t, err, ErrorCodePermissionDenied)
		_, err = m.OpenFromPage(ctx, agent, child.tab.id, child.tab.incarnation+1, OpenRequest{URL: blankURL})
		requireCode(t, err, ErrorCodeTabNotFound)
		requireOK(t, stream.Close(ctx))
	})
	t.Run("Should bind desktop effects to the original client and document", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s := testInputStream(t, AttachOperate, &mediaPage{})
		c := s.tab.control
		defer c.Close()
		s.viewer.actor.IsOperator = true
		s.tab.owner = s.viewer.actor
		c.bindPage(s.tab)
		c.page.desktopClient = "desk"
		c.documentChanged("doc")
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"desk","on_screen":true,"focused":true}`)))
		e := DesktopActivity{ClientID: "desk", Type: "gesture", GestureID: "g", Document: "doc"}
		requireOK(t, c.desktopGesture(e))
		page := DesktopActivity{
			ClientID:   "desk",
			Type:       "page_open",
			GestureID:  "other",
			Cause:      "operator",
			Foreground: true,
		}
		if c.effect(effectPage, &page) != nil {
			t.Fatal("The wrong gesture opened a page.")
		}
		page.GestureID = e.GestureID
		if cause := c.effect(effectPage, &page); cause == nil || !cause.foreground {
			t.Fatal("The original click did not activate its page.")
		}
		requireOK(t, c.desktopGesture(e))
		if c.effect(effectPage, &page) != nil {
			t.Fatal("A repeated relay frame renewed a gesture.")
		}
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"desk","on_screen":true,"focused":false}`)))
		if c.effect(effectCopy, nil) != nil {
			t.Fatal("A background client accepted clipboard content.")
		}
		c.documentChanged("new")
		requireCode(t, c.desktopGesture(e), ErrorCodePermissionDenied)
	})
	t.Run("Should spend the original gesture before the desktop open starts", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s := testInputStream(t, AttachRead, &mediaPage{})
		s.viewer.actor.IsOperator = true
		s.tab.owner = s.viewer.actor
		c := s.tab.control
		defer c.Close()
		c.bindPage(s.tab)
		c.page.desktopClient = "desk"
		c.documentChanged("doc")
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"desk","on_screen":true}`)))
		page := DesktopActivity{
			ClientID:  "desk",
			GestureID: "original",
			Document:  "doc",
			Cause:     "operator",
			URL:       blankURL,
		}
		requireOK(t, c.desktopGesture(page))
		called := false
		page.StartOpen = func(_ func(context.Context) error) bool {
			called = true
			if c.effect(effectPage, &page) != nil {
				t.Fatal("The worker started with an unspent gesture.")
			}
			return true
		}
		requireOK(t, s.tab.desktopOpen(page))
		if !called {
			t.Fatal("The gesture did not start the page open.")
		}
		page.GestureID = "later"
		requireOK(t, c.desktopGesture(page))
		if c.effect(effectPage, &page) == nil {
			t.Fatal("The first open consumed a later gesture.")
		}
	})
	t.Run("Should send the automatic download decision only to the initiating live socket", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s := testInputStream(t, AttachOperate, &mediaPage{})
		defer s.tab.control.Close()
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"one","on_screen":true,"focused":true}`)))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"mouse","action":"mousePressed","button":"left"}`)))
		other := wire.NewFrameWindow(nil)
		s.tab.hub.viewers[s.viewer] = struct{}{}
		s.tab.hub.viewers[&Viewer{window: other, mode: AttachRead}] = struct{}{}
		cause := s.tab.control.effect(effectDownload, nil)
		event := mediaNotice{Type: mediaDownload, Name: "receipt.txt", DownloadID: "file", State: downloadReady}
		for _, private := range []bool{false, true} {
			s.tab.profile.Ephemeral = private
			s.tab.sendDownload(event, cause)
			for _, window := range []*wire.FrameWindow{s.window, other} {
				messages, err := window.Flush(time.Now())
				requireOK(t, err)
				got := false
				for _, message := range messages {
					var data struct {
						Auto   bool   `json:"auto_save"`
						Client string `json:"client_id"`
					}
					requireOK(t, json.Unmarshal(message.Data, &data))
					got = got || data.Auto && data.Client == "one"
				}
				if got != (window == s.window && !private) {
					t.Fatalf("Automatic save = %t, private = %t", got, private)
				}
			}
		}
		replay, err := json.Marshal(event)
		requireOK(t, err)
		if strings.Contains(string(replay), "auto_save") {
			t.Fatal("The recorded event includes an automatic save.")
		}
	})
	t.Run("Should save a screenshot under either owner without claiming or releasing control", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		var page *mediaPage
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			page = &mediaPage{}
			return page, nil
		}
		for _, private := range []bool{false, true} {
			tab, err := m.Open(ctx, operator, OpenRequest{Ephemeral: private})
			requireOK(t, err)
			live, err := m.lookup(ctx, agent, tab.TabID)
			requireOK(t, err)
			live.values.Register("invoice-value")
			setPage := func(title, url string) {
				live.mu.Lock()
				live.info.Title, live.info.URL = title, url
				live.mu.Unlock()
			}
			page.onCapture = func() { setPage("Next page", "https://example.org/next") }
			for _, owner := range []Actor{agent, operator} {
				requireOK(t, live.control.Take(ctx, owner))
				setPage("Invoice invoice-value", "https://example.org/receipt?token=hidden")
				before := live.control.Observe()
				result, err := m.SaveScreenshot(ctx, agent, tab.TabID)
				if private {
					requireCode(t, err, ErrorCodeIncognitoPersistenceDenied)
					if result.Title != "" || result.URL != "" {
						t.Fatal("A denied screenshot returned page details.")
					}
				} else {
					requireOK(t, err)
					if result.TabID != tab.TabID || result.Title != "Invoice "+redacted ||
						result.URL != "https://example.org/receipt?token="+redacted {
						t.Fatalf("Screenshot = %+v", result)
					}
				}
				if live.control.Observe() != before {
					t.Fatal("A capture changed control.")
				}
			}
		}
	})
	t.Run("Should report a missing screenshot file without deleting its artifact row", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, operator, _ := loginService(t)
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
			return &mediaPage{}, nil
		}
		tab, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		shot, err := m.SaveScreenshot(ctx, operator, tab.TabID)
		requireOK(t, err)
		requireOK(t, os.Remove(shot.ScreenshotPath))

		_, err = m.GetArtifact(ctx, operator, shot.ArtifactID)
		requireCode(t, err, ErrorCodeTabNotFound)
		if err.Error() != missingTab().Error() {
			t.Fatalf("Unexpected error for a missing screenshot: %v", err)
		}
		db, _, err := m.storage(ctx, operator)
		requireOK(t, err)
		_, err = db.GetBrowserArtifact(ctx, operator.ProfileID, shot.ArtifactID)
		requireOK(t, err)
	})
	t.Run("Should reject a repeated answer and keep the next dialog open", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := new(servicePage)
		tab := &liveTab{driver: page, hub: &StreamHub{}}
		tab.media.document = 1
		open := func() *Dialog {
			_, err := tab.mediaEvent(
				ctx,
				CDPEvent{
					Method: "Page.javascriptDialogOpening",
					Params: []byte(`{"type":"confirm","message":"Continue?"}`),
				},
			)
			requireOK(t, err)
			return tab.info.PendingDialog
		}
		first := open()
		if first.DialogID == "" || first.DocumentGen == 0 {
			t.Fatal(first)
		}
		actor := Actor{Kind: ActorHuman}
		answer := DialogAnswer{DialogID: first.DialogID, DocumentGen: first.DocumentGen, Accept: true}
		requireOK(t, tab.answerDialog(ctx, actor, 1, answer))
		requireCode(t, tab.answerDialog(ctx, actor, 1, answer), ErrorCodeStaleRef)
		second := open()
		requireCode(t, tab.answerDialog(ctx, actor, 1, answer), ErrorCodeStaleRef)
		answer.DialogID = second.DialogID
		answer.DocumentGen++
		requireCode(t, tab.answerDialog(ctx, actor, 1, answer), ErrorCodeStaleRef)
		methods := page.recordedMethods()
		if len(methods) != 1 || second.DialogID == first.DialogID || tab.info.PendingDialog != second {
			t.Fatalf("pending = %+v, calls = %v", tab.info.PendingDialog, methods)
		}
	})
	t.Run("Should follow the operator theme only with System appearance", func(t *testing.T) {
		t.Parallel()
		var schemes []string
		page := mockPage{call: func(_ context.Context, sid string, _ uint64, method string, params, _ any) error {
			if method != "Emulation.setEmulatedMedia" {
				t.Fatalf("unexpected method %s", method)
			}
			args, ok := params.(map[string]any)
			if !ok {
				t.Fatal(params)
			}
			features, ok := args["features"].([]map[string]string)
			if !ok || len(features) != 1 || features[0][fieldName] != "prefers-color-scheme" {
				t.Fatal(params)
			}
			schemes = append(schemes, sid+features[0][fieldValue])
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		s.tab.frames = map[string]string{"": "", "frame:": "frame of another site"}
		s.tab.hub.viewers[s.viewer] = struct{}{}
		s.tab.info.Scale = 1
		s.tab.info.ColorScheme = systemColorScheme
		for _, theme := range []string{"dark", "light"} {
			requireOK(
				t,
				s.setDisplay(t.Context(), displayRequest{DPR: 1, CSSWidth: 1280, CSSHeight: 800, Theme: theme}),
			)
		}
		requireOK(t, s.tab.setAppearance(t.Context(), 1, "dark", nil))
		requireOK(t, s.setDisplay(t.Context(), displayRequest{DPR: 1, CSSWidth: 1280, CSSHeight: 800, Theme: "dark"}))
		s.tab.emulateFrame(t.Context(), "new:", frameEmulation{})
		if strings.Join(schemes, ",") != "dark,frame:dark,light,frame:light,dark,frame:dark,new:dark" {
			t.Fatal(schemes)
		}
	})
	for _, tc := range []struct {
		name    string
		replace bool
	}{
		{"the operator takes control before the agent receives the answer reply", false},
		{"a new viewer replaces the original viewer during the alert", true},
	} {
		t.Run("Should release Enter once when "+tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				local, peer := net.Pipe()
				client := cdp.New(local)
				defer func() { requireOK(t, errors.Join(client.Close(), peer.Close())) }()
				requireOK(t, peer.SetDeadline(time.Now().Add(2*time.Second)))
				reader := bufio.NewReader(peer)
				read := func(method, kind string) uint64 {
					t.Helper()
					data, err := reader.ReadBytes(0)
					requireOK(t, err)
					var cmd struct {
						ID     uint64
						Method string
						Params struct{ Type, Code string }
					}
					requireOK(t, json.Unmarshal(data[:len(data)-1], &cmd))
					if cmd.Method != method || cmd.Params.Type != kind || kind != "" && cmd.Params.Code != "Enter" {
						t.Fatalf("Unexpected CDP command = %+v", cmd)
					}
					return cmd.ID
				}
				ack := func(id uint64) {
					t.Helper()
					_, err := fmt.Fprintf(peer, `{"id":%d,"result":{}}`+"\x00", id)
					requireOK(t, err)
				}
				s := newDialogDisplayStream(t, mockPage{call: client.Call})
				tab, human := s.tab, s.viewer.actor
				tab.control.driver = client
				tab.control.setOnTransfer(nil)
				pressed := make(chan error, 1)
				go func() {
					pressed <- s.Handle(ctx, []byte(`{"type":"key","action":"rawKeyDown","key":"Enter","code":"Enter"}`))
				}()
				down := read(cdpDispatchKeyEvent, cdpRawKeyDown)
				if tc.replace {
					ack(down)
					requireOK(t, <-pressed)
				}
				_, err := io.WriteString(peer, `{"method":"Page.javascriptDialogOpening"}`+"\x00")
				requireOK(t, err)
				synctest.Wait()
				setPageAlert(t, tab, true)
				actor := human
				if tc.replace {
					requireOK(t, s.Handle(ctx, []byte(`{"type":"key","action":"keyUp","key":"Enter","code":"Enter"}`)))
					next := &Viewer{actor: human, mode: AttachOperate, hub: tab.hub,
						window: &viewerBuffer{}, replaced: make(chan struct{})}
					requireOK(t, next.publish(ctx, s.viewer))
				} else {
					requireOK(t, <-pressed)
					requireOK(t, tab.control.Release(ctx, human))
					actor = Actor{Kind: ActorAgent, ID: "agent", RunID: "run", RunGeneration: 1,
						WorkspaceID: human.WorkspaceID, ProfileID: human.ProfileID}
					requireOK(t, tab.control.Take(ctx, actor))
				}
				answered := make(chan error, 1)
				go func() {
					answered <- tab.control.Mutate(ctx, actor, func(work context.Context, epoch uint64) error {
						return tab.answerDialog(work, actor, epoch, DialogAnswer{Accept: true})
					})
				}()
				answer := read("Page.handleJavaScriptDialog", "")
				taken := make(chan error, 1)
				if !tc.replace {
					go func() { taken <- tab.control.Take(ctx, human) }()
					synctest.Wait()
					if !tab.control.Observe().Draining {
						t.Fatal("The operator must start the takeover before the answer reply.")
					}
				}
				_, err = io.WriteString(peer, `{"method":"Page.javascriptDialogClosed"}`+"\x00")
				requireOK(t, err)
				setPageAlert(t, tab, false)
				ack(answer)
				ack(read(cdpDispatchKeyEvent, cdpKeyUp))
				if tc.replace {
					requireOK(t, <-answered)
				} else {
					requireCode(t, <-answered, ErrorCodeControlLost)
					requireOK(t, <-taken)
					ack(down)
				}
				requireOK(t, tab.control.Release(ctx, human))
				if client.DriverGeneration() != 1 {
					t.Fatal("The release invalidated the browser driver.")
				}
			})
		})
	}
	t.Run("Should leave a release with CDP when the stream has not received the dialog", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var releases int
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
			if method == cdpDispatchKeyEvent && params.(map[string]any)[fieldType] == cdpKeyUp {
				releases++
				return cdp.ErrDialogPending
			}
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		defer s.tab.control.Close()
		requireOK(t, s.Handle(ctx, []byte(`{"type":"take_control"}`)))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"key","action":"rawKeyDown","key":"Enter","code":"Enter"}`)))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"key","action":"keyUp","key":"Enter","code":"Enter"}`)))
		if releases != 1 || len(s.tab.media.dialogReleases) != 0 {
			t.Fatalf("CDP releases = %d, tab queue = %v", releases, s.tab.media.dialogReleases)
		}
	})
	t.Run("Should finish input after the dialog answer cancels its caller", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		tab := &liveTab{control: NewSessionControl(fenceDriver{}), hub: &StreamHub{}}
		tab.media.life = t.Context()
		tab.info.PendingDialog = &Dialog{Type: "confirm"}
		requireOK(
			t,
			tab.deferDialogRelease(
				"",
				1,
				cdpDispatchKeyEvent,
				map[string]any{fieldType: cdpKeyDown, fieldKey: "Enter"},
			),
		)
		var released bool
		tab.driver = mockPage{call: func(work context.Context, _ string, epoch uint64, method string, _, _ any) error {
			if method == "Page.handleJavaScriptDialog" {
				_, err := tab.mediaEvent(work, CDPEvent{Method: "Page.javascriptDialogClosed", Params: []byte("{}")})
				cancel()
				return err
			}
			_, bounded := work.Deadline()
			released = method == cdpDispatchKeyEvent && epoch == 1 && bounded
			return work.Err()
		}}
		requireOK(
			t,
			tab.answerDialog(
				ctx,
				Actor{Kind: ActorHuman},
				1,
				DialogAnswer{Accept: true},
			),
		)
		if !released {
			t.Fatal("The page did not receive the pending key release within a bounded cleanup.")
		}
	})
	t.Run("Should drain held inputs after a failed dialog release", func(t *testing.T) {
		t.Parallel()
		var drained uint64
		tab := &liveTab{control: NewSessionControl(fenceDriver{fence: func(ctx context.Context, epoch uint64) error {
			drained = epoch
			return ctx.Err()
		}})}
		tab.media.life = t.Context()
		tab.driver = &servicePage{fail: cdpDispatchKeyEvent}
		tab.info.PendingDialog = &Dialog{Type: "confirm"}
		requireOK(
			t,
			tab.deferDialogRelease(
				"",
				1,
				cdpDispatchKeyEvent,
				map[string]any{fieldType: cdpKeyDown, fieldKey: "Enter"},
			),
		)
		if err := tab.answerDialog(
			t.Context(),
			Actor{Kind: ActorHuman},
			1,
			DialogAnswer{},
		); err == nil ||
			drained != 2 {
			t.Fatalf("dialog release error = %v, drain epoch = %d", err, drained)
		}
	})
	t.Run("Should guard every request and intercept only document responses", func(t *testing.T) {
		t.Parallel()
		for _, target := range []string{targetPage, targetIFrame} {
			var fetch struct {
				Patterns []struct{ RequestStage, ResourceType string }
			}
			page := mockPage{
				call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
					if method != "Fetch.enable" {
						return nil
					}
					raw, err := json.Marshal(params)
					if err != nil {
						return err
					}
					return json.Unmarshal(raw, &fetch)
				},
			}
			tab := &liveTab{driver: page, control: NewSessionControl(fenceDriver{})}
			requireOK(t, tab.guard(t.Context(), "", target))
			if len(fetch.Patterns) != 2 || fetch.Patterns[0].RequestStage != "Request" ||
				fetch.Patterns[0].ResourceType != "" || fetch.Patterns[1].RequestStage != "Response" ||
				fetch.Patterns[1].ResourceType != resourceDocument {
				t.Fatalf("target = %s, patterns = %+v", target, fetch.Patterns)
			}
		}
	})
	t.Run("Should continue attachment responses for all subresources", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []string{"Image", "Media", "Stylesheet", "Font", "Script", "XHR", "Fetch", "Other", ""} {
			page := new(servicePage)
			tab := &liveTab{driver: page}
			params := `{"requestId":"asset","resourceType":"` + kind + `","responseStatusCode":200,` +
				`"responseHeaders":[{"name":"Content-Disposition","value":"attachment; filename=asset.avif"},` +
				`{"name":"Content-Type","value":"application/octet-stream"}]}`
			handled, err := tab.mediaResponse(t.Context(), CDPEvent{Params: json.RawMessage(params)})
			requireOK(t, err)
			methods := page.recordedMethods()
			if !handled || len(methods) != 1 || methods[0] != "Fetch.continueRequest" {
				t.Fatalf("resource %q, handled = %t, calls = %v", kind, handled, methods)
			}
		}
	})
	t.Run("Should download only a document that Chromium cannot show", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			kind     string
			status   int
			download bool
		}{
			{"", 200, false},
			{"csv", 200, false},
			{"text/html; charset=utf-8", 200, false},
			{"text/markdown", 200, false},
			{"image/svg+xml", 200, false},
			{"video/mp4", 200, false},
			{"application/vnd.api+json", 200, false},
			{"application/pdf", 200, false},
			{"text/csv", 200, true},
			{"image/tiff", 200, true},
			{"application/zip", 200, true},
			{"application/octet-stream", 200, true},
			{"application/vnd.openxmlformats-officedocument.wordprocessingml.document", 200, true},
			{"application/zip", http.StatusNoContent, false},
			{"application/zip", http.StatusNotFound, false},
		} {
			page := &mediaPage{body: "data", resolved: make(chan string, 1)}
			s := testInputStream(t, AttachOperate, page)
			s.tab.profile.Ephemeral = true
			params := fmt.Sprintf(`{"requestId":"file","frameId":"child","resourceType":"Document",`+
				`"request":{"url":"https://example.test/files/report.bin?token=1"},"responseStatusCode":%d,`+
				`"responseHeaders":[{"name":"content-type","value":%q}]}`, tc.status, tc.kind)
			handled, err := s.tab.mediaResponse(t.Context(), CDPEvent{Params: json.RawMessage(params)})
			requireOK(t, err)
			s.tab.workers.Wait()
			continued := slices.Contains(page.recordedMethods(), "Fetch.continueRequest")
			if !handled || continued == tc.download || tc.download != (s.tab.media.downloadName == "report.bin") {
				t.Fatalf("%q with status %d: continued = %t, download = %q",
					tc.kind, tc.status, continued, s.tab.media.downloadName)
			}
			s.tab.control.Close()
		}
	})
	t.Run("Should report each file until it is ready or until its server stops", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			reads := make(map[string]int)
			page := mockPage{
				PageDriver: new(servicePage),
				call: func(ctx context.Context, _ string, _ uint64, method string, params, out any) error {
					switch method {
					case "Fetch.takeResponseBodyAsStream":
						id := params.(map[string]string)[fieldRequestID]
						return json.Unmarshal([]byte(`{"stream":"`+id+`"}`), out)
					case "IO.read":
						id := params.(map[string]any)["handle"].(string)
						reads[id]++
						if id == "stalled" && reads[id] > 1 {
							<-ctx.Done()
							return ctx.Err()
						}
						if id == "trickle" {
							select {
							case <-ctx.Done():
								return ctx.Err()
							case <-time.After(50 * time.Second):
								return json.Unmarshal([]byte(`{"data":"x","eof":false}`), out)
							}
						}
						// The complete download takes more than five minutes.
						time.Sleep(50 * time.Second)
						return json.Unmarshal(fmt.Appendf(nil, `{"data":"four","eof":%t}`, reads[id] == 8), out)
					}
					return nil
				},
			}
			s := testInputStream(t, AttachOperate, page)
			defer s.tab.control.Close()
			s.tab.profile.Ephemeral = true
			s.tab.hub.viewers[s.viewer] = struct{}{}
			type event struct {
				Type, State, Filename, Reason string
				Transfer                      string `json:"transfer_id"`
				Download                      string `json:"download_id"`
				Received, Size                int64
			}
			read := func(window *wire.FrameWindow) (events []event) {
				t.Helper()
				messages, err := window.Flush(time.Now())
				requireOK(t, err)
				for _, message := range messages {
					var e event
					requireOK(t, json.Unmarshal(message.Data, &e))
					if e.Type == mediaDownload {
						events = append(events, e)
					}
				}
				return events
			}
			for _, id := range []string{"stalled", "steady"} {
				params := `{"requestId":"` + id + `","resourceType":"Document","responseStatusCode":200,` +
					`"request":{"url":"https://example.test/` + id + `"},"responseHeaders":[` +
					`{"name":"Content-Type","value":"application/zip"},{"name":"Content-Length","value":"32"}]}`
				_, err := s.tab.mediaResponse(t.Context(), CDPEvent{Params: json.RawMessage(params)})
				requireOK(t, err)
			}
			time.Sleep(55 * time.Second)
			synctest.Wait()
			late := wire.NewFrameWindow(nil)
			requireOK(t, s.tab.replayMedia(&Viewer{window: late}))
			waiting := read(late)
			if len(waiting) != 2 || waiting[0].State != downloadProgress || waiting[0].Received != 4 ||
				waiting[0].Size != 32 || waiting[1].State != downloadStarted || waiting[1].Filename != "steady" {
				t.Fatalf("Files for a late viewer = %+v", waiting)
			}
			s.tab.workers.Wait()
			states := make(map[string][]string)
			last := make(map[string]event)
			names := map[string]string{waiting[0].Transfer: "stalled", waiting[1].Transfer: "steady"}
			for _, e := range read(s.window) {
				name := names[e.Transfer]
				states[name] = append(states[name], e.State)
				last[name] = e
			}
			if !slices.Equal(
				slices.Compact(states["stalled"]),
				[]string{downloadStarted, downloadProgress, downloadFailed},
			) ||
				last["stalled"].Reason != transferStalled ||
				last["stalled"].Download != "" {
				t.Fatalf("Stalled file = %v, last = %+v", states["stalled"], last["stalled"])
			}
			if !slices.Equal(
				slices.Compact(states["steady"]),
				[]string{downloadStarted, downloadProgress, downloadReady},
			) ||
				last["steady"].Download == "" ||
				last["steady"].Size != 32 {
				t.Fatalf("Steady file = %v, last = %+v", states["steady"], last["steady"])
			}
			s.tab.startTransfer(
				t.Context(),
				mediaTransfer{
					id:         "trickle",
					request:    "trickle",
					name:       "trickle.zip",
					generation: s.tab.driver.DriverGeneration(),
				},
			)
			s.tab.workers.Wait()
			events := read(s.window)
			if len(events) == 0 || events[len(events)-1].Reason != transferExpired || reads["trickle"] < 2 {
				t.Fatalf("Unbounded transfer = %+v", events)
			}
			if len(s.tab.media.active) != 0 {
				t.Fatalf("Files after the last download = %+v", s.tab.media.active)
			}
		})
	})
	t.Run("Should refuse only the files over the limit of the queue", func(t *testing.T) {
		t.Parallel()
		reading, release := make(chan struct{}, 1), make(chan struct{})
		var refused atomic.Int32
		page := mockPage{
			PageDriver: new(servicePage),
			call: func(ctx context.Context, _ string, _ uint64, method string, _, out any) error {
				switch method {
				case "Fetch.takeResponseBodyAsStream":
					return json.Unmarshal([]byte(`{"stream":"file"}`), out)
				case "IO.read":
					select {
					case reading <- struct{}{}:
					default:
					}
					select {
					case <-release:
						return json.Unmarshal([]byte(`{"eof":true,"data":"file"}`), out)
					case <-ctx.Done():
						return ctx.Err()
					}
				case cdpFailRequest:
					refused.Add(1)
				}
				return nil
			},
		}
		s := testInputStream(t, AttachOperate, page)
		defer s.tab.control.Close()
		s.tab.profile.Ephemeral = true
		s.tab.hub.viewers[s.viewer] = struct{}{}
		request := func() {
			t.Helper()
			_, err := s.tab.mediaResponse(t.Context(), CDPEvent{Params: json.RawMessage(
				`{"requestId":"file","resourceType":"Document","responseStatusCode":200,` +
					`"responseHeaders":[{"name":"Content-Type","value":"application/zip"}]}`,
			)})
			requireOK(t, err)
		}
		request()
		select {
		case <-reading:
		case <-time.After(5 * time.Second):
			t.Fatal("The first download did not start.")
		}
		for range maxWaitingTransfers {
			request()
		}
		if refused.Load() != 0 {
			t.Fatal("The queue refused a file before its limit.")
		}
		request()
		if refused.Load() != 1 {
			t.Fatalf("Refused files = %d", refused.Load())
		}
		close(release)
		s.tab.workers.Wait()
		messages, err := s.window.Flush(time.Now())
		requireOK(t, err)
		var ready int
		var reasons []string
		for _, message := range messages {
			var notice transferNotice
			requireOK(t, json.Unmarshal(message.Data, &notice))
			switch {
			case notice.Type != mediaDownload:
			case notice.State == downloadReady:
				ready++
			case notice.State == downloadFailed:
				reasons = append(reasons, notice.Reason)
			}
		}
		if ready != maxWaitingTransfers+1 || !slices.Equal(reasons, []string{transferQueueFull}) {
			t.Fatalf("Ready files = %d, reasons = %v", ready, reasons)
		}
	})
	t.Run("Should reserve storage across tabs before a transfer ends", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		m.downloads.limit = 6
		reader, writer := io.Pipe()
		defer func() { requireOK(t, writer.Close()) }()
		var result SaveScreenshotResult
		done := make(chan error, 1)
		go func() {
			var err error
			result, err = m.storeMedia(ctx, op, "first", mediaDownload, "one", mimeOctetStream, reader)
			done <- errors.Join(err, reader.Close())
		}()
		_, err := io.WriteString(writer, "abc")
		requireOK(t, err)
		// Reading the next chunk requires the first write to have completed.
		_, err = io.WriteString(writer, "d")
		requireOK(t, err)
		rejected, err := m.storeMedia(
			ctx,
			op,
			"second",
			mediaDownload,
			"two",
			mimeOctetStream,
			strings.NewReader("1234"),
		)
		if !errors.Is(err, errDownloadStorageFull) || rejected.ArtifactID != "" {
			t.Fatalf("concurrent download = %+v, err = %v", rejected, err)
		}
		requireOK(t, writer.Close())
		requireOK(t, <-done)
		saved, err := os.ReadFile(result.ScreenshotPath)
		requireOK(t, err)
		if string(saved) != "abcd" {
			t.Fatalf("saved bytes = %q", saved)
		}
		tab := &liveTab{manager: m, owner: op, id: "second", media: tabMedia{manager: m}}
		_, err = tab.storeDownload(ctx, "partial", io.MultiReader(strings.NewReader("12"), strings.NewReader("3")))
		if !errors.Is(err, errDownloadStorageFull) || tab.transferFailure(mediaTransfer{}, err) != transferStorageFull {
			t.Fatalf("expected a storage failure, got %v", err)
		}
		_, base, err := m.storage(ctx, op)
		requireOK(t, err)
		files, err := os.ReadDir(filepath.Join(base, "artifacts", "browser", tab.id, downloadsDirectory))
		requireOK(t, err)
		if len(files) != 0 {
			t.Fatal("a failed transfer left partial files")
		}
		_, err = m.storeMedia(ctx, op, tab.id, mediaDownload, "exact", mimeOctetStream, strings.NewReader("12"))
		requireOK(t, err)
	})
	t.Run("Should count retained and interrupted downloads after a restart", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		kept, err := m.storeMedia(ctx, op, "first", mediaDownload, "one", mimeOctetStream, strings.NewReader("abcd"))
		requireOK(t, err)
		db, base, err := m.storage(ctx, op)
		requireOK(t, err)
		requireOK(t, db.DismissBrowserDownload(ctx, op.ProfileID, "first", kept.ArtifactID))
		dir := filepath.Join(filepath.Dir(base), "another-project", "artifacts", "browser", "tab", downloadsDirectory)
		requireOK(t, os.MkdirAll(dir, 0o700))
		orphan := filepath.Join(dir, "bart_interrupted")
		requireOK(t, os.WriteFile(orphan, []byte("12"), 0o600))
		requireOK(t, os.WriteFile(filepath.Join(dir, "personal.txt"), []byte("private"), 0o600))

		restarted := NewService(&ServiceConfig{Database: m.cfg.Database})
		defer func() { requireOK(t, restarted.Shutdown(ctx)) }()
		restarted.downloads.limit = 6
		save := func(body string) error {
			_, err := restarted.storeMedia(
				ctx,
				op,
				"new",
				mediaDownload,
				"two",
				mimeOctetStream,
				strings.NewReader(body),
			)
			return err
		}
		if err := save("x"); !errors.Is(err, errDownloadStorageFull) {
			t.Fatalf("download after restart = %v", err)
		}
		_, err = restarted.storeMedia(ctx, op, "new", "screenshot", "", "image/png", strings.NewReader("png"))
		requireOK(t, err)
		data, err := os.ReadFile(kept.ScreenshotPath)
		requireOK(t, err)
		if string(data) != "abcd" {
			t.Fatalf("retained bytes = %q", data)
		}
		requireOK(t, os.Remove(orphan))
		requireOK(t, save("12"))
		if err := save("x"); !errors.Is(err, errDownloadStorageFull) {
			t.Fatalf("download after filling the remaining bytes = %v", err)
		}
		first := &liveTab{manager: restarted, owner: op, id: "first"}
		requireOK(t, first.discardTransfer(ctx, mediaNotice{DownloadID: kept.ArtifactID}))
		requireOK(t, save("abcd"))
	})
	t.Run("Should handle dialogs during a download and abort the stream once on close", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		life, stop := context.WithCancel(ctx)
		defer stop()
		reading := make(chan struct{})
		var closed, failed, fulfilled int
		page := mockPage{
			PageDriver: new(servicePage),
			call: func(ctx context.Context, _ string, _ uint64, method string, _, out any) error {
				switch method {
				case "Fetch.takeResponseBodyAsStream":
					return json.Unmarshal([]byte(`{"stream":"slow"}`), out)
				case "IO.read":
					close(reading)
					<-ctx.Done()
					return ctx.Err()
				case "IO.close":
					closed++
				case "Fetch.failRequest":
					failed++
				case "Fetch.fulfillRequest":
					fulfilled++
				}
				return nil
			},
		}
		tab := &liveTab{driver: page, control: NewSessionControl(page)}
		tab.hub = NewStreamHub("p", "ws", "tab", NewAttachTickets(), tab.control)
		tab.profile.Ephemeral = true
		tab.media.life = life
		tab.cancel = stop
		requireOK(t, tab.handle(life, &ServiceConfig{}, CDPEvent{Method: cdpFetchRequestPaused, Params: []byte(
			`{"requestId":"file","resourceType":"Document","responseStatusCode":200,` +
				`"responseHeaders":[{"name":"Content-Disposition","value":"attachment"}]}`,
		)}))
		select {
		case <-reading:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		requireOK(t, tab.handle(life, &ServiceConfig{}, CDPEvent{
			Method: "Page.javascriptDialogOpening", Params: []byte(`{"type":"alert","message":"Ready"}`),
		}))
		if tab.snapshot().PendingDialog == nil || ctx.Err() != nil {
			t.Fatal("The download blocked the dialog.")
		}
		requireOK(t, tab.stopDriver(ctx))
		if closed != 1 || failed != 1 || fulfilled != 0 || tab.media.download != nil {
			t.Fatalf("closed = %d, failed = %d, fulfilled = %d", closed, failed, fulfilled)
		}
	})
	t.Run("Should invalidate a verified PDF on navigation and revoke a private download on close", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := &mediaPage{resolved: make(chan string, 2)}
		waitForDownload := func() {
			t.Helper()
			select {
			case method := <-page.resolved:
				if method != "Fetch.fulfillRequest" {
					t.Fatalf("response = %s", method)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("The browser did not resolve the download.")
			}
		}
		m := NewService(
			&ServiceConfig{OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }},
		)
		defer func() { requireOK(t, m.Shutdown(ctx)) }()
		a := Actor{Kind: ActorHuman, ID: "operator", WorkspaceID: "ws", ProfileID: "profile", IsOperator: true}
		tab, err := m.Open(ctx, a, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		event := func(method, params string) {
			t.Helper()
			requireOK(t, live.handle(ctx, &m.cfg, CDPEvent{Method: method, Params: json.RawMessage(params)}))
		}
		page.body = "%PDF-1.4"
		event(
			"Fetch.requestPaused",
			`{"requestId":"child","resourceType":"Document","frameId":"child","responseStatusCode":200,`+
				`"responseHeaders":[{"name":"Content-Type","value":"application/pdf"}]}`,
		)
		if live.media.pdf.id != "" || page.closedStreams != 0 {
			t.Fatal("A child frame supplied the main PDF.")
		}
		event(
			"Fetch.requestPaused",
			`{"requestId":"pdf","resourceType":"Document","frameId":"main","responseStatusCode":200,"request":{"url":"https://example.com/receipt.pdf"},`+
				`"responseHeaders":[{"name":"Content-Type","value":"application/pdf"}]}`,
		)
		waitForDownload()
		window := wire.NewFrameWindow(nil)
		requireOK(t, live.replayMedia(&Viewer{window: window}))
		messages, err := window.Flush(time.Now())
		requireOK(t, err)
		if len(messages) != 1 {
			t.Fatalf("replayed notices = %d", len(messages))
		}
		var notice mediaNotice
		requireOK(t, json.Unmarshal(messages[0].Data, &notice))
		if notice.Name != "receipt.pdf" || notice.DocumentID != live.media.pdf.id {
			t.Fatalf("replayed receipt = %+v", notice)
		}
		id := notice.DocumentID
		doc, err := m.PDF(ctx, a, tab.TabID, id)
		requireOK(t, err)
		data, err := io.ReadAll(doc.Content)
		requireOK(t, err)
		if string(data) != page.body || doc.ContentSecurityPolicy != "sandbox" {
			t.Fatalf("unexpected PDF %q", data)
		}
		event("Page.frameNavigated", `{"frame":{"id":"main","url":"https://example.com"}}`)
		_, err = m.PDF(ctx, a, tab.TabID, id)
		requireCode(t, err, ErrorCodePermissionDenied)
		page.body = "private"
		event(
			"Fetch.requestPaused",
			`{"requestId":"file","resourceType":"Document","frameId":"child","responseStatusCode":200,`+
				`"responseHeaders":[{"name":"Content-Disposition","value":"attachment; filename=note.txt"}]}`,
		)
		waitForDownload()
		f, err := m.Download(ctx, a, tab.TabID, live.media.latest.DownloadID)
		requireOK(t, err)
		defer func() { requireOK(t, f.Body.Close()) }()
		if page.closedStreams != 2 || f.Bytes != 7 || f.Filename != "note.txt" {
			t.Fatalf("streams = %d, file = %+v", page.closedStreams, f)
		}
		old := live.media.latest.DownloadID
		event(
			"Fetch.requestPaused",
			`{"requestId":"second","resourceType":"Document","frameId":"child","responseStatusCode":200,"responseHeaders":[{"name":"Content-Disposition","value":"attachment; filename=note.txt"}]}`,
		)
		waitForDownload()
		_, err = m.Download(ctx, a, tab.TabID, old)
		requireCode(t, err, ErrorCodeTabNotFound)
		if _, err := io.ReadAll(f.Body); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("old private reader = %v", err)
		}
		stale, err := json.Marshal(map[string]string{"download_id": old})
		requireOK(t, err)
		_, err = m.Execute(ctx, a, opDownloadDismiss, tab.TabID, stale)
		requireOK(t, err)
		list, err := m.Execute(ctx, a, "downloads", tab.TabID, nil)
		requireOK(t, err)
		downloads := list.(DownloadList).Downloads
		if len(downloads) != 1 || downloads[0].DownloadID == old || downloads[0].Size != 7 ||
			downloads[0].State != "ready" {
			t.Fatal(downloads)
		}
		dismiss, err := json.Marshal(map[string]string{"download_id": downloads[0].DownloadID})
		requireOK(t, err)
		_, err = m.Execute(ctx, a, "download-dismiss", tab.TabID, dismiss)
		requireOK(t, err)
		window = wire.NewFrameWindow(nil)
		requireOK(t, live.replayMedia(&Viewer{window: window}))
		messages, err = window.Flush(time.Now())
		requireOK(t, err)
		if len(messages) != 0 {
			t.Fatal("dismissed download replayed")
		}
		current, err := m.Download(ctx, a, tab.TabID, downloads[0].DownloadID)
		requireOK(t, err)
		defer func() { requireOK(t, current.Body.Close()) }()
		requireOK(t, m.Close(ctx, a, tab.TabID))
		if _, err := io.ReadAll(current.Body); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("private download after close = %v", err)
		}
	})
	t.Run("Should reject excess files before publishing a staged upload", func(t *testing.T) {
		t.Parallel()
		staged := 0
		next := func() (UploadFile, error) {
			return UploadFile{Name: "data", Size: -1, Content: strings.NewReader("value")}, nil
		}
		err := streamUploadFiles(t.Context(), true, next, func(fn string, _ ...string) error {
			if fn == finishUploadFile {
				staged++
			}
			return nil
		})
		requireCode(t, err, ErrorCodeResultTooLarge)
		if staged != MaxUploadFiles {
			t.Fatalf("staged files = %d", staged)
		}
	})
	t.Run(
		"Should reject a forged target and clear the annotation when the operating viewer disconnects",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m := NewService(
				&ServiceConfig{
					OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return new(mediaPage), nil },
				},
			)
			defer func() { requireOK(t, m.Shutdown(ctx)) }()
			a := Actor{Kind: ActorHuman, ID: "operator", WorkspaceID: "ws", ProfileID: "profile", IsOperator: true}
			tab, err := m.Open(ctx, a, OpenRequest{Ephemeral: true})
			requireOK(t, err)
			s, err := m.StartAnnotation(ctx, a, tab.TabID)
			requireOK(t, err)
			input, err := json.Marshal(
				MediaPreview{
					Session:  s.ID,
					TargetID: "other",
					Property: "color",
					Value:    "red",
				},
			)
			requireOK(t, err)
			_, err = m.Execute(ctx, a, "style-preview", tab.TabID, input)
			requireCode(t, err, ErrorCodeStaleRef)
			input, err = json.Marshal(
				MediaCommit{Session: s.ID, TargetSession: "session"},
			)
			requireOK(t, err)
			_, err = m.Execute(ctx, a, "annotation-commit", tab.TabID, input)
			requireCode(t, err, ErrorCodeIncognitoPersistenceDenied)
			live, err := m.lookup(ctx, a, tab.TabID)
			requireOK(t, err)
			window := wire.NewFrameWindow(nil)
			ticket, err := m.MintAttachTicket(ctx, a, AttachBinding{a.ProfileID, a.WorkspaceID, tab.TabID, AttachRead})
			requireOK(t, err)
			_, err = live.hub.Attach(ticket.Token, AttachRead, window)
			requireOK(t, err)
			requireOK(t, live.disconnectMedia(&Viewer{mode: AttachOperate, actor: a}))
			if live.snapshot().Control.Annotating {
				t.Fatal("The disconnected viewer retained the annotation lock.")
			}
			messages, err := window.Flush(time.Now())
			requireOK(t, err)
			if len(messages) != 1 || messages[0].Binary {
				t.Fatalf("Expected one annotation end event, got %v", messages)
			}
			var ended struct {
				Type string
				AnnotationIdentity
			}
			requireOK(t, json.Unmarshal(messages[0].Data, &ended))
			if ended.Type != "annotation_ended" || ended.Session != s.ID || ended.Document != s.DocumentGen {
				t.Fatalf("Unexpected annotation end event = %+v", ended)
			}
		},
	)
}

type orderedTestPage struct{ mockPage }

func (orderedTestPage) EventOrder() uint64 { return 8 }

func TestStreamDocumentPaint(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the source frame usable until the commit", func(t *testing.T) {
		t.Parallel()
		s := testInputStream(t, AttachOperate, &servicePage{})
		s.tab.info.Runtime = RuntimeHeadless
		s.tab.nav.document = 3
		_, err := s.tab.beginNavigation(t.Context())
		requireOK(t, err)
		if generation, ready := s.tab.streamStamp(); !ready || generation != 3 {
			t.Fatalf("The request froze the source document: %d, %t", generation, ready)
		}
		_, revision := s.tab.media.viewport.Current()
		for _, kind := range []string{inputMouse, inputWheel, fieldKey, fieldText} {
			requireOK(t, s.validateFrame(kind, &streamInput{Revision: &revision, Generation: 3}))
		}
	})
	t.Run("Should recover a static picture after first paint during a pending load", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			frame := testStreamJPEG(t)
			encoded := []byte(`{"data":"` + base64.StdEncoding.EncodeToString(frame) + `"}`)
			shots := 0
			s := testInputStream(t, AttachOperate, mockPage{
				PageDriver: &servicePage{},
				call: func(_ context.Context, _ string, _ uint64, method string, _, out any) error {
					if method == "Page.captureScreenshot" {
						shots++
						return json.Unmarshal(encoded, out)
					}
					return nil
				},
			})
			tab := s.tab
			tab.hub.viewers[s.viewer] = struct{}{}
			tab.info.Runtime = RuntimeHeadless
			tab.info.NavigationID = 1
			tab.nav.document, tab.nav.committedID, tab.nav.published.document = 1, 1, 1
			defer func() { requireOK(t, s.setCasting(ctx, false)) }()
			_, err := tab.beginNavigation(ctx)
			requireOK(t, err)
			requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameLoading}, pageEvent{FrameID: "root"}))
			if _, active, err := s.CaptureDelay(ctx); err != nil || active {
				t.Fatalf("Still scheduled before commit: active=%t err=%v", active, err)
			}
			_, err = s.Next(ctx, time.Now())
			requireOK(t, err)
			if shots != 0 {
				t.Fatal("A pending timer captured the source document.")
			}
			var commit pageEvent
			commit.Frame.ID, commit.Frame.LoaderID, commit.Frame.URL = "root", "next", "https://example.org/"
			requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
			requireOK(t, tab.deliverCast(ctx, CDPEvent{Method: headless.ScreencastFrameEvent,
				Params: []byte(`{"sessionId":2,"data":"before","metadata":{"deviceWidth":1280,"deviceHeight":800}}`)}))
			if _, active, err := s.CaptureDelay(ctx); err != nil || active || s.latest.Load() != nil {
				t.Fatalf("Picture before paint: active=%t err=%v", active, err)
			}
			requireOK(
				t,
				tab.lifecycleEvent(
					CDPEvent{Params: []byte(`{"frameId":"root","loaderId":"next","name":"firstPaint"}`)},
				),
			)
			// The square picture comes from a surface that does not have the page size of the metadata.
			requireOK(t, tab.deliverCast(ctx, CDPEvent{Method: headless.ScreencastFrameEvent, Params: []byte(
				`{"sessionId":3,"data":"` + base64.StdEncoding.EncodeToString(frame) +
					`","metadata":{"deviceWidth":1280,"deviceHeight":800}}`,
			)}))
			if s.latest.Load() != nil {
				t.Fatal("The stream accepted a picture of the previous surface.")
			}
			delay, active, err := s.CaptureDelay(ctx)
			requireOK(t, err)
			if !active || delay != 250*time.Millisecond {
				t.Fatalf("Recovery delay = %v, active = %t", delay, active)
			}
			time.Sleep(delay)
			messages, err := s.Next(ctx, time.Now())
			requireOK(t, err)
			if shots != 1 || !tab.snapshot().Loading || len(messages) == 0 || !messages[len(messages)-1].Binary {
				t.Fatalf("Missing recovery picture during load: shots=%d messages=%d", shots, len(messages))
			}
			s.window.Ack(time.Now())
			if _, active, err := s.CaptureDelay(ctx); err != nil || active {
				t.Fatalf("Repeated recovery: active=%t err=%v", active, err)
			}
		})
	})
	t.Run("Should use the blank document screenshot only once across a zoom change", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			data := base64.StdEncoding.EncodeToString(testStreamJPEG(t))
			s := testInputStream(t, AttachOperate, mockPage{
				PageDriver: &servicePage{},
				call: func(_ context.Context, _ string, _ uint64, method string, _, out any) error {
					if method == "Page.captureScreenshot" {
						return json.Unmarshal([]byte(`{"data":"`+data+`"}`), out)
					}
					return nil
				},
			})
			s.SetCaptureLimits(0, DefaultStreamQuality, DefaultStreamFPS)
			defer func() { requireOK(t, s.setCasting(ctx, false)) }()
			s.tab.nav.document, s.tab.nav.blankDocument = 1, 1
			s.tab.info.Runtime, s.tab.info.Scale, s.tab.info.Zoom = RuntimeHeadless, 1, 1
			s.tab.info.Viewport = Viewport{Mode: viewportFill, Width: 8, Height: 8}
			s.viewer.display = displayRequest{DPR: 1, CSSWidth: 12, CSSHeight: 12}
			picture := func(scale float64) bool {
				t.Helper()
				time.Sleep(time.Second)
				s.window.Picture(time.Now())
				s.latest.Store(&castFrame{received: time.Now(), data: data, generation: 1, scale: scale})
				messages, err := s.Next(ctx, time.Now())
				requireOK(t, err)
				s.window.CastAck(time.Now(), false)
				if len(messages) == 0 || !messages[len(messages)-1].Binary {
					return false
				}
				for _, message := range messages {
					if message.Binary {
						s.window.Ack(time.Now())
					}
				}
				return true
			}
			if !picture(1) || s.metrics.stills.Load() != 1 {
				t.Fatal("The blank document did not start with one screenshot.")
			}
			s.tab.info.Zoom, s.tab.info.Scale = 1.5, 1.5
			s.window.DiscardFrames()
			if picture(1) || s.metrics.stills.Load() != 1 {
				t.Fatal("An obsolete picture triggered a screenshot.")
			}
			if !picture(1.5) || s.metrics.stills.Load() != 1 {
				t.Fatal("The first zoomed picture did not use the cast.")
			}
			delay, active, err := s.CaptureDelay(ctx)
			requireOK(t, err)
			if !active || delay != 200*time.Millisecond {
				t.Fatalf("Idle delay = %s, active = %t", delay, active)
			}
			time.Sleep(delay)
			messages, err := s.Next(ctx, time.Now())
			requireOK(t, err)
			if len(messages) == 0 || !messages[len(messages)-1].Binary || s.metrics.stills.Load() != 2 {
				t.Fatal("The zoomed page did not receive one final screenshot.")
			}
			if _, active, err := s.CaptureDelay(ctx); err != nil || active {
				t.Fatalf("Repeated zoom screenshot, active = %t, err = %v", active, err)
			}
		})
	})
	t.Run("Should finish Back within a document without a stop event", func(t *testing.T) {
		t.Parallel()
		s := testInputStream(t, AttachOperate, &servicePage{})
		tab := s.tab
		tab.media.mainFrameID = "main"
		tab.info.URL = "https://example.org/#entry"
		tab.nav.document = 1
		ctx, err := tab.reserveNavigation(t.Context(), s.viewer.actor, false)
		requireOK(t, err)
		defer tab.completeAttempt(ctx)
		_, err = tab.beginNavigation(ctx)
		requireOK(t, err)
		n := attemptFor(ctx)
		n.historyURL = "https://example.org/"
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageNavigatedWithinDocument},
			pageEvent{FrameID: "main", URL: n.historyURL}))
		if !n.committed || tab.info.Loading || tab.nav.awaitingStart || tab.nav.document != 1 {
			t.Fatal("Back did not finish within the same document.")
		}
	})
	for _, failure := range []string{cdpCreateWorld, cdpEvaluate} {
		t.Run("Should retry the cached document proof after a failed "+failure, func(t *testing.T) {
			t.Parallel()
			attempts := 0
			s := testInputStream(t, AttachOperate, orderedTestPage{mockPage{
				call: func(_ context.Context, _ string, _ uint64, method string, _, out any) error {
					if method == cdpCreateWorld {
						attempts++
					}
					if attempts == 1 && method == failure {
						return errors.New("the context is unavailable")
					}
					switch method {
					case cdpCreateWorld:
						return json.Unmarshal([]byte(`{"executionContextId":4}`), out)
					case cdpEvaluate:
						return json.Unmarshal([]byte(`{"result":{"value":true}}`), out)
					}
					return invalidAction()
				},
			}})
			tab := s.tab
			tab.info.Runtime = RuntimeHeadless
			tab.info.Loading = true
			tab.info.NavigationID = 2
			var commit pageEvent
			commit.Type = cacheRestore
			commit.Frame.ID, commit.Frame.LoaderID, commit.Frame.URL = "root", "A", "https://example.org/"
			requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
			tab.workers.Wait()
			if _, ready := tab.streamStamp(); ready || attempts != 1 || tab.snapshot().Loading {
				t.Fatalf("The failed proof changed the fence: attempts=%d ready=%t", attempts, ready)
			}
			if failure == cdpCreateWorld {
				requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameStopped}, pageEvent{FrameID: "root"}))
			} else {
				_, err := tab.stopNavigation(
					t.Context(),
					s.viewer.actor,
					NavigateRequest{Direction: "stop", NavigationID: 2},
				)
				requireOK(t, err)
			}
			tab.workers.Wait()
			if gen, ready := tab.streamStamp(); !ready || gen != 1 || attempts != 2 {
				t.Fatalf("The second proof failed: attempts=%d generation=%d ready=%t", attempts, gen, ready)
			}
			_, early := tab.castStamp(8)
			_, later := tab.castStamp(9)
			if early || !later {
				t.Fatal("The animation frame proof did not exclude earlier pictures.")
			}
		})
	}
	for _, masked := range []bool{false, true} {
		for _, oldFirst := range []bool{false, true} {
			t.Run(
				fmt.Sprintf("Should fence equal-size frames with mask=%t and old first=%t", masked, oldFirst),
				func(t *testing.T) {
					t.Parallel()
					synctest.Test(t, func(t *testing.T) {
						ctx := t.Context()
						calls := &servicePage{}
						s := testInputStream(t, AttachOperate, calls)
						tab := s.tab
						tab.hub.viewers[s.viewer] = struct{}{}
						tab.info.Runtime = RuntimeHeadless
						tab.info.Loading = true
						tab.info.VaultTainted = masked
						if masked {
							tab.vault.set(tab.id, vaultTab{refs: []string{"fixture"}})
						}
						requireOK(t, s.setCasting(ctx, true))
						defer func() { requireOK(t, s.setCasting(ctx, false)) }()
						c := &tab.hub.cast
						c.session = 4
						var commit pageEvent
						commit.Frame.ID = "root"
						commit.Frame.LoaderID = "next"
						commit.Frame.URL = "https://example.org/"
						requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
						if c.minimum != 5 {
							t.Fatalf("minimum session = %d", c.minimum)
						}
						frame := func(session int) CDPEvent {
							return CDPEvent{
								Order:  12,
								Method: headless.ScreencastFrameEvent,
								Params: fmt.Appendf(
									nil,
									`{"data":"raw","sessionId":%d,"metadata":{"deviceWidth":1280,"deviceHeight":800}}`,
									session,
								),
							}
						}
						calls.resetMethods()
						order := []int{5, 4}
						if oldFirst {
							slices.Reverse(order)
						}
						for _, session := range order {
							requireOK(t, tab.deliverCast(ctx, frame(session)))
						}
						if got := calls.recordedMethods(); !slices.Equal(got, []string{"Page.screencastFrameAck"}) ||
							s.latest.Load() != nil {
							t.Fatalf("prepaint calls = %v", got)
						}
						requireOK(
							t,
							tab.lifecycleEvent(
								CDPEvent{Params: []byte(`{"frameId":"root","loaderId":"prior","name":"firstPaint"}`)},
							),
						)
						time.Sleep(2 * time.Second)
						messages, err := s.Next(ctx, time.Now())
						requireOK(t, err)
						if len(messages) != 1 || string(messages[0].Data) != `{"type":"navigation"}` ||
							s.metrics.stills.Load() != 0 {
							t.Fatalf("before paint: %+v", messages)
						}
						rev := uint64(0)
						requireCode(
							t,
							s.validateFrame(inputMouse, &streamInput{Revision: &rev}),
							ErrorCodePermissionDenied,
						)
						queued := frame(5)
						queued.Order = 9
						requireOK(t, tab.lifecycleEvent(CDPEvent{
							Order:  10,
							Params: []byte(`{"frameId":"root","loaderId":"next","name":"firstPaint"}`),
						}))
						calls.resetMethods()
						delayed := make(chan error, 1)
						go func() { delayed <- tab.deliverCast(ctx, queued) }()
						synctest.Wait()
						if s.takePicture(time.Now()) != nil {
							t.Fatal("A queued picture crossed the paint boundary.")
						}
						requireOK(t, <-delayed)
						if got := calls.recordedMethods(); !slices.Equal(got, []string{"Page.screencastFrameAck"}) {
							t.Fatalf("Calls for the queued picture = %v", got)
						}
						if gen, ready := tab.streamStamp(); gen != 1 || !ready || !tab.snapshot().Loading {
							t.Fatalf("generation=%d ready=%t", gen, ready)
						}
						before := s.window.CaptureVersion()
						for i := range 3 {
							var child pageEvent
							child.Frame.ID = fmt.Sprint(i)
							child.Frame.ParentID = "root"
							requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, child))
							tab.control.Refs().Invalidate()
						}
						requireOK(
							t,
							tab.updatePageEvent(
								CDPEvent{Method: cdpPageNavigatedWithinDocument},
								pageEvent{FrameID: "root", URL: "https://example.org/#push"},
							),
						)
						if before != s.window.CaptureVersion() {
							t.Fatal("an iframe or pushState reset the picture")
						}
						requireOK(t, s.validateFrame(inputMouse, &streamInput{Revision: &rev, Generation: 1}))
						done := make(chan error, 1)
						go func() { done <- tab.deliverCast(ctx, frame(5)) }()
						synctest.Wait()
						latest := s.takePicture(time.Now())
						if masked && latest != nil || !masked && (latest == nil || latest.generation != 1) {
							t.Fatalf("picture after paint: %+v", latest)
						}
						requireOK(t, <-done)
					})
				},
			)
		}
	}
}
