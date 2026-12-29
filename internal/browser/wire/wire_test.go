package wire

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"
	"testing/synctest"
	"time"
)

func sampleJPEG(t *testing.T, width int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, 12)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFrameWindow(t *testing.T) {
	t.Run("Should adapt to a slower route only after the recent fast sample expires", func(t *testing.T) {
		t.Parallel()
		w := NewFrameWindow(nil)
		now := time.Unix(10, 0)
		for i := range 7 {
			at := now.Add(time.Duration(i) * time.Second)
			delay := 200 * time.Millisecond
			if i == 0 {
				delay = 20 * time.Millisecond
			}
			if err := w.Probe(); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Flush(at); err != nil {
				t.Fatal(err)
			}
			w.Ack(at.Add(delay))
			next := at.Add(delay)
			for j := range 2 {
				if err := w.Offer(sampleJPEG(t, 20+j), false, next); err != nil {
					t.Fatal(err)
				}
				if _, err := w.Next(next); err != nil {
					t.Fatal(err)
				}
			}
			if got := w.CanCapture(next.Add(180 * time.Millisecond)); got != (i >= 5) {
				t.Fatalf("Second %d, credit = %t", i, got)
			}
			for range 3 {
				w.Ack(next.Add(delay))
			}
		}
	})
	t.Run("Should fit an oversized JPEG in the transport window", func(t *testing.T) {
		t.Parallel()
		large := append(sampleJPEG(t, 64), make([]byte, spec.Limits.MaxBuffered)...)
		data, err := FitJPEG(large, 64, 12, 85, false)
		if err != nil || len(data) > spec.Limits.MaxBuffered {
			t.Fatalf("Oversized frame: %d, %v", len(data), err)
		}
		if cfg, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width != 64 {
			t.Fatalf("Invalid frame %v, %v", cfg, err)
		}
	})
	t.Run("Should reduce quality only after a continuous wait for credit", func(t *testing.T) {
		t.Parallel()
		now := time.Now()
		w := NewFrameWindow(nil)
		w.sent = make([]transmission, 6)
		for i := range w.sent {
			w.sent[i].sent = now
		}
		w.Picture(now)
		w.Picture(now.Add(100 * time.Millisecond))
		if w.Backlogged(now.Add(149*time.Millisecond)) || !w.Backlogged(now.Add(150*time.Millisecond)) ||
			!w.Backlogged(now.Add(270*time.Millisecond)) {
			t.Fatal("Incorrect credit deadline.")
		}
		w.TakePicture(now.Add(270 * time.Millisecond))
		if !w.Backlogged(now.Add(time.Second)) {
			t.Fatal("A held ACK started the still clock.")
		}
		w.CastAck(now.Add(time.Second), false)
		if w.Backlogged(now.Add(1200 * time.Millisecond)) {
			t.Fatal("The still was not sharp.")
		}
		w.sent = nil
		w.link.late = now
		for i := range 11 {
			at := now.Add(time.Duration(i) * 500 * time.Millisecond)
			w.Picture(at)
			w.TakePicture(at)
			w.CastAck(at, false)
		}
		if w.Backlogged(now.Add(5 * time.Second)) {
			t.Fatal("A blinking caret reduced quality.")
		}
	})
	t.Parallel()
	t.Run("Should notify page changes without invalidating pending frames", func(t *testing.T) {
		t.Parallel()
		w := NewFrameWindow(nil)
		version := w.CaptureVersion()
		for range 2 {
			notice := []byte(`{"type":"page_info"}`)
			if err := w.Control(notice); err != nil {
				t.Fatal(err)
			}
			out, err := w.Next(time.Now())
			if err != nil || len(out) != 1 || !bytes.Equal(out[0].Data, notice) || version != w.CaptureVersion() {
				t.Fatalf("page change: %+v, %v", out, err)
			}
		}
	})
	for _, tc := range []struct {
		name     string
		owned    bool
		spare    int
		transfer bool
	}{
		{name: "Should isolate a borrowed JPEG from subsequent writes"},
		{name: "Should transfer a private JPEG without a copy", owned: true, transfer: true},
		{name: "Should transfer a private JPEG with Base64 padding", owned: true, spare: 2, transfer: true},
		{name: "Should release an oversized encoder buffer", owned: true, spare: 8192},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := NewFrameWindow(nil)
			now := time.Unix(10, 0)
			want := sampleJPEG(t, 24)
			input := make([]byte, len(want), len(want)+tc.spare)
			copy(input, want)
			start := &input[0]
			offer := w.OfferFrame
			if tc.owned {
				offer = w.OfferOwnedFrame
			}
			if accepted, err := offer(input, false, now, FrameMeta{}, w.CaptureVersion()); err != nil || !accepted {
				t.Fatalf("Frame accepted = %t, error = %v", accepted, err)
			}
			if !tc.owned {
				clear(input)
			}
			out, err := w.Next(now)
			if err != nil || len(out) != 2 || !out[1].Binary || !bytes.Equal(out[1].Data, want) {
				t.Fatalf("Expected the original JPEG after the probe, got %d messages, error = %v", len(out), err)
			}
			if transferred := &out[1].Data[0] == start; transferred != tc.transfer {
				t.Fatalf("Buffer transfer = %t, want %t", transferred, tc.transfer)
			}
			if tc.owned && !tc.transfer && cap(out[1].Data) >= cap(input) {
				t.Fatalf("Retained %d bytes for a %d-byte JPEG", cap(out[1].Data), len(want))
			}
		})
	}
	t.Run("Should pair metadata with the latest raster and discard stale or hidden frames", func(t *testing.T) {
		t.Parallel()
		w := NewFrameWindow(nil)
		now := time.Now()
		meta := FrameMeta{Type: "frame_meta", Revision: 2, Generation: 3, Scale: 2, MotionWidth: 12}
		frame := sampleJPEG(t, 24)
		if accepted, err := w.OfferFrame(frame, true, now, meta, w.CaptureVersion()); err != nil || !accepted {
			t.Fatalf("Frame accepted = %t, error = %v", accepted, err)
		}
		for _, msg := range []string{`{"type":"cursor","css":"text"}`, `{"type":"cursor","css":"pointer"}`} {
			if err := w.Control([]byte(msg)); err != nil {
				t.Fatal(err)
			}
		}
		out, err := w.Next(now)
		if err != nil || len(out) != 4 || !bytes.Contains(out[0].Data, []byte("pointer")) ||
			!out[1].Binary || len(out[1].Data) != 0 || out[2].Binary || !bytes.Contains(out[2].Data, []byte(`"revision":2`)) ||
			!out[3].Binary || !bytes.Equal(out[3].Data, frame) {
			t.Fatalf("unexpected frame order: %d, %v", len(out), err)
		}
		w.Ack(now)
		if w.inFlight() != 1 {
			t.Fatal("probe ACK released the JPEG")
		}
		w.Ack(now)
		if accepted, err := w.OfferFrame(
			sampleJPEG(t, 26),
			true,
			now,
			meta,
			w.CaptureVersion(),
		); err != nil ||
			!accepted {
			t.Fatalf("Frame accepted = %t, error = %v", accepted, err)
		}
		if err := w.Control([]byte(`{"type":"viewport","revision":3}`)); err != nil {
			t.Fatal(err)
		}
		out, err = w.Next(now.Add(time.Second))
		if err != nil || len(out) != 1 || out[0].Binary {
			t.Fatal("stale frame after resize")
		}
		w.Pause(true)
		if accepted, err := w.OfferFrame(frame, true, now, meta, w.CaptureVersion()); err != nil || accepted {
			t.Fatalf("Frame accepted = %t, error = %v", accepted, err)
		}
		if _, armed := w.StillAt(); armed || w.CanCapture(now) {
			t.Fatal("hidden writer active")
		}
		w.Pause(false)
		if !w.CanCapture(now) || !w.NeedsFrame() {
			t.Fatal("resume needs a new sharp frame")
		}
	})
	t.Run("Should discard late captures and pending stills on navigation without granting credit", func(t *testing.T) {
		t.Parallel()
		w := NewFrameWindow(nil)
		now := time.Now()
		first, pending := sampleJPEG(t, 20), sampleJPEG(t, 24)
		if err := w.Offer(first, true, now); err != nil {
			t.Fatal(err)
		}
		if out, err := w.Next(now); err != nil || len(out) != 2 {
			t.Fatalf("First frame: %d messages, %v", len(out), err)
		}
		if err := w.Offer(pending, true, now); err != nil {
			t.Fatal(err)
		}
		version := w.CaptureVersion()
		if err := w.Control([]byte(`{"type":"navigation"}`)); err != nil {
			t.Fatal(err)
		}
		select {
		case <-w.WriterReady():
		default:
			t.Fatal("Navigation did not wake the writer.")
		}
		if accepted, err := w.OfferFrame(first, true, now, FrameMeta{}, version); err != nil || accepted {
			t.Fatalf("Frame accepted = %t, error = %v", accepted, err)
		}
		if !w.NeedsFrame() || w.inFlight() != 1 {
			t.Fatal("A stale frame survived navigation or the writer received extra credit.")
		}
		w.Ack(now)
		w.Ack(now)
		out, err := w.Next(now.Add(time.Second))
		if err != nil || len(out) != 1 || out[0].Binary || !w.CanCapture(now) {
			t.Fatal("The previous page replaced the navigation notice.")
		}
		if err := w.Offer(pending, true, now); err != nil {
			t.Fatal(err)
		}
		out, err = w.Next(now)
		if err != nil || len(out) != 2 || !bytes.Equal(out[1].Data, pending) {
			t.Fatal("The new page did not receive its first full-resolution frame.")
		}
	})
	t.Run("Should use the minimum round trip and count probes in both windows", func(t *testing.T) {
		t.Parallel()
		for _, wide := range []bool{false, true} {
			w := NewFrameWindow(nil)
			w.SetWideWindow(wide)
			now := time.Now()
			if err := w.Probe(); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Flush(now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(120 * time.Millisecond)
			w.Ack(now)
			for i := range 5 {
				at := now.Add(time.Duration(i) * time.Second / 30)
				if !w.CanCapture(at) {
					t.Fatalf("No credit for frame %d", i)
				}
				if err := w.Offer(sampleJPEG(t, 20+i), false, at); err != nil {
					t.Fatal(err)
				}
				if _, err := w.Next(at); err != nil {
					t.Fatal(err)
				}
			}
			if w.CanCapture(now.Add(221 * time.Millisecond)) {
				t.Fatal("The window exceeded the RTT allowance.")
			}
			for range 20 {
				if err := w.Probe(); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := w.Flush(now); err != nil {
				t.Fatal(err)
			}
			want := 6
			if wide {
				want = 16
			}
			if len(w.sent) != want || w.inFlight() != 5 {
				t.Fatalf("Unexpected transmissions: %d", len(w.sent))
			}
			for range want {
				w.Ack(now.Add(300 * time.Millisecond))
			}
			if w.Limit(now.Add(time.Minute)) < 2 {
				t.Fatal("Lost the minimum window.")
			}
		}
	})
	t.Run("Should preserve JPEG bytes at or below the requested motion width", func(t *testing.T) {
		t.Parallel()
		for _, width := range []int{12, 11} {
			data := sampleJPEG(t, width)
			got, err := motionJPEG(data, 60, 12)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("Changed a %d-pixel motion picture, err=%v", width, err)
			}
		}
		if MotionWidth(24, 24) != 12 || MotionWidth(24, 18) != 18 {
			t.Fatal("The motion width did not use the full viewer size.")
		}
	})
	t.Run("Should exclude local reduction time from the network window", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			w := NewFrameWindow(nil)
			start := time.Now()
			w.link.late = start
			w.roundTrips.record(start, 120*time.Millisecond)
			for i := range 2 {
				if err := w.Offer(sampleJPEG(t, 24+2*i), true, start); err != nil {
					t.Fatal(err)
				}
				// The writer started this capture before the reduced JPEG was ready.
				time.Sleep(80 * time.Millisecond)
				if _, err := w.Next(start); err != nil {
					t.Fatal(err)
				}
				start = time.Now()
			}
			if w.inFlight() != 2 || !w.CanCapture(start.Add(70*time.Millisecond)) {
				t.Fatal("Local work closed the window before the round trip allowance expired.")
			}
			if w.CanCapture(start.Add(141 * time.Millisecond)) {
				t.Fatal("The window ignored the oldest transmission.")
			}
		})
	})
	t.Run("Should shed stale frames and retain the latest control and crisp still", func(t *testing.T) {
		t.Parallel()
		w := NewFrameWindow(func() { t.Error("socket closed") })
		now := time.Unix(10, 0)
		data := sampleJPEG(t, 24)
		w.link.late = now
		w.CastAck(now, false)
		if err := w.Offer(sampleJPEG(t, 12), false, now); err != nil {
			t.Fatal(err)
		}
		if err := w.Offer(data, true, now); err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{`{"type":"control","epoch":1}`, `{"type":"dialog"}`, `{"type":"control","epoch":2}`} {
			if err := w.Control([]byte(s)); err != nil {
				t.Fatal(err)
			}
		}
		out, err := w.Next(now)
		if err != nil || len(out) != 4 || string(out[0].Data) != `{"type":"dialog"}` ||
			!bytes.Contains(out[1].Data, []byte("2")) {
			t.Fatal(out, err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(out[3].Data))
		if err != nil || cfg.Width != 12 || cfg.Height != 6 {
			t.Fatal(cfg, err)
		}
		w.Ack(now)
		w.Ack(now)
		if out, err = w.Next(now.Add(199 * time.Millisecond)); err != nil || len(out) != 0 {
			t.Fatal(out, err)
		}
		if out, err = w.Next(
			now.Add(200 * time.Millisecond),
		); err != nil || len(out) != 2 ||
			!bytes.Equal(out[1].Data, data) {
			t.Fatal("wrong still", err)
		}
	})
	t.Run("Should ignore duplicate captures and retain one sharp frame until credit returns", func(t *testing.T) {
		t.Parallel()
		w := NewFrameWindow(nil)
		now := time.Unix(10, 0)
		first, changed := sampleJPEG(t, 20), sampleJPEG(t, 24)
		offer := func(data []byte, elapsed time.Duration) {
			t.Helper()
			if err := w.Offer(data, true, now.Add(elapsed)); err != nil {
				t.Fatal(err)
			}
		}
		expect := func(elapsed time.Duration, width int) {
			t.Helper()
			out, err := w.Next(now.Add(elapsed))
			if err != nil || width == 0 && len(out) != 0 || width != 0 && len(out) == 0 {
				t.Fatalf("at %s: %d messages, %v", elapsed, len(out), err)
			}
			if width > 0 {
				cfg, err := jpeg.DecodeConfig(bytes.NewReader(out[len(out)-1].Data))
				if err != nil || cfg.Width != width {
					t.Fatalf("at %s: width = %d, want %d, %v", elapsed, cfg.Width, width, err)
				}
			}
		}
		offer(first, 0)
		expect(0, 20)
		w.Ack(now)
		w.Ack(now)
		offer(first, 50*time.Millisecond)
		expect(50*time.Millisecond, 0)
		w.link.late = now
		w.CastAck(now.Add(100*time.Millisecond), false)
		offer(changed, 100*time.Millisecond)
		expect(100*time.Millisecond, 12)
		offer(changed, 250*time.Millisecond)
		expect(300*time.Millisecond, 24)
		w.Ack(now.Add(310 * time.Millisecond))
		w.Ack(now.Add(310 * time.Millisecond))
		expect(310*time.Millisecond, 0)
		w.Ack(now.Add(320 * time.Millisecond))
		w.Ack(now.Add(320 * time.Millisecond))
		offer(changed, time.Second)
		expect(time.Second, 0)
		w.Pause(true)
		w.Pause(false)
		offer(changed, 2*time.Second)
		expect(2*time.Second, 24)
	})
	t.Run("Should close a backpressured transport exactly once", func(t *testing.T) {
		t.Parallel()
		calls := 0
		w := NewFrameWindow(func() { calls++ })
		if err := w.CheckBuffer(8 << 20); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := w.CheckBuffer((8 << 20) + 1); err != ErrBackpressure {
				t.Fatal(err)
			}
		}
		if calls != 1 {
			t.Fatal(calls)
		}
	})
	t.Run("Should classify client text frames and reject unknown messages", func(t *testing.T) {
		t.Parallel()
		if kind, read, err := DecodeClient([]byte(`{"type":"mouse"}`)); err != nil || read || kind != "mouse" {
			t.Fatal(kind, read, err)
		}
		if _, read, err := DecodeClient([]byte(`{"type":"ack"}`)); err != nil || !read {
			t.Fatal(read, err)
		}
		if _, _, err := DecodeClient([]byte(`{"type":"gone"}`)); err == nil {
			t.Fatal("accepted server message")
		}
	})
}
