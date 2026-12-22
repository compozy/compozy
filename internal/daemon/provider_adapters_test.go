package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/acpadapter"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	toolspkg "github.com/compozy/compozy/internal/tools"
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

	t.Run("Should serve the native tools with the state of the service", func(t *testing.T) {
		t.Parallel()
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			ProviderAdapters: service,
			Config: compozyconfig.Config{
				Providers: map[string]compozyconfig.ProviderConfig{"codex": {Command: "codex-acp"}},
			},
		}}
		call := func(id toolspkg.ToolID, input string) (toolspkg.ToolResult, error) {
			req := toolspkg.CallRequest{ToolID: id, Input: json.RawMessage(input)}
			return native.providerAdapterToolBindings()[id].call(t.Context(), toolspkg.Scope{}, req)
		}
		result, err := call(toolspkg.ToolIDProviderAdapterStatus, `{"provider_id":"claude"}`)
		if err != nil {
			t.Fatalf("status error = %v", err)
		}
		var payload contract.ProviderAdapterResponse
		if err := json.Unmarshal(result.Structured, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Provider != "claude" || payload.Adapter.State != contract.ProviderAdapterStateNotInstalled {
			t.Fatalf("status = %+v, want an adapter that is not installed", payload)
		}
		for input, want := range map[string]error{
			`{"provider_id":"claude","action":"rollback"}`: toolspkg.ErrToolConflict,
			`{"provider_id":"codex","action":"update"}`:    toolspkg.ErrToolConflict,
			`{"provider_id":"claude","action":"remove"}`:   toolspkg.ErrToolInvalidInput,
			`{"provider_id":"absent","action":"update"}`:   toolspkg.ErrToolInvalidInput,
		} {
			if _, err := call(toolspkg.ToolIDProviderAdapterManage, input); !errors.Is(err, want) {
				t.Errorf("manage(%s) error = %v, want %v", input, err, want)
			}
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
