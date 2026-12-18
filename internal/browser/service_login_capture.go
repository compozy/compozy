package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"time"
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

func (s *Stream) loginFrame(ctx context.Context, now time.Time) error {
	t := s.tab
	v := t.vault
	var raw, masked []byte
	info := t.snapshot()
	quality := s.quality
	if quality <= 0 {
		quality = 80
	}
	vp := info.Viewport
	width, height := vp.Width, vp.Height
	if s.maxWidth > 0 && s.maxWidth < width {
		height = max(1, height*s.maxWidth/width)
		width = s.maxWidth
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
		return s.window.Offer(data, masked == nil, now)
	})
}
