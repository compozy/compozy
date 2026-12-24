package browser

import (
	"context"
	"math"
	"sync"

	"github.com/compozy/compozy/internal/browser/wire"
)

// CSS pixels in Chromium DevTools device order.
var presets = []Viewport{
	{viewportPreset, "iphone-se", 375, 667},
	{viewportPreset, "iphone-xr", 414, 896},
	{viewportPreset, "iphone-12-pro", 390, 844},
	{viewportPreset, "iphone-14-pro-max", 430, 932},
	{viewportPreset, "pixel-7", 412, 915},
	{viewportPreset, "samsung-galaxy-s8-plus", 360, 740},
	{viewportPreset, "samsung-galaxy-s20-ultra", 412, 915},
	{viewportPreset, "ipad-mini", 768, 1024},
	{viewportPreset, "ipad-air", 820, 1180},
	{viewportPreset, "ipad-pro", 1024, 1366},
	{viewportPreset, "surface-pro-7", 912, 1368},
	{viewportPreset, "surface-duo", 540, 720},
	{viewportPreset, "galaxy-z-fold-5", 344, 882},
	{viewportPreset, "asus-zenbook-fold", 853, 1280},
	{viewportPreset, "samsung-galaxy-a51-71", 412, 914},
	{viewportPreset, "nest-hub", 1024, 600},
	{viewportPreset, "nest-hub-max", 1280, 800},
}

func ViewportPresets() []Viewport { return append([]Viewport(nil), presets...) }

func ValidateViewport(v Viewport) (Viewport, error) {
	switch v.Mode {
	case viewportPreset:
		for _, p := range presets {
			if v.PresetID != p.PresetID {
				continue
			}
			if v.Width == 0 && v.Height == 0 || v == p {
				return p, nil
			}
			if v.Width == p.Height && v.Height == p.Width {
				return v, nil
			}
		}
	case viewportFill, viewportFreeform:
		if v.PresetID == "" && (v.Mode == viewportFill && v.Width == 0 && v.Height == 0 ||
			v.Width >= 100 && v.Width <= 4096 && v.Height >= 100 && v.Height <= 4096) {
			return v, nil
		}
	}
	return Viewport{}, failure(
		ErrorCodeInvalidRequest,
		"Select a viewport preset or set both dimensions to 100 through 4096 pixels.",
	)
}

// A display update can wait for a pending CDP reply. Include that wait in
// the caller's deadline, including when a lifecycle event releases control.
type displayMutex struct {
	once  sync.Once
	token chan struct{}
}

func (m *displayMutex) init() {
	m.once.Do(func() { m.token = make(chan struct{}, 1) })
}

func (m *displayMutex) Lock() {
	m.init()
	m.token <- struct{}{}
}

func (m *displayMutex) TryLock() bool {
	m.init()
	select {
	case m.token <- struct{}{}:
		return true
	default:
		return false
	}
}

func (m *displayMutex) LockContext(ctx context.Context) error {
	m.init()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case m.token <- struct{}{}:
		if err := ctx.Err(); err != nil {
			m.Unlock()
			return err
		}
		return nil
	}
}

func (m *displayMutex) Unlock() { <-m.token }

type ViewportState struct {
	// Chromium restores the metrics it saved when a screenshot started.
	// Keep input revision reads independent of the screenshot.
	metricsMu  displayMutex
	writer     displayMutex
	mu         displayMutex
	revision   uint64
	previous   [MaxWaitingInputs]struct{ width, height int }
	current    Viewport
	box        Viewport
	lastViewer string
	deferred   deferredDisplay
	replay     displayReplay
}

// Writers stay serialized even when Fill releases the read lock for a late ACK.
func (s *ViewportState) lockUpdate(ctx context.Context) error {
	if err := s.writer.LockContext(ctx); err != nil {
		return err
	}
	if err := s.mu.LockContext(ctx); err != nil {
		s.writer.Unlock()
		return err
	}
	return nil
}

func (s *ViewportState) unlockUpdate() {
	s.mu.Unlock()
	s.writer.Unlock()
}

// The event subscriber must keep draining while a display change is pending.
func (s *ViewportState) castRevision() (uint64, bool) {
	if !s.writer.TryLock() {
		return 0, false
	}
	defer s.writer.Unlock()
	if !s.mu.TryLock() {
		return 0, false
	}
	defer s.mu.Unlock()
	return s.revision, true
}

// Resize serializes dispatch and acknowledgment for one tab.
func (s *ViewportState) Resize(
	ctx context.Context,
	v Viewport,
	apply func(context.Context, Viewport, uint64) error,
) (uint64, error) {
	v, err := ValidateViewport(v)
	if err != nil {
		return 0, err
	}
	if err := s.lockUpdate(ctx); err != nil {
		return 0, err
	}
	defer s.unlockUpdate()
	next := s.revision + 1
	if err := apply(ctx, v, next); err != nil {
		return 0, err
	}
	s.advance()
	s.current = v
	return next, nil
}

