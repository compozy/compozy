package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	profilepkg "github.com/compozy/compozy/internal/profile"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/vault"
	"github.com/gin-gonic/gin"
)

func TestProviderAuthHandlers(t *testing.T) {
	t.Parallel()

	t.Run("Should return declared Vertex readiness without a native command or recovery proof", func(t *testing.T) {
		t.Parallel()
		cfg := providerAuthTestConfig(t)
		cfg.Providers["vertex"] = compozyconfig.ProviderConfig{
			Command:         "gemini",
			RuntimeProvider: "gemini",
			Vertex: &compozyconfig.ProviderVertexConfig{
				Project:            "project",
				Location:           "global",
				CredentialsFileRef: "vault:providers/vertex/adc",
			},
		}
		var ran, succeeded, recovered, retried bool
		handlers := NewBaseHandlers(
			&BaseHandlerConfig{
				Config:                cfg,
				Vault:                 providerCredentialVault{refs: []string{"vault:providers/vertex/adc"}},
				OnProviderAuthSuccess: func() { succeeded = true },
				Sessions: &providerAuthRecoverySessions{ready: func(string, string, string) bool {
					recovered = true
					return true
				}},
				ModelCatalog: &providerAuthRecoveryCatalog{
					retry: func(string, string, time.Time) { retried = true },
				},
				ProviderAuthCommandResolver: func(context.Context, string, []string, string) (string, error) { return "/test/bin/gemini", nil },
				ProviderAuthRunner: func(context.Context, authproviders.ProviderAuthCommandSpec) (authproviders.ProviderAuthCommandResult, error) {
					ran = true
					return authproviders.ProviderAuthCommandResult{}, nil
				},
			},
		)
		router := gin.New()
		router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
		response := httptest.NewRecorder()
		router.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/providers/vertex/auth/probe", http.NoBody),
		)
		var body contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || body.AuthStatus.State != "authenticated" || !body.AuthStatus.Unverified ||
			body.Probe != nil || body.AuthStatus.LastProbeAt != nil || ran || succeeded || recovered || retried {
			t.Fatalf("declared probe = %d %s, ran=%v", response.Code, response.Body.String(), ran)
		}
	})

	t.Run("Should signal same profile session and catalog recovery after a successful auth probe", func(t *testing.T) {
		t.Parallel()
		cfg := providerAuthTestConfig(t)
		var sessionRecovered, catalogRetried bool
		sessions := &providerAuthRecoverySessions{ready: func(profile, provider, fingerprint string) bool {
			sessionRecovered = true
			if profile != store.DefaultProfileID || provider != "native" ||
				fingerprint != authproviders.AuthenticationRouteFingerprint("native", cfg.Providers["native"]) {
				t.Errorf("unexpected recovery route: %s %s %s", profile, provider, fingerprint)
			}
			return true
		}}
		now := time.Date(2026, time.November, 20, 12, 0, 0, 0, time.UTC)
		catalog := &providerAuthRecoveryCatalog{retry: func(profileID, providerID string, before time.Time) {
			catalogRetried = true
			if profileID != store.DefaultProfileID || providerID != "native" || !before.Equal(now) {
				t.Errorf("unexpected catalog recovery scope: %s %s %s", profileID, providerID, before)
			}
		}}
		handlers := NewBaseHandlers(&BaseHandlerConfig{
			Config:                      cfg,
			Sessions:                    sessions,
			ModelCatalog:                catalog,
			Now:                         func() time.Time { return now },
			ProviderAuthCommandResolver: func(context.Context, string, []string, string) (string, error) { return "/test/bin/provider-cli", nil },
			ProviderAuthRunner: func(context.Context, authproviders.ProviderAuthCommandSpec) (authproviders.ProviderAuthCommandResult, error) {
				return authproviders.ProviderAuthCommandResult{Stdout: "logged in"}, nil
			},
		})
		router := gin.New()
		router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
		response := httptest.NewRecorder()
		router.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/providers/native/auth/probe", http.NoBody),
		)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "authenticated") {
			t.Fatalf("probe = %d %s, want authenticated", response.Code, response.Body.String())
		}
		if !sessionRecovered || !catalogRetried {
			t.Fatalf("session recovery = %t, catalog retry = %t, want both", sessionRecovered, catalogRetried)
		}
	})

	t.Run("Should use the active provider generation for inventory auth and agent admission", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		settings := &activeProviderSettings{config: providerAuthTestConfig(t)}
		handlers := NewBaseHandlers(&BaseHandlerConfig{
			Config:    compozyconfig.CloneConfig(&settings.config),
			Settings:  settings,
			HomePaths: homePaths,
		})
		router := gin.New()
		router.GET("/providers", handlers.ListProviders)
		router.GET("/providers/:provider_id", handlers.GetProvider)
		router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
		settings.config.Providers["local-overlay"] = compozyconfig.ProviderConfig{
			Command:         "sh",
			RuntimeProvider: "claude",
			ReviewerMode:    "auto",
			AuthMode:        compozyconfig.ProviderAuthModeNone,
			NoneSecurity:    compozyconfig.ProviderNoneSecurityLocalTransport,
		}
		for _, endpoint := range []struct{ method, path string }{
			{http.MethodGet, "/providers"},
			{http.MethodGet, "/providers/local-overlay"},
			{http.MethodPost, "/providers/local-overlay/auth/probe"},
		} {
			t.Run("Should expose the applied overlay through "+endpoint.method+" "+endpoint.path, func(t *testing.T) {
				response := httptest.NewRecorder()
				router.ServeHTTP(
					response,
					httptest.NewRequestWithContext(t.Context(), endpoint.method, endpoint.path, http.NoBody),
				)
				if endpoint.path == "/providers" &&
					!strings.Contains(response.Body.String(), `"reviewer_mode":"auto"`) {
					t.Fatalf("reviewer metadata: %s", response.Body.String())
				}
				if endpoint.path == "/providers" {
					// FE-1: a provider without a reviewer still sends reviewer_mode, empty.
					var inventory struct {
						Providers []map[string]any `json:"providers"`
					}
					if err := json.Unmarshal(response.Body.Bytes(), &inventory); err != nil {
						t.Fatal(err)
					}
					found := false
					for _, provider := range inventory.Providers {
						if provider["name"] != "native" {
							continue
						}
						found = true
						if mode, ok := provider["reviewer_mode"]; !ok || mode != "" {
							t.Fatalf("native reviewer_mode = %v present=%v, want explicit empty", mode, ok)
						}
					}
					if !found {
						t.Fatalf("native provider missing: %s", response.Body.String())
					}
				}
				if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "local-overlay") {
					t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
				}
			})
		}
		_, _, _, cfg, err := handlers.createAgentDraftAndPath(t.Context(), contract.CreateAgentRequest{
			Scope: contract.AgentCreateScopeGlobal,
			Agent: contract.CreateAgentPayload{
				Name:     "writer",
				Provider: "local-overlay",
				Prompt:   "Write project outlines.",
			},
		})
		if err != nil || cfg.Providers["local-overlay"].RuntimeProvider != "claude" {
			t.Fatalf("agent admission config = %#v, error = %v", cfg.Providers, err)
		}
		delete(settings.config.Providers, "local-overlay")
		response := httptest.NewRecorder()
		router.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/providers/local-overlay", http.NoBody),
		)
		if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "provider_not_installed") {
			t.Fatalf("removed provider status = %d, body = %s", response.Code, response.Body.String())
		}
		settings.err = errors.New("active generation unavailable")
		response = httptest.NewRecorder()
		router.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/providers", http.NoBody),
		)
		if response.Code != http.StatusInternalServerError ||
			!strings.Contains(response.Body.String(), settings.err.Error()) {
			t.Fatalf("unavailable generation status = %d, body = %s", response.Code, response.Body.String())
		}
	})

	t.Run("Should discard cached pre-start failure after successful reauthentication", func(t *testing.T) {
		t.Parallel()

		cfg := providerAuthTestConfig(t)
		provider := cfg.Providers["native"]
		starter := authproviders.NewPreStarter()
		authenticated := false
		calls := 0
		runner := func(context.Context, authproviders.ProviderAuthCommandSpec) (authproviders.ProviderAuthCommandResult, error) {
			calls++
			if authenticated {
				return authproviders.ProviderAuthCommandResult{Stdout: "logged in"}, nil
			}
			return authproviders.ProviderAuthCommandResult{ExitCode: 1, Stderr: "not logged in"}, nil
		}
		resolver := func(context.Context, string, []string, string) (string, error) {
			return "/test/bin/provider-cli", nil
		}
		env := &authproviders.ProbeEnv{
			ProviderName: "native",
			PreStartScope: authproviders.PreStartScope{
				WorkspaceID: "workspace", ProfileID: "profile", HomeIdentity: t.TempDir(),
			},
			LookPath:       func(string) (string, error) { return "/test/bin/provider-cli", nil },
			ResolveCommand: resolver,
			RunCommand:     runner,
		}
		for range 2 {
			report := starter.PreStart(t.Context(), provider, env)
			if report.Cause != nil || report.Item == nil || report.Item.Code != contract.CodeProviderNotAuthenticated {
				t.Fatalf("pre-start report = %#v, want cached authentication failure", report)
			}
		}
		if calls != 1 {
			t.Fatalf("initial probe calls = %d, want 1", calls)
		}
		authenticated = true
		handlers := NewBaseHandlers(&BaseHandlerConfig{
			Config: cfg, ProviderAuthRunner: runner, ProviderAuthCommandResolver: resolver,
			OnProviderAuthSuccess: starter.Clear,
		})
		router := gin.New()
		router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
		response := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"/providers/native/auth/probe",
			http.NoBody,
		)
		router.ServeHTTP(response, request)
		var payload contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode probe response: %v", err)
		}
		if response.Code != http.StatusOK || payload.AuthStatus.State != contract.ProviderAuthStateAuthenticated {
			t.Fatalf("probe status = %d, body = %s", response.Code, response.Body.String())
		}
		if report := starter.PreStart(t.Context(), provider, env); report.Cause != nil || report.Item != nil {
			t.Fatalf("pre-start after reauthentication = %#v, want success", report)
		}
		if calls != 3 {
			t.Fatalf("probe calls = %d, want original failure, live auth and refreshed pre-start", calls)
		}
	})

	t.Run("Should report the last live sign-in verdict on provider reads", func(t *testing.T) {
		t.Parallel()

		verdicts := authproviders.NewAuthVerdicts()
		var resolverErr error
		cfg := providerAuthTestConfig(t)
		handlers := NewBaseHandlers(&BaseHandlerConfig{
			Config: cfg,
			ProviderAuthCommandResolver: func(context.Context, string, []string, string) (string, error) {
				if resolverErr != nil {
					return "", resolverErr
				}
				return "/test/bin/provider-cli", nil
			},
			ProviderAuthRunner: func(context.Context, authproviders.ProviderAuthCommandSpec) (authproviders.ProviderAuthCommandResult, error) {
				return authproviders.ProviderAuthCommandResult{Stdout: "logged in"}, nil
			},
			ProviderAuthVerdicts: verdicts,
		})
		router := gin.New()
		router.GET("/providers/:provider_id", handlers.GetProvider)
		router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
		read := func() contract.ProviderSummaryPayload {
			t.Helper()
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequestWithContext(
				t.Context(), http.MethodGet, "/providers/native", http.NoBody,
			))
			var payload contract.ProviderSummaryPayload
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &payload) != nil {
				t.Fatalf("get provider status = %d, body = %s", response.Code, response.Body.String())
			}
			return payload
		}
		if before := read(); before.AuthStatus.State != contract.ProviderAuthStateUnknown ||
			before.AuthStatus.LastProbeAt != nil {
			t.Fatalf("auth status before probe = %#v, want unverified", before.AuthStatus)
		}
		native, err := cfg.ResolveProvider("native")
		if err != nil {
			t.Fatalf("ResolveProvider(native) error = %v", err)
		}
		verdicts.Record("native", native, []string{"HOME=/session-seat"}, authproviders.Classification{
			State: authproviders.ProviderAuthStateAuthenticated,
		}, time.Now())
		if foreign := read(); foreign.AuthStatus.State != contract.ProviderAuthStateUnknown ||
			foreign.AuthStatus.LastProbeAt != nil {
			t.Fatalf("auth status for another auth home = %#v, want unverified", foreign.AuthStatus)
		}

		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequestWithContext(
			t.Context(), http.MethodPost, "/providers/native/auth/probe", http.NoBody,
		))
		if response.Code != http.StatusOK {
			t.Fatalf("probe status = %d, body = %s", response.Code, response.Body.String())
		}

		after := read()
		if after.AuthStatus.State != contract.ProviderAuthStateAuthenticated || after.AuthStatus.LastProbeAt == nil {
			t.Fatalf("auth status after probe = %#v, want authenticated with a check time", after.AuthStatus)
		}

		resolverErr = errors.New("open /test/bin/provider-cli: permission denied")
		failed := read()
		if failed.AuthStatus.State != contract.ProviderAuthStateUnknown || failed.AuthStatus.LastProbeAt != nil ||
			!strings.Contains(failed.AuthStatus.Message, "permission denied") {
			t.Fatalf(
				"auth status after resolver failure = %#v, want the declared error without a check time",
				failed.AuthStatus,
			)
		}
	})

	for _, tc := range []struct {
		name        string
		cancelProbe bool
	}{
		{name: "Should retain pre-start verdicts after a failed auth probe"},
		{name: "Should retain pre-start verdicts after a canceled auth probe", cancelProbe: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			invalidated := false
			handlers := NewBaseHandlers(&BaseHandlerConfig{
				Config: providerAuthTestConfig(t),
				ProviderAuthCommandResolver: func(context.Context, string, []string, string) (string, error) {
					return "/test/bin/provider-cli", nil
				},
				ProviderAuthRunner: func(context.Context, authproviders.ProviderAuthCommandSpec) (authproviders.ProviderAuthCommandResult, error) {
					if tc.cancelProbe {
						cancel()
						return authproviders.ProviderAuthCommandResult{Stdout: "logged in"}, nil
					}
					return authproviders.ProviderAuthCommandResult{ExitCode: 1, Stderr: "not logged in"}, nil
				},
				OnProviderAuthSuccess: func() { invalidated = true },
			})
			router := gin.New()
			router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
			response := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/providers/native/auth/probe", http.NoBody)
			router.ServeHTTP(response, request)
			var payload contract.ProviderAuthProbeResponse
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode probe response: %v", err)
			}
			if response.Code != http.StatusOK || payload.Provider != "native" {
				t.Fatalf("probe status = %d, body = %s", response.Code, response.Body.String())
			}
			if invalidated {
				t.Fatal("failed or canceled probe invalidated the pre-start cache")
			}
		})
	}

	t.Run("Should report explicit no auth provider state", func(t *testing.T) {
		t.Parallel()

		cfg := providerAuthTestConfig(t)
		router := providerAuthTestRouter(t, &cfg, nil)
		response := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(testutil.Context(t), http.MethodGet, "/providers/public", http.NoBody)
		router.ServeHTTP(response, req)

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", response.Code, response.Body.String())
		}
		var payload contract.ProviderSummaryPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(provider summary) error = %v", err)
		}
		if got, want := payload.AuthStatus.State, contract.ProviderAuthStateNone; got != want {
			t.Fatalf("AuthStatus.State = %q, want %q", got, want)
		}
		if got, want := payload.AuthStatus.Message, authproviders.ProviderAuthNoAuthRequiredMessage; got != want {
			t.Fatalf("AuthStatus.Message = %q, want %q", got, want)
		}
		if got, want := payload.RuntimeStrategy, contract.ProviderRuntimeStrategySessionConfig; got != want {
			t.Fatalf("RuntimeStrategy = %q, want %q", got, want)
		}
	})

	t.Run("Should classify remote probe auth failure", func(t *testing.T) {
		t.Parallel()

		runner := func(
			_ context.Context,
			spec authproviders.ProviderAuthCommandSpec,
		) (authproviders.ProviderAuthCommandResult, error) {
			if spec.Command != "provider-cli auth status" {
				t.Fatalf("Command = %q, want provider status command", spec.Command)
			}
			if !spec.NoTTY {
				t.Fatal("NoTTY = false, want daemon probe to be non-interactive")
			}
			return authproviders.ProviderAuthCommandResult{
				ExitCode: 1,
				Stdout:   `{"loggedIn":false,"email":"private@example.test","orgId":"private-org-id","orgName":"Private Organization","access_token":"stdout-secret"}`,
				Stderr:   "HTTP 401 unauthorized token=stderr-secret compozy_claim_sensitive",
			}, nil
		}
		cfg := providerAuthTestConfig(t)
		router := providerAuthTestRouter(t, &cfg, runner)
		response := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(
			testutil.Context(t),
			http.MethodPost,
			"/providers/native/auth/probe",
			http.NoBody,
		)
		router.ServeHTTP(response, req)

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", response.Code, response.Body.String())
		}
		var payload contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(provider probe) error = %v", err)
		}
		if got, want := payload.AuthStatus.State, contract.ProviderAuthStateNeedsLogin; got != want {
			t.Fatalf("AuthStatus.State = %q, want %q", got, want)
		}
		if got, want := payload.AuthStatus.Code, contract.CodeProviderNotAuthenticated; got != want {
			t.Fatalf("AuthStatus.Code = %q, want %q", got, want)
		}
		if payload.Probe == nil {
			t.Fatal("Probe = nil, want redacted probe output")
		}
		probeOutput := payload.Probe.Stdout + payload.Probe.Stderr
		for _, leaked := range []string{"stdout-secret", "stderr-secret", "compozy_claim_sensitive", "private@example.test", "private-org-id", "Private Organization"} {
			if strings.Contains(probeOutput, leaked) {
				t.Fatalf("probe output = %#v leaked %q", payload.Probe, leaked)
			}
		}
		if !strings.Contains(probeOutput, "[REDACTED]") {
			t.Fatalf("probe output = %#v, want redaction marker", payload.Probe)
		}
	})

	t.Run("Should resolve the remote probe command once with its final runtime", func(t *testing.T) {
		t.Parallel()

		cfg := providerAuthTestConfig(t)
		wantDir, err := os.Getwd()
		if err != nil {
			t.Fatalf("os.Getwd() error = %v", err)
		}
		var resolveCalls int
		var resolvedEnv []string
		resolver := func(_ context.Context, command string, env []string, dir string) (string, error) {
			resolveCalls++
			if command != "provider-cli" {
				t.Fatalf("resolver command = %q, want provider-cli", command)
			}
			if dir != wantDir {
				t.Fatalf("resolver dir = %q, want daemon working directory %q", dir, wantDir)
			}
			resolvedEnv = append([]string(nil), env...)
			if resolveCalls > 1 {
				return "", errors.New("second auth status resolution must not occur")
			}
			return "/final/bin/provider-cli", nil
		}
		runner := func(
			_ context.Context,
			spec authproviders.ProviderAuthCommandSpec,
		) (authproviders.ProviderAuthCommandResult, error) {
			if got, want := spec.Executable, "/final/bin/provider-cli"; got != want {
				t.Fatalf("Executable = %q, want %q", got, want)
			}
			if !slices.Equal(spec.Args, []string{"auth", "status"}) {
				t.Fatalf("Args = %#v, want auth status", spec.Args)
			}
			if spec.Dir != wantDir {
				t.Fatalf("Dir = %q, want daemon working directory %q", spec.Dir, wantDir)
			}
			if !slices.Equal(spec.Env, resolvedEnv) {
				t.Fatalf("Env = %#v, want resolver env %#v", spec.Env, resolvedEnv)
			}
			return authproviders.ProviderAuthCommandResult{ExitCode: 0, Stdout: "logged in"}, nil
		}
		router := providerAuthTestRouterWithResolver(t, &cfg, runner, resolver)
		response := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(
			testutil.Context(t),
			http.MethodPost,
			"/providers/native/auth/probe",
			http.NoBody,
		)
		router.ServeHTTP(response, req)

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", response.Code, response.Body.String())
		}
		if got, want := resolveCalls, 1; got != want {
			t.Fatalf("auth status resolver calls = %d, want %d", got, want)
		}
		var payload contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(provider auth probe) error = %v", err)
		}
		if got, want := payload.AuthStatus.State, contract.ProviderAuthStateAuthenticated; got != want {
			t.Fatalf("AuthStatus.State = %q, want %q", got, want)
		}
		if payload.Probe == nil || payload.Probe.Stdout != "logged in" {
			t.Fatalf("Probe = %#v, want final command result", payload.Probe)
		}
	})

	t.Run("Should pin a missing remote probe command without running it", func(t *testing.T) {
		t.Parallel()

		cfg := providerAuthTestConfig(t)
		resolveCalls := 0
		resolver := func(context.Context, string, []string, string) (string, error) {
			resolveCalls++
			if resolveCalls == 1 {
				return "", exec.ErrNotFound
			}
			return "/later/bin/provider-cli", nil
		}
		runner := func(
			_ context.Context,
			spec authproviders.ProviderAuthCommandSpec,
		) (authproviders.ProviderAuthCommandResult, error) {
			t.Fatalf("ProviderAuthRunner(%q) called after missing resolution", spec.Command)
			return authproviders.ProviderAuthCommandResult{}, nil
		}
		router := providerAuthTestRouterWithResolver(t, &cfg, runner, resolver)
		response := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(
			testutil.Context(t),
			http.MethodPost,
			"/providers/native/auth/probe",
			http.NoBody,
		)
		router.ServeHTTP(response, req)

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", response.Code, response.Body.String())
		}
		if got, want := resolveCalls, 1; got != want {
			t.Fatalf("auth status resolver calls = %d, want %d", got, want)
		}
		var payload contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(provider auth probe) error = %v", err)
		}
		if got, want := payload.AuthStatus.State, contract.ProviderAuthStateMissingCLI; got != want {
			t.Fatalf("AuthStatus.State = %q, want %q", got, want)
		}
		if got, want := payload.AuthStatus.Code, contract.CodeProviderCLIMissing; got != want {
			t.Fatalf("AuthStatus.Code = %q, want %q", got, want)
		}
		if payload.Probe != nil {
			t.Fatalf("Probe = %#v, want no probe after missing resolution", payload.Probe)
		}
	})

	t.Run("Should keep an operational remote probe resolution failure unknown", func(t *testing.T) {
		t.Parallel()

		cfg := providerAuthTestConfig(t)
		resolveCalls := 0
		resolver := func(context.Context, string, []string, string) (string, error) {
			resolveCalls++
			if resolveCalls == 1 {
				return "", errors.New("resolver failed token=api-resolution-secret")
			}
			return "/later/bin/provider-cli", nil
		}
		runner := func(
			_ context.Context,
			spec authproviders.ProviderAuthCommandSpec,
		) (authproviders.ProviderAuthCommandResult, error) {
			t.Fatalf("ProviderAuthRunner(%q) called after resolver failure", spec.Command)
			return authproviders.ProviderAuthCommandResult{}, nil
		}
		router := providerAuthTestRouterWithResolver(t, &cfg, runner, resolver)
		response := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(
			testutil.Context(t),
			http.MethodPost,
			"/providers/native/auth/probe",
			http.NoBody,
		)
		router.ServeHTTP(response, req)

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", response.Code, response.Body.String())
		}
		if got, want := resolveCalls, 1; got != want {
			t.Fatalf("auth status resolver calls = %d, want %d", got, want)
		}
		var payload contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(provider auth probe) error = %v", err)
		}
		if got, want := payload.AuthStatus.State, contract.ProviderAuthStateUnknown; got != want {
			t.Fatalf("AuthStatus.State = %q, want %q", got, want)
		}
		if got, want := payload.AuthStatus.Code, contract.CodeProviderClassificationUnknown; got != want {
			t.Fatalf("AuthStatus.Code = %q, want %q", got, want)
		}
		if payload.Probe != nil {
			t.Fatalf("Probe = %#v, want no probe after resolver failure", payload.Probe)
		}
		if strings.Contains(response.Body.String(), "api-resolution-secret") {
			t.Fatalf("body = %s, leaked resolver secret", response.Body.String())
		}
		if !strings.Contains(payload.AuthStatus.Message, "[REDACTED]") {
			t.Fatalf("AuthStatus.Message = %q, want redaction marker", payload.AuthStatus.Message)
		}
	})

	t.Run("Should distinguish missing providers from invalid provider configuration", func(t *testing.T) {
		t.Parallel()

		cfg := providerAuthTestConfig(t)
		cfg.Providers["bad"] = compozyconfig.ProviderConfig{
			Command:  "bad-provider acp",
			AuthMode: compozyconfig.ProviderAuthModeNone,
			CredentialSlots: []compozyconfig.ProviderCredentialSlot{{
				Name:      "api",
				TargetEnv: "BAD_API_KEY",
				SecretRef: "env:BAD_API_KEY",
				Required:  true,
			}},
		}
		router := providerAuthTestRouter(t, &cfg, nil)

		missing := httptest.NewRecorder()
		missingReq := httptest.NewRequestWithContext(
			testutil.Context(t),
			http.MethodGet,
			"/providers/missing",
			http.NoBody,
		)
		router.ServeHTTP(missing, missingReq)
		if missing.Code != http.StatusNotFound {
			t.Fatalf("missing provider status = %d body = %s, want 404", missing.Code, missing.Body.String())
		}

		invalid := httptest.NewRecorder()
		invalidReq := httptest.NewRequestWithContext(
			testutil.Context(t),
			http.MethodGet,
			"/providers/bad",
			http.NoBody,
		)
		router.ServeHTTP(invalid, invalidReq)
		if invalid.Code != http.StatusInternalServerError {
			t.Fatalf("invalid provider status = %d body = %s, want 500", invalid.Code, invalid.Body.String())
		}
	})

	t.Run("Should report no auth required for remote none probe", func(t *testing.T) {
		t.Parallel()

		runner := func(
			_ context.Context,
			spec authproviders.ProviderAuthCommandSpec,
		) (authproviders.ProviderAuthCommandResult, error) {
			t.Fatalf("ProviderAuthRunner(%q) called, want no subprocess for auth_mode none", spec.Command)
			return authproviders.ProviderAuthCommandResult{}, nil
		}
		cfg := providerAuthTestConfig(t)
		router := providerAuthTestRouter(t, &cfg, runner)
		response := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(
			testutil.Context(t),
			http.MethodPost,
			"/providers/public/auth/probe",
			http.NoBody,
		)
		router.ServeHTTP(response, req)

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", response.Code, response.Body.String())
		}
		var payload contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(provider none probe) error = %v", err)
		}
		if got, want := payload.AuthStatus.State, contract.ProviderAuthStateNone; got != want {
			t.Fatalf("AuthStatus.State = %q, want %q", got, want)
		}
		if got, want := payload.AuthStatus.Message, authproviders.ProviderAuthNoAuthRequiredMessage; got != want {
			t.Fatalf("AuthStatus.Message = %q, want %q", got, want)
		}
		if payload.Probe != nil {
			t.Fatalf("Probe = %#v, want nil for auth_mode none", payload.Probe)
		}
	})
}

