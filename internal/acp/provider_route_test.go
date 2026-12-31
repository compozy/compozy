package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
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
			route := newTestBoundProviderRoute(
				"route-id-claude",
				"main",
				"anthropic",
				"http://127.0.0.1:8317",
				map[string]string{"X-Api-Key": secretHeader},
			)

			proc := startHelperProcess(t, driver, "provider_proxy_ok", traceFile, StartOpts{
				ProviderRouting: &StartProviderRouting{Route: route},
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
		route := newTestBoundProviderRoute(
			"route-id-codex",
			"openai",
			"openai",
			"http://127.0.0.1:8317/v1",
			map[string]string{"Authorization": "Bearer sk-proxy-secret-ut012-cap"},
		)
		_, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName: "codex",
			Command:   helperCommand(t),
			Cwd:       t.TempDir(),
			Env:       helperEnv("provider_proxy_unsupported", traceFile),
			ProviderRouting: &StartProviderRouting{
				Route:               route,
				ModelFilterProvider: "codex",
			},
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
			route := newTestBoundProviderRoute(
				"route-id-codex",
				"openai",
				"openai",
				"http://127.0.0.1:8317/v1",
				map[string]string{"Authorization": "Bearer " + secretToken},
			)
			_, err := driver.Start(testutil.Context(t), StartOpts{
				AgentName: "codex",
				Command:   helperCommand(t),
				Cwd:       t.TempDir(),
				Env:       helperEnv("provider_proxy_refused", traceFile),
				ProviderRouting: &StartProviderRouting{
					Route:               route,
					ModelFilterProvider: "codex",
				},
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
			route := newTestBoundProviderRoute(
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
				ProviderRouting: &StartProviderRouting{
					Route:               route,
					ModelOwners:         owners,
					ModelFilterProvider: "codex",
				},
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
		route := newTestBoundProviderRoute("route-id", "main", "anthropic", "http://127.0.0.1:8317", nil)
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

type stubLaunchProviderRoute struct {
	id      string
	prepare func(ctx context.Context, command string, args []string, env []string) (LaunchRoutePreparation, error)
}

func (s *stubLaunchProviderRoute) Identity() string { return s.id }

func (s *stubLaunchProviderRoute) SetRequest() acpsdk.UnstableSetProviderRequest {
	return acpsdk.UnstableSetProviderRequest{}
}

func (s *stubLaunchProviderRoute) PrepareLaunch(
	ctx context.Context,
	command string,
	args []string,
	env []string,
) (LaunchRoutePreparation, error) {
	return s.prepare(ctx, command, args, env)
}

func TestLaunchProviderRouteLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should skip providers/set apply prepared launch and release token on exit", func(t *testing.T) {
		t.Parallel()
		const bridgeToken = "bridge-ephemeral-token-acp-test"
		var released atomic.Bool
		var prepared atomic.Bool
		driver := New()
		traceFile := filepath.Join(t.TempDir(), "order.txt")
		route := &stubLaunchProviderRoute{
			id: "route-id-agy",
			prepare: func(_ context.Context, _ string, args []string, env []string) (LaunchRoutePreparation, error) {
				prepared.Store(true)
				return LaunchRoutePreparation{
					Args:    args,
					Env:     append(slices.Clone(env), "AGY_LLM_GATEWAY_API_KEY="+bridgeToken),
					Secrets: []string{bridgeToken},
					Release: func() { released.Store(true) },
				}, nil
			},
		}

		// Helper scenario provider_proxy_unsupported does not advertise providers capability;
		// LaunchProviderRoute must succeed without sending providers/set.
		proc := startHelperProcess(t, driver, "provider_proxy_unsupported", traceFile, StartOpts{
			ProviderRouting: &StartProviderRouting{Route: route},
		})
		t.Cleanup(func() { stopProcess(t, driver, proc) })
		if !prepared.Load() {
			t.Fatal("PrepareLaunch was not called")
		}
		if proc.ProviderRouteIdentity() != "route-id-agy" {
			t.Fatalf("ProviderRouteIdentity() = %q, want route-id-agy", proc.ProviderRouteIdentity())
		}
		if released.Load() {
			t.Fatal("Release called while process is still running")
		}
		if scrubbed := proc.redactProviderRouteSecrets(
			"stderr leaked " + bridgeToken,
		); strings.Contains(
			scrubbed,
			bridgeToken,
		) {
			t.Fatal("bridge token was not scrubbed from stderr")
		}

		stopProcess(t, driver, proc)
		if !released.Load() {
			t.Fatal("Release was not called when process exited")
		}
		raw, err := os.ReadFile(traceFile)
		if err != nil {
			t.Fatalf("ReadFile(traceFile) error = %v", err)
		}
		if strings.Contains(string(raw), "providers/set") {
			t.Fatalf("LaunchProviderRoute unexpectedly sent providers/set: %q", string(raw))
		}
	})

	t.Run("Should release token and scrub secrets when launcher fails", func(t *testing.T) {
		t.Parallel()
		const bridgeToken = "bridge-ephemeral-token-fail-launch"
		var prepared atomic.Int32
		var releases atomic.Int32
		preStarter := &recordingProviderPreStarter{}
		launcher := &recordingLauncher{err: errors.New("boom with " + bridgeToken)}
		driver := New(WithProviderPreStarter(preStarter))
		route := &stubLaunchProviderRoute{
			id: "route-id-agy",
			prepare: func(_ context.Context, _ string, args []string, env []string) (LaunchRoutePreparation, error) {
				prepared.Add(1)
				return LaunchRoutePreparation{
					Args:    args,
					Env:     env,
					Secrets: []string{bridgeToken},
					Release: func() { releases.Add(1) },
				}, nil
			},
		}
		_, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:       "agy",
			ProviderName:    "agy",
			Command:         "agy acp",
			Cwd:             t.TempDir(),
			Permissions:     compozyconfig.PermissionModeApproveAll,
			Launcher:        launcher,
			ProviderRouting: &StartProviderRouting{Route: route},
		})
		if err == nil {
			t.Fatal("Start() succeeded, want launcher failure")
		}
		if strings.Contains(err.Error(), bridgeToken) {
			t.Fatal("launch error leaked bridge token")
		}
		if preStarter.calls != 1 {
			t.Fatalf("PreStart calls = %d, want 1", preStarter.calls)
		}
		if got := prepared.Load(); got != 1 {
			t.Fatalf("PrepareLaunch calls = %d, want 1", got)
		}
		if _, launched := launcher.lastSpec(); !launched {
			t.Fatal("launcher.Launch was not called")
		}
		if !strings.Contains(err.Error(), "boom with [redacted]") {
			t.Fatalf("Start() error = %v, want redacted launcher failure", err)
		}
		if got := releases.Load(); got != 1 {
			t.Fatalf("Release calls = %d, want 1", got)
		}
	})

	t.Run("Should still enforce native agy approve-all policy before preparing bridge launch", func(t *testing.T) {
		t.Parallel()
		var prepared atomic.Bool
		launcher := &recordingLauncher{err: errors.New("launcher must not run")}
		driver := New(WithProviderPreStarter(&recordingProviderPreStarter{}))
		route := &stubLaunchProviderRoute{
			id: "route-id-agy",
			prepare: func(_ context.Context, _ string, args []string, env []string) (LaunchRoutePreparation, error) {
				prepared.Store(true)
				return LaunchRoutePreparation{Args: args, Env: env}, nil
			},
		}
		_, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:       "agy",
			ProviderName:    "agy",
			Command:         "agy acp",
			Cwd:             t.TempDir(),
			Permissions:     compozyconfig.PermissionModeApproveReads,
			Launcher:        launcher,
			ProviderRouting: &StartProviderRouting{Route: route},
		})
		if !errors.Is(err, ErrNativeAgyToolPolicyUnsupported) {
			t.Fatalf("Start() error = %v, want ErrNativeAgyToolPolicyUnsupported", err)
		}
		if prepared.Load() {
			t.Fatal("PrepareLaunch ran despite native agy permission refusal")
		}
		if _, launched := launcher.lastSpec(); launched {
			t.Fatal("launcher.Launch ran despite native agy permission refusal")
		}
	})

	t.Run("Should skip user ~/.gemini probe cleanup for routed agy inspection", func(t *testing.T) {
		t.Parallel()
		route := &stubLaunchProviderRoute{id: "route-id-agy"}
		probe := newAgyProbeFiles(StartOpts{
			Inspection:      true,
			Command:         "agy acp",
			Launcher:        &localLauncher{},
			Env:             []string{"HOME=" + t.TempDir()},
			ProviderRouting: &StartProviderRouting{Route: route},
		})
		if probe != nil {
			t.Fatalf("newAgyProbeFiles(routed) = %+v, want nil", probe)
		}
	})
}

