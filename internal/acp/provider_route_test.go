package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/testutil"
)

type stubProviderRouteSource struct {
	route  ProviderRoute
	err    error
	owners map[string]string
}

func (s stubProviderRouteSource) Route(_ context.Context, _ string) (ProviderRoute, error) {
	return s.route, s.err
}

func (s stubProviderRouteSource) ModelOwners() map[string]string {
	return s.owners
}

func TestProviderProxyRouteHandshakeAndPrivacy(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should send providers/set after initialize and before session/new without leaking headers",
		func(t *testing.T) {
			t.Parallel()
			const secretHeader = "sk-proxy-secret-canary-ut011"
			var logs bytes.Buffer
			driver := New(
				WithLogger(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))),
			)
			traceFile := filepath.Join(t.TempDir(), "order.txt")
			route := NewProviderRoute(
				"route-id-claude",
				"main",
				"anthropic",
				"http://127.0.0.1:8317",
				map[string]string{"X-Api-Key": secretHeader},
			)

			proc := startHelperProcess(t, driver, "provider_proxy_ok", traceFile, StartOpts{
				ProviderRoute: route,
			})
			defer stopProcess(t, driver, proc)

			if proc.ProviderRouteIdentity() != "route-id-claude" {
				t.Fatalf("ProviderRouteIdentity() = %q, want %q", proc.ProviderRouteIdentity(), "route-id-claude")
			}
			if !proc.CapsSnapshot().SupportsProviders {
				t.Fatal("CapsSnapshot().SupportsProviders = false, want true")
			}

			raw, err := os.ReadFile(traceFile)
			if err != nil {
				t.Fatalf("ReadFile(traceFile) error = %v", err)
			}
			lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
			if len(lines) < 3 {
				t.Fatalf("expected >= 3 handshake lines, got %q", lines)
			}
			if lines[0] != "initialize" ||
				lines[1] != "providers/set|main|anthropic|http://127.0.0.1:8317|1" ||
				lines[2] != "session/new" {
				t.Fatalf("unexpected handshake order: %#v", lines)
			}

			// Verify route formatting, logging, JSON, and driver logs never expose secret headers.
			encoded, err := json.Marshal(route)
			if err != nil {
				t.Fatalf("json.Marshal(route) error = %v", err)
			}
			for surface, output := range map[string]string{
				"driver_logs": logs.String(),
				"format_v":    fmt.Sprintf("%v", route),
				"format_plus": fmt.Sprintf("%+v", route),
				"json":        string(encoded),
			} {
				if strings.Contains(output, secretHeader) {
					t.Fatalf("secret header leaked into %s", surface)
				}
			}
		},
	)

	t.Run("Should fail with provider_proxy_agent_unsupported when capability is absent", func(t *testing.T) {
		t.Parallel()
		driver := New()
		traceFile := filepath.Join(t.TempDir(), "order.txt")
		route := NewProviderRoute(
			"route-id-codex",
			"openai",
			"openai",
			"http://127.0.0.1:8317/v1",
			map[string]string{"Authorization": "Bearer sk-proxy-secret-ut012-cap"},
		)
		_, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:           "codex",
			ModelFilterProvider: "codex",
			Command:             helperCommand(t),
			Cwd:                 t.TempDir(),
			Env:                 helperEnv("provider_proxy_unsupported", traceFile),
			ProviderRoute:       route,
		})
		if err == nil {
			t.Fatal("Start() succeeded, want provider_proxy_agent_unsupported error")
		}
		if !errors.Is(err, ErrProviderProxyAgentUnsupported) {
			t.Fatalf("Start() error = %v, want ErrProviderProxyAgentUnsupported", err)
		}
		structured, ok := errors.AsType[*diagnostics.StructuredError](err)
		if !ok || structured.Item.Code != CodeProviderProxyAgentUnsupported {
			t.Fatalf("structured diagnostic = %+v, want %s", structured, CodeProviderProxyAgentUnsupported)
		}
		if !strings.Contains(structured.Item.Message, "This codex adapter cannot use a provider proxy.") {
			t.Fatalf("message = %q", structured.Item.Message)
		}
		if structured.Item.SuggestedCommand != "compozy provider adapter update codex" {
			t.Fatalf("suggested_command = %q", structured.Item.SuggestedCommand)
		}
		raw, readErr := os.ReadFile(traceFile)
		if readErr != nil {
			t.Fatalf("ReadFile(traceFile) error = %v", readErr)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if !slices.Equal(lines, []string{"initialize"}) {
			t.Fatalf("trace lines = %#v, want [initialize]", lines)
		}
	})

	t.Run(
		"Should fail with provider_proxy_agent_unsupported and redact headers when providers/set is refused",
		func(t *testing.T) {
			t.Parallel()
			const secretToken = "sk-proxy-secret-ut012-refused"
			driver := New()
			traceFile := filepath.Join(t.TempDir(), "order.txt")
			route := NewProviderRoute(
				"route-id-codex",
				"openai",
				"openai",
				"http://127.0.0.1:8317/v1",
				map[string]string{"Authorization": "Bearer " + secretToken},
			)
			_, err := driver.Start(testutil.Context(t), StartOpts{
				AgentName:           "codex",
				ModelFilterProvider: "codex",
				Command:             helperCommand(t),
				Cwd:                 t.TempDir(),
				Env:                 helperEnv("provider_proxy_refused", traceFile),
				ProviderRoute:       route,
			})
			if err == nil {
				t.Fatal("Start() succeeded, want provider_proxy_agent_unsupported error")
			}
			if strings.Contains(err.Error(), secretToken) {
				t.Fatal("refused providers/set error leaked Authorization header")
			}
			if !errors.Is(err, ErrProviderProxyAgentUnsupported) {
				t.Fatalf("Start() error = %v, want ErrProviderProxyAgentUnsupported", err)
			}
		},
	)
}

