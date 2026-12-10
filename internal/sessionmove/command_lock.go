package sessionmove

import (
	"context"

	"golang.org/x/sync/semaphore"
)

type moveCommandKey struct {
	id    string
	start bool
}

type moveCommandLock struct {
	gate *semaphore.Weighted
	refs int
}

// lockCommand serializes retries of one request or adoption of one move.
func (c *Coordinator) lockCommand(ctx context.Context, key moveCommandKey) (func(), error) {
	c.mu.Lock()
	if c.commands == nil {
		c.commands = make(map[moveCommandKey]*moveCommandLock)
	}
	entry := c.commands[key]
	if entry == nil {
		entry = &moveCommandLock{gate: semaphore.NewWeighted(1)}
		c.commands[key] = entry
	}
	entry.refs++
	c.mu.Unlock()

	drop := func() {
		c.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(c.commands, key)
		}
		c.mu.Unlock()
	}
	if err := entry.gate.Acquire(ctx, 1); err != nil {
		drop()
		return nil, err
	}
	return func() {
		entry.gate.Release(1)
		drop()
	}, nil
}