func providerAuthTestRouter(
	t *testing.T,
	cfg *compozyconfig.Config,
	runner authproviders.ProviderAuthCommandRunner,
) *gin.Engine {
	return providerAuthTestRouterWithResolver(t, cfg, runner, nil)
}

func providerAuthTestRouterWithResolver(
	t *testing.T,
	cfg *compozyconfig.Config,
	runner authproviders.ProviderAuthCommandRunner,
	resolver authproviders.ProviderAuthCommandResolver,
) *gin.Engine {
	t.Helper()

	gin.SetMode(gin.TestMode)
	if cfg == nil {
		cfg = &compozyconfig.Config{}
	}
	if resolver == nil {
		resolver = func(_ context.Context, command string, _ []string, _ string) (string, error) {
			return "/test/bin/" + command, nil
		}
	}
	handlers := NewBaseHandlers(&BaseHandlerConfig{
		Config:                      *cfg,
		ProviderAuthRunner:          runner,
		ProviderAuthCommandResolver: resolver,
	})
	router := gin.New()
	router.GET("/providers/:provider_id", handlers.GetProvider)
	router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
	return router
}

func providerAuthTestConfig(t *testing.T) compozyconfig.Config {
	t.Helper()

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	cfg := compozyconfig.DefaultWithHome(homePaths)
	cfg.Providers["public"] = compozyconfig.ProviderConfig{
		Command:      "public-provider acp",
		AuthMode:     compozyconfig.ProviderAuthModeNone,
		NoneSecurity: compozyconfig.ProviderNoneSecurityPublicReadonly,
	}
	cfg.Providers["native"] = compozyconfig.ProviderConfig{
		Command:       "provider-cli acp",
		AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
		AuthStatusCmd: "provider-cli auth status",
		AuthLoginCmd:  "provider-cli login",
	}
	return cfg
}

