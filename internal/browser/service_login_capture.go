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

func (s *Stream) captureDelay(now time.Time) time.Duration {
	if s.lastCapture.IsZero() {
		return 0
	}
	interval := time.Second / time.Duration(max(1, s.limits.fps))
	return max(0, interval-now.Sub(s.lastCapture))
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
	tainted := s.tab.vault.Tainted(s.tab.id)
	if err := s.setCasting(ctx, active && !native && !tainted); err != nil {
		return 0, false, err
	}
	// Navigation notices also arrive before Page.navigate. The next
	// notice wakes the writer when the new document is ready to paint.
	if !native && info.Loading {
		return 0, false, nil
	}
	if !s.window.CanCapture(time.Now()) || (!native || tainted) && !s.window.NeedsFrame() && s.latest.Load() == nil {
		return 0, false, nil
	}
	s.viewer.mu.Lock()
	defer s.viewer.mu.Unlock()
	return s.captureDelay(time.Now()), true, nil
}

func (s *Stream) Next(ctx context.Context, now time.Time) ([]wire.Message, error) {
	s.viewer.mu.Lock()
	if s.viewer.closed {
		s.viewer.mu.Unlock()
		return nil, io.EOF
	}
	if s.captureDelay(now) > 0 {
		s.viewer.mu.Unlock()
		return s.window.Flush(now)
	}
	s.lastCapture = now
	s.viewer.mu.Unlock()
	if s.window.Paused() {
		return s.window.Flush(now)
	}
	// A dialog can open after the timer fires or while Chromium holds a
	// screenshot. Release the socket writer without dropping the driver reply.
	err := s.tab.withPageCommand(ctx, func(work context.Context) error {
		return s.loginFrame(work, now)
	})
	if detail, ok := errors.AsType[*Error](err); ok && detail.HeldBy == actionDialog {
		return s.window.Flush(now)
	}
	if err != nil {
		return nil, err
	}
	return s.window.Next(now)
}

func (s *Stream) loginFrame(ctx context.Context, now time.Time) error {
	version := s.window.CaptureVersion()
	t := s.tab
	v := t.vault
	var raw, masked []byte
	state := &t.media.viewport
	if err := state.mu.LockContext(ctx); err != nil {
		return err
	}
	display, revision := s.viewer.display, state.revision
	info := t.snapshot()
	state.mu.Unlock()
	if info.Runtime != RuntimeDesktop && info.Loading {
		return nil
	}
	gen := t.control.Refs().annotationSequence()
	latest := s.latest.Swap(nil)
	s.viewer.mu.Lock()
	limits := s.limits
	s.viewer.mu.Unlock()
	quality := limits.jpegQuality()
	meta := wire.FrameMeta{Type: "frame_meta", Revision: revision, Generation: gen, Scale: info.Scale}
	tainted := v.Tainted(t.id) || info.VaultTainted
	width, height := display.captureSize(&info, limits.width, tainted, &meta)
	var err error
	if tainted {
		masked, err = s.maskedJPEG(width, height, quality)
		if err != nil || masked == nil {
			return err
		}
	} else {
		if s.canUseCast(latest, meta) {
			now = latest.received
			raw, err = t.castJPEG(ctx, &info, latest.data, width, height, quality)
		} else {
			s.metrics.stills.Add(1)
			raw, err = t.captureStream(ctx, &info, width, height, quality)
		}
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
	if revision != state.revision || display != s.viewer.display || gen != t.control.Refs().annotationSequence() ||
		info.Scale != t.snapshot().Scale {
		s.window.ResetCapture(quality)
		return nil
	}
	return v.OfferFrame(t.id, s.viewer, raw, masked, func(data []byte) error {
		if s.limits != limits {
			return nil
		}
		// Only changed, unmasked captures can enter motion mode.
		motion := len(raw) > 0 && (display.DPR == 0 || width > meta.MotionWidth)
		s.metrics.offered(now, info.pageViewport().Width)
		return s.window.OfferFrame(data, motion, time.Now(), meta, version)
	})
}

func (d displayRequest) captureSize(info *TabSnapshot, capWidth int, masked bool, meta *wire.FrameMeta) (int, int) {
	if !masked && d.DPR == 0 && capWidth == 0 && info.Scale <= 1 {
		// Legacy clients request the original capture.
		return 0, 0
	}
	vp := info.pageViewport()
	if d.DPR > 0 {
		motion := d
		motion.DPR = 1
		meta.MotionWidth, _ = motion.frameSize(vp, capWidth, info.Zoom)
	}
	return d.frameSize(vp, capWidth, info.Zoom)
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

func (s *Stream) canUseCast(latest *castFrame, meta wire.FrameMeta) bool {
	return latest != nil && !s.window.NeedsFrame() && latest.revision == meta.Revision &&
		latest.generation == meta.Generation && latest.scale == meta.Scale
}

func (t *liveTab) castJPEG(
	ctx context.Context,
	info *TabSnapshot,
	encoded string,
	width, height, quality int,
) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	// Chromium can constrain the screencast to the compositor surface. Read
	// the page at the requested density instead of enlarging those pixels.
	if width > 0 {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if cfg.Width < width || cfg.Height < height {
			return t.captureStream(ctx, info, width, height, quality)
		}
	}
	return wire.FitJPEG(data, width, height, quality, quality < 92)
}

func (t *liveTab) captureStream(ctx context.Context, info *TabSnapshot, width, height, quality int) ([]byte, error) {
	params := map[string]any{"format": "jpeg", "quality": quality}
	target := float64(width) / float64(info.pageViewport().Width)
	var navigation *uint64
	if info.Runtime != RuntimeDesktop {
		navigation = &info.NavigationID
	}
	encoded, _, err := t.captureScreenshot(ctx, params, target, navigation)
	if err != nil || encoded == "" {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	return wire.FitJPEG(raw, width, height, quality, false)
}
