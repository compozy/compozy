package browser

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// frameEmulation holds the page settings that Chromium applies to one renderer only.
// A frame in another process needs its own commands.
type frameEmulation struct {
	theme string
	touch bool
}

const frameEmulationTimeout = time.Second

func (t *liveTab) sendTheme(ctx context.Context, sid string, epoch uint64, scheme string) error {
	features := []map[string]string{}
	if scheme != "" {
		features = append(features, map[string]string{fieldName: "prefers-color-scheme", fieldValue: scheme})
	}
	return t.driver.Call(ctx, sid, epoch, "Emulation.setEmulatedMedia", map[string]any{"features": features}, nil)
}

func (t *liveTab) sendTouch(ctx context.Context, sid string, epoch uint64, enabled bool) error {
	return t.driver.Call(
		ctx, sid, epoch, "Emulation.setTouchEmulationEnabled", map[string]bool{fieldEnabled: enabled}, nil,
	)
}

// emulateFrames repeats a setting that the page accepted. The caller holds the viewport lock.
func (t *liveTab) emulateFrames(ctx context.Context, change func(*frameEmulation)) {
	t.mu.Lock()
	previous := t.emulation
	change(&t.emulation)
	var frames []string
	if t.info.Runtime != RuntimeDesktop && t.emulation != previous {
		for sid := range t.frames {
			if sid != "" {
				frames = append(frames, sid)
			}
		}
	}
	t.mu.Unlock()
	if len(frames) == 0 {
		return
	}
	work, cancel := context.WithTimeout(ctx, frameEmulationTimeout)
	defer cancel()
	var calls sync.WaitGroup
	for _, sid := range frames {
		calls.Go(func() { t.emulateFrame(work, sid, previous) })
	}
	calls.Wait()
}

// emulateFrame starts again if the page settings change during a call. A frame that
// goes away or does not answer must not stop the page.
func (t *liveTab) emulateFrame(ctx context.Context, sid string, applied frameEmulation) {
	for {
		t.mu.Lock()
		next := t.emulation
		t.mu.Unlock()
		if next == applied {
			return
		}
		var err error
		if next.theme != applied.theme {
			err = t.sendTheme(ctx, sid, 0, next.theme)
		}
		if err == nil && next.touch != applied.touch {
			err = t.sendTouch(ctx, sid, 0, next.touch)
		}
		if err != nil {
			slog.DebugContext(ctx, "Cannot apply the display settings to a browser frame.", fieldTabID, t.id,
				"error", pageFailure(err))
			return
		}
		applied = next
	}
}
