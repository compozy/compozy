package browser

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sync"

	"github.com/compozy/compozy/internal/browser/cdp"
)

// The viewport writer protects these flags. Each viewer keeps its own latest
// display request. A sent command may have taken effect without a reply.
type deferredDisplay struct {
	fit, theme     bool
	metrics, touch bool
}

// Each page serializes repairs. No worker waits for a superseded CDP reply.
type displayReplay struct {
	mu                    sync.Mutex
	ready                 chan struct{}
	again, metrics, touch bool
}

func (t *liveTab) pageDialogLocked() bool {
	return t.info.PendingDialog != nil && t.media.authRequest == ""
}

func (t *liveTab) pageDialogOpen() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.pageDialogLocked()
}

// Register the writer before it waits for metrics or admission. Dialog events
// only need the tab lock to cancel it. They must never wait for the writer.
func (t *liveTab) withDisplay(ctx context.Context, apply func(context.Context) error) error {
	t.mu.Lock()
	if t.pageDialogLocked() {
		t.mu.Unlock()
		return errInputOpenedDialog
	}
	life := t.media.life
	work, cancel := context.WithCancelCause(ctx)
	t.media.displayCancel = cancel
	t.mu.Unlock()
	defer cancel(nil)
	if life != nil {
		stop := context.AfterFunc(life, func() { cancel(context.Canceled) })
		defer stop()
		if life.Err() != nil {
			cancel(context.Canceled)
		}
	}
	previous := t.media.viewport.deferred
	err := work.Err()
	if err == nil {
		err = apply(work)
	}
	t.mu.Lock()
	t.media.displayCancel = nil
	t.mu.Unlock()
	if err == nil {
		return nil
	}
	if !errors.Is(context.Cause(work), cdp.ErrDisplayInterrupted) {
		t.media.viewport.deferred = previous
		return err
	}
	if life != nil && life.Err() != nil {
		return life.Err()
	}
	return errInputOpenedDialog
}

// A normal caller timeout leaves a sent Fill in order with later input. A
// dialog or page close also interrupts the command after dispatch.
func (t *liveTab) fitDisplay(ctx context.Context, epoch uint64, viewer *Viewer, resized bool) error {
	err := t.withDisplay(context.WithoutCancel(ctx), func(sent context.Context) error {
		wait, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(sent, cancel)
		defer stop()
		return t.fitViewer(wait, sent, epoch, viewer, resized)
	})
	if errors.Is(err, errInputOpenedDialog) {
		t.media.viewport.deferred.fit = true
		return nil
	}
	return err
}

func (t *liveTab) lateDisplayReply(touch bool) {
	t.scheduleDisplayReplay(true, touch)
}

// Close the gate before the event reader can deliver another page event.
// Neither reader waits for admission, metrics, or a command reply.
func (t *liveTab) scheduleDisplayReplay(metrics, touch bool) {
	r := &t.media.viewport.replay
	r.mu.Lock()
	defer r.mu.Unlock()
	if t.media.life == nil || t.media.life.Err() != nil {
		return
	}
	r.again = true
	r.metrics = r.metrics || metrics
	r.touch = r.touch || touch
	if r.ready == nil {
		r.ready = make(chan struct{})
		t.workers.Go(t.replayDisplay)
	}
}

func (t *liveTab) waitDisplayReplay(ctx context.Context) error {
	r := &t.media.viewport.replay
	for {
		r.mu.Lock()
		ready := r.ready
		r.mu.Unlock()
		if ready == nil {
			return nil
		}
		select {
		case <-ready:
		case <-ctx.Done():
			return ctx.Err()
		case <-t.media.life.Done():
			return t.media.life.Err()
		}
	}
}

