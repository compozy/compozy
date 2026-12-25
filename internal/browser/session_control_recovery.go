package browser

import (
	"context"
	"errors"
	"time"
)

const hiddenDrainTimeout = 3 * time.Second

// Only the driver that sent the releases can prove that the old input ended.
type pendingFence interface {
	error
	Wait() bool
	Cancel()
}

type fenceWait struct {
	fence      pendingFence
	epoch      uint64
	generation uint64
}

// drainLimitLocked gives a hidden desktop page more time to end its last input.
// Chromium draws such a page once each second, and each input waits for a frame.
func (c *SessionControl) drainLimitLocked() time.Duration {
	if c.page.desktopClient == "" {
		return DrainTimeout
	}
	for _, view := range c.page.views {
		if view.desktop && view.visible {
			return DrainTimeout
		}
	}
	return hiddenDrainTimeout
}

func cancelFence(err error) {
	if fence, ok := errors.AsType[pendingFence](err); ok {
		fence.Cancel()
	}
}

func (c *SessionControl) stopFenceLocked() {
	if c.pending != nil {
		c.pending.fence.Cancel()
		c.pending = nil
	}
}

func (c *SessionControl) failedFenceLocked(err error, viewer *Viewer) {
	c.invalid = true
	fence, ok := errors.AsType[pendingFence](err)
	if !ok {
		return
	}
	c.stopIdle()
	wait := &fenceWait{fence: fence, epoch: c.state.Epoch, generation: c.driver.DriverGeneration()}
	c.pending = wait
	go c.awaitFence(wait, viewer)
}

func (c *SessionControl) awaitFence(wait *fenceWait, viewer *Viewer) {
	ok := wait.fence.Wait()
	c.mu.Lock()
	if c.pending != wait {
		c.mu.Unlock()
		return
	}
	c.pending = nil
	if !ok || c.closed || !c.invalid || c.state.Epoch != wait.epoch || c.driver.DriverGeneration() != wait.generation {
		c.mu.Unlock()
		return
	}
	c.generation = wait.generation
	clear(c.pressed)
	c.finishTransferLocked(viewer)
	notify := c.onTransfer
	c.mu.Unlock()
	if notify != nil {
		notify(context.Background(), wait.epoch)
	}
}
