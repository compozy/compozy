package browser

import (
	"context"
	"sync"
	"time"
)

type streamStill struct {
	mu      sync.Mutex
	buttons int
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