type stubBoundProviderRoute struct {
	id   string
	bind func(ctx context.Context) (PreparedProviderRoute, error)
}

func (s *stubBoundProviderRoute) Identity() string { return s.id }

func (s *stubBoundProviderRoute) SetRequest() acpsdk.UnstableSetProviderRequest {
	return acpsdk.UnstableSetProviderRequest{}
}

func (s *stubBoundProviderRoute) Bind(ctx context.Context) (PreparedProviderRoute, error) {
	return s.bind(ctx)
}

func (s *stubBoundProviderRoute) Format(w fmt.State, _ rune) {
	if s == nil {
		if _, err := fmt.Fprint(w, "<nil>"); err != nil {
			return
		}
		return
	}
	if _, err := fmt.Fprint(w, s.id); err != nil {
		return
	}
}

func (s *stubBoundProviderRoute) LogValue() slog.Value {
	if s == nil {
		return slog.StringValue("")
	}
	return slog.StringValue(s.id)
}

func (s *stubBoundProviderRoute) MarshalJSON() ([]byte, error) {
	if s == nil {
		return []byte("null"), nil
	}
	return json.Marshal(struct {
		ID string `json:"id"`
	}{ID: s.id})
}

func newTestBoundProviderRoute(
	id string,
	acpProviderID string,
	apiType string,
	baseURL string,
	headers map[string]string,
) BoundProviderRoute {
	clonedHeaders := maps.Clone(headers)
	return &stubBoundProviderRoute{
		id: strings.TrimSpace(id),
		bind: func(context.Context) (PreparedProviderRoute, error) {
			return PreparedProviderRoute{
				Request: acpsdk.UnstableSetProviderRequest{
					ProviderId: acpsdk.UnstableProviderId(strings.TrimSpace(acpProviderID)),
					ApiType:    acpsdk.UnstableLlmProtocol(strings.TrimSpace(apiType)),
					BaseUrl:    strings.TrimSpace(baseURL),
					Headers:    maps.Clone(clonedHeaders),
				},
			}, nil
		},
	}
}

