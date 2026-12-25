package subprocess

import (
	"context"
	"fmt"
)

func (t *transport) unansweredCallError(method string) error {
	if method != shutdownMethod && t.process.stopWasRequested() {
		return fmt.Errorf("subprocess: call %q ended because the process stopped: %w", method, ErrShutdownInProgress)
	}
	if transportErr := t.process.currentTransportError(); transportErr != nil {
		return transportErr
	}
	return ErrTransportClosedBeforeResponse
}

func (t *transport) closePending(reason error) {
	if reason != nil {
		t.process.recordTransportError(reason)
	}
	t.pendingMu.Lock()
	defer t.pendingMu.Unlock()
	for key, responseCh := range t.pending {
		t.forgetPendingLocked(key)
		close(responseCh)
	}
}

func (t *transport) forgetPending(key string) {
	t.pendingMu.Lock()
	defer t.pendingMu.Unlock()
	t.forgetPendingLocked(key)
}

func (t *transport) forgetPendingLocked(key string) {
	delete(t.pending, key)
	if len(t.pending) == 0 && t.idle != nil {
		close(t.idle)
		t.idle = nil
	}
}

func (t *transport) waitIdle(ctx context.Context) error {
	t.pendingMu.Lock()
	if len(t.pending) == 0 {
		t.pendingMu.Unlock()
		return nil
	}
	if t.idle == nil {
		t.idle = make(chan struct{})
	}
	idle := t.idle
	t.pendingMu.Unlock()

	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
