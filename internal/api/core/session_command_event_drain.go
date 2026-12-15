package core

import (
	"context"
	"fmt"
	"sync"

	"github.com/compozy/compozy/internal/acp"
)

// CommandEventDrain owns the background drains of the session command surface.
// Each drain has an owner, an exit path — the event channel closing — and a
// completion handle the shutdown path joins.
type CommandEventDrain struct {
	mu     sync.Mutex
	closed bool
	done   map[chan struct{}]struct{}
}

// NewCommandEventDrain builds an empty drain registry.
func NewCommandEventDrain() *CommandEventDrain {
	return &CommandEventDrain{done: map[chan struct{}]struct{}{}}
}

// Start runs one drain under the registry's ownership. The drain ends when the
// event channel closes, and the shutdown path joins it.
func (d *CommandEventDrain) Start(events <-chan acp.AgentEvent) {
	if d == nil || events == nil {
		return
	}
	done := make(chan struct{})
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		close(done)
		return
	}
	d.done[done] = struct{}{}
	d.mu.Unlock()
	go func() {
		defer d.release(done)
		for range events {
			continue
		}
	}()
}

// release drops a finished drain from the registry, so a long-running daemon
// holds one entry per running drain instead of one entry per invocation.
func (d *CommandEventDrain) release(done chan struct{}) {
	d.mu.Lock()
	delete(d.done, done)
	close(done)
	d.mu.Unlock()
}

// reset reopens the registry for a transport that starts again, so accepted
// commands drain their events instead of blocking on an unread delivery buffer.
// The registry only holds running drains, so reopening keeps every live drain
// owned by the same registry.
func (d *CommandEventDrain) reset() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.closed = false
	d.mu.Unlock()
}

// Shutdown stops accepting drains and waits for the running ones.
func (d *CommandEventDrain) Shutdown(ctx context.Context) error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	d.closed = true
	pending := make([]<-chan struct{}, 0, len(d.done))
	for done := range d.done {
		pending = append(pending, done)
	}
	d.mu.Unlock()
	for _, done := range pending {
		select {
		case <-done:
		case <-ctx.Done():
			return fmt.Errorf("api: wait for session command event drains: %w", ctx.Err())
		}
	}
	return nil
}