// Keep the sizes of recent revisions without retaining a page or a picture.
func (s *ViewportState) advance() {
	old := &s.previous[s.revision%uint64(len(s.previous))]
	old.width, old.height = s.current.Width, s.current.Height
	s.revision++
}

func (s *ViewportState) mapInput(msg *streamInput) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	revision := *msg.Revision
	if revision >= s.revision || s.revision-revision > uint64(len(s.previous)) {
		return false
	}
	old := s.previous[revision%uint64(len(s.previous))]
	if old.width <= 0 || old.height <= 0 || s.current.Width <= 0 || s.current.Height <= 0 {
		return false
	}
	msg.X *= float64(s.current.Width) / float64(old.width)
	msg.Y *= float64(s.current.Height) / float64(old.height)
	*msg.Revision = s.revision
	return true
}

func (s *ViewportState) Current() (Viewport, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current, s.revision
}

const dialogHTTPAuth string = "http_auth"

type DialogAnswer DialogResponse

func HandleDialog(actor Actor, dialog Dialog, answer DialogAnswer) error {
	switch dialog.Type {
	case dialogHTTPAuth, "basic", "digest":
		if !answer.Accept && answer.Username == "" && answer.Password == "" && answer.PromptText == "" {
			return nil
		}
		if actor.Kind != ActorHuman || !actor.IsOperator {
			return failure(ErrorCodeOperatorOnly, "Only the operator can submit HTTP credentials.")
		}
	case "alert", "confirm", "prompt", dialogBeforeUnload:
		if answer.Username != "" || answer.Password != "" {
			return invalidAction()
		}
	default:
		return invalidAction()
	}
	return nil
}

type displayRequest struct {
	DPR       float64 `json:"dpr"`
	CSSWidth  float64 `json:"css_width"`
	CSSHeight float64 `json:"css_height"`
	Theme     string  `json:"theme,omitempty"`
}

func (d displayRequest) valid() bool {
	return d.DPR > 0 && d.DPR <= 32 && d.CSSWidth > 0 && d.CSSWidth <= 32768 &&
		d.CSSHeight > 0 && d.CSSHeight <= 32768 && (d.Theme == "" || d.Theme == "light" || d.Theme == "dark")
}

type deviceTraits struct {
	density                 float64
	mobile, touch, sizeOnly bool
}

func traits(v Viewport) deviceTraits {
	if v.Mode != viewportPreset || v.PresetID == "nest-hub" || v.PresetID == "nest-hub-max" {
		return deviceTraits{density: 1, sizeOnly: true}
	}
	switch v.PresetID {
	case "surface-pro-7", "asus-zenbook-fold":
		return deviceTraits{density: 2, touch: true}
	case "iphone-se", "iphone-xr", "ipad-mini", "ipad-air", "ipad-pro", "surface-duo":
		return deviceTraits{density: 2, mobile: true, touch: true}
	default:
		return deviceTraits{density: 3, mobile: true, touch: true}
	}
}

func zoomViewport(box Viewport, zoom float64) Viewport {
	if zoom > 0 && zoom != 1 {
		// Only Fill persists the zoomed dimensions as a viewport setting.
		minimum, round := 1, math.Round
		if box.Mode == viewportFill {
			minimum, round = 100, math.Floor
		}
		box.Width = min(4096, max(minimum, int(round(float64(box.Width)/zoom))))
		box.Height = min(4096, max(minimum, int(round(float64(box.Height)/zoom))))
	}
	return box
}

func (t *liveTab) pageViewport() Viewport {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.info.pageViewport()
}

// Fixed previews retain the configured device size for rotation and restore.
// Fill already reports page dimensions. Desktop guests apply their own zoom.
func (info *TabSnapshot) pageViewport() Viewport {
	if info.Runtime == RuntimeDesktop || info.Viewport.Mode == viewportFill {
		return info.Viewport
	}
	return zoomViewport(info.Viewport, info.Zoom)
}

func pageScale(v Viewport, zoom float64, densities ...float64) float64 {
	device := traits(v)
	step := device.density
	if device.sizeOnly {
		for _, d := range densities {
			step = max(step, min(3, math.Ceil(d)))
		}
	}
	if zoom <= 0 {
		zoom = 1
	}
	limit := math.Sqrt(wire.MaxFramePixels / float64(v.Width*v.Height))

	return min(step*zoom, limit)
}

// Fit a shared page into the viewer box. Only page zoom can enlarge it.
func (d displayRequest) frameSize(v Viewport, capWidth int, zoom float64) (int, int) {
	scale := 1.0
	if d.DPR > 0 {
		if zoom <= 0 {
			zoom = 1
		}
		scale = min(2, d.DPR) * min(zoom, d.CSSWidth/float64(v.Width), d.CSSHeight/float64(v.Height))
	}
	if capWidth > 0 {
		scale = min(scale, float64(capWidth)/float64(v.Width))
	}
	scale = min(scale, math.Sqrt(wire.MaxFramePixels/float64(v.Width*v.Height)))
	width := max(1, int(math.Round(float64(v.Width)*scale)))
	height := max(1, int(math.Round(float64(v.Height)*scale)))
	return width, min(height, wire.MaxFramePixels/width)
}
