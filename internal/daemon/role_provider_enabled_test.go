package daemon

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestRoleDisabledProviderRoutes(t *testing.T) {
	t.Parallel()

	defaultAgents := roleAgentResolverStub{
		agents: map[string]compozyconfig.AgentDef{
			"my-titler": {Name: "my-titler", Prompt: "title"},
		},
	}

	disabledRoleConfig := func(t *testing.T, disabled ...string) compozyconfig.Config {
		t.Helper()
		cfg := roleResolverConfig()
		cfg.Roles.AutoTitle.Enabled = true
		cfg.Roles.AutoTitle.Agent = "my-titler"
		cfg.Roles.AutoTitle.Provider = "codex"
		cfg.Roles.AutoTitle.FallbackChain = []compozyconfig.RoleFallback{
			{Provider: "gemini"},
			{Provider: "claude"},
		}
		providers := compozyconfig.CloneProviderConfigs(cfg.Providers)
		for _, name := range disabled {
			provider := providers[name]
			provider.Enabled = new(false)
			providers[name] = provider
		}
		cfg.Providers = providers
		return cfg
	}

	t.Run("Should use the first enabled fallback when the primary provider is disabled", func(t *testing.T) {
		t.Parallel()
		cfg := disabledRoleConfig(t, "codex", "gemini")
		resolved, err := newRoleResolver(&cfg, nil, defaultAgents).Resolve(
			t.Context(),
			"",
			compozyconfig.RoleAutoTitle,
		)
		if err != nil {
			t.Fatalf("Resolve(auto_title) error = %v", err)
		}
		if !resolved.PrimaryDisabled || len(resolved.Fallbacks) != 1 || resolved.Fallbacks[0].Provider != "claude" {
			t.Fatalf("Resolve(auto_title) = primary_disabled %v fallbacks %#v, want only claude",
				resolved.PrimaryDisabled, resolved.Fallbacks)
		}
		var attempts []string
		result, err := resolved.invokeRoleWithFallback(t.Context(), roleInvocationCorrelation{}, func(
			_ context.Context,
			route roleAttemptRoute,
		) (string, bool, error) {
			attempts = append(attempts, route.Provider)
			return "accepted", true, nil
		})
		if err != nil || result != "accepted" {
			t.Fatalf("invokeRoleWithFallback() = %q, %v, want accepted", result, err)
		}
		if want := []string{"claude"}; !reflect.DeepEqual(attempts, want) {
			t.Fatalf("attempts = %#v, want %#v", attempts, want)
		}
	})

	t.Run("Should fall back when a disabled primary could not resolve its runtime", func(t *testing.T) {
		t.Parallel()
		cfg := disabledRoleConfig(t, "gemini")
		cfg.Roles.AutoTitle.Provider = "custom-pi"
		cfg.Providers["custom-pi"] = compozyconfig.ProviderConfig{
			Command: "pi-acp",
			Harness: compozyconfig.ProviderHarnessPiACP,
			Enabled: new(false),
		}
		resolved, err := newRoleResolver(&cfg, nil, defaultAgents).Resolve(
			t.Context(),
			"",
			compozyconfig.RoleAutoTitle,
		)
		if err != nil {
			t.Fatalf("Resolve(auto_title) error = %v, want the claude fallback", err)
		}
		if !resolved.PrimaryDisabled || len(resolved.Fallbacks) != 1 || resolved.Fallbacks[0].Provider != "claude" {
			t.Fatalf("Resolve(auto_title) = primary_disabled %v fallbacks %#v, want only claude",
				resolved.PrimaryDisabled, resolved.Fallbacks)
		}
	})

	t.Run("Should report provider_disabled when every role route is disabled", func(t *testing.T) {
		t.Parallel()
		cfg := disabledRoleConfig(t, "codex", "gemini", "claude")
		resolver := newRoleResolver(&cfg, nil, defaultAgents)
		_, err := resolver.Resolve(t.Context(), "", compozyconfig.RoleAutoTitle)
		resolutionErr, ok := errors.AsType[*RoleResolutionError](err)
		if !ok || resolutionErr.Code != contract.CodeProviderDisabled ||
			!errors.Is(err, compozyconfig.ErrProviderDisabled) {
			t.Fatalf("Resolve(auto_title) error = %v, want provider_disabled role resolution error", err)
		}
		status, err := resolver.RoleStatus(t.Context(), "", string(compozyconfig.RoleAutoTitle))
		if err != nil {
			t.Fatalf("RoleStatus(auto_title) error = %v", err)
		}
		if len(status.Diagnostics) != 1 || status.Diagnostics[0].Code != contract.CodeProviderDisabled {
			t.Fatalf("RoleStatus(auto_title).Diagnostics = %#v, want one provider_disabled", status.Diagnostics)
		}
	})

	t.Run("Should keep role status diagnostics empty while a fallback stays enabled", func(t *testing.T) {
		t.Parallel()
		cfg := disabledRoleConfig(t, "codex", "gemini")
		status, err := newRoleResolver(
			&cfg,
			nil,
			defaultAgents,
		).RoleStatus(t.Context(), "", string(compozyconfig.RoleAutoTitle))
		if err != nil {
			t.Fatalf("RoleStatus(auto_title) error = %v", err)
		}
		if len(status.Diagnostics) != 0 {
			t.Fatalf("RoleStatus(auto_title).Diagnostics = %#v, want none", status.Diagnostics)
		}
	})

	t.Run("Should report provider_disabled for a primary inherited from the role agent", func(t *testing.T) {
		t.Parallel()
		cfg := disabledRoleConfig(t, "codex")
		cfg.Roles.AutoTitle.Provider = ""
		cfg.Roles.AutoTitle.FallbackChain = nil
		cfg.Roles.AutoTitle.Agent = "my-curator"
		resolver := newRoleResolver(&cfg, nil, roleAgentResolverStub{
			agents: map[string]compozyconfig.AgentDef{
				"my-curator": {Name: "my-curator", Provider: "codex", Prompt: "curate"},
			},
		})
		status, err := resolver.RoleStatus(t.Context(), "", string(compozyconfig.RoleAutoTitle))
		if err != nil {
			t.Fatalf("RoleStatus(auto_title) error = %v", err)
		}
		if len(status.Diagnostics) != 1 || status.Diagnostics[0].Code != contract.CodeProviderDisabled {
			t.Fatalf("RoleStatus(auto_title).Diagnostics = %#v, want one provider_disabled", status.Diagnostics)
		}
		_, err = resolver.Resolve(t.Context(), "", compozyconfig.RoleAutoTitle)
		if !errors.Is(err, compozyconfig.ErrProviderDisabled) {
			t.Fatalf("Resolve(auto_title) error = %v, want the same role unavailable at invocation", err)
		}
	})
}
