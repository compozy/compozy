package browser

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"slices"
	"strings"
	"time"

	"golang.org/x/image/draw"
)

const maxCapturePixels = 32 << 20

type captureSize uint8

const (
	captureSurface captureSize = iota
	captureCSS
	captureCrop
)

// Resolve the scale under the metrics lock so the crop matches the captured viewport.
func (size captureSize) scale(info *TabSnapshot) float64 {
	if size == captureCSS {
		return 1
	}
	if size == captureCrop && info.Runtime == RuntimeHeadless {
		return pageScale(info.pageViewport(), info.Zoom)
	}
	return info.Scale
}

func (t *liveTab) captureScreenshot(
	ctx context.Context,
	params map[string]any,
	size captureSize,
	streamNavigation *uint64,
) (string, TabSnapshot, error) {
	if err := t.waitDisplayReplay(ctx); err != nil {
		return "", TabSnapshot{}, err
	}
	state := &t.media.viewport
	if err := state.metricsMu.LockContext(ctx); err != nil {
		return "", TabSnapshot{}, err
	}
	// Navigation takes metricsMu before changing the document. The stream
	// checks the document again after it acquires the same lock.
	info := t.snapshot()
	if streamNavigation != nil && !t.canCaptureStill(*streamNavigation) {
		state.metricsMu.Unlock()
		return "", info, nil
	}
	work, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	scale := info.Scale
	if scale <= 0 {
		scale = 1
	}
	targetScale := size.scale(&info)
	if targetScale > 0 && scale != targetScale {
		// Chromium positions a clip in the document. Read the origin for
		// this frame because the page can scroll without a metrics change.
		origin, err := t.viewportOrigin(work, "", 0)
		if err != nil {
			state.metricsMu.Unlock()
			return "", info, err
		}
		page := info.pageViewport()
		params["clip"] = map[string]any{
			"x":         origin.x,
			"y":         origin.y,
			fieldWidth:  page.Width,
			fieldHeight: page.Height,
			fieldScale:  targetScale / scale,
		}
	}
	// A canceled CDP read loses its reply. Let the caller leave, but keep
	// metrics locked until Chromium restores them or the target closes.
	var shot struct{ Data string }
	done := make(chan error, 1)
	go func() {
		err := t.driver.Call(t.media.life, "", 0, "Page.captureScreenshot", params, &shot)
		state.metricsMu.Unlock()
		done <- err
	}()
	select {
	case <-work.Done():
		return "", info, work.Err()
	case err := <-done:
		if err != nil {
			return "", info, err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", info, err
	}
	if shot.Data == "" {
		return "", info, errors.New("no image returned by Chromium")
	}
	return shot.Data, info, nil
}

func (t *liveTab) capturePNG(ctx context.Context, size captureSize) ([]byte, TabSnapshot, error) {
	params := map[string]any{"format": "png", "fromSurface": true}
	encoded, info, err := t.captureScreenshot(ctx, params, size, nil)
	if err != nil {
		return nil, TabSnapshot{}, err
	}
	data, err := t.loginCapture(encoded)
	return data, info, err
}

func (t *liveTab) capture(ctx context.Context, size captureSize) ([]byte, error) {
	data, info, err := t.capturePNG(ctx, size)
	if err != nil || size != captureCSS || info.Runtime != RuntimeDesktop {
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
			return t.capture(ctx, captureCSS)
		},
	}
	var result SnapshotResult
	err = t.withPageCommand(ctx, func(work context.Context) error {
		if err := t.waitDisplayReplay(work); err != nil {
			return err
		}
		var readErr error
		result, readErr = t.control.Refs().Snapshot(work, a, source, r, t.values)
		return readErr
	})
	return result, err
}
