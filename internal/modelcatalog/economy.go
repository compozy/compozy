package modelcatalog

import "math"

func canUseEconomy(m *Model) bool {
	return m.AvailabilityState == AvailabilityStateAvailableLive && m.Available != nil && *m.Available &&
		!m.Stale && !m.Deprecated && !m.Hidden && m.CostInputPerMillion != nil
}

// EconomyModel returns a lower input price only for an available model in the same provider account.
func EconomyModel(models []Model, provider, current string) string {
	var candidates []string
	switch provider {
	case liveSourcesClaudeKey:
		candidates = []string{"claude-haiku-5-5", "claude-haiku-4-5-20251001", "claude-haiku-4-5"}
	case "codex", "openai":
		candidates = []string{"gpt-5.6-luna", "gpt-5.6-terra", "gpt-5.4-mini", "gpt-5-mini"}
	case "gemini":
		candidates = []string{"gemini-3.8-flash", "gemini-3-flash-preview", "gemini-2.5-flash"}
	default:
		return ""
	}
	var price float64
	for i := range models {
		m := &models[i]
		if m.ProviderID == provider && m.ModelID == current && m.CostInputPerMillion != nil {
			price = *m.CostInputPerMillion
			break
		}
	}
	if price <= 0 || math.IsInf(price, 0) || math.IsNaN(price) {
		return ""
	}
	var best string
	for _, id := range candidates {
		for i := range models {
			m := &models[i]
			if m.ProviderID != provider || m.ModelID != id || id == current ||
				!canUseEconomy(m) {
				continue
			}
			if cost := *m.CostInputPerMillion; cost >= 0 && cost < price {
				best, price = id, cost
			}
		}
	}
	return best
}
