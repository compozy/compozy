package backgroundmodel

import (
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
)

func TestSelect(t *testing.T) {
	t.Parallel()
	const regular, mini = "gpt-5", "gpt-5-mini"
	base := modelcatalog.Model{ProviderID: "codex", ModelID: regular, CostInputPerMillion: new(4.0)}
	live := modelcatalog.Model{ProviderID: "codex", ModelID: mini, CostInputPerMillion: new(1.0),
		Available: new(true), AvailabilityState: modelcatalog.AvailabilityStateAvailableLive}
	for _, tc := range []struct {
		name   string
		change func(*Selection)
		want   Choice
	}{
		{"Should use the role before the triage setting", func(s *Selection) {
			s.Role.Model, s.TriageModel = "explicit", "triage"
		}, Choice{Provider: "codex", Model: "explicit"}},
		{"Should preserve an explicit vendor", func(s *Selection) {
			s.Role.Provider, s.Role.Model, s.Role.ReasoningEffort = "claude", "chosen", "low"
		}, Choice{Provider: "claude", Model: "chosen", ReasoningEffort: "low"}},
		{"Should use the triage setting before an economy model", func(s *Selection) {
			s.TriageModel = "triage"
		}, Choice{Provider: "codex", Model: "triage"}},
		{"Should use a cheaper live model", func(*Selection) {}, Choice{Provider: "codex", Model: mini, Economy: true}},
		{"Should keep the agent model without a price", func(s *Selection) { s.Catalog[0].CostInputPerMillion = nil }, Choice{}},
		{"Should reject a model without a price", func(s *Selection) { s.Catalog[1].CostInputPerMillion = nil }, Choice{}},
		{"Should skip a missing model", func(s *Selection) { s.Catalog = s.Catalog[:1] }, Choice{}},
		{"Should reject a different vendor", func(s *Selection) { s.Catalog[1].ProviderID = "openai" }, Choice{}},
		{"Should reject an unavailable model", func(s *Selection) { s.Catalog[1].Available = new(false) }, Choice{}},
		{"Should reject stale availability", func(s *Selection) { s.Catalog[1].Stale = true }, Choice{}},
		{"Should reject an offline model", func(s *Selection) {
			s.Catalog[1].AvailabilityState = modelcatalog.AvailabilityStateUnknown
		}, Choice{}},
		{"Should reject a higher price", func(s *Selection) { s.Catalog[1].CostInputPerMillion = new(5.0) }, Choice{}},
		{"Should reject equal prices", func(s *Selection) { s.Catalog[1].CostInputPerMillion = new(4.0) }, Choice{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := Selection{Role: config.RoleConfig{Enabled: true}, Provider: "codex", Model: regular,
				Catalog: []modelcatalog.Model{base, live}}
			tc.change(&s)
			want := tc.want
			if want == (Choice{}) {
				want = Choice{Provider: "codex", Model: regular}
			}
			if got, err := Select(s); err != nil || got != want {
				t.Fatalf("Select() = %+v, %v, want %+v", got, err, want)
			}
		})
	}
	t.Run("Should reject a disabled role", func(t *testing.T) {
		t.Parallel()
		if _, err := Select(Selection{}); !errors.Is(err, ErrDisabled) {
			t.Fatalf("Select() error = %v", err)
		}
	})
}