func (t *liveTab) replayDisplay() {
	r := &t.media.viewport.replay
	life := t.media.life
	r.mu.Lock()
	for r.again && life.Err() == nil {
		metrics, touch := r.metrics, r.touch
		r.again, r.metrics, r.touch = false, false, false
		r.mu.Unlock()
		err := t.restoreDisplay(life, metrics, touch)
		if err != nil && life.Err() == nil && !errors.Is(err, errInputOpenedDialog) {
			slog.Warn("Cannot restore the browser display after a dialog.", fieldTabID, t.id, "error", err)
		}
		r.mu.Lock()
	}
	close(r.ready)
	r.ready = nil
	r.mu.Unlock()
}

func (t *liveTab) restoreDisplay(ctx context.Context, metrics, touch bool) error {
	state := &t.media.viewport
	if err := state.lockUpdate(ctx); err != nil {
		return err
	}
	defer state.unlockUpdate()
	state.deferred.metrics = state.deferred.metrics || metrics
	state.deferred.touch = state.deferred.touch || touch
	if state.deferred == (deferredDisplay{}) || t.pageDialogOpen() {
		return nil
	}
	if state.deferred.theme {
		info := t.snapshot()
		scheme := info.ColorScheme
		if scheme == systemColorScheme {
			scheme = t.viewerTheme()
		}
		if err := t.applyTheme(ctx, info.Control.Epoch, scheme); err != nil {
			return err
		}
		state.deferred.theme = false
	}
	if state.deferred.fit || state.deferred.metrics {
		// Read the current epoch only after admission, including after takeover.
		return t.fitDisplay(ctx, 0, nil, state.deferred.fit)
	}
	return nil
}

// The caller holds the viewport lock. Density follows the viewers, but an
// agent's CSS coordinates must stay stable between its snapshot and action.
func (t *liveTab) fitViewer(
	ctx, sent context.Context,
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
	if info.Control.Draining || viewer == nil && epoch != 0 && info.Control.Epoch != epoch {
		return nil
	}
	reporting := viewer
	viewer = t.fillViewer(info.Control.Owner, viewer)
	if viewer == nil && (reporting != nil || !state.deferred.metrics && !state.deferred.fit) {
		return nil
	}
	current := info.pageViewport()
	box, v := state.fitBox(&info, viewer, resized)
	scale := t.displayScale(v, info.Zoom)
	if info.Runtime == RuntimeDesktop {
		scale = 1
	}
	if !state.deferred.metrics && scale == info.Scale && v == current {
		state.box = box
		state.deferred.fit = false
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := t.applyFitMetrics(sent, info.Control.Epoch, v, scale); err != nil {
		return err
	}
	if err := t.publishDisplay(sent, box, v, info.Zoom, scale, v != current); err != nil {
		return err
	}
	state.deferred.fit = false
	return nil
}

func (state *ViewportState) fitBox(info *TabSnapshot, viewer *Viewer, resized bool) (Viewport, Viewport) {
	current := info.pageViewport()
	if info.Runtime == RuntimeDesktop {
		return current, current
	}
	if viewer == nil || current.Mode != viewportFill || !resized && !state.deferred.fit ||
		info.Control.Annotating || info.Control.DevTools ||
		info.Control.Owner != Unclaimed && info.Control.Owner != viewer.actor.OwnerKey() ||
		viewer.display.CSSWidth < 100 || viewer.display.CSSHeight < 100 {
		return state.box, current
	}
	// A surface wider or taller than the pane forces a resize on every picture.
	box := Viewport{
		Mode:   viewportFill,
		Width:  min(4096, int(math.Floor(viewer.display.CSSWidth))),
		Height: min(4096, int(math.Floor(viewer.display.CSSHeight))),
	}
	return box, zoomViewport(box, info.Zoom)
}

// A dialog or page close interrupts the wait. A caller deadline alone does not.
func (t *liveTab) applyFitMetrics(ctx context.Context, epoch uint64, v Viewport, scale float64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Readers can still use the last published viewport. The writer,
	// metrics and admission locks protect this update through publication.
	state := &t.media.viewport
	state.mu.Unlock()
	defer state.mu.Lock()
	return t.applyMetrics(ctx, epoch, v, scale)
}