type activeProviderSettings struct {
	SettingsService
	config compozyconfig.Config
	err    error
}

func (s *activeProviderSettings) ActiveConfig(context.Context) (compozyconfig.Config, error) {
	return compozyconfig.CloneConfig(&s.config), s.err
}

func TestProviderInventoryEnabled(t *testing.T) {
	t.Parallel()

	t.Run("Should report live apply for the configured runtime provider", func(t *testing.T) {
		t.Parallel()
		cfg := providerAuthTestConfig(t)
		provider := cfg.Providers["public"]
		provider.RuntimeProvider = "claude"
		cfg.Providers["public"] = provider
		handlers := NewBaseHandlers(&BaseHandlerConfig{Config: cfg})
		router := gin.New()
		router.GET("/providers", handlers.ListProviders)
		router.GET("/providers/:provider_id", handlers.GetProvider)

		var inventory contract.ProviderListResponse
		serveProviderJSON(t, router, "/providers", &inventory)
		liveApply := map[string]contract.ProviderRuntimeLiveApply{}
		for _, option := range inventory.Providers {
			liveApply[option.Name] = option.RuntimeLiveApply
		}
		if liveApply["public"] != contract.ProviderRuntimeLiveApplyNextStep {
			t.Fatalf("public live apply = %q, want next_step", liveApply["public"])
		}

		var detail contract.ProviderSummaryPayload
		serveProviderJSON(t, router, "/providers/public", &detail)
		if detail.RuntimeLiveApply != contract.ProviderRuntimeLiveApplyNextStep {
			t.Fatalf("public detail live apply = %q, want next_step", detail.RuntimeLiveApply)
		}
	})

	t.Run("Should list a disabled provider with enabled false next to enabled ones", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		settings := &activeProviderSettings{config: providerAuthTestConfig(t)}
		native := settings.config.Providers["native"]
		native.Enabled = new(false)
		settings.config.Providers["native"] = native
		handlers := NewBaseHandlers(&BaseHandlerConfig{
			Config:    compozyconfig.CloneConfig(&settings.config),
			Settings:  settings,
			HomePaths: homePaths,
		})
		router := gin.New()
		router.GET("/providers", handlers.ListProviders)
		response := httptest.NewRecorder()
		router.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/providers", http.NoBody),
		)
		var inventory contract.ProviderListResponse
		if err := json.Unmarshal(response.Body.Bytes(), &inventory); err != nil {
			t.Fatalf("decode inventory: %v; body=%s", err, response.Body.String())
		}
		enabled := map[string]bool{}
		for _, provider := range inventory.Providers {
			enabled[provider.Name] = provider.Enabled
		}
		if got, listed := enabled["native"]; !listed || got {
			t.Fatalf("native enabled = %v listed = %v, want listed and disabled", got, listed)
		}
		if !enabled["public"] {
			t.Fatalf("public enabled = false, want true; inventory=%v", enabled)
		}
	})

	for _, tc := range []struct {
		name          string
		globalEnabled *bool
		profileTOML   string
		want          bool
	}{
		{
			name:          "Should report a profile re-enable over a global disable",
			globalEnabled: new(false),
			profileTOML:   "[providers.native]\nenabled = true\n",
			want:          true,
		},
		{
			name:        "Should report a profile disable over an enabled global",
			profileTOML: "[providers.native]\nenabled = false\n",
			want:        false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			profileDir := filepath.Join(homePaths.ProfilesDir, compozyconfig.DefaultProfileDirName)
			if err := os.MkdirAll(profileDir, 0o700); err != nil {
				t.Fatalf("mkdir profile: %v", err)
			}
			profileFile := filepath.Join(profileDir, compozyconfig.ConfigName)
			if err := os.WriteFile(profileFile, []byte(tc.profileTOML), 0o600); err != nil {
				t.Fatalf("write profile config: %v", err)
			}
			settings := &activeProviderSettings{config: providerAuthTestConfig(t)}
			native := settings.config.Providers["native"]
			native.Enabled = tc.globalEnabled
			settings.config.Providers["native"] = native
			handlers := NewBaseHandlers(&BaseHandlerConfig{
				Config:    compozyconfig.CloneConfig(&settings.config),
				Settings:  settings,
				HomePaths: homePaths,
			})
			router := gin.New()
			router.GET("/providers", handlers.ListProviders)
			router.GET("/providers/:provider_id", handlers.GetProvider)

			var inventory contract.ProviderListResponse
			serveProviderJSON(t, router, "/providers", &inventory)
			var listed *contract.ProviderSummaryPayload
			for i := range inventory.Providers {
				if inventory.Providers[i].Name == "native" {
					listed = &inventory.Providers[i]
				}
			}
			if listed == nil || listed.Enabled != tc.want {
				t.Fatalf("list native = %+v, want enabled %v", listed, tc.want)
			}
			var single contract.ProviderSummaryPayload
			serveProviderJSON(t, router, "/providers/native", &single)
			if single.Enabled != tc.want {
				t.Fatalf("get native enabled = %v, want %v", single.Enabled, tc.want)
			}
		})
	}

	t.Run("Should report the credential that the selected profile uses", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		cfg := providerAuthTestConfig(t)
		cfg.Providers["bound"] = compozyconfig.ProviderConfig{
			Command:  "bound-provider acp",
			AuthMode: compozyconfig.ProviderAuthModeBoundSecret,
			CredentialSlots: []compozyconfig.ProviderCredentialSlot{
				{
					Name:      "api_key",
					TargetEnv: "BOUND_PROVIDER_KEY",
					SecretRef: "vault:providers/bound/api_key",
					Required:  true,
				},
			},
		}
		handlers := NewBaseHandlers(&BaseHandlerConfig{
			Config:    cfg,
			HomePaths: homePaths,
			Profiles:  providerCredentialProfiles{},
			Vault:     providerCredentialVault{refs: []string{"vault:profiles/marketing/providers/bound/api_key"}},
		})
		router := gin.New()
		router.GET("/providers", handlers.ListProviders)
		router.GET("/providers/:provider_id", handlers.GetProvider)

		for _, tc := range []struct{ query, want string }{
			{query: "?profile=marketing", want: string(authproviders.ProviderAuthStateAuthenticated)},
			{query: "?profile=sales", want: string(authproviders.ProviderAuthStateMissingCredential)},
			{query: "", want: string(authproviders.ProviderAuthStateMissingCredential)},
			{query: "?all_profiles=true", want: string(authproviders.ProviderAuthStateMissingCredential)},
		} {
			var inventory contract.ProviderListResponse
			serveProviderJSON(t, router, "/providers"+tc.query, &inventory)
			listed := slices.IndexFunc(inventory.Providers, func(provider contract.ProviderSummaryPayload) bool {
				return provider.Name == "bound"
			})
			if listed < 0 || inventory.Providers[listed].AuthStatus.State != tc.want {
				t.Fatalf("list bound for %q = %#v, want state %s", tc.query, inventory.Providers, tc.want)
			}
			var single contract.ProviderSummaryPayload
			serveProviderJSON(t, router, "/providers/bound"+tc.query, &single)
			if single.AuthStatus.State != tc.want {
				t.Fatalf("get bound for %q = %q, want %s", tc.query, single.AuthStatus.State, tc.want)
			}
		}

		unresolved := resolvedProfileReadScope{Scope: profilepkg.ReadScope{ProfileID: "profile-unresolved"}}
		_, err = handlers.providerListResponse(t.Context(), unresolved)
		if !errors.Is(err, profilepkg.ErrUnavailable) {
			t.Fatalf("list for a profile without a name = %v, want ErrUnavailable instead of the user credential", err)
		}
	})

	t.Run("Should list a provider defined only in the profile with its enabled state", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		profileDir := filepath.Join(homePaths.ProfilesDir, compozyconfig.DefaultProfileDirName)
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			t.Fatalf("mkdir profile: %v", err)
		}
		profileTOML := "[providers.work]\ncommand = \"work-acp\"\ndisplay_name = \"Work\"\nauth_mode = \"none\"\n" +
			"enabled = false\n\n" +
			"[providers.ghost]\nenabled = false\n"
		profileFile := filepath.Join(profileDir, compozyconfig.ConfigName)
		if err := os.WriteFile(profileFile, []byte(profileTOML), 0o600); err != nil {
			t.Fatalf("write profile config: %v", err)
		}
		settings := &activeProviderSettings{config: providerAuthTestConfig(t)}
		handlers := NewBaseHandlers(&BaseHandlerConfig{
			Config:    compozyconfig.CloneConfig(&settings.config),
			Settings:  settings,
			HomePaths: homePaths,
		})
		router := gin.New()
		router.GET("/providers", handlers.ListProviders)
		router.GET("/providers/:provider_id", handlers.GetProvider)
		router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)

		var inventory contract.ProviderListResponse
		serveProviderJSON(t, router, "/providers", &inventory)
		listed := map[string]contract.ProviderSummaryPayload{}
		for _, provider := range inventory.Providers {
			listed[provider.Name] = provider
		}
		work, ok := listed["work"]
		if !ok || work.Enabled || work.DisplayName != "Work" {
			t.Fatalf("list work = %+v listed = %v, want the profile definition listed disabled", work, ok)
		}
		if _, ok := listed["ghost"]; ok {
			t.Fatalf("list ghost listed, want an enabled-only profile entry without a command left out")
		}
		var single contract.ProviderSummaryPayload
		serveProviderJSON(t, router, "/providers/work", &single)
		if single.Name != "work" || single.Enabled {
			t.Fatalf("get work = %+v, want the profile-only provider reported disabled", single)
		}
		probe := httptest.NewRecorder()
		router.ServeHTTP(probe, httptest.NewRequestWithContext(
			t.Context(), http.MethodPost, "/providers/work/auth/probe", http.NoBody,
		))
		var probed contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(probe.Body.Bytes(), &probed); err != nil || probe.Code != http.StatusOK {
			t.Fatalf("probe work status = %d err = %v; body=%s", probe.Code, err, probe.Body.String())
		}
		if probed.Provider != "work" || probed.AuthStatus.Mode != "none" {
			t.Fatalf("probe work = %+v, want the profile-only definition probed", probed)
		}
	})
}

