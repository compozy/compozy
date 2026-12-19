package browser

import (
	"context"
	"sync"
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

type ViewportState struct {
	mu       sync.Mutex
	revision uint64
	current  Viewport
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	next := s.revision + 1
	if err := apply(ctx, v, next); err != nil {
		return 0, err
	}
	s.current = v
	s.revision = next
	return next, nil
}

func (s *ViewportState) Current() (Viewport, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current, s.revision
}

type DialogAnswer struct {
	DialogResponse
	Username, Password string
}

func HandleDialog(actor Actor, dialog Dialog, answer DialogAnswer) error {
	switch dialog.Type {
	case "http_auth", "basic", "digest":
		if !answer.Accept && answer.Username == "" && answer.Password == "" && answer.PromptText == "" {
			return nil
		}
		if actor.Kind != ActorHuman || !actor.IsOperator {
			return failure(ErrorCodeOperatorOnly, "Only the operator can submit HTTP credentials.")
		}
	case "alert", "confirm", "prompt", "beforeunload":
		if answer.Username != "" || answer.Password != "" {
			return invalidAction()
		}
	default:
		return invalidAction()
	}
	return nil
}
