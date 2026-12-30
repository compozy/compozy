package daemon

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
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

func TestRoutineSuggestionCooldown(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	failure := errors.New("provider offline")
	done, retry := [2]string{"profile-a", "workspace"}, [2]string{"profile-b", "workspace"}
	t.Run("Should retry an unsupported workspace without reporting a sweep failure", func(t *testing.T) {
		t.Parallel()
		cooldowns := routineCooldowns{}
		policy := fmt.Errorf("confirm routine: %w", acp.ErrNativeAgyToolPolicyUnsupported)
		if err := cooldowns.record(retry, now, policy); err != nil {
			t.Fatalf("unexpected sweep error: %v", err)
		}
		if got := cooldowns.next(now, nil); !got.Equal(now.Add(time.Hour)) {
			t.Fatalf("next sweep = %v", got)
		}
		if err := cooldowns.record(done, now, failure); !errors.Is(err, failure) {
			t.Fatalf("other workspace error = %v", err)
		}
	})
	cooldowns := routineCooldowns{done: routineNextAttempt(now, nil), retry: routineNextAttempt(now, failure)}
	next := cooldowns.next(now, failure)
	if !next.Equal(now.Add(time.Hour)) {
		t.Fatalf("first retry = %v", next)
	}
	cooldowns.expire(next)
	if len(cooldowns) != 1 || !cooldowns[done].Equal(now.Add(24*time.Hour)) {
		t.Fatalf("unexpected retries across profiles: %v", cooldowns)
	}
	cooldowns[retry] = routineNextAttempt(next, nil)
	if got := cooldowns.next(next, nil); !got.Equal(now.Add(24 * time.Hour)) {
		t.Fatalf("retry delayed a successful workspace until %v", got)
	}
}
