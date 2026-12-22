package browser

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"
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

const (
	fieldScale        = "scale"
	systemColorScheme = "system"
	displayTimeout    = 5 * time.Second
)

func (t *liveTab) initializeDisplay(ctx context.Context, v Viewport, scheme string) error {
	if err := t.resize(ctx, 1, v); err != nil {
		return err
	}
	if scheme == systemColorScheme {
		return nil
	}
	return t.setAppearance(ctx, 1, scheme, nil)
}

func (t *liveTab) setAppearance(ctx context.Context, epoch uint64, scheme string, zoom *float64) error {
	state := &t.media.viewport
	if err := state.lockUpdate(ctx); err != nil {
		return err
	}
	defer state.unlockUpdate()
	if scheme != "" {
		resolved := scheme
		if scheme == systemColorScheme {
			resolved = t.viewerTheme()
		}
		if err := t.applyTheme(ctx, epoch, resolved); err != nil {
			return err
		}
		t.mu.Lock()
		t.info.ColorScheme = scheme
		t.mu.Unlock()
	}
	if zoom == nil {
		return nil
	}
	info := t.snapshot()
	if info.Runtime != RuntimeDesktop && info.Zoom != *zoom {
		if err := state.metricsMu.LockContext(ctx); err != nil {
			return err
		}
		defer state.metricsMu.Unlock()
		v := zoomViewport(state.box, *zoom)
		scale := t.displayScale(v, *zoom)
		if err := t.applyMetrics(ctx, epoch, v, scale); err != nil {
			return err
		}
		if state.current != v {
			state.revision++
		}
		t.publishDisplay(state.box, v, *zoom, scale)
		return nil
	}
	t.mu.Lock()
	t.info.Zoom = *zoom
	t.mu.Unlock()
	return nil
}

func (t *liveTab) viewerTheme() string {
	owner := t.control.Observe().Owner
	var fallback, key string
	for _, viewer := range t.hub.Viewers() {
		if viewer.mode != AttachOperate || viewer.display.Theme == "" {
			continue
		}
		id := viewer.actor.OwnerKey()
		if id == owner {
			return viewer.display.Theme
		}
		if key == "" || id < key {
			fallback, key = viewer.display.Theme, id
		}
	}
	return fallback
}

func (t *liveTab) applyTheme(ctx context.Context, epoch uint64, scheme string) error {
	features := []map[string]string{}
	if scheme != "" {
		features = append(features, map[string]string{fieldName: "prefers-color-scheme", fieldValue: scheme})
	}
	return t.driver.Call(ctx, "", epoch, "Emulation.setEmulatedMedia", map[string]any{"features": features}, nil)
}

func (t *liveTab) displayScale(v Viewport, zoom float64) float64 {
	var densities []float64
	for _, viewer := range t.hub.Viewers() {
		if viewer.mode == AttachOperate {
			densities = append(densities, viewer.display.DPR)
		}
	}
	return pageScale(v, zoom, densities...)
}

// Hold metricsMu until publishDisplay makes these metrics available to captures.
func (t *liveTab) applyMetrics(ctx context.Context, epoch uint64, v Viewport, scale float64) error {
	info := t.snapshot()
	device := traits(v)
	if traits(info.Viewport).touch != device.touch || v.Mode == viewportPreset {
		if err := t.driver.Call(
			ctx,
			"",
			epoch,
			"Emulation.setTouchEmulationEnabled",
			map[string]bool{"enabled": device.touch},
			nil,
		); err != nil {
			return err
		}
	}
	if info.Runtime == RuntimeDesktop {
		if v.Mode == viewportFill {
			return t.driver.Call(ctx, "", epoch, "Emulation.clearDeviceMetricsOverride", nil, nil)
		}
		scale = 0
	}
	return t.driver.Call(ctx, "", epoch, "Emulation.setDeviceMetricsOverride", map[string]any{
		fieldWidth: v.Width, fieldHeight: v.Height, "mobile": device.mobile, "deviceScaleFactor": scale,
	}, nil)
}

// The caller holds the viewport lock. Publish the preview box and page CSS
// coordinates together so input can use the dimensions of the painted frame.
func (t *liveTab) publishDisplay(box, page Viewport, zoom, scale float64) {
	state := &t.media.viewport
	state.box, state.current = box, page
	if box.Mode == viewportFill {
		box = page
	}
	t.mu.Lock()
	t.info.Viewport, t.info.Zoom, t.info.Scale = box, zoom, scale
	event := t.info.viewportEvent(state.revision)
	t.mu.Unlock()
	t.broadcastMedia(event)
}

