package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cobra"
)

func TestProviderAuthStatusCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should report native CLI auth without requiring credentials", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, nil)
		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "claude", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status error = %v", err)
		}

		var record providerAuthStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider auth status) error = %v", err)
		}
		if got, want := record.Provider, "claude"; got != want {
			t.Fatalf("Provider = %q, want %q", got, want)
		}
		if got, want := record.AuthMode, "native_cli"; got != want {
			t.Fatalf("AuthMode = %q, want %q", got, want)
		}
		if len(record.Credentials) != 0 {
			t.Fatalf("Credentials = %#v, want none for native CLI provider", record.Credentials)
		}
		if !record.Login.Configured || record.Login.Executable != "claude" {
			t.Fatalf("Login = %#v, want configured claude descriptor", record.Login)
		}
	})

	t.Run("Should report native CLI lookup errors without failing status", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, nil)
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
			cfg.Providers["local"] = compozyconfig.ProviderConfig{
				Command:       "local-agent acp",
				AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
				AuthStatusCmd: "status-helper auth status",
			}
			return cfg, nil
		}
		resolveCalls := 0
		deps.resolveProviderAuthCommand = func(_ context.Context, name string, _ []string, _ string) (string, error) {
			resolveCalls++
			if name != "status-helper" {
				t.Fatalf("resolveProviderAuthCommand(%q), want status-helper", name)
			}
			if resolveCalls == 1 {
				return "", errors.New("permission denied scanning PATH token=cli-resolution-secret")
			}
			return "/later/bin/status-helper", nil
		}
		deps.runProviderAuthCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			t.Fatalf("runProviderAuthCommand(%q) called after resolver failure", spec.Command)
			return providerAuthCommandResult{}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "local", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status error = %v", err)
		}

		var record providerAuthStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider auth status) error = %v", err)
		}
		if got, want := record.State, "unknown"; got != want {
			t.Fatalf("State = %q, want %q", got, want)
		}
		if got, want := record.Code, contract.CodeProviderClassificationUnknown; got != want {
			t.Fatalf("Code = %q, want %q", got, want)
		}
		if strings.Contains(record.Message, "cli-resolution-secret") {
			t.Fatalf("message = %q, leaked resolver secret", record.Message)
		}
		if !strings.Contains(record.Message, "[REDACTED]") {
			t.Fatalf("message = %q, want redaction marker", record.Message)
		}
		if got := record.Login.Executable; got != "" {
			t.Fatalf("login executable = %q, want no configured login descriptor", got)
		}
		if got, want := resolveCalls, 1; got != want {
			t.Fatalf("auth status resolver calls = %d, want %d", got, want)
		}
		if strings.Contains(stdout, "cli-resolution-secret") {
			t.Fatalf("stdout leaked resolver secret: %s", stdout)
		}
	})

	t.Run("Should report missing required bound secret credentials", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, nil)
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
			cfg.Providers["custom"] = compozyconfig.ProviderConfig{
				Command:  "custom-agent --acp",
				AuthMode: compozyconfig.ProviderAuthModeBoundSecret,
				CredentialSlots: []compozyconfig.ProviderCredentialSlot{
					{
						Name:      "api_key",
						TargetEnv: "CUSTOM_API_KEY",
						SecretRef: "env:CUSTOM_API_KEY",
						Kind:      "api_key",
						Required:  true,
					},
				},
			}
			return cfg, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "custom", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status error = %v", err)
		}

		var record providerAuthStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider auth status) error = %v", err)
		}
		if got, want := record.State, "missing_credential"; got != want {
			t.Fatalf("State = %q, want %q", got, want)
		}
		if len(record.Credentials) != 1 || record.Credentials[0].Present {
			t.Fatalf("Credentials = %#v, want one missing credential", record.Credentials)
		}
	})

	t.Run("Should run configured native status command", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, nil)
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
			cfg.Providers["claude"] = compozyconfig.ProviderConfig{
				AuthStatusCmd: "claude auth status",
			}
			return cfg, nil
		}
		deps.resolveProviderAuthCommand = func(_ context.Context, name string, _ []string, _ string) (string, error) {
			if name != "claude" {
				t.Fatalf("lookPath(%q), want claude", name)
			}
			return "/usr/local/bin/claude", nil
		}
		deps.runProviderAuthCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			if !strings.Contains(spec.Command, "claude auth status") {
				t.Fatalf("Command = %q, want claude status command", spec.Command)
			}
			if providerTestEnvValue(spec.Env, "COMPOZY_PROVIDER_AUTH_MODE") != "native_cli" {
				t.Fatalf("COMPOZY_PROVIDER_AUTH_MODE missing from provider auth command env: %#v", spec.Env)
			}
			return providerAuthCommandResult{ExitCode: 0, Stdout: "logged in"}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "claude", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status error = %v", err)
		}

		var record providerAuthStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider auth status) error = %v", err)
		}
		if got, want := record.State, "authenticated"; got != want {
			t.Fatalf("State = %q, want %q", got, want)
		}
		if record.Probe == nil || record.Probe.Stdout != "logged in" {
			t.Fatalf("Probe = %#v, want status command result", record.Probe)
		}
		if !record.Login.Configured || record.Login.Executable != "claude" ||
			record.Login.Presence != authproviders.ProviderLoginPresencePresent {
			t.Fatalf("Login = %#v, want present claude descriptor", record.Login)
		}
	})

	t.Run("Should resolve the native status command once with its final runtime", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, nil)
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
			cfg.Providers["native"] = compozyconfig.ProviderConfig{
				Command:       "native-agent acp",
				AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
				AuthStatusCmd: "status-helper auth status",
			}
			return cfg, nil
		}

		var resolveCalls int
		var resolvedEnv []string
		deps.resolveProviderAuthCommand = func(
			_ context.Context,
			command string,
			env []string,
			dir string,
		) (string, error) {
			resolveCalls++
			if command != "status-helper" {
				t.Fatalf("resolver command = %q, want status-helper", command)
			}
			if dir != "/workspace/project" {
				t.Fatalf("resolver dir = %q, want the operator working directory", dir)
			}
			resolvedEnv = append([]string(nil), env...)
			if resolveCalls > 1 {
				return "", errors.New("second auth status resolution must not occur")
			}
			return "/final/bin/status-helper", nil
		}
		deps.runProviderAuthCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			if got, want := spec.Executable, "/final/bin/status-helper"; got != want {
				t.Fatalf("Executable = %q, want %q", got, want)
			}
			if !slices.Equal(spec.Args, []string{"auth", "status"}) {
				t.Fatalf("Args = %#v, want auth status", spec.Args)
			}
			if spec.Dir != "/workspace/project" {
				t.Fatalf("Dir = %q, want the operator working directory", spec.Dir)
			}
			if !slices.Equal(spec.Env, resolvedEnv) {
				t.Fatalf("Env = %#v, want resolver env %#v", spec.Env, resolvedEnv)
			}
			return providerAuthCommandResult{ExitCode: 0, Stdout: "logged in"}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "native", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status error = %v", err)
		}
		if got, want := resolveCalls, 1; got != want {
			t.Fatalf("auth status resolver calls = %d, want %d", got, want)
		}

		var record providerAuthStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider auth status) error = %v", err)
		}
		if got, want := record.State, "authenticated"; got != want {
			t.Fatalf("State = %q, want %q", got, want)
		}
		if record.Login.Configured {
			t.Fatalf("Login = %#v, want no configured login command", record.Login)
		}
		if strings.Contains(stdout, "/final/bin/status-helper") {
			t.Fatalf("stdout leaked resolved CLI path: %s", stdout)
		}
	})

	t.Run("Should report missing native CLI before probing status command", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, nil)
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
			cfg.Providers["local"] = compozyconfig.ProviderConfig{
				Command:       "missing-agent acp",
				AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
				AuthStatusCmd: "missing-agent auth status",
				AuthLoginCmd:  "missing-agent auth login",
			}
			return cfg, nil
		}
		resolveCalls := 0
		deps.resolveProviderAuthCommand = func(_ context.Context, name string, _ []string, _ string) (string, error) {
			resolveCalls++
			if name != "missing-agent" {
				t.Fatalf("lookPath(%q), want missing-agent", name)
			}
			if resolveCalls == 1 {
				return "", exec.ErrNotFound
			}
			return "/later/bin/missing-agent", nil
		}
		deps.runProviderAuthCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			t.Fatalf("runProviderAuthCommand(%q) called, want missing CLI to stop before probe", spec.Command)
			return providerAuthCommandResult{}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "local", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status error = %v", err)
		}

		var record providerAuthStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider auth status) error = %v", err)
		}
		if got, want := record.State, "missing_cli"; got != want {
			t.Fatalf("State = %q, want %q", got, want)
		}
		if got, want := record.Code, contract.CodeProviderCLIMissing; got != want {
			t.Fatalf("Code = %q, want %q", got, want)
		}
		if !record.Login.Configured || record.Login.Executable != "missing-agent" ||
			record.Login.Presence != authproviders.ProviderLoginPresenceMissing {
			t.Fatalf("Login = %#v, want missing missing-agent descriptor", record.Login)
		}
		if record.Probe != nil {
			t.Fatalf("Probe = %#v, want no probe when native CLI is missing", record.Probe)
		}
		if strings.Contains(record.Message, "missing-agent auth login") {
			t.Fatalf("Message = %q, leaked full login command", record.Message)
		}
		if got, want := record.Login.RecommendedAction, authproviders.ProviderFailureActionInstallCLI; got != want {
			t.Fatalf("Login.RecommendedAction = %q, want %q", got, want)
		}
		if got, want := resolveCalls, 1; got != want {
			t.Fatalf("auth status resolver calls = %d, want %d", got, want)
		}
	})

	t.Run("Should expose a safe login descriptor when native status probe needs login", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, nil)
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
			cfg.Providers["local"] = compozyconfig.ProviderConfig{
				Command:       "claude acp",
				AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
				AuthStatusCmd: "claude auth status",
				AuthLoginCmd:  "claude auth login",
			}
			return cfg, nil
		}
		deps.resolveProviderAuthCommand = func(_ context.Context, name string, _ []string, _ string) (string, error) {
			if name != "claude" {
				t.Fatalf("lookPath(%q), want claude", name)
			}
			return "/usr/local/bin/claude", nil
		}
		deps.runProviderAuthCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			if spec.Command != "claude auth status" {
				t.Fatalf("Command = %q, want claude auth status", spec.Command)
			}
			return providerAuthCommandResult{ExitCode: 1, Stderr: "not logged in"}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "local", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status error = %v", err)
		}

		var record providerAuthStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider auth status) error = %v", err)
		}
		if got, want := record.State, "needs_login"; got != want {
			t.Fatalf("State = %q, want %q", got, want)
		}
		if strings.Contains(record.Message, "claude auth login") {
			t.Fatalf("Message = %q, leaked full login command", record.Message)
		}
		if !record.Login.Configured || record.Login.Executable != "claude" ||
			record.Login.Presence != authproviders.ProviderLoginPresencePresent ||
			record.Login.RecommendedAction != authproviders.ProviderFailureActionLogin {
			t.Fatalf("Login = %#v, want present claude login action", record.Login)
		}
		if strings.Contains(stdout, "/usr/local/bin/claude") {
			t.Fatalf("stdout leaked resolved CLI path: %s", stdout)
		}
	})
}

func TestProviderInspectCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should inspect credentials for the selected profile", func(t *testing.T) {
		t.Parallel()

		client := &profileAwareStubClient{
			stubClient: withWorkspaceResolution(&stubClient{}),
			profileClientStub: &profileClientStub{profiles: []contract.Profile{
				{Name: "default", State: "active"},
				{Name: "marketing", State: "active"},
			}},
		}
		deps := newTestDeps(t, client)
		originalGetenv := deps.getenv
		deps.getenv = func(name string) string {
			if name == "GH_TOKEN" {
				return "session-env-inspection-secret-canary"
			}
			return originalGetenv(name)
		}
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
			cfg.Providers["custom"] = compozyconfig.ProviderConfig{
				Command: "custom acp",
				SessionEnv: compozyconfig.SessionEnv{
					"GH_TOKEN": {Ref: "env:GH_TOKEN", Required: true},
				},
				AuthMode: compozyconfig.ProviderAuthModeBoundSecret,
				CredentialSlots: []compozyconfig.ProviderCredentialSlot{
					{
						Name:      "api_key",
						TargetEnv: "CUSTOM_API_KEY",
						SecretRef: "vault:providers/custom/api_key",
						Kind:      "api_key",
						Required:  true,
					},
				},
			}
			return cfg, nil
		}

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"--profile",
			"marketing",
			"provider",
			"inspect",
			"custom",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("provider inspect error = %v", err)
		}
		var record providerAuthStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider inspect) error = %v", err)
		}
		if len(record.Credentials) != 1 || record.Credentials[0].Source != "user (default)" {
			t.Fatalf("Credentials = %#v, want selected-profile source labels", record.Credentials)
		}
		if len(record.SessionEnv) != 1 || !record.SessionEnv[0].Present || record.SessionEnv[0].Source != "env" ||
			record.SessionEnv[0].SecretRef != "env:GH_TOKEN" {
			t.Fatalf("SessionEnv = %#v, want reference-only presence and source", record.SessionEnv)
		}
		if strings.Contains(stdout, "session-env-inspection-secret-canary") {
			t.Fatal("provider inspect leaked the declared environment value")
		}
	})
}

