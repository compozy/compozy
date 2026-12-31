package cli

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/providerproxy"
	authproviders "github.com/compozy/compozy/internal/providers"
)

type proxyStatusStubClient struct {
	*stubClient
	providerProxyFn func(context.Context, string, any) (providerproxy.Status, error)
}

func (c *proxyStatusStubClient) ProviderProxy(
	ctx context.Context,
	action string,
	body any,
) (providerproxy.Status, error) {
	if c.providerProxyFn == nil {
		return providerproxy.Status{}, errors.New("unexpected ProviderProxy call")
	}
	return c.providerProxyFn(ctx, action, body)
}

func TestProviderAuthStatusProxyRoute(t *testing.T) {
	t.Parallel()

	newRoutedDeps := func(t *testing.T, client DaemonClient, localRuns *int, acpRuns *int) commandDeps {
		t.Helper()
		deps := newTestDeps(t, client)
		cfg, err := deps.loadConfig()
		if err != nil {
			t.Fatal(err)
		}
		cfg.Providers["claude"] = compozyconfig.ProviderConfig{
			Command:       "claude-agent-acp",
			AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
			AuthStatusCmd: "claude auth status",
			AuthLoginCmd:  "claude auth login",
		}
		cfg.ProviderProxy = compozyconfig.DefaultProviderProxyConfig()
		cfg.ProviderProxy.Enabled = true
		cfg.ProviderProxy.BaseURL = "http://127.0.0.1:8317"
		cfg.ProviderProxy.Providers = map[string]string{
			providerproxy.ProviderClaude: providerproxy.RouteAutomatic,
			providerproxy.ProviderCodex:  providerproxy.RouteAutomatic,
			providerproxy.ProviderAgy:    providerproxy.RouteAutomatic,
		}
		deps.loadConfig = func() (compozyconfig.Config, error) { return cfg, nil }
		deps.lookPath = func(command string) (string, error) { return "/test/bin/" + command, nil }
		deps.resolveProviderAuthCommand = func(_ context.Context, command string, _ []string, _ string) (string, error) {
			return deps.lookPath(command)
		}
		deps.runProviderAuthCommand = func(context.Context, providerAuthCommandSpec) (providerAuthCommandResult, error) {
			*localRuns++
			return providerAuthCommandResult{ExitCode: 1, Stderr: "not logged in"}, nil
		}
		deps.runACPProbe = func(context.Context, acp.SessionInspectionRequest) error {
			*acpRuns++
			return errors.New("should not run local ACP probe")
		}
		return deps
	}

	t.Run("Should return the daemon verdict for a routed provider without local probes", func(t *testing.T) {
		t.Parallel()
		var daemonCalls, localRuns, acpRuns int
		client := &stubClient{
			probeProviderAuthFn: func(_ context.Context, provider string) (contract.ProviderAuthProbeResponse, error) {
				daemonCalls++
				return contract.ProviderAuthProbeResponse{
					Provider: provider,
					AuthStatus: contract.ProviderAuthStatusPayload{
						Mode:       string(compozyconfig.ProviderAuthModeNativeCLI),
						EnvPolicy:  string(compozyconfig.ProviderEnvPolicyFiltered),
						HomePolicy: string(compozyconfig.ProviderHomePolicyOperator),
						StatusCmd:  "claude auth status",
						State:      string(authproviders.ProviderAuthStateAuthenticated),
						Message:    providerProxyAuthenticatedMessage,
						Login: contract.ProviderLoginDescriptorPayload{
							RecommendedAction: contract.ProviderRecommendedActionNone,
						},
					},
				}, nil
			},
		}
		deps := newRoutedDeps(t, client, &localRuns, &acpRuns)
		deps.newClient = func(ClientTarget) (DaemonClient, error) { return client, nil }

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "claude", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status error = %v", err)
		}
		record := decodeAuthStatus(t, stdout)
		if record.State != string(authproviders.ProviderAuthStateAuthenticated) ||
			record.ProbeSource != providerProbeSourceDaemon {
			t.Fatalf("state/source = %q/%q, want authenticated/daemon", record.State, record.ProbeSource)
		}
		if daemonCalls != 1 || localRuns != 0 || acpRuns != 0 {
			t.Fatalf("calls daemon=%d local=%d acp=%d, want 1/0/0", daemonCalls, localRuns, acpRuns)
		}
	})

	t.Run(
		"Should report route not checked when the daemon is unavailable without starting local probes",
		func(t *testing.T) {
			t.Parallel()
			var localRuns, acpRuns int
			client := &stubClient{
				probeProviderAuthFn: func(context.Context, string) (contract.ProviderAuthProbeResponse, error) {
					return contract.ProviderAuthProbeResponse{}, errors.New(
						"dial unix compozy.sock: connect: connection refused",
					)
				},
			}
			deps := newRoutedDeps(t, client, &localRuns, &acpRuns)
			deps.newClient = func(ClientTarget) (DaemonClient, error) { return client, nil }

			stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "claude", "-o", "json")
			if err != nil {
				t.Fatalf("provider auth status error = %v", err)
			}
			record := decodeAuthStatus(t, stdout)
			if record.State != string(authproviders.ProviderAuthStateUnknown) {
				t.Fatalf("state = %q, want unknown", record.State)
			}
			if record.Message != providerProxyRouteNotCheckedMessage {
				t.Fatalf("message = %q, want %q", record.Message, providerProxyRouteNotCheckedMessage)
			}
			if record.Login.RecommendedAction != authproviders.ProviderFailureActionInspect {
				t.Fatalf("recommended_action = %q, want inspect", record.Login.RecommendedAction)
			}
			if localRuns != 0 || acpRuns != 0 {
				t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
			}
		},
	)

	t.Run("Should fail with an explicit error when --local is used for a routed provider", func(t *testing.T) {
		t.Parallel()
		var localRuns, acpRuns int
		deps := newRoutedDeps(t, &stubClient{}, &localRuns, &acpRuns)

		_, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "claude", "--local", "-o", "json")
		if err == nil {
			t.Fatal("provider auth status --local succeeded for routed provider, want error")
		}
		if !strings.Contains(err.Error(), "--local") || !strings.Contains(err.Error(), "provider proxy") {
			t.Fatalf("error = %v, want explicit --local provider proxy error", err)
		}
		if localRuns != 0 || acpRuns != 0 {
			t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
		}
	})

	t.Run("Should report route not checked when daemon settings mismatch without local probes", func(t *testing.T) {
		t.Parallel()
		var localRuns, acpRuns int
		client := &stubClient{
			probeProviderAuthFn: func(_ context.Context, provider string) (contract.ProviderAuthProbeResponse, error) {
				return contract.ProviderAuthProbeResponse{
					Provider: provider,
					AuthStatus: contract.ProviderAuthStatusPayload{
						Mode:       string(compozyconfig.ProviderAuthModeNativeCLI),
						EnvPolicy:  string(compozyconfig.ProviderEnvPolicyFiltered),
						HomePolicy: string(compozyconfig.ProviderHomePolicyOperator),
						StatusCmd:  "stale status command",
						State:      string(authproviders.ProviderAuthStateAuthenticated),
						Message:    providerProxyAuthenticatedMessage,
					},
				}, nil
			},
		}
		deps := newRoutedDeps(t, client, &localRuns, &acpRuns)
		deps.newClient = func(ClientTarget) (DaemonClient, error) { return client, nil }

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "claude", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status error = %v", err)
		}
		record := decodeAuthStatus(t, stdout)
		if record.State != string(authproviders.ProviderAuthStateUnknown) ||
			record.Message != providerProxyRouteNotCheckedMessage {
			t.Fatalf("record = %+v, want unknown / %q", record, providerProxyRouteNotCheckedMessage)
		}
		if localRuns != 0 || acpRuns != 0 {
			t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
		}
	})

	t.Run("Should reject direct daemon verdicts when daemon has not reloaded provider_proxy", func(t *testing.T) {
		t.Parallel()

		t.Run("Should report route not checked when daemon proxy status is disabled", func(t *testing.T) {
			t.Parallel()
			var probeCalls, localRuns, acpRuns int
			client := &proxyStatusStubClient{
				stubClient: &stubClient{
					probeProviderAuthFn: func(
						_ context.Context,
						provider string,
					) (contract.ProviderAuthProbeResponse, error) {
						probeCalls++
						return contract.ProviderAuthProbeResponse{
							Provider: provider,
							AuthStatus: contract.ProviderAuthStatusPayload{
								Mode:       string(compozyconfig.ProviderAuthModeNativeCLI),
								EnvPolicy:  string(compozyconfig.ProviderEnvPolicyFiltered),
								HomePolicy: string(compozyconfig.ProviderHomePolicyOperator),
								StatusCmd:  "claude auth status",
								State:      string(authproviders.ProviderAuthStateAuthenticated),
								Message:    "Provider status command completed successfully.",
							},
						}, nil
					},
				},
				providerProxyFn: func(context.Context, string, any) (providerproxy.Status, error) {
					return providerproxy.Status{Enabled: false, State: providerproxy.StateOff}, nil
				},
			}
			deps := newRoutedDeps(t, client, &localRuns, &acpRuns)
			deps.newClient = func(ClientTarget) (DaemonClient, error) { return client, nil }

			stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "claude", "-o", "json")
			if err != nil {
				t.Fatalf("provider auth status error = %v", err)
			}
			record := decodeAuthStatus(t, stdout)
			if record.State != string(authproviders.ProviderAuthStateUnknown) ||
				record.Message != providerProxyRouteNotCheckedMessage {
				t.Fatalf("record = %+v, want unknown / %q", record, providerProxyRouteNotCheckedMessage)
			}
			if probeCalls != 0 || localRuns != 0 || acpRuns != 0 {
				t.Fatalf("calls probe=%d local=%d acp=%d, want 0/0/0", probeCalls, localRuns, acpRuns)
			}
		})

		t.Run("Should reject a direct probe payload when proxy status is unavailable", func(t *testing.T) {
			t.Parallel()
			var localRuns, acpRuns int
			client := &stubClient{
				probeProviderAuthFn: func(
					_ context.Context,
					provider string,
				) (contract.ProviderAuthProbeResponse, error) {
					return contract.ProviderAuthProbeResponse{
						Provider: provider,
						AuthStatus: contract.ProviderAuthStatusPayload{
							Mode:       string(compozyconfig.ProviderAuthModeNativeCLI),
							EnvPolicy:  string(compozyconfig.ProviderEnvPolicyFiltered),
							HomePolicy: string(compozyconfig.ProviderHomePolicyOperator),
							StatusCmd:  "claude auth status",
							State:      string(authproviders.ProviderAuthStateAuthenticated),
							Message:    "Provider status command completed successfully.",
						},
						Probe: &contract.ProviderAuthProbeResult{ExitCode: 0, Stdout: "logged in"},
					}, nil
				},
			}
			deps := newRoutedDeps(t, client, &localRuns, &acpRuns)
			deps.newClient = func(ClientTarget) (DaemonClient, error) { return client, nil }

			stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "claude", "-o", "json")
			if err != nil {
				t.Fatalf("provider auth status error = %v", err)
			}
			record := decodeAuthStatus(t, stdout)
			if record.State != string(authproviders.ProviderAuthStateUnknown) ||
				record.Message != providerProxyRouteNotCheckedMessage {
				t.Fatalf("record = %+v, want unknown / %q", record, providerProxyRouteNotCheckedMessage)
			}
			if localRuns != 0 || acpRuns != 0 {
				t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
			}
		})
	})

	t.Run("Should check the launch executable instead of AuthStatusCmd for routed providers", func(t *testing.T) {
		t.Parallel()

		t.Run("Should route when launch command exists even if AuthStatusCmd binary is missing", func(t *testing.T) {
			t.Parallel()
			var daemonCalls, localRuns, acpRuns int
			client := &stubClient{
				probeProviderAuthFn: func(
					_ context.Context,
					provider string,
				) (contract.ProviderAuthProbeResponse, error) {
					daemonCalls++
					return contract.ProviderAuthProbeResponse{
						Provider: provider,
						AuthStatus: contract.ProviderAuthStatusPayload{
							Mode:       string(compozyconfig.ProviderAuthModeNativeCLI),
							EnvPolicy:  string(compozyconfig.ProviderEnvPolicyFiltered),
							HomePolicy: string(compozyconfig.ProviderHomePolicyOperator),
							StatusCmd:  "claude auth status",
							State:      string(authproviders.ProviderAuthStateAuthenticated),
							Message:    providerProxyAuthenticatedMessage,
						},
					}, nil
				},
			}
			deps := newRoutedDeps(t, client, &localRuns, &acpRuns)
			deps.newClient = func(ClientTarget) (DaemonClient, error) { return client, nil }
			deps.lookPath = func(command string) (string, error) {
				if command == "claude-agent-acp" {
					return "/test/bin/claude-agent-acp", nil
				}
				return "", exec.ErrNotFound
			}
			deps.resolveProviderAuthCommand = func(_ context.Context, command string, _ []string, _ string) (string, error) {
				return deps.lookPath(command)
			}

			stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "claude", "-o", "json")
			if err != nil {
				t.Fatalf("provider auth status error = %v", err)
			}
			record := decodeAuthStatus(t, stdout)
			if record.State != string(authproviders.ProviderAuthStateAuthenticated) {
				t.Fatalf("state = %q, want authenticated", record.State)
			}
			if daemonCalls != 1 || localRuns != 0 || acpRuns != 0 {
				t.Fatalf("calls daemon=%d local=%d acp=%d, want 1/0/0", daemonCalls, localRuns, acpRuns)
			}
		})

		t.Run("Should report missing_cli when routed launch command is missing", func(t *testing.T) {
			t.Parallel()
			var daemonCalls, localRuns, acpRuns int
			client := &stubClient{
				probeProviderAuthFn: func(
					context.Context,
					string,
				) (contract.ProviderAuthProbeResponse, error) {
					daemonCalls++
					return contract.ProviderAuthProbeResponse{}, nil
				},
			}
			deps := newRoutedDeps(t, client, &localRuns, &acpRuns)
			deps.newClient = func(ClientTarget) (DaemonClient, error) { return client, nil }
			deps.lookPath = func(command string) (string, error) {
				if command == "claude" {
					return "/test/bin/claude", nil
				}
				return "", exec.ErrNotFound
			}
			deps.resolveProviderAuthCommand = func(_ context.Context, command string, _ []string, _ string) (string, error) {
				return deps.lookPath(command)
			}

			stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "claude", "-o", "json")
			if err != nil {
				t.Fatalf("provider auth status error = %v", err)
			}
			record := decodeAuthStatus(t, stdout)
			if record.State != string(authproviders.ProviderAuthStateMissingCLI) ||
				record.Code != contract.CodeProviderCLIMissing {
				t.Fatalf(
					"state/code = %q/%q, want missing_cli/%q",
					record.State,
					record.Code,
					contract.CodeProviderCLIMissing,
				)
			}
			if daemonCalls != 0 || localRuns != 0 || acpRuns != 0 {
				t.Fatalf("calls daemon=%d local=%d acp=%d, want 0/0/0", daemonCalls, localRuns, acpRuns)
			}
		})
	})

	t.Run("Should handle proxy-aware Antigravity routing and direct fallbacks", func(t *testing.T) {
		t.Parallel()

		t.Run("Should use daemon proxy verdict for routed built-in agy without local ACP probe", func(t *testing.T) {
			t.Parallel()
			var daemonCalls, localRuns, acpRuns int
			client := &proxyStatusStubClient{
				stubClient: &stubClient{
					probeProviderAuthFn: func(
						_ context.Context,
						provider string,
					) (contract.ProviderAuthProbeResponse, error) {
						daemonCalls++
						return contract.ProviderAuthProbeResponse{
							Provider: provider,
							AuthStatus: contract.ProviderAuthStatusPayload{
								Mode:       string(compozyconfig.ProviderAuthModeNativeCLI),
								EnvPolicy:  string(compozyconfig.ProviderEnvPolicyFiltered),
								HomePolicy: string(compozyconfig.ProviderHomePolicyOperator),
								State:      string(authproviders.ProviderAuthStateAuthenticated),
								Message:    providerProxyAuthenticatedMessage,
							},
						}, nil
					},
				},
				providerProxyFn: func(context.Context, string, any) (providerproxy.Status, error) {
					return providerproxy.Status{
						Enabled: true,
						BaseURL: "http://127.0.0.1:8317",
						State:   providerproxy.StateConnected,
						Providers: []providerproxy.ProviderStatus{{
							ProviderID:  providerproxy.ProviderAgy,
							Route:       providerproxy.RouteAutomatic,
							ActiveRoute: providerproxy.ActiveRouteProxy,
						}},
					}, nil
				},
			}
			deps := newRoutedDeps(t, client, &localRuns, &acpRuns)
			deps.newClient = func(ClientTarget) (DaemonClient, error) { return client, nil }

			stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "agy", "-o", "json")
			if err != nil {
				t.Fatalf("provider auth status agy error = %v", err)
			}
			record := decodeAuthStatus(t, stdout)
			if record.State != string(authproviders.ProviderAuthStateAuthenticated) ||
				record.ProbeSource != providerProbeSourceDaemon {
				t.Fatalf("state/source = %q/%q, want authenticated/daemon", record.State, record.ProbeSource)
			}
			if daemonCalls != 1 || localRuns != 0 || acpRuns != 0 {
				t.Fatalf("calls daemon=%d local=%d acp=%d, want 1/0/0", daemonCalls, localRuns, acpRuns)
			}
		})

		t.Run("Should refuse --local for routed built-in agy", func(t *testing.T) {
			t.Parallel()
			var localRuns, acpRuns int
			deps := newRoutedDeps(t, &stubClient{}, &localRuns, &acpRuns)

			_, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "agy", "--local", "-o", "json")
			if err == nil {
				t.Fatal("provider auth status agy --local succeeded, want error")
			}
			if !strings.Contains(err.Error(), "--local") || !strings.Contains(err.Error(), "provider proxy") {
				t.Fatalf("error = %v, want explicit --local provider proxy error", err)
			}
			if localRuns != 0 || acpRuns != 0 {
				t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
			}
		})

		t.Run("Should fall back to direct ACP probe for agy with agy_no_models", func(t *testing.T) {
			t.Parallel()
			var daemonCalls, localRuns, acpRuns int
			client := &proxyStatusStubClient{
				stubClient: &stubClient{
					probeProviderAuthFn: func(
						context.Context,
						string,
					) (contract.ProviderAuthProbeResponse, error) {
						daemonCalls++
						return contract.ProviderAuthProbeResponse{}, nil
					},
				},
				providerProxyFn: func(context.Context, string, any) (providerproxy.Status, error) {
					return providerproxy.Status{
						Enabled:  true,
						BaseURL:  "http://127.0.0.1:8317",
						State:    providerproxy.StateConnected,
						Warnings: []string{providerproxy.WarningAgyNoModels},
						Providers: []providerproxy.ProviderStatus{{
							ProviderID:  providerproxy.ProviderAgy,
							Route:       providerproxy.RouteAutomatic,
							ActiveRoute: providerproxy.RouteDirect,
						}},
					}, nil
				},
			}
			deps := newRoutedDeps(t, client, &localRuns, &acpRuns)
			deps.newClient = func(ClientTarget) (DaemonClient, error) { return client, nil }
			deps.runACPProbe = func(context.Context, acp.SessionInspectionRequest) error {
				acpRuns++
				return nil
			}

			stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "agy", "-o", "json")
			if err != nil {
				t.Fatalf("provider auth status agy error = %v", err)
			}
			record := decodeAuthStatus(t, stdout)
			if record.State != string(authproviders.ProviderAuthStateAuthenticated) ||
				record.ProbeSource != providerProbeSourceLocal {
				t.Fatalf("state/source = %q/%q, want authenticated/local", record.State, record.ProbeSource)
			}
			if daemonCalls != 0 || localRuns != 0 || acpRuns != 1 {
				t.Fatalf("calls daemon=%d local=%d acp=%d, want 0/0/1", daemonCalls, localRuns, acpRuns)
			}
		})

		t.Run("Should keep direct ACP probe and --local working for agy with custom command", func(t *testing.T) {
			t.Parallel()
			var localRuns, acpRuns int
			deps := newRoutedDeps(t, &stubClient{}, &localRuns, &acpRuns)
			baseLoad := deps.loadConfig
			deps.loadConfig = func() (compozyconfig.Config, error) {
				cfg, err := baseLoad()
				if err != nil {
					return cfg, err
				}
				cfg.Providers[providerproxy.ProviderAgy] = compozyconfig.ProviderConfig{
					Command: "/custom/agy-wrapper acp",
				}
				return cfg, nil
			}
			deps.runACPProbe = func(context.Context, acp.SessionInspectionRequest) error {
				acpRuns++
				return nil
			}

			stdout, _, err := executeRootCommand(
				t,
				deps,
				"provider",
				"auth",
				"status",
				"agy",
				"--local",
				"-o",
				"json",
			)
			if err != nil {
				t.Fatalf("provider auth status agy --local error = %v", err)
			}
			record := decodeAuthStatus(t, stdout)
			if record.State != string(authproviders.ProviderAuthStateAuthenticated) ||
				record.ProbeSource != providerProbeSourceLocal {
				t.Fatalf("state/source = %q/%q, want authenticated/local", record.State, record.ProbeSource)
			}
			if localRuns != 0 || acpRuns != 1 {
				t.Fatalf("localRuns=%d acpRuns=%d, want 0/1", localRuns, acpRuns)
			}
		})
	})

	t.Run("Should propagate context cancellation when daemon probe is canceled", func(t *testing.T) {
		t.Parallel()
		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()

		_, _, err := probeRoutedProviderAuthStatus(
			canceledCtx,
			nil,
			"claude",
			providerAuthStatusRecord{
				Provider:      "claude",
				AuthMode:      string(compozyconfig.ProviderAuthModeNativeCLI),
				EnvPolicy:     string(compozyconfig.ProviderEnvPolicyFiltered),
				HomePolicy:    string(compozyconfig.ProviderHomePolicyOperator),
				StatusCommand: "claude auth status",
			},
			providerAuthStatusOptions{
				probe: true,
				daemonProbe: func(ctx context.Context, _ string) (contract.ProviderAuthProbeResponse, error) {
					return contract.ProviderAuthProbeResponse{}, ctx.Err()
				},
			},
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("probeRoutedProviderAuthStatus(canceled) error = %v, want context.Canceled", err)
		}
	})
}

