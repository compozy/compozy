package desktoprelay

import "context"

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
