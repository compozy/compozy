package wire

import (
	"bytes"
	"encoding/json"
	"image/jpeg"
	"log/slog"
	"slices"
	"sync"
	"time"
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
	mu                    sync.Mutex
	link                  linkState
	pending               []byte
	controls              []control
	controlBytes          int
	sent                  []transmission
	writerReady           chan struct{}
	probes, motionQuality int
	roundTrips            roundTripWindow
	wide, paused, closed  bool

	stillAt                time.Time
	crisp, last            []byte
	meta                   FrameMeta
	version                uint64
	destroy                func()
	pageInfo, warnedLegacy bool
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

// DiscardFrames requests a fresh image without changing frame credit or controls.
func (w *FrameWindow) DiscardFrames() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.clearFrames()
}

func (w *FrameWindow) clearFrames() {
	w.pending, w.crisp, w.last = nil, nil, nil
	w.version++
	w.link = linkState{}
	w.wakeWriter()
}

func (w *FrameWindow) wakeWriter() {
	select {
	case w.writerReady <- struct{}{}:
	default:
	}
}

func (w *FrameWindow) Wake() { w.wakeWriter() }

func (w *FrameWindow) NeedsFrame() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last == nil
}

// HasGeneration survives a viewport reset. Only the first picture of a blank
// document needs a screenshot after the two animation frames.
func (w *FrameWindow) HasGeneration(generation uint64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.meta.Generation == generation
}

func (w *FrameWindow) WriterReady() <-chan struct{} { return w.writerReady }

