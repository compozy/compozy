package browser

import (
	"context"
	"sync"
	"time"
)

type streamStill struct {
	mu      sync.Mutex
	buttons int
	leave   bool
	done    chan struct{}
	invalid bool
}

func (g *streamStill) beforeInput(ctx context.Context, kind string, msg streamInput) error {
	g.mu.Lock()
	if kind == inputMouse {
		g.buttons = msg.Buttons
		if msg.Action == cdpMousePressed && g.buttons == 0 {
			g.buttons = 1
		}
	}
	done := g.done
	g.mu.Unlock()
	if done == nil {
		return nil
	}
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
	case <-timer.C:
		g.mu.Lock()
		if g.done == done {
			g.invalid = true
		}
		g.mu.Unlock()
	}
	return nil
}

func (g *streamStill) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.buttons = 0
	g.leave = false
}

// Do not end a drag when the pointer leaves the viewer. Dispatch the outside
// move after the last release, unless the pointer has already returned.
func (g *streamStill) pointerLeave(msg *streamInput) (skip, after bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case msg.Left:
		if g.buttons != 0 {
			g.leave = true
			return true, false
		}
		msg.outsidePage()
	case msg.Action == cdpMouseReleased && msg.Buttons == 0:
		after = g.leave
		g.leave = false
	case msg.Action == cdpMouseMoved || msg.Action == cdpMousePressed:
		g.leave = false
	}
	return false, after
}

func (msg *streamInput) outsidePage() {
	msg.Action = cdpMouseMoved
	msg.Button = "none"
	msg.Buttons, msg.ClickCount = 0, 0
	msg.X, msg.Y = -1, -1
}
func (g *streamStill) begin() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.buttons != 0 || g.done != nil {
		return false
	}
	g.done = make(chan struct{})
	g.invalid = false
	return true
}
func (g *streamStill) finish() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	close(g.done)
	g.done = nil
	return !g.invalid
}