type stubUnboundProviderRoute struct {
	id  string
	req acpsdk.UnstableSetProviderRequest
}

func (s *stubUnboundProviderRoute) Identity() string { return s.id }

func (s *stubUnboundProviderRoute) SetRequest() acpsdk.UnstableSetProviderRequest { return s.req }

func TestBoundProviderRouteLifecycleAndNoProxy(t *testing.T) {
	t.Parallel()

	t.Run("Should bind ephemeral token before providers/set and release on exit", func(t *testing.T) {
		t.Parallel()
		const bridgeToken = "bridge-ephemeral-token-bound-ok"
		var boundCalls, releases atomic.Int32
		driver := New()
		traceFile := filepath.Join(t.TempDir(), "order.txt")
		route := &stubBoundProviderRoute{
			id: "route-id-claude-bridge",
			bind: func(context.Context) (PreparedProviderRoute, error) {
				boundCalls.Add(1)
				return PreparedProviderRoute{
					Request: acpsdk.UnstableSetProviderRequest{
						ProviderId: "main",
						ApiType:    "anthropic",
						BaseUrl:    "http://127.0.0.1:41234",
						Headers:    map[string]string{"X-Api-Key": bridgeToken},
					},
					Secrets: []string{bridgeToken},
					Release: func() { releases.Add(1) },
				}, nil
			},
		}

		proc := startHelperProcess(t, driver, "provider_proxy_ok", traceFile, StartOpts{
			ProviderRouting: &StartProviderRouting{Route: route},
		})
		t.Cleanup(func() { stopProcess(t, driver, proc) })

		if got := boundCalls.Load(); got != 1 {
			t.Fatalf("Bind() calls = %d, want 1", got)
		}
		if proc.ProviderRouteIdentity() != "route-id-claude-bridge" {
			t.Fatalf("ProviderRouteIdentity() = %q, want route-id-claude-bridge", proc.ProviderRouteIdentity())
		}
		if got := releases.Load(); got != 0 {
			t.Fatalf("Release() calls while running = %d, want 0", got)
		}
		if scrubbed := proc.redactProviderRouteSecrets("err " + bridgeToken); strings.Contains(scrubbed, bridgeToken) {
			t.Fatal("bound bridge token was not scrubbed from stderr/logs")
		}
		raw, err := os.ReadFile(traceFile)
		if err != nil {
			t.Fatalf("ReadFile(traceFile) error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) < 3 ||
			lines[0] != "initialize" ||
			lines[1] != "providers/set|main|anthropic|http://127.0.0.1:41234|1" ||
			lines[2] != "session/new" {
			t.Fatalf("unexpected bound handshake order: %#v", lines)
		}

		stopProcess(t, driver, proc)
		if got := releases.Load(); got != 1 {
			t.Fatalf("Release() calls after exit = %d, want 1", got)
		}
	})

	t.Run("Should revoke bound token immediately when providers/set is rejected", func(t *testing.T) {
		t.Parallel()
		const bridgeToken = "bridge-ephemeral-token-bound-refused"
		var releases atomic.Int32
		driver := New()
		traceFile := filepath.Join(t.TempDir(), "order.txt")
		route := &stubBoundProviderRoute{
			id: "route-id-claude-refused",
			bind: func(context.Context) (PreparedProviderRoute, error) {
				return PreparedProviderRoute{
					Request: acpsdk.UnstableSetProviderRequest{
						ProviderId: "main",
						ApiType:    "anthropic",
						BaseUrl:    "http://127.0.0.1:41235",
						Headers:    map[string]string{"X-Api-Key": bridgeToken},
					},
					Secrets: []string{bridgeToken},
					Release: func() { releases.Add(1) },
				}, nil
			},
		}

		_, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:       "claude",
			Command:         helperCommand(t),
			Cwd:             t.TempDir(),
			Env:             helperEnv("provider_proxy_refused", traceFile),
			ProviderRouting: &StartProviderRouting{Route: route},
		})
		if !errors.Is(err, ErrProviderProxyAgentUnsupported) {
			t.Fatalf("Start() error = %v, want ErrProviderProxyAgentUnsupported", err)
		}
		if strings.Contains(err.Error(), bridgeToken) {
			t.Fatal("Start() error leaked bound bridge token")
		}
		if got := releases.Load(); got != 1 {
			t.Fatalf("Release() calls after providers/set refusal = %d, want 1", got)
		}
	})

	t.Run("Should skip binding when adapter lacks providers capability", func(t *testing.T) {
		t.Parallel()
		var boundCalls atomic.Int32
		driver := New()
		traceFile := filepath.Join(t.TempDir(), "order.txt")
		route := &stubBoundProviderRoute{
			id: "route-id-unsupported",
			bind: func(context.Context) (PreparedProviderRoute, error) {
				boundCalls.Add(1)
				return PreparedProviderRoute{}, nil
			},
		}

		_, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:       "claude",
			Command:         helperCommand(t),
			Cwd:             t.TempDir(),
			Env:             helperEnv("provider_proxy_unsupported", traceFile),
			ProviderRouting: &StartProviderRouting{Route: route},
		})
		if !errors.Is(err, ErrProviderProxyAgentUnsupported) {
			t.Fatalf("Start() error = %v, want ErrProviderProxyAgentUnsupported", err)
		}
		if got := boundCalls.Load(); got != 0 {
			t.Fatalf("Bind() calls = %d, want 0 when capability is absent", got)
		}
	})

	t.Run("Should revoke bound token immediately if process already released before attach", func(t *testing.T) {
		t.Parallel()
		var releases atomic.Int32
		proc := &AgentProcess{}
		proc.releaseProviderRoute()
		if ok := proc.setProviderRouteRelease(func() { releases.Add(1) }); ok {
			t.Fatal("setProviderRouteRelease() = true after releaseProviderRoute, want false")
		}
		if got := releases.Load(); got != 1 {
			t.Fatalf("Release() calls = %d, want 1", got)
		}
	})

	t.Run(
		"Should inject loopback NO_PROXY entries for bridge routes while preserving existing hosts",
		func(t *testing.T) {
			t.Parallel()
			route := &stubBoundProviderRoute{id: "route-id-noproxy"}
			env := launchEnv(testutil.Context(t), StartOpts{
				Env: []string{
					"HTTP_PROXY=http://127.0.0.1:1",
					"NO_PROXY=corp.internal,localhost",
					"no_proxy=extra.internal",
				},
				ProviderRouting: &StartProviderRouting{Route: route},
			})
			got := make(map[string]string, len(env))
			for _, kv := range env {
				k, v, ok := strings.Cut(kv, "=")
				if ok {
					got[k] = v
				}
			}
			want := "corp.internal,localhost,extra.internal,127.0.0.1,::1"
			if got["NO_PROXY"] != want || got["no_proxy"] != want {
				t.Fatalf("NO_PROXY=%q no_proxy=%q, want both %q", got["NO_PROXY"], got["no_proxy"], want)
			}
		},
	)

	t.Run("Should refuse unbound provider route without sending providers/set", func(t *testing.T) {
		t.Parallel()
		const secretHeader = "sk-proxy-secret-unbound-must-not-send"
		driver := New()
		traceFile := filepath.Join(t.TempDir(), "order.txt")
		route := &stubUnboundProviderRoute{
			id: "route-id-unbound",
			req: acpsdk.UnstableSetProviderRequest{
				ProviderId: "main",
				ApiType:    "anthropic",
				BaseUrl:    "http://127.0.0.1:8317",
				Headers:    map[string]string{"X-Api-Key": secretHeader},
			},
		}

		_, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:       "claude",
			Command:         helperCommand(t),
			Cwd:             t.TempDir(),
			Env:             helperEnv("provider_proxy_ok", traceFile),
			ProviderRouting: &StartProviderRouting{Route: route},
		})
		if err == nil {
			t.Fatal("Start() with unbound route succeeded, want refusal error")
		}
		if strings.Contains(err.Error(), secretHeader) {
			t.Fatal("unbound route refusal error leaked secret header")
		}
		raw, readErr := os.ReadFile(traceFile)
		if readErr != nil {
			t.Fatalf("ReadFile(traceFile) error = %v", readErr)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if !slices.Equal(lines, []string{"initialize"}) {
			t.Fatalf("trace lines = %#v, want [initialize] without providers/set", lines)
		}
	})
}
