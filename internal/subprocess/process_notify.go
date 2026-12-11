package subprocess

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Notify writes a JSON-RPC notification without allocating a response slot.
func (p *Process) Notify(ctx context.Context, method string, params any) error {
	if ctx == nil {
		return errors.New("subprocess: context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if p == nil || p.transport == nil {
		return ErrTransportDisabled
	}
	if p.currentState() != processStateReady {
		return ErrNotInitialized
	}
	return p.transport.writeNotification(ctx, rpcRequest{JSONRPC: jsonRPCVersion, Method: method, Params: params})
}

func (t *transport) writeNotification(ctx context.Context, request rpcRequest) (err error) {
	if !t.writeMu.TryLock() {
		return errors.New("subprocess: notification skipped while the transport is writing")
	}
	defer t.writeMu.Unlock()
	pipe, ok := t.process.stdin.(interface{ SetWriteDeadline(time.Time) error })
	if !ok {
		return errors.New("subprocess: notification requires a bounded pipe write")
	}
	deadline := time.Now().Add(time.Second)
	if callerDeadline, ok := ctx.Deadline(); ok && callerDeadline.Before(deadline) {
		deadline = callerDeadline
	}
	if err := pipe.SetWriteDeadline(deadline); err != nil {
		return fmt.Errorf("subprocess: set notification write deadline: %w", err)
	}
	defer func() {
		if clearErr := pipe.SetWriteDeadline(time.Time{}); clearErr != nil {
			err = errors.Join(err, fmt.Errorf("subprocess: clear notification write deadline: %w", clearErr))
		}
	}()
	encoded, err := t.encodeJSONFrame(request)
	if err != nil {
		return err
	}
	if written, err := t.process.stdin.Write(encoded); err != nil {
		writeErr := fmt.Errorf("subprocess: write notification frame: %w", err)
		if written > 0 {
			t.failTransport(writeErr)
		}
		return writeErr
	}
	return nil
}
