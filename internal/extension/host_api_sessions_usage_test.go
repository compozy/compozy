package extensionpkg

import (
	"context"
	"testing"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/store"
)

type usageTestObserver struct {
	hostAPIObserver
	stats []store.TokenStats
}

func (o usageTestObserver) QueryTokenStats(_ context.Context, _ store.TokenStatsQuery) ([]store.TokenStats, error) {
	return o.stats, nil
}

func TestHostAPISessionsUsage(t *testing.T) {
	t.Parallel()
	env := newHostAPITestEnv(t)
	env.grant("usage", []string{"sessions/usage"}, []string{"session.read"})
	env.grant("denied", nil, nil)
	sess := env.createSession(t)
	env.handler.observer = usageTestObserver{hostAPIObserver: env.observer, stats: []store.TokenStats{
		{
			InputTokens:  new(int64(10)),
			OutputTokens: new(int64(4)),
			TotalTokens:  new(int64(14)),
			TotalCost:    new(0.02),
			CostCurrency: new("USD"),
			CostStatus:   "estimated",
			CostSource:   "catalog_config",
			TurnCount:    2,
		},
		{
			InputTokens:  new(int64(3)),
			OutputTokens: new(int64(2)),
			TotalTokens:  new(int64(5)),
			TotalCost:    new(0.01),
			CostCurrency: new("USD"),
			CostStatus:   "estimated",
			CostSource:   "catalog_config",
			TurnCount:    1,
		},
	}}
	params := map[string]string{"workspace_id": env.workspaceID, "session_id": sess.ID}
	t.Run("Should aggregate populated usage", func(t *testing.T) {
		result, err := env.call(t, "usage", "sessions/usage", params)
		if err != nil {
			t.Fatalf("usage: %v", err)
		}
		var usage extensioncontract.SessionUsage
		decodeResult(t, result, &usage)
		if usage.InputTokens == nil || *usage.InputTokens != 13 || usage.OutputTokens == nil ||
			*usage.OutputTokens != 6 ||
			usage.TotalTokens == nil ||
			*usage.TotalTokens != 19 ||
			usage.TurnCount != 3 {
			t.Fatalf("unexpected aggregate: %+v", usage)
		}
		if usage.CacheReadTokens != nil || usage.CacheWriteTokens != nil {
			t.Fatalf("absent metrics: %+v", usage)
		}
		if usage.TotalCost == nil || *usage.TotalCost < 0.0299 || *usage.TotalCost > 0.0301 ||
			usage.CostCurrency != "USD" ||
			usage.CostStatus != "estimated" ||
			usage.CostSource != "catalog_config" {
			t.Fatalf("cost: %+v", usage)
		}
	})
	t.Run("Should return empty usage", func(t *testing.T) {
		env.handler.observer = usageTestObserver{hostAPIObserver: env.observer}
		result, err := env.call(t, "usage", "sessions/usage", params)
		if err != nil {
			t.Fatalf("empty usage: %v", err)
		}
		var empty extensioncontract.SessionUsage
		decodeResult(t, result, &empty)
		if empty.InputTokens != nil || empty.OutputTokens != nil || empty.TotalTokens != nil ||
			empty.TotalCost != nil ||
			empty.TurnCount != 0 {
			t.Fatalf("empty usage: %+v", empty)
		}
	})
	t.Run("Should reject a foreign workspace", func(t *testing.T) {
		foreign := env.addForeignWorkspace(t)
		_, err := env.call(
			t,
			"usage",
			"sessions/usage",
			map[string]string{"workspace_id": foreign.WorkspaceID, "session_id": sess.ID},
		)
		assertRPCErrorCode(t, err, HostAPINotFoundCode)
	})
	t.Run("Should deny missing capability", func(t *testing.T) {
		_, err := env.call(t, "denied", "sessions/usage", params)
		assertCapabilityDenied(t, err, "sessions/usage")
	})
}
