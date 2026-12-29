package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"time"

	"github.com/compozy/compozy/internal/browser/wire"
)

// CDP does not bind DOM bounds to a capture. Use the opaque fallback when
// a page can change its reflected text between inspection and capture.
func (t *liveTab) maskedLoginImage(width, height int) (*image.RGBA, error) {
	if width <= 0 || height <= 0 || width > wire.MaxFramePixels/height {
		return nil, invalidAction()
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	t.vault.MaskCapture(t.id, dst, nil, false)
	return dst, nil
}

func (t *liveTab) loginCapture(encoded string) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	if !t.vault.Tainted(t.id) && !t.snapshot().VaultTainted {
		return data, nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	dst, err := t.maskedLoginImage(cfg.Width, cfg.Height)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// The viewer lock protects both capture limits and the capture clock.
type captureLimits struct {
	width, quality, fps int
}

func (l captureLimits) jpegQuality() int {
	if l.quality <= 0 {
		return DefaultStreamQuality
	}
	return l.quality
}

func (s *Stream) SetCaptureLimits(width, quality, fps int) {
	s.viewer.mu.Lock()
	defer s.viewer.mu.Unlock()
	if !s.remote && s.tab.manager != nil && fps == DefaultStreamFPS {
		fps = 60
	}
	s.ceiling = captureLimits{width, quality, fps}
	s.limits = s.ceiling
	s.window.ResetCapture(quality)
}

// An omitted cap keeps the current value. A nonpositive cap restores the negotiated ceiling.
func frameLimit(request *int, current, ceiling int) int {
	if request == nil {
		return current
	}
	if *request <= 0 {
		return ceiling
	}
	if ceiling == 0 {
		return *request
	}
	return min(*request, ceiling)
}

func (s *Stream) applyFrameCap(msg streamInput) {
	s.viewer.mu.Lock()
	defer s.viewer.mu.Unlock()
	next := captureLimits{
		width:   frameLimit(msg.MaxWidth, s.limits.width, s.ceiling.width),
		quality: frameLimit(msg.MaxQuality, s.limits.quality, s.ceiling.quality),
		fps:     frameLimit(msg.MaxFPS, s.limits.fps, s.ceiling.fps),
	}
	if next != s.limits {
		s.limits = next
		s.window.ResetCapture(next.quality)
	}
}

// The caller holds viewer.mu. Remote limits remain fixed for this attachment.
func (s *Stream) fpsLocked() int {
	fps := s.limits.fps
	if !s.remote && s.tab != nil && s.tab.manager != nil {
		live := s.tab.manager.liveConfig().StreamMaxFPS
		if live == 0 {
			live = DefaultStreamFPS
		}
		fps = min(fps, live)
	}
	return max(1, fps)
}

// The caller holds viewer.mu. Count a cast interval only once. A viewer
// with a lower limit still waits for its own slot. Keep the slot across
// restarts and rate changes so a change of source cannot reset the budget.
func (s *Stream) capturePlan(now time.Time, frame *castFrame) (time.Duration, time.Time) {
	interval := time.Second / time.Duration(s.fpsLocked())
	due := s.captureSlot.Add(interval)
	slot := due
	if now.After(slot) {
		slot = now
	}
	if frame != nil && frame.ackInterval >= interval {
		due = s.captureSlot
	}
	return max(0, due.Sub(now)), slot
}

// CaptureDelay disables the capture clock on idle, hidden or credit-starved sockets.
func (s *Stream) CaptureDelay(ctx context.Context) (time.Duration, bool, error) {
	if s.castFailed.Load() {
		return 0, false, io.EOF
	}
	if s.tab.pageDialogOpen() {
		return 0, false, nil
	}
	info := s.tab.snapshot()
	native := info.Runtime == RuntimeDesktop
	active := !s.window.Paused()
	tainted := s.tab.vault.Tainted(s.tab.id) || info.VaultTainted
	if err := s.setCasting(ctx, active && !native && !tainted); err != nil {
		return 0, false, err
	}
	generation, ready := s.tab.streamStamp()
	if !ready {
		return 0, false, nil
	}
	now := time.Now()
	if !s.window.CanCapture(now) {
		return 0, false, nil
	}
	still := tainted || native || s.tab.canCaptureStill(info.NavigationID)
	s.viewer.mu.Lock()
	defer s.viewer.mu.Unlock()
	frame := s.latest.Load()
	delay, _ := s.capturePlan(now, frame)
	if frame != nil || native && !tainted {
		return delay, true, nil
	}
	if !still {
		return 0, false, nil
	}
	if s.window.NeedsFrame() {
		if tainted || generation == 0 {
			return delay, true, nil
		}
		return max(delay, s.recoveryDelay(now, generation)), true, nil
	}
	if s.needsStill && !tainted {
		at, ok := s.window.IdleDeadline()
		return max(delay, at.Sub(now)), ok, nil
	}
	return 0, false, nil
}

// A replacement document cannot inherit the previous recovery deadline.
func (s *Stream) recoveryDelay(now time.Time, generation uint64) time.Duration {
	if s.recovery.IsZero() || s.recoveryGen != generation {
		s.recoveryGen = generation
		s.recovery = now.Add(250 * time.Millisecond)
	}
	return s.recovery.Sub(now)
}

func (s *Stream) Next(ctx context.Context, now time.Time) ([]wire.Message, error) {
	s.viewer.mu.Lock()
	if s.viewer.closed {
		s.viewer.mu.Unlock()
		return nil, io.EOF
	}
	delay, slot := s.capturePlan(now, s.latest.Load())
	if delay > 0 || !s.window.CanCapture(now) {
		s.viewer.mu.Unlock()
		return s.window.Flush(now)
	}
	s.viewer.mu.Unlock()
	// A dialog can open after the timer fires or while Chromium holds a
	// screenshot. Release the socket writer without dropping the driver reply.
	err := s.tab.withPageCommand(ctx, func(work context.Context) error {
		return s.loginFrame(work, now, slot)
	})
	if detail, ok := errors.AsType[*Error](err); ok && detail.HeldBy == actionDialog {
		return s.window.Flush(now)
	}
	if err != nil {
		return nil, err
	}
	if _, ready := s.tab.streamStamp(); !ready {
		return s.window.Flush(now)
	}
	return s.window.Next(now)
}

// A restart or a page change can replace the cast between Next and
// takePicture. Never transfer its ACK interval to a screenshot.
func (s *Stream) frameLimits(
	now, slot time.Time, frame *castFrame, info *TabSnapshot, blank, tainted bool,
) (captureLimits, bool) {
	s.viewer.mu.Lock()
	defer s.viewer.mu.Unlock()
	if frame == nil || tainted || blank || info.Runtime == RuntimeDesktop {
		if slot.After(now) {
			return captureLimits{}, false
		}
		// Limit screenshot attempts even when the page has not changed.
		s.captureSlot = now
	}
	return s.limits, true
}

func (s *Stream) loginFrame(ctx context.Context, now, slot time.Time) error {
	version := s.window.CaptureVersion()
	t := s.tab
	v := t.vault
	var raw, masked []byte
	state := &t.media.viewport
	if err := state.mu.LockContext(ctx); err != nil {
		return err
	}
	display, revision := s.viewer.display, state.revision
	t.mu.Lock()
	info := t.snapshotLocked()
	gen, ready := t.streamStampLocked()
	blank := gen != 0 && t.nav.blankDocument == gen
	t.mu.Unlock()
	state.mu.Unlock()
	if !ready {
		return nil
	}
	latest := s.takePicture(now)
	tainted := v.Tainted(t.id) || info.VaultTainted
	blank = blank && !s.window.HasGeneration(gen)
	limits, ok := s.frameLimits(now, slot, latest, &info, blank, tainted)
	if !ok {
		return nil
	}
	quality := limits.jpegQuality()
	meta := wire.FrameMeta{Type: "frame_meta", Revision: revision, Generation: gen, Scale: info.Scale}
	width, height := s.frameSize(display, &info, limits.width, tainted, &meta)
	var err error
	var motionWidth int
	if tainted {
		masked, err = s.maskedJPEG(width, height, quality)
		if err != nil || masked == nil {
			return err
		}
	} else {
		if latest.stale(meta) {
			// A stale picture does not advance the recovery deadline.
			return nil
		}
		if blank {
			latest = nil
		}
		if latest != nil {
			now = latest.received
			motionWidth = latest.motionWidth(&info, width, meta.MotionWidth)
		}
		raw, err = s.unmaskedJPEG(ctx, &info, latest, width, height, quality, motionWidth)
		if err != nil || raw == nil {
			return err
		}
	}
	// A control transfer can resume Fill while the viewer lock is held.
	// Use the same lock order when the frame enters the queue.
	s.viewer.mu.Lock()
	defer s.viewer.mu.Unlock()
	if err := state.mu.LockContext(ctx); err != nil {
		return err
	}
	defer state.mu.Unlock()
	if !s.currentFrameLocked(display, meta) {
		s.window.ResetCapture(quality)
		return nil
	}
	return v.OfferFrame(t.id, s.viewer, raw, masked, func(data []byte) error {
		if s.limits != limits {
			return nil
		}
		motion := len(raw) > 0 && motionWidth == 0
		// Both capture paths allocate a private JPEG for this viewer.
		accepted, err := s.window.OfferOwnedFrame(data, motion, time.Now(), meta, version)
		if accepted {
			s.captureSlot = slot
			s.recovery = time.Time{}
			s.metrics.offered(now, info.pageViewport().Width)
		}
		return err
	})
}

// The caller holds the viewer and viewport locks.
func (s *Stream) currentFrameLocked(display displayRequest, meta wire.FrameMeta) bool {
	t := s.tab
	t.mu.Lock()
	defer t.mu.Unlock()
	gen, ready := t.streamStampLocked()
	return ready && meta.Generation == gen && meta.Scale == t.info.Scale &&
		meta.Revision == t.media.viewport.revision && display == s.viewer.display
}

func (s *Stream) unmaskedJPEG(
	ctx context.Context, info *TabSnapshot, latest *castFrame, width, height, quality, motionWidth int,
) ([]byte, error) {
	if latest != nil {
		if s.lastCast == latest.data && !s.window.NeedsFrame() {
			return nil, nil
		}
		s.lastCast = latest.data
		return s.castJPEG(info, latest, width, height, quality, motionWidth)
	}
	if !s.tab.hub.still.begin() {
		return nil, nil
	}
	s.metrics.stills.Add(1)
	raw, err := s.tab.captureStream(ctx, info, width, height, quality)
	if !s.tab.hub.still.finish() {
		return nil, nil
	}
	s.needsStill = false
	return raw, err
}

func (s *Stream) frameSize(
	d displayRequest,
	info *TabSnapshot,
	capWidth int,
	masked bool,
	meta *wire.FrameMeta,
) (int, int) {
	if !masked && d.DPR == 0 && capWidth == 0 && info.Scale <= 1 {
		// Legacy clients request the original capture.
		meta.MotionWidth = wire.MotionWidth(info.pageViewport().Width, 0)
		return 0, 0
	}
	vp := info.pageViewport()
	if source, ok := s.tab.driver.(interface{ RenderDensity() int }); ok {
		d.DPR = min(d.DPR, float64(source.RenderDensity()))
	}
	if d.DPR > 0 {
		motion := d
		motion.DPR = 1
		meta.MotionWidth, _ = motion.frameSize(vp, capWidth, info.Zoom)
	}
	width, height := d.frameSize(vp, capWidth, info.Zoom)
	meta.MotionWidth = wire.MotionWidth(width, meta.MotionWidth)
	return width, height
}

func (s *Stream) maskedJPEG(width, height, quality int) ([]byte, error) {
	if s.viewer.mode == AttachRead || s.viewer.actor.Kind == ActorApp {
		s.window.Pause(true)
		return nil, nil
	}
	if !s.tab.vault.CanRead(s.tab.id) {
		return nil, nil
	}
	dst, err := s.tab.maskedLoginImage(width, height)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (f *castFrame) stale(meta wire.FrameMeta) bool {
	return f != nil && (f.revision != meta.Revision || f.generation != meta.Generation || f.scale != meta.Scale)
}

func (s *Stream) takePicture(now time.Time) *castFrame {
	s.pictureMu.Lock()
	latest := s.latest.Swap(nil)
	if latest != nil {
		s.window.TakePicture(now)
	}
	s.pictureMu.Unlock()
	if latest != nil {
		s.tab.hub.cast.wake()
	}
	return latest
}

// A full cast keeps the original JPEG for the still. A smaller source must recover it from Chromium.
func (f *castFrame) motionWidth(info *TabSnapshot, width, target int) int {
	if width == 0 {
		width = info.pageViewport().Width
	}
	if f.maxWidth > 0 && f.maxWidth < width {
		return target
	}
	return 0
}

func (s *Stream) castJPEG(
	info *TabSnapshot, frame *castFrame, width, height, quality, motionWidth int,
) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(frame.data)
	if err != nil {
		return nil, err
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if motionWidth > 0 {
		// The cast already serves a late viewer. A larger peer can still require a local reduction.
		s.needsStill = false
		quality = min(quality, jpeg.DefaultQuality)
		width = min(motionWidth, cfg.Width)
		height = max(1, cfg.Height*width/cfg.Width)
		return wire.FitJPEG(data, width, height, quality, quality < frame.quality)
	}
	s.needsStill = info.Zoom > 1
	if width > 0 && (cfg.Width < width || cfg.Height < height) {
		if driver, ok := s.tab.driver.(interface{ DensityUnavailable(float64) bool }); ok && info.Zoom == 1 {
			s.needsStill = driver.DensityUnavailable(float64(cfg.Width) / float64(info.pageViewport().Width))
		}
		width, height = min(width, cfg.Width), min(height, cfg.Height)
	}
	return wire.FitJPEG(data, width, height, quality, quality < frame.quality)
}

func (t *liveTab) captureStream(ctx context.Context, info *TabSnapshot, width, height, quality int) ([]byte, error) {
	params := map[string]any{"format": "jpeg", "quality": quality}
	var navigation *uint64
	if info.Runtime != RuntimeDesktop {
		navigation = &info.NavigationID
	}
	encoded, _, err := t.captureScreenshot(ctx, params, captureSurface, navigation)
	if err != nil || encoded == "" {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	return wire.FitJPEG(raw, width, height, quality, false)
}
