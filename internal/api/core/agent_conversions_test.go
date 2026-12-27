package core_test

import (
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestConfigProfileReadAgreesWithAgentEffectiveRuntime(t *testing.T) {
	t.Parallel()

	// Invariant: `config get --scope profile` and `agent info` answer from the same profile
	// layer, so the preset an operator reads is the runtime an agent actually resolves.
	// Owner: API agent runtime projection; canonical suite: agent_conversions_test.go.
	t.Run("Should agree on the effective runtime for the same profile", func(t *testing.T) {
		t.Parallel()

		fixture := newProfileRuntimeFixture(t, "pv1")
		profileConfig, err := compozyconfig.LoadForHome(
			fixture.HomePaths, compozyconfig.WithProfile("pv1"),
		)
		if err != nil {
			t.Fatalf("LoadForHome(profile pv1) error = %v", err)
		}
		activeConfig, err := fixture.Settings.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
		}
		entry := core.AgentCatalogEntry{
			Def:    profileRuntimeAgents()[0],
			Origin: contract.AgentOriginGlobal,
		}
		fromConfigGet := core.AgentPayloadFromEntryWithConfig(&entry, &profileConfig)
		fromAgentInfo := core.AgentPayloadFromEntryWithConfig(&entry, &activeConfig)
		if fromConfigGet.EffectiveRuntime == nil || fromAgentInfo.EffectiveRuntime == nil {
			t.Fatalf(
				"EffectiveRuntime = (config get %v, agent info %v), want both projections",
				fromConfigGet.EffectiveRuntime, fromAgentInfo.EffectiveRuntime,
			)
		}
		if got, want := fromConfigGet.EffectiveRuntime.Model, "PROFILE-MODEL"; got != want {
			t.Fatalf("config get model = %q, want the profile preset %q", got, want)
		}
		if fromAgentInfo.EffectiveRuntime.Model != fromConfigGet.EffectiveRuntime.Model {
			t.Fatalf(
				"agent info model = %q, want the config get value %q",
				fromAgentInfo.EffectiveRuntime.Model, fromConfigGet.EffectiveRuntime.Model,
			)
		}
		if fromAgentInfo.EffectiveRuntime.Sources.Model != contract.AgentRuntimeValueSourceConfigOverride {
			t.Fatalf(
				"agent info model source = %q, want config_override",
				fromAgentInfo.EffectiveRuntime.Sources.Model,
			)
		}
	})
}