func TestProviderProxyConnectWarnsWhenConfigLoadFails(t *testing.T) {
	t.Parallel()

	client := &proxyStatusStubClient{
		stubClient: &stubClient{},
		providerProxyFn: func(_ context.Context, action string, _ any) (providerproxy.Status, error) {
			if action != providerProxyConnectAction {
				t.Fatalf("action = %q, want %q", action, providerProxyConnectAction)
			}
			return providerproxy.Status{
				Enabled: true,
				BaseURL: "http://127.0.0.1:8317",
				State:   providerproxy.StateConnected,
				Version: "8.1.36",
			}, nil
		},
	}
	deps := newTestDeps(t, client)
	deps.newClient = func(ClientTarget) (DaemonClient, error) { return client, nil }
	// A command reaches the daemon with a broken configuration only while that daemon runs.
	deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
		return compozydaemon.Info{PID: 42, Socket: "/run/user/compozy.sock", StartedAt: fixedTestNow}, nil
	}
	deps.processAlive = func(pid int) bool { return pid == 42 }
	deps.inspectDaemonLock = func(string) (compozydaemon.LockOwner, error) {
		return compozydaemon.LockOwner{PID: 42, Held: true}, nil
	}
	deps.loadConfig = func() (compozyconfig.Config, error) {
		return compozyconfig.Config{}, errors.New("config read error")
	}

	stdout, stderr, err := executeRootCommand(
		t,
		deps,
		"provider",
		"proxy",
		"connect",
		"http://127.0.0.1:8317",
		"--keys-from-vault",
	)
	if err != nil {
		t.Fatalf("provider proxy connect error = %v", err)
	}
	if !strings.Contains(stdout, "Connected to CLIProxyAPI 8.1.36.") {
		t.Fatalf("stdout = %q, want connected output", stdout)
	}
	if strings.Count(stderr, "config read error") != 1 {
		t.Fatalf("stderr = %q, want one configuration load warning", stderr)
	}
}