func TestProviderDaemonCommands(t *testing.T) {
	t.Parallel()

	t.Run("Should list providers through daemon client", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			listProvidersFn: func(_ context.Context) (contract.ProviderListResponse, error) {
				return contract.ProviderListResponse{
					Providers: []contract.ProviderSummaryPayload{
						{
							Name:        "public",
							DisplayName: "Public",
							Default:     true,
							AuthStatus: contract.ProviderAuthStatusPayload{
								Mode:    "none",
								State:   contract.ProviderAuthStateNone,
								Message: "No auth required.",
							},
						},
					},
				}, nil
			},
		}
		deps := newTestDeps(t, client)

		stdout, _, err := executeRootCommand(t, deps, "provider", "list", "-o", "json")
		if err != nil {
			t.Fatalf("provider list error = %v", err)
		}

		var record contract.ProviderListResponse
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider list) error = %v", err)
		}
		if got, want := record.Providers[0].AuthStatus.State, contract.ProviderAuthStateNone; got != want {
			t.Fatalf("AuthStatus.State = %q, want %q", got, want)
		}
	})

	t.Run("Should show each provider's enabled state in the list", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			listProvidersFn: func(_ context.Context) (contract.ProviderListResponse, error) {
				return contract.ProviderListResponse{
					Providers: []contract.ProviderSummaryPayload{
						{Name: "codex", Default: true, Enabled: true},
						{Name: "gemini", Enabled: false},
					},
				}, nil
			},
		}
		deps := newTestDeps(t, client)

		stdout, _, err := executeRootCommand(t, deps, "provider", "list", "-o", "json")
		if err != nil {
			t.Fatalf("provider list -o json error = %v", err)
		}
		var record struct {
			Providers []map[string]any `json:"providers"`
		}
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider list) error = %v", err)
		}
		if got, ok := record.Providers[1]["enabled"]; !ok || got != false {
			t.Fatalf("gemini enabled = %v present=%v, want explicit false", got, ok)
		}

		human, _, err := executeRootCommand(t, deps, "provider", "list", "-o", "human")
		if err != nil {
			t.Fatalf("provider list -o human error = %v", err)
		}
		if !strings.Contains(strings.ToUpper(human), "ENABLED") || !strings.Contains(human, "false") {
			t.Fatalf("provider list human output = %q, want an ENABLED column with false for gemini", human)
		}
	})

	t.Run("Should list providers for the selected profile", func(t *testing.T) {
		t.Parallel()

		var gotProfile string
		client := &profileAwareStubClient{
			stubClient: withWorkspaceResolution(&stubClient{
				listProvidersFn: func(ctx context.Context) (contract.ProviderListResponse, error) {
					gotProfile = profileQueryValues(ctx, nil).Get(profileFlagName)
					return contract.ProviderListResponse{}, nil
				},
			}),
			profileClientStub: &profileClientStub{profiles: []contract.Profile{
				{Name: "default", State: "active"},
				{Name: "marketing", State: "active"},
			}},
		}
		deps := newTestDeps(t, client)

		if _, _, err := executeRootCommand(
			t,
			deps,
			"--profile",
			"marketing",
			"provider",
			"list",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("provider list error = %v", err)
		}
		if gotProfile != "marketing" {
			t.Fatalf("provider list profile query = %q, want marketing", gotProfile)
		}
	})

	t.Run("Should run remote auth status through daemon client", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			probeProviderAuthFn: func(_ context.Context, providerID string) (contract.ProviderAuthProbeResponse, error) {
				if providerID != "codex" {
					t.Fatalf("providerID = %q, want codex", providerID)
				}
				return contract.ProviderAuthProbeResponse{
					Provider: "codex",
					AuthStatus: contract.ProviderAuthStatusPayload{
						Mode:  "native_cli",
						State: contract.ProviderAuthStateNeedsLogin,
						Code:  contract.CodeProviderNotAuthenticated,
					},
					Probe: &contract.ProviderAuthProbeResult{ExitCode: 1, Stderr: "not logged in"},
				}, nil
			},
		}
		deps := newTestDeps(t, client)

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "codex", "--remote", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status --remote error = %v", err)
		}

		var record contract.ProviderAuthProbeResponse
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider auth probe) error = %v", err)
		}
		if got, want := record.AuthStatus.Code, contract.CodeProviderNotAuthenticated; got != want {
			t.Fatalf("AuthStatus.Code = %q, want %q", got, want)
		}
	})
}

// nativeStatusDeps configures a native-CLI provider whose local status command counts its runs.
func nativeStatusDeps(t *testing.T, client DaemonClient, localRuns *int) commandDeps {
	t.Helper()
	deps := newTestDeps(t, client)
	deps.loadConfig = func() (compozyconfig.Config, error) {
		cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
		cfg.Providers["native"] = compozyconfig.ProviderConfig{
			Command:       "native-agent acp",
			AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
			AuthStatusCmd: "status-helper auth status",
		}
		return cfg, nil
	}
	deps.resolveProviderAuthCommand = func(_ context.Context, command string, _ []string, _ string) (string, error) {
		return "/bin/" + command, nil
	}
	deps.runProviderAuthCommand = func(context.Context, providerAuthCommandSpec) (providerAuthCommandResult, error) {
		*localRuns++
		return providerAuthCommandResult{ExitCode: 1, Stderr: "not logged in"}, nil
	}
	return deps
}

// nativeDaemonStatus is the daemon's view of the "native" provider that nativeStatusDeps configures.
func nativeDaemonStatus(state string) contract.ProviderAuthStatusPayload {
	provider := compozyconfig.ProviderConfig{AuthMode: compozyconfig.ProviderAuthModeNativeCLI}
	return contract.ProviderAuthStatusPayload{
		Mode:       "native_cli",
		EnvPolicy:  string(provider.EffectiveEnvPolicy()),
		HomePolicy: string(provider.EffectiveHomePolicy()),
		StatusCmd:  "status-helper auth status",
		State:      state,
		Login:      contract.ProviderLoginDescriptorPayload{Presence: "present"},
	}
}

func daemonAuthenticatedProbe(calls *int) *stubClient {
	return &stubClient{
		probeProviderAuthFn: func(_ context.Context, providerID string) (contract.ProviderAuthProbeResponse, error) {
			*calls++
			return contract.ProviderAuthProbeResponse{
				Provider:   providerID,
				AuthStatus: nativeDaemonStatus("authenticated"),
				Probe:      &contract.ProviderAuthProbeResult{ExitCode: 0, Stdout: "Logged in", DurationMs: 9},
			}, nil
		},
	}
}

func decodeAuthStatus(t *testing.T, stdout string) providerAuthStatusRecord {
	t.Helper()
	var record providerAuthStatusRecord
	if err := json.Unmarshal([]byte(stdout), &record); err != nil {
		t.Fatalf("json.Unmarshal(provider auth status) error = %v", err)
	}
	return record
}

