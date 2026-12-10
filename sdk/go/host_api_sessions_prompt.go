package compozysdk

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// PromptSession submits one prompt, optionally waiting only for admission.
func (h *HostAPI) PromptSession(
	ctx context.Context, params contracts.SessionsPromptParams,
) (contracts.SessionPromptResult, error) {
	var result contracts.SessionPromptResult
	err := h.Request(ctx, HostAPIMethodSessionsPrompt, params, &result)
	return result, err
}

// SessionPromptStatus reads the state of an admitted prompt by its idempotency key.
func (h *HostAPI) SessionPromptStatus(
	ctx context.Context, params contracts.SessionPromptStatusParams,
) (contracts.SessionPromptStatusResult, error) {
	var result contracts.SessionPromptStatusResult
	err := h.Request(ctx, HostAPIMethodSessionsPromptStatus, params, &result)
	return result, err
}
