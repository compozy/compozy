package browser

import "context"

func (h *StreamHub) claim(token, mode string, window ViewerWindow) (*Viewer, *Viewer, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, nil, missingTab()
	}
	b := AttachBinding{ProfileID: h.profileID, WorkspaceID: h.workspaceID, TabID: h.tabID, Mode: mode}
	t, err := h.tickets.Claim(token, b, h.incarnation)
	if err != nil {
		return nil, nil, err
	}
	old := h.sameOperator(t.Actor, mode)
	if old != nil && !t.takeover {
		return nil, nil, shownElsewhere()
	}
	v := &Viewer{hub: h, actor: t.Actor, mode: mode, window: window, replaced: make(chan struct{})}
	return v, old, nil
}

func (v *Viewer) publish(ctx context.Context, old *Viewer) error {
	h := v.hub
	if old != nil {
		// Wait for active input without blocking disconnect or a pending Fill.
		if err := old.input.LockContext(ctx); err != nil {
			return err
		}
		defer old.input.Unlock()
		old.mu.Lock()
		defer old.mu.Unlock()
		if err := h.control.admission.LockContext(ctx); err != nil {
			return err
		}
		defer h.control.admission.Unlock()
		if !old.closed {
			if err := h.control.fenceViewer(ctx, old.actor); err != nil {
				return err
			}
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return missingTab()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if current := h.sameOperator(v.actor, v.mode); current != nil && current != old {
		return shownElsewhere()
	}
	if old != nil && !old.closed {
		old.closed = true
		delete(h.viewers, old)
		close(old.replaced)
	}
	h.viewers[v] = struct{}{}
	return nil
}

// The caller holds admission. Drain held input at the same epoch without transferring control.
func (c *SessionControl) fenceViewer(ctx context.Context, actor Actor) error {
	c.mu.Lock()
	if !c.owns(actor) {
		c.mu.Unlock()
		return nil
	}
	if c.state.Draining {
		c.mu.Unlock()
		return controlLost()
	}
	driver, epoch := c.driver, c.state.Epoch
	c.state.Draining = true
	c.mu.Unlock()

	drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), DrainTimeout)
	defer cancel()
	err := driver.FenceTakeover(drain, epoch)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Epoch != epoch {
		cancelFence(err)
		return controlLost()
	}
	if page, ok := driver.(PageDriver); err == nil && drain.Err() != nil && (!ok || page.Runtime() != RuntimeHeadless) {
		err = drain.Err()
	}
	if err != nil {
		c.failedFenceLocked(err, nil)
		return &Error{Code: ErrorCodeControlLost, Message: "The browser driver failed to release input.", Err: err}
	}
	clear(c.pressed)
	c.releaseDue = false
	c.signalLocked()
	c.state.Draining = false
	return nil
}