func TestProviderAuthStatusProbeSource(t *testing.T) {
	t.Parallel()

	t.Run("Should probe through the local daemon when it answers", func(t *testing.T) {
		t.Parallel()
		var daemonCalls, localRuns int
		client := daemonAuthenticatedProbe(&daemonCalls)
		deps := nativeStatusDeps(t, client, &localRuns)
		const socket = "/run/compozy-test/compozyd.sock"
		loadConfig := deps.loadConfig
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg, err := loadConfig()
			cfg.Daemon.Socket = socket
			return cfg, err
		}
		var targets []ClientTarget
		deps.newClient = func(target ClientTarget) (DaemonClient, error) {
			targets = append(targets, target)
			return client, nil
		}
		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "native", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status error = %v", err)
		}
		if len(targets) == 0 || targets[len(targets)-1] != LocalClientTarget(socket) {
			t.Fatalf("daemon probe targets = %#v, want the local socket %s", targets, socket)
		}
		record := decodeAuthStatus(t, stdout)
		if record.Login.Presence != authproviders.ProviderLoginPresencePresent {
			t.Fatalf("Login.Presence = %q, want the daemon's present", record.Login.Presence)
		}
		if record.State != "authenticated" || record.ProbeSource != providerProbeSourceDaemon {
			t.Fatalf("State/ProbeSource = %q/%q, want authenticated/daemon", record.State, record.ProbeSource)
		}
		if record.Probe == nil || record.Probe.DurationMs != 9 || daemonCalls != 1 || localRuns != 0 {
			t.Fatalf("probe = %#v, daemon calls %d, local runs %d", record.Probe, daemonCalls, localRuns)
		}
	})

	for _, tc := range []struct {
		name    string
		failure error
	}{
		{"Should fall back to the local probe when the daemon is unreachable",
			errors.New("dial unix compozy.sock: connect: connection refused")},
		{"Should fall back to the local probe when the daemon rejects the provider",
			errors.New("provider_not_found")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var localRuns int
			client := &stubClient{
				probeProviderAuthFn: func(context.Context, string) (contract.ProviderAuthProbeResponse, error) {
					return contract.ProviderAuthProbeResponse{}, tc.failure
				},
			}
			deps := nativeStatusDeps(t, client, &localRuns)
			stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "native", "-o", "json")
			if err != nil {
				t.Fatalf("provider auth status error = %v", err)
			}
			record := decodeAuthStatus(t, stdout)
			if record.ProbeSource != providerProbeSourceLocal || record.State != "needs_login" || localRuns != 1 {
				t.Fatalf("ProbeSource/State = %q/%q, local runs %d", record.ProbeSource, record.State, localRuns)
			}
		})
	}

	t.Run("Should fall back to the local probe when the daemon probed other settings", func(t *testing.T) {
		t.Parallel()
		var localRuns int
		stale := nativeDaemonStatus("authenticated")
		stale.StatusCmd = "status-helper auth status --old"
		client := &stubClient{
			probeProviderAuthFn: func(context.Context, string) (contract.ProviderAuthProbeResponse, error) {
				return contract.ProviderAuthProbeResponse{Provider: "native", AuthStatus: stale}, nil
			},
		}
		deps := nativeStatusDeps(t, client, &localRuns)
		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "native", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status error = %v", err)
		}
		record := decodeAuthStatus(t, stdout)
		if record.ProbeSource != providerProbeSourceLocal || record.State != "needs_login" || localRuns != 1 {
			t.Fatalf("ProbeSource/State = %q/%q, local runs %d", record.ProbeSource, record.State, localRuns)
		}
	})

	t.Run("Should probe an ACP-only provider locally because the daemon reports no ACP command", func(t *testing.T) {
		t.Parallel()
		var daemonCalls int
		deps := newTestDeps(t, daemonAuthenticatedProbe(&daemonCalls))
		deps.resolveProviderAuthCommand = agyTestResolver(t)
		deps.runACPProbe = func(context.Context, acp.SessionInspectionRequest) error {
			return errors.New("ACP session/new failed: not authenticated")
		}
		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "agy", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth status agy error = %v", err)
		}
		record := decodeAuthStatus(t, stdout)
		if record.ProbeSource != providerProbeSourceLocal || record.State != "needs_login" || daemonCalls != 0 {
			t.Fatalf("ProbeSource/State = %q/%q, daemon calls %d", record.ProbeSource, record.State, daemonCalls)
		}
	})

	t.Run("Should probe locally with --local even when the daemon answers", func(t *testing.T) {
		t.Parallel()
		var daemonCalls, localRuns int
		deps := nativeStatusDeps(t, daemonAuthenticatedProbe(&daemonCalls), &localRuns)
		stdout, _, err := executeRootCommand(
			t, deps, "provider", "auth", "status", "native", "--local", "-o", "json",
		)
		if err != nil {
			t.Fatalf("provider auth status --local error = %v", err)
		}
		record := decodeAuthStatus(t, stdout)
		if record.ProbeSource != providerProbeSourceLocal || daemonCalls != 0 || localRuns != 1 {
			t.Fatalf("ProbeSource %q, daemon calls %d, local runs %d", record.ProbeSource, daemonCalls, localRuns)
		}
	})

	t.Run("Should run no probe and report no source with --no-probe", func(t *testing.T) {
		t.Parallel()
		var daemonCalls, localRuns int
		deps := nativeStatusDeps(t, daemonAuthenticatedProbe(&daemonCalls), &localRuns)
		stdout, _, err := executeRootCommand(
			t, deps, "provider", "auth", "status", "native", "--no-probe", "-o", "json",
		)
		if err != nil {
			t.Fatalf("provider auth status --no-probe error = %v", err)
		}
		if strings.Contains(stdout, "probe_source") || daemonCalls != 0 || localRuns != 0 {
			t.Fatalf("stdout %s, daemon calls %d, local runs %d", stdout, daemonCalls, localRuns)
		}
	})

	t.Run("Should reject --local together with --remote", func(t *testing.T) {
		t.Parallel()
		var daemonCalls, localRuns int
		deps := nativeStatusDeps(t, daemonAuthenticatedProbe(&daemonCalls), &localRuns)
		_, _, err := executeRootCommand(t, deps, "provider", "auth", "status", "native", "--local", "--remote")
		if err == nil || !strings.Contains(err.Error(), "--local and --remote cannot be used together") {
			t.Fatalf("error = %v, want the flag conflict", err)
		}
	})
}

