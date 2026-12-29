package spec

import "testing"

func TestAgentInstanceDailyBudgetUpdateSchema(t *testing.T) {
	t.Run("Should accept exactly one instance mutation with nonnegative optional caps", func(t *testing.T) {
		t.Parallel()
		document := sharedSpecDocument(t)
		schema := document.Components.Schemas["AgentInstanceUpdateRequest"].Value
		for _, tc := range []struct {
			name  string
			body  map[string]any
			valid bool
		}{
			{name: "monthly USD", body: map[string]any{"monthly_budget": map[string]any{"usd": 20.0}}, valid: true},
			{name: "monthly zero", body: map[string]any{"monthly_budget": map[string]any{"tokens": 0.0}}, valid: true},
			{name: "monthly negative", body: map[string]any{"monthly_budget": map[string]any{"tokens": -1.0}}},
			{name: "monthly typo", body: map[string]any{"monthly_budget": map[string]any{"token": 1.0}}},
			{name: "two budgets", body: map[string]any{"monthly_budget": map[string]any{}, "daily_budget": map[string]any{}}},
			{name: "checks only", body: map[string]any{"checks_enabled": false}, valid: true},
			{name: "disable follow-ups", body: map[string]any{"follow_ups_enabled": false}, valid: true},
			{name: "enable automatic memory", body: map[string]any{"auto_memory_enabled": true}, valid: true},
			{name: "both switches", body: map[string]any{"follow_ups_enabled": false, "auto_memory_enabled": false}},
			{name: "switch with budget", body: map[string]any{"follow_ups_enabled": false, "daily_budget": map[string]any{}}},
			{name: "clear", body: map[string]any{"daily_budget": map[string]any{}}, valid: true},
			{name: "zero", body: map[string]any{"daily_budget": map[string]any{"tokens": float64(0), "usd": nil}}, valid: true},
			{name: "null counterpart", body: map[string]any{"checks_enabled": nil, "daily_budget": map[string]any{}}, valid: true},
			{name: "missing", body: map[string]any{}},
			{name: "both", body: map[string]any{"checks_enabled": true, "daily_budget": map[string]any{}}},
			{name: "only null", body: map[string]any{"daily_budget": nil}},
			{name: "negative", body: map[string]any{"daily_budget": map[string]any{"usd": float64(-1)}}},
			{name: "typo", body: map[string]any{"daily_budget": map[string]any{"token": float64(1)}}},
			{name: "misplaced cap", body: map[string]any{"daily_budget": map[string]any{}, "usd": float64(1.25)}},
		} {
			if err := schema.VisitJSON(tc.body); (err == nil) != tc.valid {
				t.Errorf("%s error=%v, want valid=%t", tc.name, err, tc.valid)
			}
		}
	})
}
