package cli

import (
	"context"
	"net/http"
)

func (c *daemonClient) MoveSessionToProfile(
	ctx context.Context,
	id string,
	request MoveSessionToProfileRequest,
) (MoveSessionToProfileResponse, error) {
	var response MoveSessionToProfileResponse
	path, err := c.sessionScopedPath(ctx, id, "/move-to-profile")
	if err != nil {
		return MoveSessionToProfileResponse{}, err
	}
	// The daemon limits the move itself. The copy of the ignored files can need more than the unary budget.
	if err := c.doJSONWithClient(
		ctx, http.MethodPost, path, nil, request, &response, c.streamHTTPClient(),
	); err != nil {
		return MoveSessionToProfileResponse{}, err
	}
	return response, nil
}
