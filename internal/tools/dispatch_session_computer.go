package tools

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"net/http"

	"github.com/compozy/compozy/internal/remoteproto"
)

// A named create has already passed the source reach check. Auto selects a destination only
// inside the handler, so that it cannot reserve a slot before the source approves the call.
type sessionComputerDispatch struct {
	approved   *approvedDispatch
	forwarder  ComputerForwarder
	named      ComputerCall
	descriptor Descriptor
	scope      Scope
}

type sessionComputerKey struct{}

// SendSessionCreate sends through the same signed link as an explicit computer call.
func SendSessionCreate(ctx context.Context, req CallRequest, destination remoteproto.ComputerID) (ToolResult, error) {
	source, ok := ctx.Value(sessionComputerKey{}).(*sessionComputerDispatch)
	if !ok || source.forwarder == nil || source.scope.RemoteCaller != nil || req.ToolID != ToolIDSessionCreate ||
		destination == "" || computerForwardingDisabled(ctx) {
		return ToolResult{}, computerCallError(
			req.ToolID,
			ErrorCodeNotForwardable,
			"No session link is available.",
			http.StatusForbidden,
		)
	}
	call := source.named
	if call != nil {
		if req.ForwardComputer != string(destination) {
			return ToolResult{}, ErrToolDenied
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(req.Input, &fields); err != nil {
			return ToolResult{}, err
		}
		delete(fields, computerArgument)
		if req.View != "" {
			view, err := json.Marshal(req.View)
			if err != nil {
				return ToolResult{}, err
			}
			fields[ResultViewInputKey] = view
		}
		input, err := json.Marshal(fields)
		if err != nil {
			return ToolResult{}, err
		}
		req.Input = input
	} else {
		req.ForwardComputer = string(destination)
		var err error
		bound := req
		bound.replay = source.approved
		call, err = source.forwarder.PrepareComputer(ctx, source.scope, source.descriptor, bound)
		if err != nil {
			return ToolResult{}, err
		}
		if err := call.Authorize(ctx, req); err != nil {
			return ToolResult{}, err
		}
		ctx, err = call.Recheck(ctx)
		if err != nil {
			return ToolResult{}, err
		}
	}
	result, err := call.Send(ctx, req)
	result.ComputerID = destination
	return result, err
}

func changedComputerError(id ToolID) error {
	return computerCallError(id, ErrorCodeDenied,
		"A pre-call hook cannot change the destination computer.", http.StatusForbidden)
}

func checkSessionComputerHook(before, after CallRequest) error {
	original, err := splitComputerInput(before)
	if err != nil {
		return err
	}
	bound, err := splitComputerInput(after)
	if err != nil {
		return err
	}
	// The handler consumes the exact string, including spaces that a name lookup would trim.
	var input struct {
		Computer string `json:"computer"`
	}
	if err := jsonv2.Unmarshal(after.Input, &input); err != nil ||
		original.ForwardComputer != bound.ForwardComputer || input.Computer != original.ForwardComputer {
		return changedComputerError(before.ToolID)
	}
	return nil
}

func (r *RuntimeRegistry) sessionCreateContext(
	ctx context.Context,
	scope Scope,
	target *dispatchTarget,
	id ToolID,
	approved *approvedDispatch,
) context.Context {
	if id != ToolIDSessionCreate || scope.RemoteCaller != nil {
		return ctx
	}
	return context.WithValue(ctx, sessionComputerKey{}, &sessionComputerDispatch{
		approved:   approved,
		forwarder:  r.computerForwarder,
		named:      target.computer,
		descriptor: target.descriptor,
		scope:      scope,
	})
}