func TestProviderAuthLoginCommand(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		loginCommand  string
		statusCommand string
		acpMethod     string
	}{
		{name: "Should publish the daemon verdict after ACP login", acpMethod: "oauth-personal"},
		{name: "Should publish the daemon verdict after native login", loginCommand: "login-helper login",
			statusCommand: "login-helper status"},
		{name: "Should publish the daemon verdict after native login with ACP readiness",
			loginCommand: "login-helper login", acpMethod: "copilot-login"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			const providerID = "login-target"
			deps := newTestDeps(t, nil)
			cfg, err := deps.loadConfig()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Providers[providerID] = compozyconfig.ProviderConfig{
				Command: "login-helper acp", AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
				AuthLoginCmd: tc.loginCommand, AuthStatusCmd: tc.statusCommand, AuthACPMethod: tc.acpMethod,
			}
			deps.loadConfig = func() (compozyconfig.Config, error) { return cfg, nil }
			deps.lookPath = func(command string) (string, error) { return "/test/bin/" + command, nil }
			deps.resolveProviderAuthCommand = func(_ context.Context, command string, _ []string, _ string) (string, error) {
				return deps.lookPath(command)
			}
			ready := false
			deps.runACPLogin = func(context.Context, acp.AuthenticationRequest) error {
				ready = true
				return nil
			}
			deps.runProviderAuthLoginCommand = func(
				context.Context, providerAuthCommandSpec,
			) (providerAuthCommandResult, error) {
				ready = true
				return providerAuthCommandResult{}, nil
			}
			deps.runACPProbe = func(context.Context, acp.SessionInspectionRequest) error {
				if !ready {
					return errors.New("not authenticated")
				}
				return nil
			}
			deps.runProviderAuthCommand = func(
				context.Context, providerAuthCommandSpec,
			) (providerAuthCommandResult, error) {
				if !ready {
					return providerAuthCommandResult{ExitCode: 1, Stderr: "not logged in"}, nil
				}
				return providerAuthCommandResult{Stdout: "logged in"}, nil
			}
			client := providerLoginHandlerClient(t, deps, &cfg)
			deps.newClient = func(target ClientTarget) (DaemonClient, error) {
				if target.kind != clientTargetLocal {
					t.Fatalf("login probe target kind = %q, want the local socket", target.kind)
				}
				return client, nil
			}
			before, err := client.ProbeProviderAuth(t.Context(), providerID)
			if err != nil || before.AuthStatus.State != contract.ProviderAuthStateNeedsLogin {
				t.Fatalf("pre-login probe = %#v, error = %v, want needs_login", before.AuthStatus, err)
			}
			stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "login", providerID, "-o", "json")
			if err != nil {
				t.Fatalf("provider auth login error = %v", err)
			}
			record := decodeAuthStatus(t, stdout)
			if record.State != contract.ProviderAuthStateAuthenticated ||
				record.ProbeSource != providerProbeSourceLocal {
				t.Fatalf("login result = %#v, want authenticated local verdict", record)
			}
			inventory, err := client.ListProviders(t.Context())
			if err != nil {
				t.Fatalf("ListProviders() error = %v", err)
			}
			i := slices.IndexFunc(inventory.Providers, func(provider contract.ProviderSummaryPayload) bool {
				return provider.Name == providerID
			})
			if i < 0 || inventory.Providers[i].AuthStatus.State != contract.ProviderAuthStateAuthenticated {
				t.Fatalf("provider inventory = %#v, want %s authenticated", inventory, providerID)
			}
		})
	}

	t.Run("Should run configured native login command locally", func(t *testing.T) {
		t.Parallel()

		const loginCommand = "QA_LOGIN_TOKEN=raw-env-secret codex login --tenant hidden-account"
		deps := newTestDeps(t, nil)
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
			cfg.Providers["codex"] = compozyconfig.ProviderConfig{
				AuthLoginCmd: loginCommand,
			}
			return cfg, nil
		}
		deps.lookPath = func(name string) (string, error) {
			if name != "codex" {
				t.Fatalf("lookPath(%q), want codex", name)
			}
			return "/usr/local/bin/codex", nil
		}
		deps.runProviderAuthLoginCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			if spec.Command != loginCommand {
				t.Fatalf("Login command = %q, want configured command", spec.Command)
			}
			return providerAuthCommandResult{ExitCode: 0}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "login", "codex", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth login error = %v", err)
		}

		var record providerAuthStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider auth login) error = %v", err)
		}
		if got, want := record.State, "unknown"; got != want {
			t.Fatalf("State = %q, want %q", got, want)
		}
		if record.Code != "provider_classification_unknown" {
			t.Fatalf("Code = %q, want provider_classification_unknown", record.Code)
		}
		if !record.Login.Configured || record.Login.Executable != "codex" ||
			record.Login.Presence != authproviders.ProviderLoginPresencePresent {
			t.Fatalf("Login = %#v, want present codex descriptor", record.Login)
		}
		for _, forbidden := range []string{
			"QA_LOGIN_TOKEN",
			"raw-env-secret",
			"hidden-account",
			"codex login",
			`"login_command":`,
		} {
			if strings.Contains(stdout, forbidden) {
				t.Fatalf("stdout leaked login detail %q: %s", forbidden, stdout)
			}
		}
	})

	t.Run("Should reject the removed print-command flag", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, nil)
		deps.runProviderAuthLoginCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			t.Fatalf("runProviderAuthLoginCommand(%q) called for removed flag", spec.Command)
			return providerAuthCommandResult{}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "login", "codex", "--print-command")
		if err == nil {
			t.Fatal("provider auth login --print-command error = nil, want unknown flag")
		}
		if !strings.Contains(err.Error(), "unknown flag: --print-command") {
			t.Fatalf("provider auth login --print-command error = %v, want unknown flag", err)
		}
		if strings.Contains(stdout, "codex login") {
			t.Fatalf("stdout leaked raw login command: %s", stdout)
		}
	})

	t.Run("Should expose builtin Pi login against the isolated Pi auth directory", func(t *testing.T) {
		t.Parallel()

		homePaths := mustTestHomePaths(t)
		deps := newTestDeps(t, nil)
		deps.resolveHome = func() (compozyconfig.HomePaths, error) {
			return homePaths, nil
		}
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(homePaths)
			cfg.Providers["pi"] = compozyconfig.ProviderConfig{
				EnvPolicy:  compozyconfig.ProviderEnvPolicyIsolated,
				HomePolicy: compozyconfig.ProviderHomePolicyIsolated,
			}
			return cfg, nil
		}
		deps.lookPath = func(name string) (string, error) {
			if name != "npx" {
				t.Fatalf("lookPath(%q), want npx", name)
			}
			return "/usr/local/bin/npx", nil
		}
		deps.runProviderAuthLoginCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			if spec.Command != "npx -y pi-acp@latest --terminal-login" {
				t.Fatalf("Login command = %q, want Pi terminal login", spec.Command)
			}
			if providerTestEnvValue(spec.Env, "PI_CODING_AGENT_DIR") == "" {
				t.Fatalf("Login env = %#v, want PI_CODING_AGENT_DIR", spec.Env)
			}
			return providerAuthCommandResult{ExitCode: 0}, nil
		}
		deps.runProviderAuthCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			t.Fatalf("runProviderAuthCommand(%q) called, want no status command after Pi login", spec.Command)
			return providerAuthCommandResult{}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "login", "pi", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth login error = %v", err)
		}

		var record providerAuthStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider auth login) error = %v", err)
		}
		if got, want := record.AuthMode, "native_cli"; got != want {
			t.Fatalf("AuthMode = %q, want %q", got, want)
		}
		if got, want := record.State, "unknown"; got != want {
			t.Fatalf("State = %q, want %q", got, want)
		}
		if !record.Login.Configured || record.Login.Executable != "npx" ||
			record.Login.Presence != authproviders.ProviderLoginPresencePresent {
			t.Fatalf("Login = %#v, want present npx descriptor", record.Login)
		}
		for _, forbidden := range []string{
			"npx -y pi-acp@latest --terminal-login",
			"PI_CODING_AGENT_DIR=",
			`"login_env":`,
			`"native_cli":`,
		} {
			if strings.Contains(stdout, forbidden) {
				t.Fatalf("stdout leaked forbidden login detail %q: %s", forbidden, stdout)
			}
		}
	})

	t.Run("Should run the builtin Copilot CLI login", func(t *testing.T) {
		t.Parallel()

		homePaths := mustTestHomePaths(t)
		deps := newTestDeps(t, nil)
		deps.resolveHome = func() (compozyconfig.HomePaths, error) {
			return homePaths, nil
		}
		deps.loadConfig = func() (compozyconfig.Config, error) {
			return compozyconfig.DefaultWithHome(homePaths), nil
		}
		deps.lookPath = func(name string) (string, error) {
			if name != "copilot" {
				t.Fatalf("lookPath(%q), want copilot", name)
			}
			return "/usr/local/bin/copilot", nil
		}
		ran := false
		deps.runProviderAuthLoginCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			if spec.Command != "copilot login" {
				t.Fatalf("Login command = %q, want copilot login", spec.Command)
			}
			ran = true
			return providerAuthCommandResult{ExitCode: 0}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "provider", "auth", "login", "copilot", "-o", "json")
		if err != nil {
			t.Fatalf("provider auth login copilot error = %v", err)
		}
		if !ran {
			t.Fatal("provider auth login copilot did not run the native login")
		}
		var record providerAuthStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(provider auth login) error = %v", err)
		}
		if !record.Login.Configured || record.Login.Executable != "copilot" ||
			record.Login.Presence != authproviders.ProviderLoginPresencePresent {
			t.Fatalf("Login = %#v, want present copilot descriptor", record.Login)
		}
	})

	t.Run("Should fail safely when native login CLI is missing", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, nil)
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
			cfg.Providers["local"] = compozyconfig.ProviderConfig{
				Command:      "local-agent acp",
				AuthMode:     compozyconfig.ProviderAuthModeNativeCLI,
				AuthLoginCmd: "missing-agent auth login",
			}
			return cfg, nil
		}
		deps.lookPath = func(name string) (string, error) {
			if name != "missing-agent" {
				t.Fatalf("lookPath(%q), want missing-agent", name)
			}
			return "", exec.ErrNotFound
		}
		deps.runProviderAuthCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			t.Fatalf("runProviderAuthCommand(%q) called, want missing CLI to stop first", spec.Command)
			return providerAuthCommandResult{}, nil
		}

		_, _, err := executeRootCommand(t, deps, "provider", "auth", "login", "local")
		if err == nil {
			t.Fatal("provider auth login missing CLI error = nil, want missing CLI error")
		}
		if !strings.Contains(err.Error(), `native CLI "missing-agent" was not found on PATH`) {
			t.Fatalf("provider auth login missing CLI error = %v, want missing CLI guidance", err)
		}
		if strings.Contains(err.Error(), "missing-agent auth login") {
			t.Fatalf("provider auth login missing CLI error leaked raw command: %v", err)
		}
	})

	t.Run("Should explain native login boundary when login command is missing", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, nil)
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
			cfg.Providers["local"] = compozyconfig.ProviderConfig{
				Command:  "local-agent acp",
				AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
			}
			return cfg, nil
		}
		deps.runProviderAuthCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			t.Fatalf("runProviderAuthCommand(%q) called, want missing login command to stop first", spec.Command)
			return providerAuthCommandResult{}, nil
		}

		_, _, err := executeRootCommand(t, deps, "provider", "auth", "login", "local", "-o", "json")
		if err == nil {
			t.Fatal("provider auth login local error = nil, want missing auth_login_command error")
		}
		if !strings.Contains(err.Error(), "set providers.local.auth_login_command") {
			t.Fatalf("provider auth login local error = %v, want config guidance", err)
		}
	})

	t.Run("Should reject builtin wrapped provider login without running Pi terminal auth", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, nil)
		deps.runProviderAuthCommand = func(
			_ context.Context,
			spec providerAuthCommandSpec,
		) (providerAuthCommandResult, error) {
			t.Fatalf("runProviderAuthCommand(%q) called, want no native login for wrapped provider", spec.Command)
			return providerAuthCommandResult{}, nil
		}

		_, _, err := executeRootCommand(t, deps, "provider", "auth", "login", "openrouter", "-o", "json")
		if err == nil {
			t.Fatal("provider auth login openrouter error = nil, want missing auth_login_command error")
		}
		if !strings.Contains(err.Error(), `provider "openrouter" does not define auth_login_command`) {
			t.Fatalf("provider auth login openrouter error = %v, want missing auth_login_command", err)
		}
	})
}

