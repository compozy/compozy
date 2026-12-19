package browser

import (
	"context"
	"strconv"
	"strings"
)

func normalizeViewport(v Viewport) (Viewport, error) {
	if v == (Viewport{}) || v.Mode == viewportFill && v.Width == 0 && v.Height == 0 {
		v.Width, v.Height = 1280, 800
	}
	if v.Mode == "" {
		v.Mode = viewportFreeform
	}
	return ValidateViewport(v)
}

func (c MediaConfig) initialViewport(v Viewport) (Viewport, error) {
	if v == (Viewport{}) && c.DefaultViewport != "" {
		if id, ok := strings.CutPrefix(c.DefaultViewport, "preset:"); ok {
			v = Viewport{Mode: viewportPreset, PresetID: id}
		} else if c.DefaultViewport == viewportFill {
			v.Mode = viewportFill
		} else {
			width, height, _ := strings.Cut(c.DefaultViewport, "x")
			w, err := strconv.Atoi(width)
			if err != nil {
				return Viewport{}, invalidAction()
			}
			h, err := strconv.Atoi(height)
			if err != nil {
				return Viewport{}, invalidAction()
			}
			v = Viewport{Mode: viewportFreeform, Width: w, Height: h}
		}
	}
	return normalizeViewport(v)
}

const systemColorScheme = "system"

func (t *liveTab) initializeDisplay(ctx context.Context, v Viewport, scheme string) error {
	if err := t.resize(ctx, 1, v); err != nil {
		return err
	}
	if scheme == systemColorScheme {
		return nil
	}
	return t.setAppearance(ctx, 1, scheme, nil)
}

// The renderer scales the viewport. Only color emulation changes the page.
func (t *liveTab) setAppearance(ctx context.Context, epoch uint64, scheme string, zoom *float64) error {
	if scheme != "" {
		features := []map[string]string{}
		if scheme != systemColorScheme {
			features = append(features, map[string]string{fieldName: "prefers-color-scheme", fieldValue: scheme})
		}
		args := map[string]any{"features": features}
		if err := t.driver.Call(ctx, "", epoch, "Emulation.setEmulatedMedia", args, nil); err != nil {
			return err
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if scheme != "" {
		t.info.ColorScheme = scheme
	}
	if zoom != nil {
		t.info.Zoom = *zoom
	}
	return nil
}

func (t *liveTab) resizeMedia(ctx context.Context, epoch uint64, v Viewport) error {
	v, err := normalizeViewport(v)
	if err != nil {
		return err
	}
	_, err = t.media.viewport.Resize(ctx, v, func(ctx context.Context, v Viewport, rev uint64) error {
		args := map[string]any{
			fieldWidth:          v.Width,
			fieldHeight:         v.Height,
			"mobile":            v.Mode == viewportPreset,
			"deviceScaleFactor": 1,
		}
		if err := t.driver.Call(ctx, "", epoch, "Emulation.setDeviceMetricsOverride", args, nil); err != nil {
			return err
		}
		t.mu.Lock()
		t.info.Viewport = v
		t.mu.Unlock()
		t.broadcastMedia(
			map[string]any{
				fieldType:     fieldViewport,
				fieldViewport: v,
				"revision":    rev,
				fieldWidth:    v.Width,
				fieldHeight:   v.Height,
			},
		)
		return nil
	})
	return err
}
