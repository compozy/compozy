package wire

import (
	"bytes"
	"image"
	"image/jpeg"
	"slices"
	"sync"
	"time"

	"golang.org/x/image/draw"
)

type Message struct {
	Binary bool
	Data   []byte
}

type transmission struct {
	sent  time.Time
	probe bool
}

type control struct {
	kind string
	data []byte
}

// FrameWindow has one writer. Producers can replace the pending JPEG while
// the writer waits for an ACK. Control messages never consume frame credit.
type FrameWindow struct {
	mu                            sync.Mutex
	pending                       []byte
	controls                      []control
	controlBytes                  int
	sent                          []transmission
	writerReady                   chan struct{}
	probes, motionQuality         int
	latency                       time.Duration
	sampled, fast, paused, closed bool
	contrary                      int
	lastAck, stillAt              time.Time
	crisp, last                   []byte
	destroy                       func()
}

func NewFrameWindow(destroy func()) *FrameWindow {
	return &FrameWindow{destroy: destroy, writerReady: make(chan struct{}, 1), motionQuality: jpeg.DefaultQuality}
}

// Discard images encoded before a viewer changed its limits.
func (w *FrameWindow) ResetCapture(quality int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.clearFrames()
	w.motionQuality = min(quality, jpeg.DefaultQuality)
}

func (w *FrameWindow) clearFrames() {
	w.pending, w.crisp, w.last = nil, nil, nil
}

func (w *FrameWindow) wakeWriter() {
	select {
	case w.writerReady <- struct{}{}:
	default:
	}
}

func (w *FrameWindow) WriterReady() <-chan struct{} { return w.writerReady }

func (w *FrameWindow) Probe() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return ErrBackpressure
	}
	if w.probes+len(w.sent) < 2*spec.Limits.Fast {
		w.probes++
		w.wakeWriter()
	}
	return nil
}

// CheckBuffer closes the transport once. The socket owner calls this after writes.
func (w *FrameWindow) CheckBuffer(buffered int) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrBackpressure
	}
	if buffered <= spec.Limits.MaxBuffered-w.controlBytes {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	w.controls = nil
	w.clearFrames()
	w.mu.Unlock()
	if w.destroy != nil {
		w.destroy()
	}
	return ErrBackpressure
}

func (w *FrameWindow) Control(data []byte) error {
	kind, err := messageType(data, spec.Server)
	if err != nil {
		return err
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrBackpressure
	}
	switch kind {
	case "viewport", "control", "pointer", "dialog", "select_menu", "login_request":
		for i, c := range w.controls {
			if c.kind == kind {
				w.controlBytes -= len(c.data)
				w.controls = slices.Delete(w.controls, i, i+1)
				break
			}
		}
	}
	w.controls = append(w.controls, control{kind, bytes.Clone(data)})
	w.controlBytes += len(data)
	w.mu.Unlock()
	return w.CheckBuffer(0)
}

func (w *FrameWindow) Paused() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.paused
}

func (w *FrameWindow) Pause(paused bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.paused = paused
	if paused {
		w.clearFrames()
	}
}

// Offer retains only the newest full-resolution frame. Motion frames are
// reduced on send, so discarded frames do not consume encoder time.
func (w *FrameWindow) Offer(data []byte, allowMotion bool, now time.Time) error {
	if len(data) < 4 || len(data) > spec.Limits.MaxBuffered || data[0] != 0xff || data[1] != 0xd8 {
		return ErrInvalidFrame
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return ErrBackpressure
	}
	if w.paused || bytes.Equal(data, w.last) {
		return nil
	}
	motion := allowMotion && w.last != nil
	w.last = bytes.Clone(data)
	w.pending = w.last
	w.crisp = nil
	if motion {
		w.stillAt = now.Add(time.Duration(spec.Limits.StillMS) * time.Millisecond)
		w.crisp = w.pending
	}
	return nil
}

func (w *FrameWindow) limit(now time.Time) int {
	if now.Sub(w.lastAck) > 2*time.Second {
		w.fast = false
		w.sampled = false
		w.contrary = 0
	}
	if w.fast {
		return spec.Limits.Fast
	}
	return 1
}

func (w *FrameWindow) Limit(now time.Time) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.limit(now)
}

func (w *FrameWindow) Ack(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.sent) == 0 {
		return
	}
	w.limit(now)
	tx := w.sent[0]
	w.sent = w.sent[1:]
	w.lastAck = now
	elapsed := now.Sub(tx.sent)
	if tx.probe {
		w.latency = elapsed
		w.sampled = true
		return
	}
	if w.pending != nil || w.crisp != nil {
		w.wakeWriter()
	}
	if !w.sampled {
		return
	}
	// Subtract the probe RTT to isolate transfer time. Two consecutive
	// measurements avoid changing the window on a single delayed ACK.
	if (elapsed-w.latency <= 33*time.Millisecond) == w.fast {
		w.contrary = 0
	} else {
		w.contrary++
		if w.contrary >= 2 {
			w.fast = !w.fast
			w.contrary = 0
		}
	}
}

func (w *FrameWindow) inFlight() int {
	count := 0
	for _, tx := range w.sent {
		if !tx.probe {
			count++
		}
	}
	return count
}

// StillAt gives the writer its next wake deadline when motion stops.
func (w *FrameWindow) StillAt() (time.Time, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// An ACK wakes the writer if the deadline expires without credit.
	return w.stillAt, w.crisp != nil && w.inFlight() < w.limit(time.Now())
}

// Next returns pending text messages followed by an optional empty binary
// probe and the latest JPEG. The client acknowledges each binary message.
func (w *FrameWindow) Next(now time.Time) ([]Message, error) {
	return w.next(now, true)
}

// Flush sends controls and probes without consuming JPEG credit.
func (w *FrameWindow) Flush(now time.Time) ([]Message, error) {
	return w.next(now, false)
}

func (w *FrameWindow) next(now time.Time, frames bool) ([]Message, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil, ErrBackpressure
	}
	out := make([]Message, 0, len(w.controls)+2)
	for _, c := range w.controls {
		out = append(out, Message{Data: c.data})
	}
	w.controls = nil
	w.controlBytes = 0
	for range w.probes {
		out = w.appendProbe(out, now)
	}
	w.probes = 0
	if !frames || w.paused || w.inFlight() >= w.limit(now) {
		return out, nil
	}
	if w.crisp != nil && !now.Before(w.stillAt) {
		w.pending = w.crisp
		w.crisp = nil
	}
	data := w.pending
	if len(data) == 0 {
		return out, nil
	}
	w.pending = nil
	if w.crisp != nil {
		scaled, err := motionJPEG(data, w.motionQuality)
		if err != nil {
			w.crisp = nil
			return out, err
		}
		data = scaled
	}
	if len(w.sent) == 0 {
		out = w.appendProbe(out, now)
	}
	w.sent = append(w.sent, transmission{sent: now})
	return append(out, Message{Binary: true, Data: data}), nil
}

func (w *FrameWindow) appendProbe(out []Message, now time.Time) []Message {
	w.sent = append(w.sent, transmission{sent: now, probe: true})
	return append(out, Message{Binary: true, Data: []byte{}})
}

func motionJPEG(data []byte, quality int) ([]byte, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || int64(cfg.Width)*int64(cfg.Height) > 32<<20 {
		return nil, ErrInvalidFrame
	}
	src, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrInvalidFrame
	}
	width := max(1, int(float64(cfg.Width)*spec.Limits.Scale))
	height := max(1, int(float64(cfg.Height)*spec.Limits.Scale))
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
