package compozysdk

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// CreateChildSession accepts a child of the session that owns params.InvocationID.
func (h *HostAPI) CreateChildSession(
	ctx context.Context, params contracts.SessionsChildCreateParams,
) (contracts.SessionsChildCreateResult, error) {
	var result contracts.SessionsChildCreateResult
	err := h.Request(ctx, HostAPIMethodSessionsChildrenCreate, params, &result)
	return result, err
}

// AnnotateSession compares and updates the annotation on the invocation's session.
func (h *HostAPI) AnnotateSession(
	ctx context.Context, params contracts.SessionsAnnotateParams,
) (contracts.SessionsAnnotateResult, error) {
	var result contracts.SessionsAnnotateResult
	err := h.Request(ctx, HostAPIMethodSessionsAnnotate, params, &result)
	return result, err
}

// ListAnnotatedSessions returns one page of sessions owned by the annotation namespace.
func (h *HostAPI) ListAnnotatedSessions(
	ctx context.Context, params contracts.SessionsListParams,
) (contracts.SessionsAnnotatedListResult, error) {
	var result contracts.SessionsAnnotatedListResult
	if params.Annotation == nil {
		return result, NewInvalidParamsError("annotation filter is required", nil)
	}
	err := h.Request(ctx, HostAPIMethodSessionsList, params, &result)
	return result, err
}
