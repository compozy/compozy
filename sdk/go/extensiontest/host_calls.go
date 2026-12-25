package extensiontest

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type bucket struct {
	rate   float64
	tokens float64
	last   time.Time
}

func (b *bucket) allow(now time.Time) error {
	if now.After(b.last) {
		b.tokens = min(2*b.rate, b.tokens+now.Sub(b.last).Seconds()*b.rate)
		b.last = now
	}
	if b.tokens < 1 {
		return sdk.NewRPCError(sdk.HostAPIRateLimitedCode, "Rate limited", map[string]any{
			"retry_after_ms": math.Ceil((1 - b.tokens) * 1000 / b.rate),
		})
	}
	b.tokens--
	return nil
}

func (h *Host) accept(ctx context.Context, request sdk.JSONRPCRequestEnvelope) {
	h.mu.Lock()
	if request.Method == "$/cancelRequest" {
		var params struct {
			ID json.RawMessage `json:"id"`
		}
		if json.Unmarshal(request.Params, &params) == nil {
			if cancel := h.calls[string(params.ID)]; cancel != nil {
				cancel()
			}
		}
		h.mu.Unlock()
		return
	}
	method := sdk.HostAPIMethod(request.Method)
	var err error
	switch {
	case h.stopping:
		err = sdk.NewShutdownInProgressError(10000)
	case !h.ready:
		err = sdk.NewNotInitializedError()
	case !slices.Contains(h.permissions, method):
		err = sdk.NewCapabilityDeniedError(map[string]any{"method": method})
	case request.Method == "view/patch":
		err = h.limits[1].allow(h.now())
	default:
		err = h.limits[0].allow(h.now())
	}
	handler := h.handlers[method]
	child, cancel := context.WithCancel(ctx)
	h.calls[string(request.ID)] = cancel
	h.mu.Unlock()
	go func() {
		defer cancel()
		defer func() {
			h.mu.Lock()
			delete(h.calls, string(request.ID))
			h.mu.Unlock()
		}()
		var result any
		if err == nil {
			switch {
			case request.Method == "view/patch":
				result, err = h.patch(child, handler, request)
			case handler == nil:
				err = sdk.NewMethodNotFoundError(request.Method)
			default:
				result, err = handler(child, request.Params, request)
			}
		}
		if len(request.ID) == 0 || child.Err() != nil {
			return
		}
		if err == nil {
			if writeErr := h.write(
				map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result},
			); writeErr == nil {
				return
			} else {
				err = writeErr
			}
		}
		rpc, ok := errors.AsType[*sdk.RPCError](err)
		if !ok {
			rpc = sdk.NewInternalError(err.Error())
		}
		reply := sdk.JSONRPCErrorObject{Code: rpc.Code, Message: rpc.Message, Data: rpc.Data}
		if err := h.write(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": reply}); err != nil {
			_ = h.write(
				map[string]any{
					"jsonrpc": "2.0",
					"id":      request.ID,
					"error":   sdk.JSONRPCErrorObject{Code: -32603, Message: "Error exceeds the message limit"},
				},
			)
		}
	}()
}

func (h *Host) patch(
	ctx context.Context,
	handler sdk.TransportHandler,
	request sdk.JSONRPCRequestEnvelope,
) (any, error) {
	var frame contracts.ViewFrame
	if err := json.Unmarshal(request.Params, &frame); err != nil {
		return nil, sdk.NewInvalidParamsError(err.Error(), nil)
	}
	h.mu.Lock()
	current, open := h.revisions[frame.ViewSession]
	h.mu.Unlock()
	if !open {
		return nil, sdk.NewRPCError(-32603, "The view is closed.", map[string]string{"code": "view_session_gone"})
	}
	if frame.Revision == "" || frame.Revision == current || frame.Patch != nil && frame.Patch.From != current ||
		frame.Collection != nil && frame.Collection.From != current {
		return nil, revisionMismatch()
	}
	if handler != nil {
		if _, err := handler(ctx, request.Params, request); err != nil {
			return nil, err
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.revisions[frame.ViewSession] != current {
		return nil, revisionMismatch()
	}
	h.revisions[frame.ViewSession] = frame.Revision
	return contracts.EmptyResult{}, nil
}

func revisionMismatch() error {
	return sdk.NewRPCError(-32603, "The panel revision changed.", map[string]string{"code": "view_revision_mismatch"})
}
