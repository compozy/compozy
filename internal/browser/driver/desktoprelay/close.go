package desktoprelay

import "context"

func (d *Driver) endDevToolsLocked() {
	if d.devtools != nil {
		close(d.devtools)
		d.devtools = nil
	}
}

// CloseDevTools waits for the debugger of this guest. The control snapshot
// can lag the relay reader, so use the same state that gates CDP commands.
func (d *Driver) CloseDevTools(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d.relay.mu.Lock()
	closed := d.devtools
	supported := d.relay.supports(CapabilityPageDialogs)
	d.relay.mu.Unlock()
	if !supported {
		return denied()
	}
	if closed == nil {
		return nil
	}
	if err := d.send(ctx, &Envelope{Type: "close_devtools"}); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-closed:
		if !d.connected() {
			return lost()
		}
		return nil
	}
}

func (d *Driver) RequestPageClose(ctx context.Context, closed chan<- struct{}) error {
	d.relay.mu.Lock()
	if !d.relay.supports(CapabilityPageDialogs) || d.detached || d.pageClosed || d.pageClose != nil {
		d.relay.mu.Unlock()
		return denied()
	}
	d.pageClose = closed
	d.relay.mu.Unlock()
	if err := d.send(ctx, &Envelope{Type: "close_page"}); err != nil {
		d.CancelPageClose()
		return err
	}
	return nil
}

func (d *Driver) CancelPageClose() {
	d.relay.mu.Lock()
	d.pageClose = nil
	d.relay.mu.Unlock()
}

func (d *Driver) PageClosed() bool {
	d.relay.mu.Lock()
	defer d.relay.mu.Unlock()
	return d.pageClosed
}

func (d *Driver) detachPageLocked(reason string) {
	if reason == "closed" && d.pageClose != nil {
		// Keep the event subscription and the last dialog reply until the manager commits the close.
		d.pageClosed = true
		d.finishFenceLocked(lost())
		close(d.pageClose)
		d.pageClose = nil
		return
	}
	if reason == "unmounted" || d.pageClosed {
		return
	}
	d.invalidateLocked()
}
