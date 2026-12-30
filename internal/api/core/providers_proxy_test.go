package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
	authproviders "github.com/compozy/compozy/internal/providers"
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
		})
		if _, err := svc.Poll(t.Context()); err != nil {
			t.Fatalf("svc.Poll() error = %v", err)
		}
		handlers := NewBaseHandlers(&BaseHandlerConfig{
			Config:        compozyconfig.CloneConfig(&cfg),
			HomePaths:     homePaths,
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
			if _, err := svc.Check(t.Context()); err == nil {
				t.Fatal("Check() succeeded after 401, want client_key_refused")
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
}

func TestProviderProxyPrivateHTTPAcknowledgement(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should reject unacknowledged private HTTP on PUT /api/provider-proxy before vault resolution",
		func(t *testing.T) {
			t.Parallel()
			resolveCalls := 0
			svc := providerproxy.New(providerproxy.Options{
				Config: compozyconfig.DefaultProviderProxyConfig(),
				Resolve: func(_ context.Context, _ string) (string, error) {
					resolveCalls++
					return "secret", nil
				},
			})
			handlers := NewBaseHandlers(&BaseHandlerConfig{ProviderProxy: svc})
			router := gin.New()
			router.PUT("/api/provider-proxy", handlers.ProviderProxyRequest)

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
			if resolveCalls != 0 {
				t.Fatalf("resolveCalls = %d, want 0 before acknowledgement", resolveCalls)
			}

			// With acknowledge_private_http: true, the handler accepts the field and proceeds to key validation.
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
		})
}
