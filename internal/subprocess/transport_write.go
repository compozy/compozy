package subprocess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// cancelWriteTimeout bounds how long a canceled caller waits to send its cancel notification.
const cancelWriteTimeout = 250 * time.Millisecond

// errFrameStarted reports that the caller stopped, but the child can still receive the frame.
var errFrameStarted = errors.New("subprocess: caller stopped during a frame write")

// writeJSON sends one frame. The context bounds the wait of the caller and not the frame, because a
// cut frame would end the transport for every other caller. A frame that started keeps the write slot
// until the child reads it or its stdin closes.
func (t *transport) writeJSON(ctx context.Context, message any) error {
	encoded, err := t.encodeJSONFrame(message)
	if err != nil {
		return err
	}
	select {
	case t.writeSlot <- struct{}{}:
	case <-ctx.Done():
		return fmt.Errorf("subprocess: write frame: %w", ctx.Err())
	}
	return t.writeFrame(ctx, encoded)
}

// writeFrame takes over the write slot from the caller and frees it when the write ends.
func (t *transport) writeFrame(ctx context.Context, encoded []byte) error {
	written := make(chan error, 1)
	go func() {
		_, err := t.process.stdin.Write(encoded)
		t.releaseWrite()
		written <- err
	}()
	select {
	case err := <-written:
		if err != nil {
			return fmt.Errorf("subprocess: write frame: %w", err)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("%w: %w", errFrameStarted, ctx.Err())
	}
}

func (t *transport) tryAcquireWrite() bool {
	select {
	case t.writeSlot <- struct{}{}:
		return true
	default:
		return false
	}
}

func (t *transport) releaseWrite() {
	<-t.writeSlot
}

// sendCancel tells the child to stop a call that the caller no longer waits for. It waits for the
// frame in progress only for a short time, because a child that does not read must not hold the caller.
func (t *transport) sendCancel(ctx context.Context, method string, id json.RawMessage) {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cancelWriteTimeout)
	defer cancel()
	if err := t.writeJSON(writeCtx, rpcRequest{
		JSONRPC: jsonRPCVersion,
		Method:  jsonRPCCancel,
		Params:  rpcCancelParams{ID: id},
	}); err != nil {
		t.process.logger.Debug(
			"subprocess cancellation notification failed",
			transportMethodKey,
			method,
			transportErrorKey,
			err,
		)
	}
}