func providerLoginHandlerClient(t *testing.T, deps commandDeps, cfg *compozyconfig.Config) *daemonClient {
	t.Helper()
	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatal(err)
	}
	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
		Config: *cfg, HomePaths: homePaths,
		ProviderAuthCommandResolver: deps.resolveProviderAuthCommand,
		ProviderAuthRunner:          deps.runProviderAuthCommand,
		ProviderACPProbe:            deps.runACPProbe,
		ProviderAuthVerdicts:        authproviders.NewAuthVerdicts(),
	})
	router := gin.New()
	router.POST("/api/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
	router.GET("/api/providers", handlers.ListProviders)
	return &daemonClient{
		target: LocalClientTarget(homePaths.DaemonSocket),
		httpClient: &http.Client{Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			return response.Result(), nil
		})},
	}
}

func mustTestHomePaths(t *testing.T) compozyconfig.HomePaths {
	t.Helper()

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	return homePaths
}

func providerTestEnvValue(env []string, key string) string {
	prefix := key + "="
	for _, entry := range env {
		if value, ok := strings.CutPrefix(entry, prefix); ok {
			return value
		}
	}
	return ""
}

func TestProviderCredentialSourceLabels(t *testing.T) {
	t.Parallel()

	t.Run("Should distinguish profile overrides from user fallback [E2E-007]", func(t *testing.T) {
		t.Parallel()

		statuses := []providerCredentialStatusItem{
			{SecretRef: "vault:profiles/marketing/providers/openai/api_key"},
			{SecretRef: "vault:providers/openai/organization"},
		}
		labelProviderCredentialSources(statuses, "marketing")
		if got, want := statuses[0].Source, "profile marketing (override)"; got != want {
			t.Fatalf("override source = %q, want %q", got, want)
		}
		if got, want := statuses[1].Source, "user (default)"; got != want {
			t.Fatalf("fallback source = %q, want %q", got, want)
		}
	})
}

func TestProviderAuthLanguage(t *testing.T) {
	t.Run("Should format the verdict and keep credential names, source values and machine fields", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		record := providerAuthStatusRecord{
			Provider: "active", State: "needs_login", AuthMode: "native_cli", Code: "needs_login",
			DisplayName: "Presence", Message: "Sign in locally with compozy provider auth login active.",
			Login: authproviders.ProviderLoginDescriptor{
				Configured: true, Presence: authproviders.ProviderLoginPresencePresent,
				RecommendedAction: authproviders.ProviderFailureActionLogin, Executable: "running",
			},
			Credentials: []providerCredentialStatusItem{{
				Name: "missing", TargetEnv: "SECRET", Source: "profile active (override)", Required: true,
			}},
		}
		bundle := providerAuthStatusBundle(record)
		got, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"login necessário", "needs_login", "CLI nativa",
			"Faça login localmente com compozy provider auth login active.",
			"fazer login", "running", "missing", "SECRET", "perfil active (substituição)", "sim", "não",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("auth status = %q, want %q", got, want)
			}
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "needs_login") || !strings.Contains(toon, "native_cli") {
			t.Fatalf("auth TOON = %q, %v", toon, err)
		}
		data, err := json.Marshal(bundle.jsonValue)
		if err != nil || !strings.Contains(string(data), "profile active (override)") {
			t.Fatalf("auth JSON = %s, %v", data, err)
		}
	})
	t.Run("Should only translate the diagnostic prefix on remote probes", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := providerAuthProbeBundle(contract.ProviderAuthProbeResponse{
			Provider: "active",
			AuthStatus: contract.ProviderAuthStatusPayload{
				State:   "unknown",
				Message: "Provider ACP probe failed: active",
			},
			Probe: &contract.ProviderAuthProbeResult{Stderr: "No auth required."},
		})
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "Falha na verificação ACP do provider: active") ||
			!strings.Contains(got, "No auth required.") {
			t.Fatalf("remote probe = %q, %v", got, err)
		}
	})
	t.Run("Should keep provider display names apart from catalog values", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := providerListBundle(contract.ProviderListResponse{Providers: []contract.ProviderSummaryPayload{{
			Name: "active", DisplayName: "authenticated", Enabled: true,
			AuthStatus: contract.ProviderAuthStatusPayload{State: "authenticated", Mode: "bound_secret"},
		}}})
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "authenticated") || !strings.Contains(got, "autenticado") ||
			!strings.Contains(got, "segredo vinculado") || !strings.Contains(got, "sim") {
			t.Fatalf("provider list = %q, %v", got, err)
		}
	})
}