func (info *TabSnapshot) viewportEvent(revision uint64) map[string]any {
	page := info.pageViewport()
	return map[string]any{
		fieldType:     fieldViewport,
		fieldViewport: info.Viewport,
		"revision":    revision,
		"zoom":        info.Zoom,
		fieldScale:    info.Scale,
		fieldWidth:    page.Width,
		fieldHeight:   page.Height,
	}
}

func (t *liveTab) resizeMedia(ctx context.Context, epoch uint64, v Viewport) error {
	box, err := normalizeViewport(v)
	if err != nil {
		return err
	}
	state := &t.media.viewport
	if err := state.lockUpdate(ctx); err != nil {
		return err
	}
	defer state.unlockUpdate()
	return t.resizeMediaLocked(ctx, epoch, box)
}

func (t *liveTab) resizeMediaLocked(ctx context.Context, epoch uint64, box Viewport) error {
	state := &t.media.viewport
	info := t.snapshot()
	v := box
	scale := 1.0
	if info.Runtime != RuntimeDesktop {
		v = zoomViewport(box, info.Zoom)
		scale = t.displayScale(v, info.Zoom)
		// The stream can report the same settled pane before the toolbar action arrives.
		if box.Mode == viewportFill && box == state.box && v == state.current && scale == info.Scale {
			return nil
		}
	}
	if err := state.metricsMu.LockContext(ctx); err != nil {
		return err
	}
	defer state.metricsMu.Unlock()
	if err := t.applyMetrics(ctx, epoch, v, scale); err != nil {
		return err
	}
	state.revision++
	t.publishDisplay(box, v, info.Zoom, scale)
	return nil
}

func (s *Stream) sendViewport() error {
	state := &s.tab.media.viewport
	state.mu.Lock()
	defer state.mu.Unlock()
	info := s.tab.snapshot()
	data, err := json.Marshal(info.viewportEvent(state.revision))
	if err != nil {
		return err
	}
	return s.window.Control(data)
}

// A reconnect would submit the same display again. Report failures to this viewer only.
func (s *Stream) handleDisplay(ctx context.Context, raw []byte) error {
	// The client invalidates its painted frame before each display request.
	// Even a rejected request needs a fresh frame at the last accepted settings.
	defer s.resetCapture()
	var next displayRequest
	if err := json.Unmarshal(raw, &next); err != nil || !next.valid() {
		return s.sendViewerError(ErrorCodeInvalidRequest, "The browser display settings are invalid.")
	}
	if s.remote {
		next.DPR = min(next.DPR, 2)
	} else {
		next.DPR = min(next.DPR, 3)
	}
	if err := s.setDisplay(ctx, next); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return s.sendViewerError("browser_display_failed", "The browser could not apply the display settings.")
	}
	return nil
}

func (s *Stream) sendViewerError(code ErrorCode, message string) error {
	data, err := json.Marshal(struct {
		Type    string    `json:"type"`
		Code    ErrorCode `json:"code"`
		Message string    `json:"message"`
	}{eventError, code, message})
	if err != nil {
		return err
	}
	return s.window.Control(data)
}

// Limit the caller's wait. The worker serializes writers through
// publication, even if a sent resize outlasts the caller.
func (t *liveTab) updateDisplay(ctx context.Context, update func(context.Context) error) error {
	work, cancel := context.WithTimeout(ctx, displayTimeout)
	defer cancel()
	if t.media.life != nil {
		stop := context.AfterFunc(t.media.life, cancel)
		defer stop()
	}
	state := &t.media.viewport
	if err := state.lockUpdate(work); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		err := update(work)
		state.unlockUpdate()
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-work.Done():
		return work.Err()
	}
}

func (s *Stream) setDisplay(ctx context.Context, next displayRequest) error {
	return s.tab.updateDisplay(ctx, func(work context.Context) error {
		return s.applyDisplay(work, next)
	})
}

// A density change affects rasterization only. Keep the CSS revision and the document.
func (s *Stream) applyDisplay(work context.Context, next displayRequest) error {
	t := s.tab
	// The new window submits its own display. Ignore late input and cleanup from the old socket.
	select {
	case <-s.Replaced():
		return nil
	default:
	}
	previous := s.viewer.display
	if previous == next {
		return nil
	}
	s.viewer.display = next
	info := t.snapshot()
	if s.viewer.mode == AttachOperate {
		updateTheme := info.ColorScheme == systemColorScheme && previous.Theme != next.Theme
		if updateTheme {
			if err := t.applyTheme(work, info.Control.Epoch, t.viewerTheme()); err != nil {
				s.viewer.display = previous
				return err
			}
		}
		if info.Runtime != RuntimeDesktop {
			resized := next.CSSWidth != previous.CSSWidth || next.CSSHeight != previous.CSSHeight
			if err := t.fitDisplay(work, info.Control.Epoch, s.viewer, resized); err != nil {
				s.viewer.display = previous
				if updateTheme && !t.control.Observe().Draining {
					t.media.viewport.mu.Unlock()
					defer t.media.viewport.mu.Lock()
					rollback, stop := context.WithTimeout(t.media.life, time.Second)
					defer stop()
					return errors.Join(err, t.applyTheme(rollback, info.Control.Epoch, t.viewerTheme()))
				}
				return err
			}
			if resized && next.DPR > 0 {
				t.media.viewport.lastViewer = s.viewer.actor.OwnerKey()
			}
		}
	}
	return nil
}

