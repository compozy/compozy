package browser

import (
	"bytes"
	"context"
	"encoding/base64"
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
	if width <= 0 || height <= 0 || width > 4096 || height > 4096 {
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

func (s *Stream) CaptureDelay() time.Duration {
	s.viewer.mu.Lock()
	defer s.viewer.mu.Unlock()
	return s.captureDelay(time.Now())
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
	if err := s.loginFrame(ctx, now); err != nil {
		return nil, err
	}
	return s.window.Next(now)
}

func (s *Stream) loginFrame(ctx context.Context, now time.Time) error {
	t := s.tab
	v := t.vault
	var raw, masked []byte
	info := t.snapshot()
	s.viewer.mu.Lock()
	limits := s.limits
	s.viewer.mu.Unlock()
	quality := limits.quality
	if quality <= 0 {
		quality = DefaultStreamQuality
	}
	vp := info.Viewport
	width, height := vp.Width, vp.Height
	if limits.width > 0 && limits.width < width {
		height = max(1, height*limits.width/width)
		width = limits.width
	}
	if v.Tainted(t.id) || info.VaultTainted {
		if s.viewer.mode == AttachRead || s.viewer.actor.Kind == ActorApp {
			s.window.Pause(true)
			return nil
		}
		if !v.CanRead(t.id) {
			return nil
		}
		dst, err := t.maskedLoginImage(width, height)
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
			return err
		}
		masked = buf.Bytes()
	} else {
		var shot struct{ Data string }
		params := map[string]any{"format": "jpeg", "quality": quality}
		if width < vp.Width {
			params["clip"] = map[string]any{
				"x":         0,
				"y":         0,
				fieldWidth:  vp.Width,
				fieldHeight: vp.Height,
				"scale":     float64(width) / float64(vp.Width),
			}
		}
		if err := t.driver.Call(ctx, "", 0, "Page.captureScreenshot", params, &shot); err != nil {
			return err
		}
		var err error
		raw, err = base64.StdEncoding.DecodeString(shot.Data)
		if err != nil {
			return err
		}
	}
	return v.OfferFrame(t.id, s.viewer, raw, masked, func(data []byte) error {
		s.viewer.mu.Lock()
		defer s.viewer.mu.Unlock()
		if s.limits != limits {
			return nil
		}
		// Only changed, unmasked captures can enter motion mode.
		return s.window.Offer(data, len(raw) > 0, now)
	})
}
