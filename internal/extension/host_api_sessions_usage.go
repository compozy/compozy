package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/store"
)

func (h *HostAPIHandler) handleSessionsUsage(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPISessionTargetParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.SessionID) == "" {
		return nil, invalidParamsRPCError(errors.New("session_id is required"))
	}
	info, err := h.requireHostAPISessionWorkspace(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	if h.observer == nil {
		return nil, errors.New("extension: observer is not configured")
	}
	stats, err := h.observer.QueryTokenStats(ctx, store.TokenStatsQuery{SessionID: info.ID})
	if err != nil {
		return nil, fmt.Errorf("extension: query session token stats: %w", err)
	}
	usage := observe.AggregateSessionTokenUsage(stats)
	return extensioncontract.SessionUsage{
		InputTokens:      usage.InputTokens,
		OutputTokens:     usage.OutputTokens,
		CacheReadTokens:  usage.CacheReadTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
		TotalTokens:      usage.TotalTokens,
		TotalCost:        usage.TotalCost,
		CostCurrency:     usage.CostCurrency,
		CostStatus:       usage.CostStatus,
		CostSource:       usage.CostSource,
		TurnCount:        usage.TurnCount,
	}, nil
}
