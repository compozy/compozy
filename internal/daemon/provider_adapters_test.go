package daemon

import (
	"context"
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/acpadapter"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

// Owner: daemon composition. The adapter store decides, and this layer only maps it.
func TestProviderAdapterService(t *testing.T) {
	t.Parallel()

	manager, err := acpadapter.New(acpadapter.Options{
		Root: t.TempDir(), AutoUpdate: true,
		Handshake: func(context.Context, acpadapter.Launch) error { return nil },
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	service := &providerAdapterService{Manager: manager, release: func() {}}
	claude := compozyconfig.BuiltinProviders()["claude"]

	t.Run("Should describe the adapter of a built-in provider", func(t *testing.T) {
		t.Parallel()
		payload := service.ProviderAdapter(claude)
		if payload == nil {
			t.Fatal("ProviderAdapter() = nil, want a managed adapter")
		}
		if payload.State != contract.ProviderAdapterStateNotInstalled || payload.BaselineVersion == "" ||
			!payload.AutoUpdate || !payload.CanUpdate || payload.CanRollBack || payload.LastCheckAt != nil {
			t.Fatalf("ProviderAdapter() = %+v, want an adapter that is not installed", payload)
		}
	})

	t.Run("Should describe no adapter for a custom command", func(t *testing.T) {
		t.Parallel()
		custom := claude
		custom.Command = "claude-agent-acp"
		if payload := service.ProviderAdapter(custom); payload != nil {
			t.Fatalf("ProviderAdapter() = %+v, want nil", payload)
		}
	})

	t.Run("Should report a rollback without a previous version as a conflict", func(t *testing.T) {
		t.Parallel()
		if err := service.RollbackProviderAdapter(claude); !errors.Is(err, core.ErrProviderAdapterConflict) {
			t.Fatalf("RollbackProviderAdapter() error = %v, want a conflict", err)
		}
	})

	t.Run("Should prepare the adapter of the default provider", func(t *testing.T) {
		t.Parallel()
		for provider, want := range map[string]string{"": "", "claude": "claude-agent-acp", "opencode": ""} {
			daemon := &Daemon{config: compozyconfig.Config{Defaults: compozyconfig.DefaultsConfig{Provider: provider}}}
			if got := daemon.defaultProviderAdapter(); got != want {
				t.Errorf("defaultProviderAdapter(%q) = %q, want %q", provider, got, want)
			}
		}
	})
}
