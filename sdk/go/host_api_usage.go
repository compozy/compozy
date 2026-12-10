package compozysdk

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// HostAPIMethodSessionsUsageSummary reads usage for an annotation group.
const HostAPIMethodSessionsUsageSummary = HostAPIMethod(contracts.HostAPIMethodSessionsUsageSummary)

// SessionUsageSummary reads the token and cost aggregates of sessions in an annotation group.
func (h *HostAPI) SessionUsageSummary(
	ctx context.Context, params contracts.SessionsUsageSummaryParams,
) (contracts.SessionsUsageSummaryResult, error) {
	var result contracts.SessionsUsageSummaryResult
	err := h.Request(ctx, HostAPIMethodSessionsUsageSummary, params, &result)
	return result, err
}
