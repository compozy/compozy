package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	authproviders "github.com/compozy/compozy/internal/providers"
)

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
		cfg.ProviderProxy.Providers = map[string]string{"claude": "automatic", "codex": "automatic"}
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
						Mode:    string(compozyconfig.ProviderAuthModeNativeCLI),
						State:   string(authproviders.ProviderAuthStateAuthenticated),
						Message: "Routed through the provider proxy.",
						Login: contract.ProviderLoginDescriptorPayload{
							RecommendedAction: string(authproviders.ProviderFailureActionNone),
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
}
