package tools

import "context"

func (r *RuntimeRegistry) authorizeBoundCallInput(
	ctx context.Context,
	scope Scope,
	descriptor Descriptor,
	request CallRequest,
) error {
	if r.callInputAuthorizer == nil {
		return nil
	}
	return r.callInputAuthorizer.AuthorizeCallInput(ctx, scope, descriptor, request)
}

// AuthorizeHeldInput checks the deciding session's reach without invoking the tool.
// Keep the original bound input for exact grants, including the destination computer.
func (r *RuntimeRegistry) AuthorizeHeldInput(
	ctx context.Context,
	scope Scope,
	d Descriptor,
	call *CallRequest,
) (context.Context, error) {
	ctx = withCallScopeAccess(ctx)
	req, err := splitComputerInput(*call)
	if err != nil {
		return ctx, err
	}
	if req.ForwardComputer != "" {
		if err := checkComputerForwardable(ctx, d, req); err != nil {
			return ctx, err
		}
		destination := req.ForwardComputer
		if err := r.resolveComputerCall(ctx, scope, d, &req); err != nil {
			return ctx, err
		}
		if sourceSelectsComputer(req.ToolID) {
			bound, splitErr := splitComputerInput(req)
			if splitErr != nil || bound.ForwardComputer != destination {
				return ctx, ErrApprovalUnauthorized
			}
		} else if req.ForwardComputer != destination {
			return ctx, ErrApprovalUnauthorized
		}
	}
	if err := r.authorizeDispatchInput(ctx, scope, d, req); err != nil {
		return ctx, err
	}
	if req.ForwardComputer != "" && req.ToolID != ToolIDSubagentDelegate {
		remote, err := r.computerForwarder.PrepareComputer(ctx, scope, d, req)
		if err != nil {
			return ctx, err
		}
		if err := remote.Authorize(ctx, req); err != nil {
			return ctx, err
		}
		if _, err := remote.Recheck(ctx); err != nil {
			return ctx, err
		}
	}
	call.ForwardComputer = req.ForwardComputer
	return ctx, nil
}
