package browser

import (
	"context"
	"encoding/json"
	"time"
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

func (t *liveTab) streamStampLocked() (generation uint64, ready bool) {
	return t.nav.document, t.info.Runtime == RuntimeDesktop || t.nav.paint == nil && !t.nav.awaitingStart
}

func (t *liveTab) commitStreamLocked(p pageEvent) {
	if previous := t.nav.paint; previous != nil && previous.cancel != nil {
		previous.cancel()
	}
	t.nav.document++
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
		ctx, cancel := context.WithTimeout(t.media.life, 3*time.Second)
		err := t.restartCastLocked(ctx, c.target())
		cancel()
		if err != nil {
			t.hub.failCast(t.media.life)
		}
	}
	c.mu.Unlock()
	t.mu.Lock()
	fence.announced = true
	t.mu.Unlock()
	t.releasePaint(fence, false)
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
		t.releasePaint(fence, true)
	}
	return nil
}

func (t *liveTab) releasePaint(fence *paintFence, painted bool) {
	t.mu.Lock()
	if t.nav.paint != fence {
		t.mu.Unlock()
		return
	}
	fence.painted = fence.painted || painted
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
		var world struct{ ExecutionContextID int }
		params := map[string]string{fieldFrameID: fence.frame, fieldWorldName: pageWorld}
		if err := t.driver.Call(
			ctx,
			"",
			0,
			cdpCreateWorld,
			params,
			&world,
		); err != nil ||
			world.ExecutionContextID == 0 {
			return
		}
		var reply evaluateReply
		input := map[string]any{
			"contextId":        world.ExecutionContextID,
			"awaitPromise":     true,
			fieldReturnByValue: true,
			fieldSilent:        true,
			fieldExpression:    "new Promise(r => requestAnimationFrame(() => requestAnimationFrame(() => r(true))))",
		}
		if err := t.driver.Call(
			ctx,
			"",
			0,
			cdpEvaluate,
			input,
			&reply,
		); err != nil || reply.ExceptionDetails != nil ||
			string(reply.Result.Value) != "true" {
			return
		}
		t.mu.Lock()
		if t.nav.paint == fence {
			t.nav.blankDocument = t.nav.document
		}
		t.mu.Unlock()
		t.releasePaint(fence, true)
	})
}
