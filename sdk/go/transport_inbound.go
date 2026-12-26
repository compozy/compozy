package compozysdk

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime/debug"
	"strings"
	"time"
)

type inboundCancel struct {
	cancel   context.CancelFunc
	done     chan struct{}
	shutdown bool
}

func (t *StdioTransport) sendCancel(id json.RawMessage) {
	go func() {
		if err := t.writeFrame(requestFrame{
			JSONRPC: JSONRPCVersion,
			Method:  jsonRPCCancelMethod,
			Params:  cancelRequestParams{ID: id},
		}); err != nil {
			t.fail(wrapTransportError("transport: send cancel", err))
		}
	}()
}

func (t *StdioTransport) dispatchNotification(ctx context.Context, request JSONRPCRequestEnvelope) {
	t.mu.Lock()
	handler := t.handlers[strings.TrimSpace(request.Method)]
	t.mu.Unlock()
	if handler != nil {
		go func() {
			returned := false
			defer t.recoverHandler(ctx, nil, &returned)
			// A notification has no response slot. Keep the handler's private error off the wire.
			_, err := handler(ctx, request.Params, request)
			returned = true
			if err != nil && ctx.Err() == nil && t.stderr != nil {
				fmt.Fprintln(t.stderr, "The extension could not handle a notification.")
			}
		}()
	}
}

func (t *StdioTransport) startRequest(parent context.Context, request JSONRPCRequestEnvelope) {
	requestCtx, cancel := context.WithCancel(parent)
	key := pendingKey(request.ID)
	entry := &inboundCancel{cancel: cancel, done: make(chan struct{}), shutdown: request.Method == shutdownMethod}
	t.mu.Lock()
	previous := t.inbound[key]
	t.inbound[key] = entry
	t.mu.Unlock()
	if previous != nil {
		previous.cancel()
	}
	go t.dispatchRequest(requestCtx, request, entry)
}

func (t *StdioTransport) dispatchRequest(
	ctx context.Context,
	request JSONRPCRequestEnvelope,
	entry *inboundCancel,
) {
	key := pendingKey(request.ID)
	defer t.releaseInbound(key, entry)
	t.mu.Lock()
	handler := t.handlers[strings.TrimSpace(request.Method)]
	t.mu.Unlock()
	if handler == nil {
		t.sendError(request.ID, NewMethodNotFoundError(request.Method))
		return
	}
	returned := false
	defer t.recoverHandler(ctx, request.ID, &returned)
	result, err := handler(ctx, cloneRawMessage(request.Params), request)
	returned = true
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		t.sendError(request.ID, ensureRPCError(err))
		return
	}
	if t.sendResult(request.ID, result) && request.Method == initializeMethod && t.initialized != nil {
		t.initialized()
	}
}

func (t *StdioTransport) cancelInbound(raw json.RawMessage) {
	var params cancelRequestParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return
	}
	t.mu.Lock()
	entry := t.inbound[pendingKey(params.ID)]
	t.mu.Unlock()
	if entry != nil {
		entry.cancel()
	}
}

func (t *StdioTransport) releaseInbound(key string, entry *inboundCancel) {
	t.mu.Lock()
	if t.inbound[key] == entry {
		delete(t.inbound, key)
	}
	t.mu.Unlock()
	entry.cancel()
	close(entry.done)
}

func (t *StdioTransport) recoverHandler(ctx context.Context, id json.RawMessage, returned *bool) {
	if recover() == nil && *returned {
		return
	}
	if t.stderr != nil {
		fmt.Fprintf(t.stderr, "The extension handler stopped unexpectedly.\n%s", debug.Stack())
	}
	if len(id) != 0 && ctx.Err() == nil {
		t.sendError(id, NewInternalError("The extension handler stopped unexpectedly."))
	}
}

func (t *StdioTransport) drainHandlers(ctx context.Context, deadline time.Duration) {
	t.mu.Lock()
	active := make([]*inboundCancel, 0, len(t.inbound))
	for _, entry := range t.inbound {
		if !entry.shutdown {
			active = append(active, entry)
		}
	}
	t.mu.Unlock()
	if len(active) == 0 {
		return
	}
	grace := deadline - min(deadline/4, time.Second)
	drain, cancel := context.WithTimeout(ctx, grace)
	defer cancel()
	for _, entry := range active {
		select {
		case <-entry.done:
		case <-drain.Done():
			for _, pending := range active {
				pending.cancel()
			}
			return
		}
	}
}