func TestProviderLoginLanguage(t *testing.T) {
	t.Run("Should keep the command and config path for a provider without native login", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := providerMissingAuthLoginCommandError("active", compozyconfig.ProviderConfig{
			AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
		})
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, `o provider "active" não define auth_login_command`) ||
			!strings.Contains(got, "configure providers.active.auth_login_command") ||
			!strings.Contains(err.Error(), "set providers.active.auth_login_command") {
			t.Fatalf("human login failure = %q, machine = %v", got, err)
		}
	})
	t.Run("Should preserve agy command overrides and login instructions", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := providerMissingNativeCLIError("agy", compozyconfig.ProviderConfig{}, &providerNativeCLIStatusRecord{
			Command: "agy_acp_server", Source: "auth_login_command",
		})
		got, ok := renderHumanExecutionError(err)
		const hint = "O servidor independente" //nolint:misspell // pt-BR catalog text
		if !ok || !strings.Contains(got, hint) || !strings.Contains(got, "providers.agy.auth_login_command") ||
			!strings.Contains(got, "compozy provider auth login agy") ||
			!strings.Contains(err.Error(), "The standalone server in providers.agy.auth_login_command") {
			t.Fatalf("human agy hint = %q, machine = %v", got, err)
		}
	})
	t.Run("Should keep ACP method IDs and pass through unrelated failures", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := mapACPLoginError("running", false, &acp.AuthMethodUnavailableError{MethodID: "running"})
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, `método ACP "running"`) || !strings.Contains(err.Error(), "not advertised") {
			t.Fatalf("human method = %q, machine = %v", got, err)
		}
		other := errors.New("active")
		if !errors.Is(mapACPLoginError("running", false, other), other) {
			t.Fatal("unexpected replacement of provider failure")
		}
	})
}

func newProxyStatusFixture() providerproxy.Status {
	return providerproxy.Status{
		State:   "connected",
		Version: "8.1.36",
		Providers: []providerproxy.ProviderStatus{
			{
				ProviderID:      "codex",
				ActiveRoute:     "proxy",
				CommandOverride: true,
				Pool:            providerproxy.Pool{Status: providerproxy.Open, Total: 3, Available: 2},
			},
		},
	}
}

type failingWriter struct {
	failOn int
	writes int
	err    error
}

func (w *failingWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes >= w.failOn {
		return 0, w.err
	}
	return len(p), nil
}

func TestProviderProxyOutput(t *testing.T) {
	for _, locale := range []string{"en", cliPortuguese} {
		for _, action := range []string{"connect", "status", "check", "off", "on", "disconnect"} {
			t.Run("Should render "+action+" output in "+locale, func(t *testing.T) {
				t.Setenv("COMPOZY_LANG", locale)
				v := newProxyStatusFixture()
				got := renderProxy(action, v)
				if action == "disconnect" {
					want := map[string]string{"en": "Disconnected", cliPortuguese: "Desconectado"}[locale]
					if !strings.Contains(got, want) {
						t.Fatal(got)
					}
					return
				}
				want := map[string]string{"en": "2 of 3 available", cliPortuguese: "2 de 3 disponíveis"}[locale]
				if !strings.Contains(got, "compozy config unset providers.codex.command") ||
					!strings.Contains(got, want) {
					t.Fatal(got)
				}
			})
		}
		for _, state := range []string{
			providerproxy.ReasonAddressNotAllowed,
			providerproxy.StateClientKeyRefused,
			providerproxy.StateManagementKeyRefused,
			providerproxy.StateUnreachable,
			providerproxy.ReasonOperatorOnly,
			providerproxy.StateUpdateRequired,
			providerproxy.ReasonProviderUnsupported,
			providerproxy.ReasonAccountNotFound,
			providerproxy.ReasonAccountRecheckIneligible,
		} {
			t.Run("Should render "+state+" action in "+locale, func(t *testing.T) {
				t.Setenv("COMPOZY_LANG", locale)
				v := newProxyStatusFixture()
				v.Error = providerproxy.ProblemForState(state, "https://example.org")
				if !strings.Contains(renderProxy("status", v), humanLabel(v.Error.Action)) {
					t.Fatal(state)
				}
			})
		}
	}
}

func TestProviderProxyPromptAndPrivateHTTPWarning(t *testing.T) {
	t.Run("Should return wrapped error when prompt label write fails without reading", func(t *testing.T) {
		f, err := os.CreateTemp(t.TempDir(), "prompt")
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if closeErr := f.Close(); closeErr != nil {
				t.Errorf("close temp file: %v", closeErr)
			}
		}()
		writeErr := errors.New("stderr closed")
		readCalled := false
		_, err = readProxyPrompt(
			t.Context(),
			f,
			&failingWriter{failOn: 1, err: writeErr},
			"Client key",
			func() ([]byte, error) {
				readCalled = true
				return []byte("secret"), nil
			},
		)
		if !errors.Is(err, writeErr) || readCalled {
			t.Fatalf("readProxyPrompt() err=%v readCalled=%v, want %v without read", err, readCalled, writeErr)
		}
	})
	t.Run("Should preserve password read error when trailing newline write also fails", func(t *testing.T) {
		f, err := os.CreateTemp(t.TempDir(), "prompt")
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if closeErr := f.Close(); closeErr != nil {
				t.Errorf("close temp file: %v", closeErr)
			}
		}()
		readErr := errors.New("tty read failed")
		writeErr := errors.New("newline failed")
		_, err = readProxyPrompt(
			t.Context(),
			f,
			&failingWriter{failOn: 2, err: writeErr},
			"Client key",
			func() ([]byte, error) { return nil, readErr },
		)
		if !errors.Is(err, readErr) {
			t.Fatalf("readProxyPrompt() err=%v, want %v", err, readErr)
		}
	})
	t.Run("Should return wrapped error when trailing newline write fails after read", func(t *testing.T) {
		f, err := os.CreateTemp(t.TempDir(), "prompt")
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if closeErr := f.Close(); closeErr != nil {
				t.Errorf("close temp file: %v", closeErr)
			}
		}()
		writeErr := errors.New("newline failed")
		_, err = readProxyPrompt(
			t.Context(),
			f,
			&failingWriter{failOn: 2, err: writeErr},
			"Client key",
			func() ([]byte, error) { return []byte("secret"), nil },
		)
		if !errors.Is(err, writeErr) {
			t.Fatalf("readProxyPrompt() err=%v, want %v", err, writeErr)
		}
	})
	t.Run("Should warn before private HTTP connect and stay quiet for loopback or HTTPS", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", "en")
		for _, tc := range []struct {
			name     string
			address  string
			wantWarn bool
		}{
			{"Should warn on private HTTP address", "http://192.168.1.20:8317", true},
			{"Should not warn on loopback HTTP address", "http://127.0.0.1:8317", false},
			{"Should not warn on HTTPS address", "https://proxy.example.org", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var stderr bytes.Buffer
				cmd := &cobra.Command{}
				cmd.SetErr(&stderr)
				body, err := providerProxyRequestBody(
					t.Context(),
					cmd,
					providerProxyConnectAction,
					[]string{tc.address},
					true,
					nil,
					false,
				)
				if err != nil {
					t.Fatalf("providerProxyRequestBody() error = %v", err)
				}
				req, ok := body.(providerproxy.ConnectRequest)
				if !ok {
					t.Fatalf("unexpected request body %T", body)
				}
				if req.AcknowledgePrivateHTTP != tc.wantWarn {
					t.Fatalf("AcknowledgePrivateHTTP = %v, want %v", req.AcknowledgePrivateHTTP, tc.wantWarn)
				}
				gotWarn := strings.Contains(stderr.String(), privateHTTPWarning)
				if gotWarn != tc.wantWarn {
					t.Fatalf("stderr = %q, wantWarn=%v", stderr.String(), tc.wantWarn)
				}
			})
		}
	})
}

