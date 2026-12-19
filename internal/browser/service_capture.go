package browser

import (
	"context"
	"errors"
	"slices"
	"strings"
)

func (t *liveTab) capture(ctx context.Context, width int) ([]byte, error) {
	info := t.snapshot()

	params := map[string]any{"format": "png", "fromSurface": true}
	if width > 0 && info.Viewport.Width > width {
		params["clip"] = map[string]any{
			"x":         0,
			"y":         0,
			fieldWidth:  info.Viewport.Width,
			fieldHeight: info.Viewport.Height,
			"scale":     float64(width) / float64(info.Viewport.Width),
		}
	}
	var image struct{ Data string }
	if err := t.driver.Call(ctx, "", 0, "Page.captureScreenshot", params, &image); err != nil {
		return nil, err
	}
	if image.Data == "" {
		return nil, errors.New("no image returned by Chromium")
	}
	return t.loginCapture(image.Data)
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
	source := &DriverSnapshotSource{Driver: t.driver, Frames: frames, State: t.metadata, Capture: t.capture}
	return t.control.Refs().Snapshot(ctx, a, source, r, t.values)
}