func TestProviderProxyCodexModelFilteringAndAuthSkip(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should filter non-OpenAI Codex models while keeping unknown owners and active selection",
		func(t *testing.T) {
			t.Parallel()
			driver := New()
			traceFile := filepath.Join(t.TempDir(), "order.txt")
			route := NewProviderRoute(
				"route-id-codex",
				"openai",
				"openai",
				"http://127.0.0.1:8317/v1",
				map[string]string{"Authorization": "Bearer sk-proxy-secret-ut013"},
			)
			owners := map[string]string{
				"gpt-5.4":           "openai",
				"claude-sonnet-4-6": "anthropic",
				"claude-opus-4-6":   "anthropic",
			}
			proc := startHelperProcess(t, driver, "provider_proxy_codex_models", traceFile, StartOpts{
				ModelFilterProvider: "codex",
				ProviderRoute:       route,
				ModelOwners:         owners,
			})
			defer stopProcess(t, driver, proc)

			modelOpt, ok := ModelConfigOption(proc.CapsSnapshot().ConfigOptions)
			if !ok {
				t.Fatal("missing model config option")
			}
			ids := make([]string, 0, len(modelOpt.Values))
			for _, v := range modelOpt.Values {
				ids = append(ids, v.Value)
			}
			// Keeps openai model, unknown-owner model, and the currently selected model even if non-OpenAI;
			// drops unselected non-OpenAI model (claude-opus-4-6).
			for _, want := range []string{"gpt-5.4", "claude-sonnet-4-6", "custom-unknown-model"} {
				if !slices.Contains(ids, want) {
					t.Fatalf("filtered model ids = %v, missing %q", ids, want)
				}
			}
			if slices.Contains(ids, "claude-opus-4-6") {
				t.Fatalf("filtered model ids = %v, should drop unselected anthropic model", ids)
			}
		},
	)

	t.Run("Should skip ACP authentication probe for routed providers", func(t *testing.T) {
		t.Parallel()
		route := NewProviderRoute("route-id", "main", "anthropic", "http://127.0.0.1:8317", nil)
		// Command is intentionally invalid: ProbeAuthentication must return before launching any subprocess.
		err := ProbeAuthentication(testutil.Context(t), SessionInspectionRequest{
			AgentName:           "claude",
			ProviderName:        "claude",
			Command:             "/nonexistent/binary/must/not/run",
			Cwd:                 t.TempDir(),
			ProviderRouteSource: stubProviderRouteSource{route: route},
		})
		if err != nil {
			t.Fatalf("ProbeAuthentication(routed) error = %v, want nil", err)
		}
	})

	t.Run("Should propagate proxy route error in ProbeAuthentication without running direct probe", func(t *testing.T) {
		t.Parallel()
		wantErr := errors.New("provider proxy unreachable")
		err := ProbeAuthentication(testutil.Context(t), SessionInspectionRequest{
			AgentName:           "claude",
			ProviderName:        "claude",
			Command:             "/nonexistent/binary/must/not/run",
			Cwd:                 t.TempDir(),
			ProviderRouteSource: stubProviderRouteSource{err: wantErr},
		})
		if !errors.Is(err, wantErr) {
			t.Fatalf("ProbeAuthentication(proxy err) = %v, want %v", err, wantErr)
		}
	})
}
