package observe

import "github.com/compozy/compozy/internal/store"

// SessionTokenUsage is the numeric aggregate of token stats for a session.
type SessionTokenUsage struct {
	InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens, TotalTokens *int64
	TotalCost                                                                 *float64
	CostCurrency, CostStatus, CostSource                                      string
	TurnCount                                                                 int64
}

// AggregateSessionTokenUsage folds every per-agent token-stats row for one session into
// a single session-level summary. Sessions normally carry one agent row, but the
// stats table is keyed by (session_id, agent_name), so multiple rows are summed
// defensively. Token/cost fields stay absent unless at least one row reported them.
func AggregateSessionTokenUsage(stats []store.TokenStats) SessionTokenUsage {
	payload := SessionTokenUsage{}
	for i := range stats {
		stat := stats[i]
		payload.CacheReadTokens = addOptionalInt64(payload.CacheReadTokens, stat.CacheReadTokens)
		payload.CacheWriteTokens = addOptionalInt64(payload.CacheWriteTokens, stat.CacheWriteTokens)
		payload.InputTokens = addOptionalInt64(payload.InputTokens, stat.InputTokens)
		payload.OutputTokens = addOptionalInt64(payload.OutputTokens, stat.OutputTokens)
		payload.TotalTokens = addOptionalInt64(payload.TotalTokens, stat.TotalTokens)
		payload.TurnCount += stat.TurnCount
	}
	cost := store.AggregateTokenStatsCost(stats)
	payload.TotalCost = cost.TotalCost
	if cost.Currency != nil {
		payload.CostCurrency = *cost.Currency
	}
	payload.CostStatus = string(cost.Status)
	payload.CostSource = string(cost.Source)
	return payload
}

func addOptionalInt64(acc *int64, delta *int64) *int64 {
	if delta == nil {
		return acc
	}
	if acc == nil {
		return new(*delta)
	}
	return new(*acc + *delta)
}