// Invariant: a phone sees only the providers that can start a session, only the choices that each
// model takes, and nothing about how the computer runs or signs in to a provider.
// Owning layer: api/core mobile runtime options.
func TestMobileRuntimeOptions(t *testing.T) {
	t.Parallel()

	const secret = "sk-runtime-options-secret"
	cfg := providerAuthTestConfig(t)
	disabled := cfg.Providers["native"]
	disabled.Enabled = new(false)
	cfg.Providers["disabled"] = disabled
	absent := cfg.Providers["native"]
	absent.Command, absent.AuthStatusCmd = "absent-cli acp", "absent-cli auth status"
	cfg.Providers["absent"] = absent
	public := cfg.Providers["public"]
	public.DisplayName = "Public models"
	public.Command = "public-provider acp --token " + secret
	cfg.Providers["public"] = public

	low, high := modelcatalog.ReasoningEffortLow, modelcatalog.ReasoningEffortHigh
	model := func(id string, change func(*modelcatalog.Model)) modelcatalog.Model {
		entry := modelcatalog.Model{
			ProviderID: "public", ModelID: id,
			AvailabilityState: modelcatalog.AvailabilityStateAvailableLive,
		}
		if change != nil {
			change(&entry)
		}
		return entry
	}
	models := []modelcatalog.Model{
		model("full", func(entry *modelcatalog.Model) {
			entry.DisplayName = "Full"
			entry.ReasoningEfforts = []modelcatalog.ReasoningEffort{low, high}
			entry.DefaultReasoningEffort = &high
			entry.LastError = secret
		}),
		model("matrix", func(entry *modelcatalog.Model) {
			entry.ReasoningEfforts = []modelcatalog.ReasoningEffort{low, high}
			entry.DefaultReasoningEffort = &high
			entry.TransportBindings = []modelcatalog.ModelTransportBinding{
				{TransportModelID: secret, ReasoningEffort: &low, Fast: new(false)},
			}
		}),
		model("fast-only", func(entry *modelcatalog.Model) {
			entry.ReasoningEfforts = []modelcatalog.ReasoningEffort{low}
			entry.TransportBindings = []modelcatalog.ModelTransportBinding{
				{TransportModelID: secret, Fast: new(false)}, {TransportModelID: secret, Fast: new(true)},
			}
		}),
		model("hidden", func(entry *modelcatalog.Model) { entry.Hidden = true }),
		model("gone", func(entry *modelcatalog.Model) {
			entry.AvailabilityState = modelcatalog.AvailabilityStateUnavailableLive
		}),
	}
	handlers := NewBaseHandlers(&BaseHandlerConfig{
		Config: cfg,
		ModelCatalog: &modelCatalogServiceSpy{
			listModelsFn: func(_ context.Context, opts modelcatalog.ListOptions) ([]modelcatalog.Model, error) {
				if opts.ExecutionContext.ProfileID != store.DefaultProfileID {
					t.Errorf("catalog profile = %q, want the default profile", opts.ExecutionContext.ProfileID)
				}
				return slices.Clone(models), nil
			},
		},
		ProviderAuthCommandResolver: func(_ context.Context, command string, _ []string, _ string) (string, error) {
			if strings.HasPrefix(command, "absent-cli") {
				return "", exec.ErrNotFound
			}
			return "/test/bin/" + command, nil
		},
	})
	router := gin.New()
	router.GET("/mobile/runtime-options", handlers.GetMobileRuntimeOptions)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequestWithContext(
		t.Context(), http.MethodGet, "/mobile/runtime-options", http.NoBody,
	))
	if response.Code != http.StatusOK {
		t.Fatalf("runtime options = %d %s, want 200", response.Code, response.Body.String())
	}
	var payload contract.MobileRuntimeOptionsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode runtime options: %v", err)
	}
	providers := make(map[string]contract.MobileRuntimeProviderOption, len(payload.Providers))
	for _, provider := range payload.Providers {
		providers[provider.ID] = provider
	}

	t.Run("Should list only the providers that can start a session", func(t *testing.T) {
		t.Parallel()
		for id, want := range map[string]bool{
			"public": true, "native": true, "disabled": false, "absent": false,
		} {
			if _, listed := providers[id]; listed != want {
				t.Fatalf("provider %s listed = %t, want %t", id, listed, want)
			}
		}
		if got := providers["public"].DisplayName; got != "Public models" {
			t.Fatalf("display name = %q, want Public models", got)
		}
		if got := providers["native"].DisplayName; got != "native" {
			t.Fatalf("display name without a configured one = %q, want the provider id", got)
		}
		if got := providers["native"].Models; got == nil || len(got) != 0 {
			t.Fatalf("models of a provider without a catalog = %#v, want an empty list", got)
		}
	})

	t.Run("Should offer only the choices that a model takes", func(t *testing.T) {
		t.Parallel()
		normal, both := []contract.Speed{
			contract.SpeedNormal,
		}, []contract.Speed{
			contract.SpeedNormal,
			contract.SpeedFast,
		}
		want := []contract.MobileRuntimeModelOption{
			{
				ID: "full", DisplayName: "Full", ReasoningEfforts: []contract.ReasoningEffort{low, high},
				DefaultReasoningEffort: high, Speeds: both,
			},
			// The configuration takes "low" only, so the catalog default is not a valid choice.
			{ID: "matrix", DisplayName: "matrix", ReasoningEfforts: []contract.ReasoningEffort{low}, Speeds: normal},
			{ID: "fast-only", DisplayName: "fast-only", ReasoningEfforts: []contract.ReasoningEffort{}, Speeds: both},
		}
		if got := providers["public"].Models; !reflect.DeepEqual(got, want) {
			t.Fatalf("models = %#v, want %#v", got, want)
		}
	})

	t.Run("Should hold no secret path or command", func(t *testing.T) {
		t.Parallel()
		for _, private := range []string{secret, "/test/bin", "provider-cli", "public-provider"} {
			if strings.Contains(response.Body.String(), private) {
				t.Fatalf("runtime options hold %q: %s", private, response.Body.String())
			}
		}
	})

	t.Run("Should report an absent model catalog", func(t *testing.T) {
		t.Parallel()
		without := NewBaseHandlers(&BaseHandlerConfig{Config: compozyconfig.CloneConfig(&cfg)})
		engine := gin.New()
		engine.GET("/mobile/runtime-options", without.GetMobileRuntimeOptions)
		refused := httptest.NewRecorder()
		engine.ServeHTTP(refused, httptest.NewRequestWithContext(
			t.Context(), http.MethodGet, "/mobile/runtime-options", http.NoBody,
		))
		if refused.Code != http.StatusServiceUnavailable {
			t.Fatalf("runtime options = %d %s, want 503", refused.Code, refused.Body.String())
		}
	})
}

