package wire

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"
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
	t.Parallel()
	t.Run("Should measure transfer time and bound outstanding frames", func(t *testing.T) {
		t.Parallel()
		w := NewFrameWindow(func() { t.Error("socket closed") })
		now := time.Unix(0, 0)
		width := 20
		send := func(want int) {
			t.Helper()
			width++
			if err := w.Offer(sampleJPEG(t, width), false, now); err != nil {
				t.Fatal(err)
			}
			out, err := w.Next(now)
			if err != nil || len(out) != want {
				t.Fatalf("frames = %d, error = %v", len(out), err)
			}
			if want == 2 && (!out[0].Binary || len(out[0].Data) > 0) {
				t.Fatal("missing RTT probe")
			}
		}
		for range 2 {
			send(2)
			send(0)
			w.Ack(now.Add(10 * time.Millisecond))
			w.Ack(now.Add(20 * time.Millisecond))
			now = now.Add(30 * time.Millisecond)
		}
		if w.Limit(now) != 6 {
			t.Fatal("fast window unavailable")
		}
		send(2)
		for range 5 {
			send(1)
		}
		send(0)
		w.Ack(now.Add(time.Millisecond))
		w.Ack(now.Add(80 * time.Millisecond))
		w.Ack(now.Add(90 * time.Millisecond))
		if w.Limit(now.Add(95*time.Millisecond)) != 1 {
			t.Fatal("slow window unavailable")
		}
	})
	t.Run("Should shed stale frames and retain the latest control and crisp still", func(t *testing.T) {
		t.Parallel()
		w := NewFrameWindow(func() { t.Error("socket closed") })
		now := time.Unix(10, 0)
		data := sampleJPEG(t, 24)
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
			if err != nil || width == 0 && len(out) != 0 || width != 0 && len(out) != 2 {
				t.Fatalf("at %s: %d messages, %v", elapsed, len(out), err)
			}
			if width > 0 {
				cfg, err := jpeg.DecodeConfig(bytes.NewReader(out[1].Data))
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
		offer(changed, 100*time.Millisecond)
		expect(100*time.Millisecond, 12)
		offer(changed, 250*time.Millisecond)
		expect(300*time.Millisecond, 0)
		w.Ack(now.Add(310 * time.Millisecond))
		w.Ack(now.Add(310 * time.Millisecond))
		expect(310*time.Millisecond, 24)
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
