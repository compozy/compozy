package browser

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
)

// Only a main document commit advances nav.document. References can change
// independently when an iframe or an element changes.
type paintFence struct {
	frame, loader      string
	announced, painted bool
	cancel             context.CancelFunc
}

func (t *liveTab) streamStamp() (generation uint64, ready bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.streamStampLocked()
}

// The cast reader can receive an older picture after the lifecycle reader opens the fence.
func (t *liveTab) castStamp(order uint64) (generation uint64, ready bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	generation, ready = t.streamStampLocked()
	return generation, ready && (t.nav.paintOrder == 0 || order > t.nav.paintOrder)
}

func (t *liveTab) streamStampLocked() (generation uint64, ready bool) {
	return t.nav.document, t.nav.paint == nil
}

// A still holds the metrics lock that navigation needs. Wait for the
// document commit and its paint, not for the remaining page resources.
func (t *liveTab) canCaptureStill(navigation uint64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return navigation == t.info.NavigationID && t.nav.paint == nil &&
		(!t.info.Loading || t.nav.committedID == navigation && t.nav.document != 0)
}

func (t *liveTab) commitStreamLocked(p pageEvent) {
	if previous := t.nav.paint; previous != nil && previous.cancel != nil {
		previous.cancel()
	}
	t.nav.document++
	t.nav.committedID = t.info.NavigationID
	t.nav.awaitingStart = false
	t.nav.paint = nil
	if t.info.Runtime == RuntimeHeadless {
		t.nav.paint = &paintFence{frame: p.Frame.ID, loader: p.Frame.LoaderID}
	}
}

// Control must enter every window before the first new picture can enter one.
func (t *liveTab) announceDocument(generation uint64) {
	t.broadcastMedia(map[string]string{fieldType: "navigation"})
	t.mu.Lock()
	fence := t.nav.paint
	active := t.nav.document == generation && fence != nil
	t.mu.Unlock()
	if !active {
		return
	}
	c := &t.hub.cast
	c.mu.Lock()
	if c.cancel != nil {
		if err := t.restartCastLocked(c.target()); err != nil {
			slog.DebugContext(
				t.media.life,
				"Cannot restart the browser stream.",
				fieldTabID,
				t.id,
				"error",
				pageFailure(err),
			)
		}
	}
	c.mu.Unlock()
	t.mu.Lock()
	fence.announced = true
	t.mu.Unlock()
	t.releasePaint(fence, false, 0)
}

func (t *liveTab) lifecycleEvent(e CDPEvent) error {
	if e.SessionID != "" {
		return nil
	}
	var event struct{ Name, FrameID, LoaderID string }
	if err := json.Unmarshal(e.Params, &event); err != nil {
		return err
	}
	if event.Name != "firstPaint" || event.LoaderID == "" {
		return nil
	}
	t.mu.Lock()
	fence := t.nav.paint
	match := fence != nil && fence.frame == event.FrameID && fence.loader == event.LoaderID
	t.mu.Unlock()
	if match {
		t.releasePaint(fence, true, e.Order)
	}
	return nil
}

func (t *liveTab) releasePaint(fence *paintFence, painted bool, order uint64) {
	t.mu.Lock()
	if t.nav.paint != fence {
		t.mu.Unlock()
		return
	}
	if painted && !fence.painted {
		fence.painted = true
		t.nav.paintOrder = order
	}
	if !fence.announced || !fence.painted {
		t.mu.Unlock()
		return
	}
	if fence.cancel != nil {
		fence.cancel()
	}
	t.nav.paint = nil
	t.mu.Unlock()
	for _, viewer := range t.hub.Viewers() {
		if w, ok := viewer.window.(interface{ Wake() }); ok {
			w.Wake()
		}
	}
}

// A blank document need not emit firstPaint. Use the compositor's frame
// callbacks only after the load ends. A timeout never opens the fence.
func (t *liveTab) finishUnpainted() {
	t.mu.Lock()
	fence := t.nav.paint
	if fence == nil || fence.cancel != nil || t.media.life == nil || t.info.Loading || t.hub == nil {
		t.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(t.media.life)
	fence.cancel = cancel
	t.mu.Unlock()
	t.workers.Go(func() {
		defer cancel()
		if err := t.waitAnimationFrames(ctx, fence.frame); err != nil {
			t.mu.Lock()
			current := t.nav.paint == fence
			if current {
				fence.cancel = nil
			}
			t.mu.Unlock()
			if current {
				slog.DebugContext(
					ctx,
					"Cannot confirm the first browser paint.",
					fieldTabID,
					t.id,
					"error",
					pageFailure(err),
				)
			}
			return
		}
		t.mu.Lock()
		if t.nav.paint == fence {
			t.nav.blankDocument = t.nav.document
		}
		t.mu.Unlock()
		t.releasePaint(fence, true, pageEventOrder(t.driver))
	})
}

func (t *liveTab) waitAnimationFrames(ctx context.Context, frame string) error {
	var world struct{ ExecutionContextID int }
	params := map[string]string{fieldFrameID: frame, fieldWorldName: pageWorld}
	if err := t.driver.Call(ctx, "", 0, cdpCreateWorld, params, &world); err != nil {
		return err
	}
	if world.ExecutionContextID == 0 {
		return errors.New("missing browser execution context")
	}
	var reply evaluateReply
	input := map[string]any{
		"contextId":        world.ExecutionContextID,
		"awaitPromise":     true,
		fieldReturnByValue: true,
		fieldSilent:        true,
		fieldExpression:    "new Promise(r => requestAnimationFrame(() => requestAnimationFrame(() => r(true))))",
	}
	if err := t.driver.Call(ctx, "", 0, cdpEvaluate, input, &reply); err != nil {
		return err
	}
	if reply.ExceptionDetails != nil || string(reply.Result.Value) != "true" {
		return errors.New("the browser did not confirm two animation frames")
	}
	return nil
}