func (w *FrameWindow) Probe() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return ErrBackpressure
	}
	if w.probes+len(w.sent) < w.ceiling() {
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

// SetPageInfo applies the capabilities of this viewer only.
func (w *FrameWindow) SetPageInfo(enabled bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pageInfo = enabled
}

// PageNotice preserves navigation for clients from before v0.8.18.
// Remove the fallback and its warning in v0.8.19.
func (w *FrameWindow) PageNotice(tabID string, logger *slog.Logger) error {
	w.mu.Lock()
	enabled := w.pageInfo
	warn := !enabled && !w.warnedLegacy
	w.warnedLegacy = w.warnedLegacy || warn
	w.mu.Unlock()
	if enabled {
		return w.Control([]byte(`{"type":"page_info"}`))
	}
	if warn {
		logger.Warn(
			"browser.stream.legacy_client",
			"tab_id",
			tabID,
			"missing_feature",
			"page_info",
			"replacement",
			"display.features: page_info",
		)
	}
	return w.Control([]byte(`{"type":"navigation"}`))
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
	// A static document may never send a screencast event. Its first
	// screenshot must not compete with a still from the previous page.
	if kind == "viewport" || kind == "navigation" {
		w.clearFrames()
	}
	switch kind {
	case "viewport", "cursor", "control", "pointer", "dialog", "select_menu", "context_menu", "login_request":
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
	w.wakeWriter()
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
	if w.paused == paused {
		return
	}
	w.paused = paused
	w.wakeWriter()
	if paused {
		w.clearFrames()
	}
}

// CaptureVersion identifies the window state before a capture starts.
func (w *FrameWindow) CaptureVersion() uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.version
}

// Offer retains only the newest full-resolution frame. Motion frames are
// reduced on send, so discarded frames do not consume encoder time.
func (w *FrameWindow) Offer(data []byte, allowMotion bool, now time.Time) error {
	_, err := w.OfferFrame(data, allowMotion, now, FrameMeta{}, w.CaptureVersion())
	return err
}

// OfferFrame reports whether the picture entered the queue.
func (w *FrameWindow) OfferFrame(
	data []byte, allowMotion bool, now time.Time, meta FrameMeta, version uint64,
) (bool, error) {
	if len(data) < 4 || len(data) > spec.Limits.MaxBuffered || data[0] != 0xff || data[1] != 0xd8 {
		return false, ErrInvalidFrame
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return false, ErrBackpressure
	}
	if w.paused || version != w.version || meta == w.meta && bytes.Equal(data, w.last) {
		return false, nil
	}
	motion := allowMotion && w.link.backlogged(now)
	w.version++
	w.meta = meta
	w.last = bytes.Clone(data)
	w.pending = w.last
	w.crisp = nil
	if motion {
		w.stillAt = w.link.ack.Add(stillDelay())
		w.crisp = w.pending
	}
	return true, nil
}

func (w *FrameWindow) SetWideWindow(wide bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wide = wide
	w.wakeWriter()
}
func (w *FrameWindow) ceiling() int {
	if w.wide {
		return spec.Limits.Wide
	}
	return spec.Limits.Standard
}
func (w *FrameWindow) limit(now time.Time) int {
	if len(w.sent) == 0 || now.Sub(w.sent[0].sent) < w.roundTrips.minimum(now)+100*time.Millisecond {
		return w.ceiling()
	}
	return 2
}
func (w *FrameWindow) credit(now time.Time) bool {
	return len(w.sent) < w.ceiling() && w.inFlight() < w.limit(now)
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
	tx := w.sent[0]
	w.sent = w.sent[1:]
	elapsed := max(0, now.Sub(tx.sent))
	w.roundTrips.record(now, elapsed)
	if !w.link.wait.IsZero() && w.credit(now) {
		w.link.backlogged(now)
		w.link.wait = time.Time{}
	}
	w.wakeWriter()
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

func (w *FrameWindow) CanCapture(now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.closed && !w.paused && w.credit(now)
}

// StillAt gives the writer its next wake deadline when motion stops.
func (w *FrameWindow) StillAt() (time.Time, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// An ACK wakes the writer if the deadline expires without credit.
	// A reduced cast has no local full frame. Wake the writer to restore the cast instead.
	return w.stillAt, (w.crisp != nil || !w.link.late.IsZero()) && w.link.idle() && w.credit(time.Now())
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
	// Consume the idle deadline even when a dialog or a mask suspends cast negotiation.
	w.link.backlogged(now)
	if w.closed {
		return nil, ErrBackpressure
	}
	out := make([]Message, 0, len(w.controls)+2)
	for _, c := range w.controls {
		out = append(out, Message{Data: c.data})
	}
	w.controls = nil
	w.controlBytes = 0
	for range min(w.probes, max(0, w.ceiling()-len(w.sent))) {
		out = w.appendProbe(out, now)
	}
	w.probes = 0
	if !frames || w.paused || !w.credit(now) {
		return out, nil
	}
	if w.crisp != nil && w.link.idle() && !now.Before(w.stillAt) {
		w.pending = w.crisp
		w.crisp = nil
	}
	data := w.pending
	if len(data) == 0 {
		return out, nil
	}
	w.pending = nil
	if w.crisp != nil {
		version, quality, width := w.version, w.motionQuality, w.meta.MotionWidth
		w.mu.Unlock()
		scaled, err := motionJPEG(data, quality, width)
		w.mu.Lock()
		if version != w.version || w.closed {
			return out, nil
		}
		if err != nil {
			w.crisp = nil
			return out, err
		}
		data = scaled
		// The socket cannot send the picture or its probe during the transcode.
		now = time.Now()
	}
	if len(w.sent) == 0 {
		out = w.appendProbe(out, now)
	}
	if w.meta.Type != "" {
		meta, err := json.Marshal(w.meta)
		if err != nil {
			return out, err
		}
		out = append(out, Message{Data: meta})
	}
	w.sent = append(w.sent, transmission{sent: now})
	return append(out, Message{Binary: true, Data: data}), nil
}

func (w *FrameWindow) appendProbe(out []Message, now time.Time) []Message {
	w.sent = append(w.sent, transmission{sent: now, probe: true})
	return append(out, Message{Binary: true, Data: []byte{}})
}

// MotionWidth resolves the size against the full viewer target, before Chromium can shrink it.
func MotionWidth(full, densityOne int) int {
	if densityOne == 0 || densityOne*4 > full*3 {
		return max(1, int(float64(full)*spec.Limits.Scale))
	}
	return densityOne
}

func motionJPEG(data []byte, quality, width int) ([]byte, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrInvalidFrame
	}
	if width == 0 {
		width = MotionWidth(cfg.Width, 0)
	}
	if width >= cfg.Width {
		return data, nil
	}
	return FitJPEG(data, width, max(1, cfg.Height*width/cfg.Width), quality, false)
}