func TestProviderProxyAgyNotesAndWarnings(t *testing.T) {
	statusCustom := providerproxy.Status{
		State:   "connected",
		Version: "8.1.36",
		Providers: []providerproxy.ProviderStatus{
			{
				ProviderID:      providerproxy.ProviderAgy,
				ActiveRoute:     providerproxy.ActiveRouteCustomCommand,
				CommandOverride: true,
				Pool:            providerproxy.Pool{Status: providerproxy.Open, Total: 2, Available: 2},
			},
		},
	}
	statusNoModels := providerproxy.Status{
		State:    "connected",
		Version:  "8.1.36",
		Warnings: []string{providerproxy.WarningAgyNoModels},
		Providers: []providerproxy.ProviderStatus{
			{
				ProviderID:  providerproxy.ProviderAgy,
				ActiveRoute: providerproxy.RouteDirect,
				Pool:        providerproxy.Pool{Status: providerproxy.Unknown},
			},
		},
	}

	const antigravityCustomNoteKey = "%s uses the proxy after you remove its custom command:"
	ptCustomNoteTemplate := portugueseOutput()[antigravityCustomNoteKey]
	if ptCustomNoteTemplate == "" || ptCustomNoteTemplate == antigravityCustomNoteKey {
		t.Fatalf("missing Portuguese translation for %q", antigravityCustomNoteKey)
	}

	for _, tc := range []struct {
		locale         string
		wantPermNote   string
		wantCustomNote string
		wantNoModels   string
	}{
		{
			locale:         "en",
			wantPermNote:   "Google Antigravity works only with approve-all permissions. This limit stays the same.",
			wantCustomNote: "Google Antigravity uses the proxy after you remove its custom command:",
			wantNoModels:   "Google Antigravity keeps direct sign-in because the proxy has no Antigravity models.",
		},
		{
			locale:         cliPortuguese,
			wantPermNote:   "O Google Antigravity funciona somente com permissões approve-all. Esse limite continua igual.",
			wantCustomNote: fmt.Sprintf(ptCustomNoteTemplate, "Google Antigravity"),
			wantNoModels:   "O Google Antigravity mantém o login direto porque o proxy não tem modelos do Antigravity.",
		},
	} {
		t.Run("Should explain the Antigravity route in "+tc.locale, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tc.locale)

			connectReads := renderProxyForPermissions("connect", statusCustom, compozyconfig.PermissionModeApproveReads)
			if !strings.Contains(connectReads, tc.wantPermNote) {
				t.Fatalf("connect output missing permission note:\n%s", connectReads)
			}
			if !strings.Contains(connectReads, tc.wantCustomNote) ||
				!strings.Contains(connectReads, "compozy config unset providers.agy.command") {
				t.Fatalf("connect output missing custom command note:\n%s", connectReads)
			}

			connectApproveAll := renderProxyForPermissions(
				"connect",
				statusCustom,
				compozyconfig.PermissionModeApproveAll,
			)
			if strings.Contains(connectApproveAll, tc.wantPermNote) {
				t.Fatalf("connect with approve-all unexpectedly printed permission note:\n%s", connectApproveAll)
			}

			statusOutput := renderProxyForPermissions("status", statusCustom, compozyconfig.PermissionModeApproveReads)
			if strings.Contains(statusOutput, tc.wantPermNote) {
				t.Fatalf("status output unexpectedly printed connect-only permission note:\n%s", statusOutput)
			}

			noModelsOutput := renderProxyForPermissions(
				"status",
				statusNoModels,
				compozyconfig.PermissionModeApproveReads,
			)
			if !strings.Contains(noModelsOutput, tc.wantNoModels) {
				t.Fatalf("status output missing no-models warning:\n%s", noModelsOutput)
			}
		})
	}
}

func TestProviderProxyRecheckOutput(t *testing.T) {
	for _, tc := range []struct {
		locale            string
		wantRecheckLine   string
		wantDisabledNote  string
		wantMissingKeyErr string
		wantMissingAction string
		wantServiceErrs   []string
	}{
		{
			locale:            "en",
			wantRecheckLine:   "Account acc_7f3a91 is available again.\n",
			wantDisabledNote:  "Automatic account rechecks are off because this CLIProxyAPI version has no verify endpoint.",
			wantMissingKeyErr: "The provider proxy has no management key.",
			wantMissingAction: "Add the management key to test accounts and see limits.",
			wantServiceErrs: []string{
				"The provider proxy service is unavailable.",
				"Invalid provider proxy request.",
				"Cannot save the provider proxy settings.",
			},
		},
		{
			locale:            cliPortuguese,
			wantRecheckLine:   "A conta acc_7f3a91 está disponível novamente.\n",
			wantDisabledNote:  "As reverificações automáticas de contas estão desativadas porque esta versão do CLIProxyAPI não tem o endpoint de verificação.",
			wantMissingKeyErr: "O proxy dos provedores não tem chave de gerenciamento.",
			wantMissingAction: "Adicione a chave de gerenciamento para testar contas e ver os limites.",
			wantServiceErrs: []string{
				"O serviço de proxy dos provedores está indisponível.",
				"Solicitação inválida do proxy dos provedores.",
				"Não foi possível salvar as configurações do proxy dos provedores.",
			},
		},
	} {
		t.Run("Should render manual recheck and endpoint-unavailable note in "+tc.locale, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tc.locale)
			if got := renderProxyRecheck("acc_7f3a91"); got != tc.wantRecheckLine {
				t.Fatalf("renderProxyRecheck() = %q, want %q", got, tc.wantRecheckLine)
			}
			v := newProxyStatusFixture()
			v.Recheck = providerproxy.RecheckStatus{
				Enabled:   true,
				Available: false,
				Reason:    providerproxy.RecheckReasonEndpointUnavailable,
			}
			if got := renderProxy("status", v); !strings.Contains(got, tc.wantDisabledNote) {
				t.Fatalf("status output missing disabled reason note:\n%s", got)
			}
			prob := providerproxy.ProblemForState(providerproxy.ReasonManagementKeyMissing, "")
			if got := providerUsageMessage(prob.Message); got != tc.wantMissingKeyErr {
				t.Fatalf("providerUsageMessage(%q) = %q, want %q", prob.Message, got, tc.wantMissingKeyErr)
			}
			if got := humanLabel(prob.Action); got != tc.wantMissingAction {
				t.Fatalf("humanLabel(%q) = %q, want %q", prob.Action, got, tc.wantMissingAction)
			}
			for i, message := range []string{
				"The provider proxy service is unavailable.",
				"Invalid provider proxy request.",
				"Cannot save the provider proxy settings.",
			} {
				if got := providerUsageMessage(message); got != tc.wantServiceErrs[i] {
					t.Fatalf("providerUsageMessage(%q) = %q, want %q", message, got, tc.wantServiceErrs[i])
				}
			}
		})
	}
}