func serveProviderJSON(t *testing.T, router http.Handler, path string, out any) {
	t.Helper()
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
	if response.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d; body=%s", path, response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), out); err != nil {
		t.Fatalf("decode %s: %v; body=%s", path, err, response.Body.String())
	}
}

type providerAuthRecoveryCatalog struct {
	ModelCatalogService
	retry func(string, string, time.Time)
}

func (s *providerAuthRecoveryCatalog) RetryProviderLiveFailures(profileID, providerID string, before time.Time) {
	s.retry(profileID, providerID, before)
}

type providerCredentialProfiles struct{ ProfileService }

func (providerCredentialProfiles) Resolve(
	_ context.Context,
	input profilepkg.ResolveInput,
) (profilepkg.Resolution, error) {
	id := "profile-" + input.Flag
	if input.Flag == profileDefaultName {
		id = store.DefaultProfileID
	}
	return profilepkg.Resolution{Profile: profilepkg.Profile{ID: id, Name: input.Flag}}, nil
}

// providerCredentialVault holds metadata only for its refs.
type providerCredentialVault struct {
	VaultService
	refs []string
}

func (v providerCredentialVault) GetMetadata(_ context.Context, ref string) (vault.Metadata, error) {
	if slices.Contains(v.refs, ref) {
		return vault.Metadata{Ref: ref, Present: true}, nil
	}
	return vault.Metadata{}, vault.ErrSecretNotFound
}