// A viewer can report a new box during an agent turn. Apply it once the
// agent releases control, even if the viewer sends no further display event.
func (t *liveTab) resumeFill(ctx context.Context, epoch uint64) {
	err := t.updateDisplay(ctx, func(work context.Context) error {
		info := t.snapshot()
		if info.Control.Epoch != epoch || info.Runtime == RuntimeDesktop || info.Viewport.Mode != viewportFill {
			return nil
		}
		return t.fitDisplay(work, epoch, nil, true)
	})
	if err != nil && ctx.Err() == nil {
		slog.Warn("Cannot resize the browser page after a control change.", fieldTabID, t.id, "error", err)
	}
}

func (t *liveTab) fillViewer(owner string, reporting *Viewer) *Viewer {
	// Handover shares admission with Fill. The viewer can change during the metrics wait.
	if reporting != nil {
		select {
		case <-reporting.replaced:
			return nil
		default:
		}
	}
	if reporting != nil && reporting.display.DPR > 0 {
		return reporting
	}
	var fallback *Viewer
	for _, viewer := range t.hub.Viewers() {
		if viewer.mode != AttachOperate || viewer.display.DPR == 0 {
			continue
		}
		key := viewer.actor.OwnerKey()
		if key == owner || owner == Unclaimed && key == t.media.viewport.lastViewer {
			return viewer
		}
		if owner == Unclaimed && (fallback == nil || key < fallback.actor.OwnerKey()) {
			fallback = viewer
		}
	}
	if fallback != nil {
		return fallback
	}
	// A disconnect must still recalculate density when no viewer can resize.
	return reporting
}

// The caller holds the viewport lock. Density follows the viewers, but an
// agent's CSS coordinates must stay stable between its snapshot and action.
func (t *liveTab) fitDisplay(
	ctx context.Context,
	epoch uint64,
	viewer *Viewer,
	resized bool,
) error {
	state := &t.media.viewport
	if err := state.metricsMu.LockContext(ctx); err != nil {
		return err
	}
	defer state.metricsMu.Unlock()
	// A new agent can claim an unowned tab without changing the epoch
	// while the last screenshot completes. Read ownership after that wait.
	if err := t.control.admission.LockContext(ctx); err != nil {
		return err
	}
	defer t.control.admission.Unlock()
	info := t.snapshot()
	if info.Control.Draining || viewer == nil && info.Control.Epoch != epoch {
		return nil
	}
	viewer = t.fillViewer(info.Control.Owner, viewer)
	if viewer == nil {
		return nil
	}
	current := info.pageViewport()
	v, box := current, state.box
	next := viewer.display
	canFit := info.Control.Owner == Unclaimed || info.Control.Owner == viewer.actor.OwnerKey()
	frozen := info.Control.Annotating || info.Control.DevTools
	if canFit && !frozen && v.Mode == viewportFill && resized && next.CSSWidth >= 100 && next.CSSHeight >= 100 {
		box = Viewport{
			Mode:   viewportFill,
			Width:  min(4096, int(math.Round(next.CSSWidth))),
			Height: min(4096, int(math.Round(next.CSSHeight))),
		}
		v = zoomViewport(box, info.Zoom)
	}
	scale := t.displayScale(v, info.Zoom)
	if scale == info.Scale && v == current {
		state.box = box
		return nil
	}
	if err := t.applyFitMetrics(ctx, info.Control.Epoch, v, scale); err != nil {
		return err
	}
	if v != current {
		state.revision++
	}
	t.publishDisplay(box, v, info.Zoom, scale)
	return nil
}

// Once sent, only a reply or the end of this target can release admission.
// A caller deadline cannot cancel a resize in Chromium.
func (t *liveTab) applyFitMetrics(ctx context.Context, epoch uint64, v Viewport, scale float64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Readers can still use the last published viewport. The writer,
	// metrics and admission locks protect this update through publication.
	state := &t.media.viewport
	state.mu.Unlock()
	defer state.mu.Lock()
	if err := t.applyMetrics(t.media.life, epoch, v, scale); err != nil {
		return err
	}
	return t.media.life.Err()
}
