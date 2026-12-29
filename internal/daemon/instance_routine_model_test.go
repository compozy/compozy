package daemon

import (
	"testing"

	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
)

func TestRoutineModelProjection(t *testing.T) {
	t.Parallel()
	main := config.ResolvedAgent{Provider: "codex", Model: "regular"}
	regular := modelcatalog.Model{ProviderID: main.Provider, ModelID: main.Model, CostInputPerMillion: new(10.0)}
	mini := modelcatalog.Model{
		ProviderID:          main.Provider,
		ModelID:             "gpt-5-mini",
		DisplayName:         "Mini",
		Available:           new(true),
		AvailabilityState:   modelcatalog.AvailabilityStateAvailableLive,
		CostInputPerMillion: new(1.0),
	}
	s := backgroundmodel.Selection{
		Provider: main.Provider,
		Model:    main.Model,
		Role:     config.RoleConfig{Enabled: true},
		Catalog:  []modelcatalog.Model{regular, mini},
	}
	got := describeRoutineModel(s, main)
	if got.Model != "Mini" || got.SavingPercent == nil || *got.SavingPercent != 90 || got.UsesAgentModel {
		t.Fatalf("economy: %+v", got)
	}
	s.Catalog = s.Catalog[:1]
	if got := describeRoutineModel(s, main); !got.UsesAgentModel || got.SavingPercent != nil {
		t.Fatalf("removed: %+v", got)
	}
	s.TriageModel = "custom"
	if got := describeRoutineModel(s, main); got.Model != "custom" || got.SavingPercent != nil {
		t.Fatalf("no price: %+v", got)
	}
}