type providerAuthRecoverySessions struct {
	sessionManagerStub
	ready func(string, string, string) bool
}

func (s *providerAuthRecoverySessions) ProviderAuthenticationReady(profile, provider, fingerprint string) bool {
	return s.ready(profile, provider, fingerprint)
}

type stubProviderAdapters struct {
	payload *contract.ProviderAdapterPayload
	err     error
	calls   []string
}

func (s *stubProviderAdapters) ProviderAdapter(provider compozyconfig.ProviderConfig) *contract.ProviderAdapterPayload {
	if provider.Command != "provider-cli acp" {
		return nil
	}
	return s.payload
}

func (s *stubProviderAdapters) record(action string) error {
	s.calls = append(s.calls, action)
	return s.err
}

func (s *stubProviderAdapters) CheckProviderAdapter(context.Context, compozyconfig.ProviderConfig) error {
	return s.record("check")
}

func (s *stubProviderAdapters) UpdateProviderAdapter(compozyconfig.ProviderConfig) error {
	return s.record("update")
}

func (s *stubProviderAdapters) RollbackProviderAdapter(compozyconfig.ProviderConfig) error {
	return s.record("rollback")
}

func TestProviderAdapterHandlers(t *testing.T) {
	t.Parallel()
	newRouter := func(t *testing.T, adapters ProviderAdapterService) func(method, path string) *httptest.ResponseRecorder {
		t.Helper()
		handlers := NewBaseHandlers(&BaseHandlerConfig{
			Config:           providerAuthTestConfig(t),
			ProviderAdapters: adapters,
			ProviderAuthCommandResolver: func(_ context.Context, command string, _ []string, _ string) (string, error) {
				return "/test/bin/" + command, nil
			},
		})
		router := gin.New()
		router.GET("/providers/:provider_id", handlers.GetProvider)
		router.POST("/providers/:provider_id/adapter/check", handlers.CheckProviderAdapter)
		router.POST("/providers/:provider_id/adapter/update", handlers.UpdateProviderAdapter)
		router.POST("/providers/:provider_id/adapter/rollback", handlers.RollbackProviderAdapter)
		return func(method, path string) *httptest.ResponseRecorder {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody))
			return response
		}
	}
	installed := &contract.ProviderAdapterPayload{
		Package: "adapter", State: contract.ProviderAdapterStateInstalling, BaselineVersion: "1.0.0",
	}

	t.Run("Should run each action and return the adapter after it", func(t *testing.T) {
		t.Parallel()
		adapters := &stubProviderAdapters{payload: installed}
		call := newRouter(t, adapters)
		for _, tc := range []struct {
			action string
			status int
		}{{"check", http.StatusOK}, {"update", http.StatusAccepted}, {"rollback", http.StatusOK}} {
			response := call(http.MethodPost, "/providers/native/adapter/"+tc.action)
			var body contract.ProviderAdapterResponse
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if response.Code != tc.status || body.Provider != "native" || body.Adapter != *installed {
				t.Fatalf("%s = %d %s", tc.action, response.Code, response.Body.String())
			}
		}
		if !slices.Equal(adapters.calls, []string{"check", "update", "rollback"}) {
			t.Fatalf("calls = %v", adapters.calls)
		}
	})

	t.Run("Should show the adapter only on a managed provider", func(t *testing.T) {
		t.Parallel()
		call := newRouter(t, &stubProviderAdapters{payload: installed})
		for name, want := range map[string]bool{"native": true, "public": false} {
			response := call(http.MethodGet, "/providers/"+name)
			var body contract.ProviderSummaryPayload
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if response.Code != http.StatusOK || (body.Adapter != nil) != want {
				t.Fatalf("GET %s = %d %s", name, response.Code, response.Body.String())
			}
		}
	})

	t.Run("Should map each failure to its status", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			provider string
			err      error
			status   int
			called   bool
		}{
			{"native", ErrProviderAdapterConflict, http.StatusConflict, true},
			{"native", ErrProviderAdapterRegistry, http.StatusBadGateway, true},
			{"native", errors.New("disk full"), http.StatusInternalServerError, true},
			{"public", nil, http.StatusConflict, false},
			{"missing", nil, http.StatusNotFound, false},
		} {
			adapters := &stubProviderAdapters{payload: installed, err: tc.err}
			response := newRouter(t, adapters)(http.MethodPost, "/providers/"+tc.provider+"/adapter/check")
			if response.Code != tc.status || (len(adapters.calls) > 0) != tc.called {
				t.Fatalf("%s with %v = %d %s", tc.provider, tc.err, response.Code, response.Body.String())
			}
		}
	})
}
