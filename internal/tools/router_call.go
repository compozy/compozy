package tools

import (
	"errors"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/toolmeta"
)

// UnwrapRouterCall preserves trusted caller fields across hosted and registry entry points.
func UnwrapRouterCall(req CallRequest) (CallRequest, error) {
	call, ok, err := toolmeta.ParseRouterCall(req.ToolID.String(), req.Input)
	if err != nil {
		message := err.Error() + "."
		failure := NewToolError(
			ErrorCodeInvalidInput,
			req.ToolID,
			message,
			ErrToolInvalidInput,
			ReasonSchemaInvalid,
		)
		failure.PublicMessage = message
		return CallRequest{}, failure
	}
	if ok {
		req.RoutedBy = req.ToolID
		req.ToolID = ToolID(call.InnerToolID)
		req.Input = call.Arguments
	}
	return req, nil
}

func routedFailure(err error, d Descriptor) error {
	failure, ok := errors.AsType[*ToolError](err)
	if !ok {
		return err
	}
	copyErr := *failure
	switch {
	case failure.Code == ErrorCodeNotFound && slices.Contains(failure.ReasonCodes, ReasonToolUnknown):
		copyErr.Message = fmt.Sprintf(
			"tool %q not found. Call compozy__tool_search to find the tool ID.",
			failure.ToolID,
		)
		copyErr.PublicMessage = copyErr.Message
	case slices.Contains(failure.ReasonCodes, ReasonSchemaInvalid) && len(d.InputSchema) <= 32<<10:
		copyErr.InputSchema = slices.Clone(d.InputSchema)
	default:
		return err
	}
	return &copyErr
}
