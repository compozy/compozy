package core

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

func TestProviderProxyAuthReadiness(t *testing.T) {
	t.Parallel()

	newProxyHandlers := func(
		t *testing.T,
		upstream *proxytest.Server,
		cliInstalled bool,
		localRuns *int,
		acpRuns *int,
	) (*BaseHandlers, *providerproxy.Service) {
		t.Helper()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		cfg := compozyconfig.DefaultWithHome(homePaths)
		cfg.Providers["claude"] = compozyconfig.ProviderConfig{
			Command:       "claude-agent-acp",
			AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
			AuthStatusCmd: "claude auth status",
			AuthLoginCmd:  "claude auth login",
		}
		proxyCfg := compozyconfig.DefaultProviderProxyConfig()
		proxyCfg.Enabled = true
		proxyCfg.BaseURL = upstream.URL
		proxyCfg.ClientKeyRef = providerproxy.ClientRef
		proxyCfg.ManagementKeyRef = providerproxy.ManagementRef
		proxyCfg.Providers = map[string]string{"claude": "automatic", "codex": "automatic"}
		cfg.ProviderProxy = proxyCfg

		now := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
		svc := providerproxy.New(providerproxy.Options{
			Config:    proxyCfg,
			Providers: compozyconfig.CloneConfig(&cfg).Providers,
			Now:       func() time.Time { return now },
			Resolve: func(_ context.Context, ref string) (string, error) {
				switch ref {
				case providerproxy.ClientRef:
					return upstream.ClientKey, nil
				case providerproxy.ManagementRef:
					return upstream.ManagementKey, nil
				default:
					return "", nil
				}
			},
			Save: func(context.Context, compozyconfig.ProviderProxyConfig, map[string]string) error {
				return nil
			},
		})
		if _, err := svc.Poll(t.Context()); err != nil {
			t.Fatalf("svc.Poll() error = %v", err)
		}
		handlers := NewBaseHandlers(&BaseHandlerConfig{
			Config:        compozyconfig.CloneConfig(&cfg),
			HomePaths:     homePaths,
			Profiles:      providerCredentialProfiles{},
			ProviderProxy: svc,
			Now:           func() time.Time { return now },
			ProviderAuthCommandResolver: func(context.Context, string, []string, string) (string, error) {
				if !cliInstalled {
					return "", http.ErrMissingFile
				}
				return "/test/bin/claude-agent-acp", nil
			},
			ProviderAuthRunner: func(context.Context, authproviders.ProviderAuthCommandSpec) (authproviders.ProviderAuthCommandResult, error) {
				*localRuns++
				return authproviders.ProviderAuthCommandResult{ExitCode: 1, Stderr: "not logged in"}, nil
			},
			ProviderACPProbe: func(context.Context, acp.SessionInspectionRequest) error {
				*acpRuns++
				return nil
			},
		})
		return handlers, svc
	}

	t.Run(
		"Should report authenticated for a routed provider with an open pool without local probes",
		func(t *testing.T) {
			t.Parallel()
			upstream := proxytest.New(t)
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"claude","name":"acct","auth_index":"idx-1"}]}`,
			})
			var localRuns, acpRuns int
			handlers, _ := newProxyHandlers(t, upstream, true, &localRuns, &acpRuns)

			router := gin.New()
			router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
			router.GET("/providers/:provider_id", handlers.GetProvider)

			rec := httptest.NewRecorder()
			router.ServeHTTP(
				rec,
				httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/providers/claude/auth/probe",
					http.NoBody,
				),
			)
			if rec.Code != http.StatusOK {
				t.Fatalf("probe status = %d body = %s", rec.Code, rec.Body.String())
			}
			var probeResp contract.ProviderAuthProbeResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &probeResp); err != nil {
				t.Fatal(err)
			}
			if probeResp.AuthStatus.State != string(authproviders.ProviderAuthStateAuthenticated) {
				t.Fatalf("state = %q, want authenticated", probeResp.AuthStatus.State)
			}
			if localRuns != 0 || acpRuns != 0 {
				t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
			}

			getRec := httptest.NewRecorder()
			router.ServeHTTP(
				getRec,
				httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/providers/claude", http.NoBody),
			)
			if getRec.Code != http.StatusOK {
				t.Fatalf("get status = %d body = %s", getRec.Code, getRec.Body.String())
			}
			var summary contract.ProviderSummaryPayload
			if err := json.Unmarshal(getRec.Body.Bytes(), &summary); err != nil {
				t.Fatal(err)
			}
			if summary.AuthStatus.State != string(authproviders.ProviderAuthStateAuthenticated) {
				t.Fatalf("inventory state = %q, want authenticated", summary.AuthStatus.State)
			}
		},
	)

	t.Run("Should report no_account with inspect action rather than direct login redirect", func(t *testing.T) {
		t.Parallel()
		upstream := proxytest.New(t)
		upstream.Set("/v8/management/credentials", proxytest.Response{Status: 200, Body: `{"files":[]}`})
		var localRuns, acpRuns int
		handlers, _ := newProxyHandlers(t, upstream, true, &localRuns, &acpRuns)

		router := gin.New()
		router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)

		rec := httptest.NewRecorder()
		router.ServeHTTP(
			rec,
			httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/providers/claude/auth/probe", http.NoBody),
		)
		if rec.Code != http.StatusOK {
			t.Fatalf("probe status = %d body = %s", rec.Code, rec.Body.String())
		}
		var probeResp contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &probeResp); err != nil {
			t.Fatal(err)
		}
		if probeResp.AuthStatus.Code != contract.CodeProviderProxyNoAccount {
			t.Fatalf("code = %q, want %q", probeResp.AuthStatus.Code, contract.CodeProviderProxyNoAccount)
		}
		if probeResp.AuthStatus.Login.RecommendedAction != contract.ProviderRecommendedActionInspect {
			t.Fatalf("recommended_action = %q, want inspect", probeResp.AuthStatus.Login.RecommendedAction)
		}
		if localRuns != 0 || acpRuns != 0 {
			t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
		}
	})

	t.Run(
		"Should report proxy errors with inspect action instead of falling back to direct probes",
		func(t *testing.T) {
			t.Parallel()
			upstream := proxytest.New(t)
			var localRuns, acpRuns int
			handlers, svc := newProxyHandlers(t, upstream, true, &localRuns, &acpRuns)
			upstream.Set("/v1/models", proxytest.Response{Status: 401})
			_, err := svc.Check(t.Context())
			if checkProblem, ok := errors.AsType[*providerproxy.Problem](err); !ok ||
				checkProblem.Code != providerproxy.ProblemCodeClientKeyRefused {
				t.Fatalf("Check() error = %v, want %q", err, providerproxy.ProblemCodeClientKeyRefused)
			}

			router := gin.New()
			router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
			rec := httptest.NewRecorder()
			router.ServeHTTP(
				rec,
				httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/providers/claude/auth/probe",
					http.NoBody,
				),
			)
			if rec.Code != http.StatusOK {
				t.Fatalf("probe status = %d body = %s", rec.Code, rec.Body.String())
			}
			var probeResp contract.ProviderAuthProbeResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &probeResp); err != nil {
				t.Fatal(err)
			}
			if probeResp.AuthStatus.Code != contract.CodeProviderProxyClientKeyRefused {
				t.Fatalf("code = %q, want %q", probeResp.AuthStatus.Code, contract.CodeProviderProxyClientKeyRefused)
			}
			if probeResp.AuthStatus.Login.RecommendedAction != contract.ProviderRecommendedActionInspect {
				t.Fatalf("recommended_action = %q, want inspect", probeResp.AuthStatus.Login.RecommendedAction)
			}
			if localRuns != 0 || acpRuns != 0 {
				t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
			}
		},
	)

	t.Run("Should preserve auth_mode none in inventory and probe when proxy is active", func(t *testing.T) {
		t.Parallel()
		upstream := proxytest.New(t)
		upstream.Set("/v8/management/credentials", proxytest.Response{Status: 200, Body: `{"files":[]}`})
		var localRuns, acpRuns int
		handlers, _ := newProxyHandlers(t, upstream, true, &localRuns, &acpRuns)
		noneProvider := handlers.Config.Providers["claude"]
		noneProvider.AuthMode = compozyconfig.ProviderAuthModeNone
		noneProvider.AuthStatusCmd = ""
		noneProvider.AuthLoginCmd = ""
		noneProvider.AuthACPMethod = ""
		noneProvider.CredentialSlots = nil
		handlers.Config.Providers["claude"] = noneProvider

		router := gin.New()
		router.GET("/providers/:provider_id", handlers.GetProvider)
		router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)

		getRec := httptest.NewRecorder()
		router.ServeHTTP(
			getRec,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/providers/claude", http.NoBody),
		)
		if getRec.Code != http.StatusOK {
			t.Fatalf("get status = %d body = %s", getRec.Code, getRec.Body.String())
		}
		var summary contract.ProviderSummaryPayload
		if err := json.Unmarshal(getRec.Body.Bytes(), &summary); err != nil {
			t.Fatal(err)
		}
		if summary.AuthStatus.State != string(authproviders.ProviderAuthStateNone) {
			t.Fatalf("inventory state = %q, want none", summary.AuthStatus.State)
		}

		probeRec := httptest.NewRecorder()
		router.ServeHTTP(
			probeRec,
			httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/providers/claude/auth/probe", http.NoBody),
		)
		if probeRec.Code != http.StatusOK {
			t.Fatalf("probe status = %d body = %s", probeRec.Code, probeRec.Body.String())
		}
		var probeResp contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(probeRec.Body.Bytes(), &probeResp); err != nil {
			t.Fatal(err)
		}
		if probeResp.AuthStatus.State != string(authproviders.ProviderAuthStateNone) {
			t.Fatalf("probe state = %q, want none", probeResp.AuthStatus.State)
		}
		if localRuns != 0 || acpRuns != 0 {
			t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
		}
	})

	t.Run("Should bypass proxy in inventory and probe for a profile bound_secret overlay", func(t *testing.T) {
		t.Parallel()
		upstream := proxytest.New(t)
		upstream.Set("/v8/management/credentials", proxytest.Response{
			Status: 200,
			Body:   `{"files":[{"provider":"claude","name":"acct","auth_index":"idx-1"}]}`,
		})
		var localRuns, acpRuns int
		handlers, _ := newProxyHandlers(t, upstream, true, &localRuns, &acpRuns)

		profileDir := filepath.Join(handlers.HomePaths.ProfilesDir, "work")
		if err := os.MkdirAll(profileDir, 0o755); err != nil {
			t.Fatal(err)
		}
		overlay := strings.Join([]string{
			"[providers.claude]",
			`auth_mode = "bound_secret"`,
			"",
			"[[providers.claude.credential_slots]]",
			`name = "api_key"`,
			`target_env = "TEST_CLAUDE_API_KEY"`,
			`secret_ref = "env:TEST_CLAUDE_API_KEY"`,
			"required = true",
			"",
		}, "\n")
		if err := os.WriteFile(
			filepath.Join(profileDir, compozyconfig.ConfigName),
			[]byte(overlay),
			0o600,
		); err != nil {
			t.Fatal(err)
		}

		router := gin.New()
		router.GET("/providers/:provider_id", handlers.GetProvider)
		router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)

		getRec := httptest.NewRecorder()
		router.ServeHTTP(
			getRec,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/providers/claude?profile=work", http.NoBody),
		)
		if getRec.Code != http.StatusOK {
			t.Fatalf("get status = %d body = %s", getRec.Code, getRec.Body.String())
		}
		var summary contract.ProviderSummaryPayload
		if err := json.Unmarshal(getRec.Body.Bytes(), &summary); err != nil {
			t.Fatal(err)
		}
		if summary.AuthStatus.Mode != string(compozyconfig.ProviderAuthModeNativeCLI) {
			t.Fatalf(
				"inventory auth mode = %q, want %q",
				summary.AuthStatus.Mode,
				compozyconfig.ProviderAuthModeNativeCLI,
			)
		}
		if summary.AuthStatus.Message == providerProxyAuthenticatedMessage {
			t.Fatalf("profile bound_secret inventory falsely reported proxy route: %+v", summary.AuthStatus)
		}

		probeRec := httptest.NewRecorder()
		router.ServeHTTP(
			probeRec,
			httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/providers/claude/auth/probe?profile=work",
				http.NoBody,
			),
		)
		if probeRec.Code != http.StatusOK {
			t.Fatalf("probe status = %d body = %s", probeRec.Code, probeRec.Body.String())
		}
		var probeResp contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(probeRec.Body.Bytes(), &probeResp); err != nil {
			t.Fatal(err)
		}
		if probeResp.AuthStatus.Mode != string(compozyconfig.ProviderAuthModeNativeCLI) {
			t.Fatalf(
				"probe auth mode = %q, want %q",
				probeResp.AuthStatus.Mode,
				compozyconfig.ProviderAuthModeNativeCLI,
			)
		}
		if probeResp.AuthStatus.State != string(authproviders.ProviderAuthStateNeedsLogin) {
			t.Fatalf(
				"probe auth state = %q, want %q",
				probeResp.AuthStatus.State,
				authproviders.ProviderAuthStateNeedsLogin,
			)
		}
		if probeResp.AuthStatus.Message == providerProxyAuthenticatedMessage {
			t.Fatalf("profile bound_secret probe falsely reported proxy route: %+v", probeResp.AuthStatus)
		}
		if localRuns != 1 || acpRuns != 0 {
			t.Fatalf("localRuns=%d acpRuns=%d, want 1/0", localRuns, acpRuns)
		}
	})

	t.Run("Should keep inventory identity and bypass proxy for a profile auth_mode none overlay", func(t *testing.T) {
		t.Parallel()
		upstream := proxytest.New(t)
		upstream.Set("/v8/management/credentials", proxytest.Response{
			Status: 200,
			Body:   `{"files":[{"provider":"claude","name":"acct","auth_index":"idx-1"}]}`,
		})
		var localRuns, acpRuns int
		handlers, _ := newProxyHandlers(t, upstream, true, &localRuns, &acpRuns)

		profileDir := filepath.Join(handlers.HomePaths.ProfilesDir, "work-none")
		if err := os.MkdirAll(profileDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(profileDir, compozyconfig.ConfigName),
			[]byte("[providers.claude]\nauth_mode = \"none\"\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}

		router := gin.New()
		router.GET("/providers/:provider_id", handlers.GetProvider)
		router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)

		getRec := httptest.NewRecorder()
		router.ServeHTTP(
			getRec,
			httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"/providers/claude?profile=work-none",
				http.NoBody,
			),
		)
		if getRec.Code != http.StatusOK {
			t.Fatalf("get status = %d body = %s", getRec.Code, getRec.Body.String())
		}
		var summary contract.ProviderSummaryPayload
		if err := json.Unmarshal(getRec.Body.Bytes(), &summary); err != nil {
			t.Fatal(err)
		}
		if summary.AuthStatus.Mode != string(compozyconfig.ProviderAuthModeNativeCLI) {
			t.Fatalf("inventory auth mode = %q, want native_cli", summary.AuthStatus.Mode)
		}
		if summary.AuthStatus.Message == providerProxyAuthenticatedMessage {
			t.Fatalf("profile none inventory falsely reported proxy route: %+v", summary.AuthStatus)
		}

		probeRec := httptest.NewRecorder()
		router.ServeHTTP(
			probeRec,
			httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/providers/claude/auth/probe?profile=work-none",
				http.NoBody,
			),
		)
		if probeRec.Code != http.StatusOK {
			t.Fatalf("probe status = %d body = %s", probeRec.Code, probeRec.Body.String())
		}
		var probeResp contract.ProviderAuthProbeResponse
		if err := json.Unmarshal(probeRec.Body.Bytes(), &probeResp); err != nil {
			t.Fatal(err)
		}
		if probeResp.AuthStatus.Mode != string(compozyconfig.ProviderAuthModeNativeCLI) {
			t.Fatalf("probe auth mode = %q, want native_cli", probeResp.AuthStatus.Mode)
		}
		if probeResp.AuthStatus.State != string(authproviders.ProviderAuthStateNeedsLogin) {
			t.Fatalf("probe auth state = %q, want needs_login", probeResp.AuthStatus.State)
		}
		if probeResp.AuthStatus.Message == providerProxyAuthenticatedMessage {
			t.Fatalf("profile none probe falsely reported proxy route: %+v", probeResp.AuthStatus)
		}
		if localRuns != 1 || acpRuns != 0 {
			t.Fatalf("localRuns=%d acpRuns=%d, want 1/0", localRuns, acpRuns)
		}
	})

	t.Run(
		"Should run a fresh bounded check on explicit routed probe instead of reusing cached launch route",
		func(t *testing.T) {
			t.Parallel()
			upstream := proxytest.New(t)
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"claude","name":"acct","auth_index":"idx-1"}]}`,
			})
			var localRuns, acpRuns int
			handlers, _ := newProxyHandlers(t, upstream, true, &localRuns, &acpRuns)

			var recoveryCalls int
			handlers.Sessions = &providerAuthRecoverySessions{
				ready: func(string, string, string) bool {
					recoveryCalls++
					return true
				},
			}

			// Revoke the client key immediately after the initial poll, while still inside the 30s route cache.
			upstream.Set("/v1/models", proxytest.Response{Status: 401})

			router := gin.New()
			router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
			rec := httptest.NewRecorder()
			router.ServeHTTP(
				rec,
				httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/providers/claude/auth/probe",
					http.NoBody,
				),
			)
			if rec.Code != http.StatusOK {
				t.Fatalf("probe status = %d body = %s", rec.Code, rec.Body.String())
			}
			var probeResp contract.ProviderAuthProbeResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &probeResp); err != nil {
				t.Fatal(err)
			}
			if probeResp.AuthStatus.Code != contract.CodeProviderProxyClientKeyRefused {
				t.Fatalf("code = %q, want %q", probeResp.AuthStatus.Code, contract.CodeProviderProxyClientKeyRefused)
			}
			if recoveryCalls != 0 {
				t.Fatalf("revoked key probe triggered recovery %d times, want 0", recoveryCalls)
			}
			if localRuns != 0 || acpRuns != 0 {
				t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
			}
		},
	)

	t.Run(
		"Should keep a refused management key blocked across repeated probes while still checking the client key",
		func(t *testing.T) {
			t.Parallel()
			upstream := proxytest.New(t)
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"claude","name":"acct","auth_index":"idx-1"}]}`,
			})
			var localRuns, acpRuns int
			handlers, svc := newProxyHandlers(t, upstream, true, &localRuns, &acpRuns)

			// Refuse the management key once.
			upstream.Set("/v8/management/credentials", proxytest.Response{Status: 403})
			if _, err := svc.Poll(t.Context()); err == nil {
				t.Fatal("Poll() after management 403 succeeded, want management_key_refused")
			}
			if got := svc.Status().State; got != providerproxy.StateManagementKeyRefused {
				t.Fatalf("status.State = %q, want %q", got, providerproxy.StateManagementKeyRefused)
			}
			mgmtHitsAfterRefusal := upstream.Hits("/v8/management/credentials")
			modelHitsBeforeProbes := upstream.Hits("/v1/models")

			router := gin.New()
			router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
			router.POST("/api/provider-proxy/check", handlers.ProviderProxyRequest)

			// Probe six times: never resend the refused management key, but check the client key each time.
			for i := range 6 {
				rec := httptest.NewRecorder()
				router.ServeHTTP(
					rec,
					httptest.NewRequestWithContext(
						t.Context(),
						http.MethodPost,
						"/providers/claude/auth/probe",
						http.NoBody,
					),
				)
				if rec.Code != http.StatusOK {
					t.Fatalf("probe %d status = %d body = %s", i+1, rec.Code, rec.Body.String())
				}
				var probeResp contract.ProviderAuthProbeResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &probeResp); err != nil {
					t.Fatal(err)
				}
				if probeResp.AuthStatus.State != string(authproviders.ProviderAuthStateAuthenticated) {
					t.Fatalf("probe %d state = %q, want authenticated", i+1, probeResp.AuthStatus.State)
				}
			}
			if got := upstream.Hits("/v8/management/credentials"); got != mgmtHitsAfterRefusal {
				t.Fatalf("management hits after 6 probes = %d, want %d (must stay gated)", got, mgmtHitsAfterRefusal)
			}
			if got := upstream.Hits("/v1/models"); got != modelHitsBeforeProbes+6 {
				t.Fatalf("client /v1/models hits after 6 probes = %d, want %d", got, modelHitsBeforeProbes+6)
			}

			// An explicit Check clears the gate and sends the management key one more time.
			checkRec := httptest.NewRecorder()
			router.ServeHTTP(
				checkRec,
				httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/api/provider-proxy/check",
					http.NoBody,
				),
			)
			if checkRec.Code != http.StatusBadRequest {
				t.Fatalf("explicit check status = %d body = %s, want 400", checkRec.Code, checkRec.Body.String())
			}
			if got := upstream.Hits("/v8/management/credentials"); got != mgmtHitsAfterRefusal+1 {
				t.Fatalf("management hits after explicit Check = %d, want %d", got, mgmtHitsAfterRefusal+1)
			}
			if localRuns != 0 || acpRuns != 0 {
				t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
			}
		},
	)

	t.Run(
		"Should pair pool and route identity from one PoolSnapshot generation during routed probe",
		func(t *testing.T) {
			t.Parallel()
			var localRuns, acpRuns int
			upstream := proxytest.New(t)
			handlers, _ := newProxyHandlers(t, upstream, true, &localRuns, &acpRuns)
			var pollBounded bool
			stub := &snapshotProxyServiceStub{
				status: providerproxy.Status{
					Enabled: true,
					BaseURL: "http://127.0.0.1:8317",
					State:   providerproxy.StateConnected,
					Providers: []providerproxy.ProviderStatus{{
						ProviderID:  providerproxy.ProviderClaude,
						Route:       providerproxy.RouteAutomatic,
						ActiveRoute: providerproxy.ActiveRouteProxy,
						Pool:        providerproxy.Pool{Status: providerproxy.Open, Total: 1, Available: 1},
					}},
				},
				onPoll: func(ctx context.Context) {
					_, pollBounded = ctx.Deadline()
				},
				snapPool:    providerproxy.Pool{Status: providerproxy.NoAccount, Total: 0, Available: 0},
				snapRouteID: "route-gen-2",
				snapRouted:  true,
			}
			handlers.ProviderProxy = stub

			var recoveryCalls int
			handlers.Sessions = &providerAuthRecoverySessions{
				ready: func(string, string, string) bool {
					recoveryCalls++
					return true
				},
			}

			router := gin.New()
			router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
			rec := httptest.NewRecorder()
			router.ServeHTTP(
				rec,
				httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/providers/claude/auth/probe",
					http.NoBody,
				),
			)
			if rec.Code != http.StatusOK {
				t.Fatalf("probe status = %d body = %s", rec.Code, rec.Body.String())
			}
			var probeResp contract.ProviderAuthProbeResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &probeResp); err != nil {
				t.Fatal(err)
			}
			if !pollBounded {
				t.Fatal("Poll() context was not bounded by a probe deadline")
			}
			if probeResp.AuthStatus.Code != contract.CodeProviderProxyNoAccount {
				t.Fatalf(
					"code = %q, want %q from PoolSnapshot",
					probeResp.AuthStatus.Code,
					contract.CodeProviderProxyNoAccount,
				)
			}
			if recoveryCalls != 0 {
				t.Fatalf("recovery triggered %d times on snapshot no_account, want 0", recoveryCalls)
			}
		},
	)

	t.Run(
		"Should trigger auth recovery on successful routed probe with proxy route fingerprint only",
		func(t *testing.T) {
			t.Parallel()
			upstream := proxytest.New(t)
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"claude","name":"acct","auth_index":"idx-1"}]}`,
			})
			var localRuns, acpRuns int
			handlers, svc := newProxyHandlers(t, upstream, true, &localRuns, &acpRuns)

			var authSuccessCalls int
			handlers.OnProviderAuthSuccess = func() { authSuccessCalls++ }
			var recoveredProfile, recoveredProvider, recoveredFingerprint string
			var recoveryCalls int
			handlers.Sessions = &providerAuthRecoverySessions{
				ready: func(profileID, provider, fingerprint string) bool {
					recoveryCalls++
					recoveredProfile = profileID
					recoveredProvider = provider
					recoveredFingerprint = fingerprint
					return true
				},
			}
			var catalogRetryCalls int
			handlers.ModelCatalog = &providerAuthRecoveryCatalog{
				retry: func(profileID, providerID string, _ time.Time) {
					if profileID == store.DefaultProfileID && providerID == "claude" {
						catalogRetryCalls++
					}
				},
			}

			router := gin.New()
			router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)

			rec := httptest.NewRecorder()
			router.ServeHTTP(
				rec,
				httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/providers/claude/auth/probe",
					http.NoBody,
				),
			)
			if rec.Code != http.StatusOK {
				t.Fatalf("probe status = %d body = %s", rec.Code, rec.Body.String())
			}

			claudeCfg := handlers.Config.Providers["claude"]
			beforeDurableID := svc.ActiveRouteID("claude")
			beforeRuntimeID := svc.ActiveRuntimeRouteID("claude")
			wantFP := authproviders.AuthenticationRouteFingerprintForProxy(
				"claude",
				claudeCfg,
				beforeRuntimeID,
			)
			directFP := authproviders.AuthenticationRouteFingerprint("claude", claudeCfg)
			if wantFP == directFP {
				t.Fatalf("routed fingerprint collided with direct fingerprint: %q", wantFP)
			}
			if authSuccessCalls != 1 || recoveryCalls != 1 || catalogRetryCalls != 1 {
				t.Fatalf(
					"recovery hooks authSuccess=%d sessionRecovery=%d catalogRetry=%d, want 1/1/1",
					authSuccessCalls,
					recoveryCalls,
					catalogRetryCalls,
				)
			}
			if recoveredProfile != store.DefaultProfileID || recoveredProvider != "claude" ||
				recoveredFingerprint != wantFP {
				t.Fatalf(
					"recovery args = (%q, %q, %q), want (%q, %q, %q)",
					recoveredProfile,
					recoveredProvider,
					recoveredFingerprint,
					store.DefaultProfileID,
					"claude",
					wantFP,
				)
			}

			// Rotating the client key preserves durable ActiveRouteID but changes the auth fingerprint.
			const rotatedAuthKey = "rotated-auth-probe-client-key"
			upstream.SetClientKey(rotatedAuthKey)
			if _, err := svc.Connect(t.Context(), providerproxy.ConnectRequest{
				BaseURL:       upstream.URL,
				ClientKey:     rotatedAuthKey,
				ManagementKey: upstream.ManagementKey,
			}); err != nil {
				t.Fatalf("Connect(rotated client key) error = %v", err)
			}
			if got := svc.ActiveRouteID("claude"); got != beforeDurableID {
				t.Fatalf("durable ActiveRouteID changed on key rotation: %q != %q", got, beforeDurableID)
			}
			rotRec := httptest.NewRecorder()
			router.ServeHTTP(
				rotRec,
				httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/providers/claude/auth/probe",
					http.NoBody,
				),
			)
			if rotRec.Code != http.StatusOK {
				t.Fatalf("rotated probe status = %d body = %s", rotRec.Code, rotRec.Body.String())
			}
			wantRotatedFP := authproviders.AuthenticationRouteFingerprintForProxy(
				"claude",
				claudeCfg,
				svc.ActiveRuntimeRouteID("claude"),
			)
			if wantRotatedFP == wantFP {
				t.Fatal("client key rotation did not change routed auth verdict fingerprint")
			}
			if authSuccessCalls != 2 || recoveryCalls != 2 || catalogRetryCalls != 2 {
				t.Fatalf(
					"rotated recovery hooks authSuccess=%d sessionRecovery=%d catalogRetry=%d, want 2/2/2",
					authSuccessCalls,
					recoveryCalls,
					catalogRetryCalls,
				)
			}
			if recoveredFingerprint != wantRotatedFP {
				t.Fatalf("rotated recovery fingerprint = %q, want %q", recoveredFingerprint, wantRotatedFP)
			}

			// Failed routed probe (no_account) must not trigger recovery hooks.
			upstream.Set("/v8/management/credentials", proxytest.Response{Status: 200, Body: `{"files":[]}`})
			if _, err := svc.Poll(t.Context()); err != nil {
				t.Fatalf("svc.Poll() error = %v", err)
			}
			noAcctRec := httptest.NewRecorder()
			router.ServeHTTP(
				noAcctRec,
				httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/providers/claude/auth/probe",
					http.NoBody,
				),
			)
			if authSuccessCalls != 2 || recoveryCalls != 2 || catalogRetryCalls != 2 {
				t.Fatalf(
					"no_account probe triggered recovery hooks: authSuccess=%d sessionRecovery=%d catalogRetry=%d",
					authSuccessCalls,
					recoveryCalls,
					catalogRetryCalls,
				)
			}
		},
	)

	t.Run(
		"Should fail closed on invalid profile overlay and unresolved profile without calling provider or proxy",
		func(t *testing.T) {
			t.Parallel()
			upstream := proxytest.New(t)
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"claude","name":"acct","auth_index":"idx-1"}]}`,
			})
			var localRuns, acpRuns int
			handlers, _ := newProxyHandlers(t, upstream, true, &localRuns, &acpRuns)

			// Write a profile overlay that has an unknown auth mode while passing
			// minimal provider-enabled TOML parsing.
			profileDir := filepath.Join(handlers.HomePaths.ProfilesDir, "broken")
			if err := os.MkdirAll(profileDir, 0o755); err != nil {
				t.Fatal(err)
			}
			badOverlay := "[providers.claude]\nauth_mode = \"not_a_real_auth_mode\"\n"
			if err := os.WriteFile(
				filepath.Join(profileDir, compozyconfig.ConfigName),
				[]byte(badOverlay),
				0o600,
			); err != nil {
				t.Fatal(err)
			}

			router := gin.New()
			router.GET("/providers", handlers.ListProviders)
			router.GET("/providers/:provider_id", handlers.GetProvider)
			router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)

			for _, req := range []struct {
				name   string
				method string
				path   string
			}{
				{"Should fail closed on provider list with invalid profile overlay", http.MethodGet, "/providers?profile=broken"},
				{
					"Should fail closed on provider get with invalid profile overlay",
					http.MethodGet,
					"/providers/claude?profile=broken",
				},
				{
					"Should fail closed on provider probe with invalid profile overlay",
					http.MethodPost,
					"/providers/claude/auth/probe?profile=broken",
				},
			} {
				t.Run(req.name, func(t *testing.T) {
					rec := httptest.NewRecorder()
					router.ServeHTTP(
						rec,
						httptest.NewRequestWithContext(t.Context(), req.method, req.path, http.NoBody),
					)
					if rec.Code != http.StatusInternalServerError {
						t.Fatalf(
							"%s %s status = %d body = %s, want 500",
							req.method,
							req.path,
							rec.Code,
							rec.Body.String(),
						)
					}
				})
			}

			// Unresolved non-default profile fails with ErrUnavailable without touching providers or proxy.
			unresolved := resolvedProfileReadScope{Scope: profilepkg.ReadScope{ProfileID: "profile-unresolved"}}
			if _, err := handlers.providerListResponse(
				t.Context(),
				unresolved,
			); !errors.Is(
				err,
				profilepkg.ErrUnavailable,
			) {
				t.Fatalf("providerListResponse(unresolved) error = %v, want ErrUnavailable", err)
			}

			// Default profile without an overlay file continues to route cleanly through the proxy.
			defaultRec := httptest.NewRecorder()
			router.ServeHTTP(
				defaultRec,
				httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/providers", http.NoBody),
			)
			if defaultRec.Code != http.StatusOK {
				t.Fatalf(
					"GET /providers (default no overlay) status = %d body = %s",
					defaultRec.Code,
					defaultRec.Body.String(),
				)
			}
			var listResp contract.ProviderListResponse
			if err := json.Unmarshal(defaultRec.Body.Bytes(), &listResp); err != nil {
				t.Fatal(err)
			}
			foundClaude := false
			for _, item := range listResp.Providers {
				if item.Name == "claude" {
					foundClaude = true
					if item.AuthStatus.State != string(authproviders.ProviderAuthStateAuthenticated) {
						t.Fatalf("default profile claude state = %q, want authenticated", item.AuthStatus.State)
					}
				}
			}
			if !foundClaude {
				t.Fatal("default profile inventory omitted claude")
			}
			if localRuns != 0 || acpRuns != 0 {
				t.Fatalf("localRuns=%d acpRuns=%d, want 0/0", localRuns, acpRuns)
			}
		},
	)
}

func TestProviderProxyPrivateHTTPAcknowledgement(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should reject unacknowledged private HTTP on PUT /api/provider-proxy before vault resolution",
		func(t *testing.T) {
			t.Parallel()
			resolveCalls := 0
			saveCalls := 0
			svc := providerproxy.New(providerproxy.Options{
				Config: compozyconfig.DefaultProviderProxyConfig(),
				Resolve: func(_ context.Context, _ string) (string, error) {
					resolveCalls++
					return "secret", nil
				},
				Save: func(context.Context, compozyconfig.ProviderProxyConfig, map[string]string) error {
					saveCalls++
					return nil
				},
			})
			handlers := NewBaseHandlers(&BaseHandlerConfig{ProviderProxy: svc})
			router := gin.New()
			router.PUT("/api/provider-proxy", handlers.ProviderProxyRequest)

			// Local operator request without private HTTP acknowledgement fails before Vault resolution.
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPut,
				"/api/provider-proxy",
				strings.NewReader(`{"base_url":"http://192.168.1.20:8317","keys_from_vault":true}`),
			)
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body = %s, want 400", rec.Code, rec.Body.String())
			}
			var payload contract.ErrorPayload
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Code != contract.CodeProviderProxyPrivateHTTPAckRequired {
				t.Fatalf(
					"code = %q, want %q",
					payload.Code,
					contract.CodeProviderProxyPrivateHTTPAckRequired,
				)
			}
			if resolveCalls != 0 || saveCalls != 0 {
				t.Fatalf("resolveCalls=%d saveCalls=%d, want 0/0 before acknowledgement", resolveCalls, saveCalls)
			}

			// Local operator request with acknowledge_private_http: true proceeds to key validation.
			recAck := httptest.NewRecorder()
			reqAck := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPut,
				"/api/provider-proxy",
				strings.NewReader(`{"base_url":"http://192.168.1.20:8317","acknowledge_private_http":true}`),
			)
			reqAck.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(recAck, reqAck)
			if recAck.Code != http.StatusBadRequest {
				t.Fatalf("acknowledged status = %d body = %s, want 400", recAck.Code, recAck.Body.String())
			}
			var ackPayload contract.ErrorPayload
			if err := json.Unmarshal(recAck.Body.Bytes(), &ackPayload); err != nil {
				t.Fatal(err)
			}
			if ackPayload.Code != contract.CodeProviderProxyClientKeyRefused {
				t.Fatalf("acknowledged code = %q, want %q", ackPayload.Code, contract.CodeProviderProxyClientKeyRefused)
			}
			if resolveCalls != 0 || saveCalls != 0 {
				t.Fatalf("resolveCalls=%d saveCalls=%d, want 0/0 on missing client key", resolveCalls, saveCalls)
			}

			// Agent and shell callers remain forbidden with provider_proxy_operator_only before service connect.
			for _, tc := range []struct {
				name   string
				header string
			}{
				{"Should forbid session agent header on provider proxy connect", agentidentity.HeaderSessionID},
				{"Should forbid shell session header on provider proxy connect", agentidentity.HeaderShellSession},
			} {
				t.Run(tc.name, func(t *testing.T) {
					recAgent := httptest.NewRecorder()
					reqAgent := httptest.NewRequestWithContext(
						t.Context(),
						http.MethodPut,
						"/api/provider-proxy",
						strings.NewReader(`{"base_url":"http://192.168.1.20:8317","acknowledge_private_http":true}`),
					)
					reqAgent.Header.Set("Content-Type", "application/json")
					reqAgent.Header.Set(tc.header, "sess-agent")
					router.ServeHTTP(recAgent, reqAgent)
					if recAgent.Code != http.StatusForbidden {
						t.Fatalf("%s status = %d body = %s, want 403", tc.header, recAgent.Code, recAgent.Body.String())
					}
					var agentPayload contract.ErrorPayload
					if err := json.Unmarshal(recAgent.Body.Bytes(), &agentPayload); err != nil {
						t.Fatal(err)
					}
					if agentPayload.Code != contract.CodeProviderProxyOperatorOnly {
						t.Fatalf(
							"%s code = %q, want %q",
							tc.header,
							agentPayload.Code,
							contract.CodeProviderProxyOperatorOnly,
						)
					}
				})
			}
			if resolveCalls != 0 || saveCalls != 0 {
				t.Fatalf("resolveCalls=%d saveCalls=%d, want 0/0 after agent refusal", resolveCalls, saveCalls)
			}
		})

	t.Run(
		"Should enforce operator permission and error statuses on POST /api/provider-proxy/accounts/:account_id/recheck",
		func(t *testing.T) {
			t.Parallel()
			upstream := proxytest.New(t)
			upstream.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body:   `{"data":[{"id":"claude-sonnet-5","owned_by":"anthropic"}]}`,
			})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body: `{"files":[
					{"provider":"claude","name":"active-acct","auth_index":"idx-active","quota_blocked":true},
					{"provider":"claude","name":"off-acct","auth_index":"idx-off","disabled":true}
				]}`,
			})
			upstream.Set("/v8/management/credentials/verify", proxytest.Response{
				Status: 200,
				Body:   `{"success":true}`,
			})

			refs := map[string]string{}
			svc := providerproxy.New(providerproxy.Options{
				Config:  compozyconfig.DefaultProviderProxyConfig(),
				Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
				Save: func(_ context.Context, _ compozyconfig.ProviderProxyConfig, v map[string]string) error {
					maps.Copy(refs, v)
					return nil
				},
			})
			if _, err := svc.Connect(t.Context(), providerproxy.ConnectRequest{
				BaseURL:       upstream.URL,
				ClientKey:     upstream.ClientKey,
				ManagementKey: upstream.ManagementKey,
			}); err != nil {
				t.Fatalf("Connect() error = %v", err)
			}

			var activeID, offID string
			for _, a := range svc.Accounts(providerproxy.ProviderClaude) {
				if a.State == providerproxy.AccountStateOff {
					offID = a.ID
				} else {
					activeID = a.ID
				}
			}

			handlers := NewBaseHandlers(&BaseHandlerConfig{ProviderProxy: svc})
			router := gin.New()
			router.POST("/api/provider-proxy/accounts/:account_id/recheck", handlers.RecheckProviderProxyAccount)

			// Agent and shell callers receive 403 provider_proxy_operator_only.
			for _, header := range []string{agentidentity.HeaderSessionID, agentidentity.HeaderShellSession} {
				rec := httptest.NewRecorder()
				req := httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/api/provider-proxy/accounts/"+activeID+"/recheck",
					http.NoBody,
				)
				req.Header.Set(header, "sess-agent")
				router.ServeHTTP(rec, req)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("%s status = %d body = %s, want 403", header, rec.Code, rec.Body.String())
				}
				var payload contract.ErrorPayload
				if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
					t.Fatal(err)
				}
				if payload.Code != contract.CodeProviderProxyOperatorOnly {
					t.Fatalf("%s code = %q, want %q", header, payload.Code, contract.CodeProviderProxyOperatorOnly)
				}
			}

			// Unknown account returns 404.
			recMissing := httptest.NewRecorder()
			reqMissing := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/api/provider-proxy/accounts/acc_unknown/recheck",
				http.NoBody,
			)
			router.ServeHTTP(recMissing, reqMissing)
			if recMissing.Code != http.StatusNotFound {
				t.Fatalf("missing status = %d body = %s, want 404", recMissing.Code, recMissing.Body.String())
			}
			var missingPayload contract.ErrorPayload
			if err := json.Unmarshal(recMissing.Body.Bytes(), &missingPayload); err != nil {
				t.Fatal(err)
			}
			if missingPayload.Code != contract.CodeProviderProxyAccountNotFound {
				t.Fatalf("missing code = %q, want %q", missingPayload.Code, contract.CodeProviderProxyAccountNotFound)
			}

			// Disabled account returns 409.
			recOff := httptest.NewRecorder()
			reqOff := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/api/provider-proxy/accounts/"+offID+"/recheck",
				http.NoBody,
			)
			router.ServeHTTP(recOff, reqOff)
			if recOff.Code != http.StatusConflict {
				t.Fatalf("off status = %d body = %s, want 409", recOff.Code, recOff.Body.String())
			}
			var offPayload contract.ErrorPayload
			if err := json.Unmarshal(recOff.Body.Bytes(), &offPayload); err != nil {
				t.Fatal(err)
			}
			if offPayload.Code != contract.CodeProviderProxyAccountRecheckInelig {
				t.Fatalf("off code = %q, want %q", offPayload.Code, contract.CodeProviderProxyAccountRecheckInelig)
			}

			// Local operator succeeds with 200 and updated status.
			recOK := httptest.NewRecorder()
			reqOK := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/api/provider-proxy/accounts/"+activeID+"/recheck",
				http.NoBody,
			)
			router.ServeHTTP(recOK, reqOK)
			if recOK.Code != http.StatusOK {
				t.Fatalf("ok status = %d body = %s, want 200", recOK.Code, recOK.Body.String())
			}
			var st providerproxy.Status
			if err := json.Unmarshal(recOK.Body.Bytes(), &st); err != nil {
				t.Fatal(err)
			}
			if st.State != providerproxy.StateConnected {
				t.Fatalf("status state = %q, want connected", st.State)
			}

			// Missing verify endpoint returns 400 and records explicit disabled reason on status.
			upstream.Set("/v8/management/credentials/verify", proxytest.Response{Status: 404})
			rec404 := httptest.NewRecorder()
			req404 := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/api/provider-proxy/accounts/"+activeID+"/recheck",
				http.NoBody,
			)
			router.ServeHTTP(rec404, req404)
			if rec404.Code != http.StatusBadRequest {
				t.Fatalf("missing endpoint status = %d body = %s, want 400", rec404.Code, rec404.Body.String())
			}
			if got := svc.Status().Recheck; got.Available ||
				got.Reason != providerproxy.RecheckReasonEndpointUnavailable {
				t.Fatalf(
					"Recheck status = %+v, want unavailable with reason %q",
					got,
					providerproxy.RecheckReasonEndpointUnavailable,
				)
			}

			// Refused management key returns 400 provider_proxy_management_key_refused.
			upstream.Set("/v8/management/credentials/verify", proxytest.Response{
				Status: http.StatusUnauthorized,
				Body:   `{"error":"invalid management key"}`,
			})
			recRefused := httptest.NewRecorder()
			reqRefused := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/api/provider-proxy/accounts/"+activeID+"/recheck",
				http.NoBody,
			)
			router.ServeHTTP(recRefused, reqRefused)
			if recRefused.Code != http.StatusBadRequest {
				t.Fatalf("refused key status = %d body = %s, want 400", recRefused.Code, recRefused.Body.String())
			}
			var refusedPayload contract.ErrorPayload
			if err := json.Unmarshal(recRefused.Body.Bytes(), &refusedPayload); err != nil {
				t.Fatal(err)
			}
			if refusedPayload.Code != contract.CodeProviderProxyManagementKeyRefused {
				t.Fatalf(
					"refused key code = %q, want %q",
					refusedPayload.Code,
					contract.CodeProviderProxyManagementKeyRefused,
				)
			}

			// Missing management key returns the same 400 status with provider_proxy_management_key_missing and no request.
			noKeyRefs := map[string]string{}
			noKeySvc := providerproxy.New(providerproxy.Options{
				Config:  compozyconfig.DefaultProviderProxyConfig(),
				Resolve: func(_ context.Context, ref string) (string, error) { return noKeyRefs[ref], nil },
				Save: func(_ context.Context, _ compozyconfig.ProviderProxyConfig, v map[string]string) error {
					maps.Copy(noKeyRefs, v)
					return nil
				},
			})
			if _, err := noKeySvc.Connect(t.Context(), providerproxy.ConnectRequest{
				BaseURL:   upstream.URL,
				ClientKey: upstream.ClientKey,
			}); err != nil {
				t.Fatalf("Connect(no management key) error = %v", err)
			}
			noKeyHandlers := NewBaseHandlers(&BaseHandlerConfig{ProviderProxy: noKeySvc})
			noKeyRouter := gin.New()
			noKeyRouter.POST(
				"/api/provider-proxy/accounts/:account_id/recheck",
				noKeyHandlers.RecheckProviderProxyAccount,
			)
			verifyHitsBeforeMissing := upstream.Hits("/v8/management/credentials/verify")
			recNoKey := httptest.NewRecorder()
			reqNoKey := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/api/provider-proxy/accounts/"+activeID+"/recheck",
				http.NoBody,
			)
			noKeyRouter.ServeHTTP(recNoKey, reqNoKey)
			if recNoKey.Code != http.StatusBadRequest {
				t.Fatalf("missing key status = %d body = %s, want 400", recNoKey.Code, recNoKey.Body.String())
			}
			var noKeyPayload contract.ErrorPayload
			if err := json.Unmarshal(recNoKey.Body.Bytes(), &noKeyPayload); err != nil {
				t.Fatal(err)
			}
			if noKeyPayload.Code != contract.CodeProviderProxyManagementKeyMissing ||
				noKeyPayload.Error != "The provider proxy has no management key." {
				t.Fatalf(
					"missing key payload = %+v, want code=%q error=%q",
					noKeyPayload,
					contract.CodeProviderProxyManagementKeyMissing,
					"The provider proxy has no management key.",
				)
			}
			if upstream.Hits("/v8/management/credentials/verify") != verifyHitsBeforeMissing {
				t.Fatalf(
					"missing management key called verify endpoint: hits=%d want %d",
					upstream.Hits("/v8/management/credentials/verify"),
					verifyHitsBeforeMissing,
				)
			}
			if st := noKeySvc.Status(); st.State != providerproxy.StateConnected ||
				st.Recheck.Reason != providerproxy.RecheckReasonManagementKeyMissing {
				t.Fatalf("status after missing-key recheck = %+v, want connected/management_key_missing", st)
			}
		},
	)
}

type snapshotProxyServiceStub struct {
	status      providerproxy.Status
	onPoll      func(context.Context)
	snapPool    providerproxy.Pool
	snapRouteID string
	snapRouted  bool
}

var _ ProviderProxyService = (*snapshotProxyServiceStub)(nil)

func (s *snapshotProxyServiceStub) Status() providerproxy.Status { return s.status }
func (*snapshotProxyServiceStub) Active() func()                 { return func() {} }

func (s *snapshotProxyServiceStub) Connect(
	context.Context,
	providerproxy.ConnectRequest,
) (providerproxy.Status, error) {
	return s.status, nil
}
func (s *snapshotProxyServiceStub) Update(context.Context, providerproxy.Patch) (providerproxy.Status, error) {
	return s.status, nil
}
func (s *snapshotProxyServiceStub) Disconnect(context.Context) (providerproxy.Status, error) {
	return s.status, nil
}
func (s *snapshotProxyServiceStub) Check(context.Context) (providerproxy.Status, error) {
	return s.status, nil
}
func (s *snapshotProxyServiceStub) Poll(ctx context.Context) (providerproxy.Status, error) {
	if s.onPoll != nil {
		s.onPoll(ctx)
	}
	return s.status, nil
}
func (*snapshotProxyServiceStub) Recheck(context.Context, string) error {
	return nil
}
func (s *snapshotProxyServiceStub) PoolSnapshot(string, string) providerproxy.PoolState {
	return providerproxy.PoolState{
		Pool:           s.snapPool,
		RouteID:        s.snapRouteID,
		RuntimeRouteID: s.snapRouteID,
		ResumeSessions: true,
		Routed:         s.snapRouted,
	}
}
