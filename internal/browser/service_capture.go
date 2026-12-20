package browser

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"slices"
	"strings"

	"golang.org/x/image/draw"
)

const maxCapturePixels = 32 << 20

func (t *liveTab) captureScreenshot(ctx context.Context, params map[string]any) (string, error) {
	state := &t.media.viewport
	state.metricsMu.Lock()
	defer state.metricsMu.Unlock()
	var shot struct{ Data string }
	if err := t.driver.Call(ctx, "", 0, "Page.captureScreenshot", params, &shot); err != nil {
		return "", err
	}
	if shot.Data == "" {
		return "", errors.New("no image returned by Chromium")
	}
	return shot.Data, nil
}

func (t *liveTab) capture(ctx context.Context, targetScale float64) ([]byte, error) {
	info := t.snapshot()

	params := map[string]any{"format": "png", "fromSurface": true}
	if targetScale > 0 && info.Scale > 0 && info.Scale != targetScale {
		page := info.pageViewport()
		params["clip"] = map[string]any{
			"x":         0,
			"y":         0,
			fieldWidth:  page.Width,
			fieldHeight: page.Height,
			fieldScale:  targetScale / info.Scale,
		}
	}
	encoded, err := t.captureScreenshot(ctx, params)
	if err != nil {
		return nil, err
	}
	data, err := t.loginCapture(encoded)
	if err != nil || targetScale != 1 || info.Runtime != RuntimeDesktop {
		return data, err
	}
	return nativeSnapshot(data, info.pageViewport())
}

// The desktop guest uses the display's native density. Its PNG can be larger
// than the CSS viewport even when the emulation scale is one.
func nativeSnapshot(data []byte, page Viewport) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if page.Width <= 0 || page.Height <= 0 || cfg.Width <= page.Width || cfg.Height <= page.Height {
		return data, nil
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxCapturePixels {
		return nil, tooLargeImage()
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, page.Width, page.Height))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (m *Manager) Snapshot(ctx context.Context, a Actor, id string, r SnapshotRequest) (SnapshotResult, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return SnapshotResult{}, err
	}
	t.mu.Lock()
	frames := make([]FrameSession, 0, len(t.frames))
	for session, frame := range t.frames {
		frames = append(frames, FrameSession{session, frame})
	}
	t.mu.Unlock()
	slices.SortFunc(frames, func(a, b FrameSession) int { return strings.Compare(a.SessionID, b.SessionID) })
	source := &DriverSnapshotSource{
		Driver: t.driver,
		Frames: frames,
		State:  t.metadata,
		Capture: func(ctx context.Context, _ int) ([]byte, error) {
			return t.capture(ctx, 1)
		},
	}
	return t.control.Refs().Snapshot(ctx, a, source, r, t.values)
}
