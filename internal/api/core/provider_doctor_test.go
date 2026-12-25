package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/observe"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/gin-gonic/gin"
)

func TestDoctorProviderFilterIncludesProviderDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("Should include provider diagnostics when filtering doctor output", func(t *testing.T) {
		t.Parallel()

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
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			Config:   cfg,
			Observer: apitestutil.StubObserver{},
			Sessions: &apitestutil.StubSessionManager{},
		})
		router := gin.New()
		router.GET("/doctor", handlers.GetDoctor)

		response := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(
			testutil.Context(t),
			http.MethodGet,
			"/doctor?only=provider",
			http.NoBody,
		)
		router.ServeHTTP(response, req)

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s, want 200", response.Code, response.Body.String())
		}
		var payload contract.DoctorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(doctor) error = %v", err)
		}
		for _, item := range payload.Items {
			if item.Category != contract.CategoryProvider {
				t.Fatalf("Doctor item category = %q, want provider-only items", item.Category)
			}
			if item.ID == "doctor.provider.public" &&
				item.Message == authproviders.ProviderAuthNoAuthRequiredMessage {
				return
			}
		}
		t.Fatalf("Doctor items = %#v, want provider public no-auth diagnostic", payload.Items)
	})
}

// Invariant: doctor includes unresolved adapter startup failures even when auth is ready.
func TestDoctorNPXStartupFailure(t *testing.T) {
	t.Parallel()
	t.Run("Should show cached adapter recovery guidance", func(t *testing.T) {
		t.Parallel()
		var scans atomic.Int64
		now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			Config: compozyconfig.DefaultWithHome(compozyconfig.HomePaths{}), Observer: apitestutil.StubObserver{},
			Now: func() time.Time { return now },
			Sessions: &apitestutil.StubSessionManager{ListAllFn: func(context.Context) ([]*session.Info, error) {
				scans.Add(1)
				failed := func(id, provider string, at time.Time) *session.Info {
					return &session.Info{
						ID: id, Provider: provider, State: session.StateStopped, CreatedAt: at, UpdatedAt: at,
						Failure: &store.SessionFailure{
							Kind:       store.FailureHandshake,
							ReasonCode: store.FailureReasonNPXInitialize,
							Summary:    "ACP adapter initialize failed: npx launched but ACP initialize timed out.",
						},
					}
				}
				recovered := failed("recovered", "claude", now.Add(-time.Hour))
				recovered.State = session.StateActive
				return []*session.Info{
					failed("failed-start", "claude", now.Add(-time.Hour)),
					recovered,
					{
						ID:           "earlier-start",
						Provider:     "claude",
						State:        session.StateStopped,
						ACPSessionID: "acp-earlier",
						CreatedAt:    now.Add(-2 * time.Hour),
						UpdatedAt:    now,
					},
					failed("failed-last-month", "claude", now.Add(-30*24*time.Hour)),
					failed("failed-before-good-start", "codex", now.Add(-time.Hour)),
					{
						ID: "later-start", Provider: "codex", State: session.StateStopped, ACPSessionID: "acp-later",
						CreatedAt: now.Add(-time.Minute), UpdatedAt: now,
					},
				}, nil
			}},
		})
		router := gin.New()
		router.GET("/doctor", handlers.GetDoctor)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet,
			"/doctor", http.NoBody))
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
		}
		if scans.Load() != 1 {
			t.Fatalf("session inventory scanned %d times", scans.Load())
		}
		var payload contract.DoctorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		for _, item := range payload.Items {
			for _, id := range []string{"recovered", "failed-last-month", "failed-before-good-start"} {
				if item.ID == "doctor.session."+id+".adapter" {
					t.Fatalf("outdated adapter failure reported: %#v", item)
				}
			}
		}
		for _, item := range payload.Items {
			if item.ID == "doctor.session.failed-start.adapter" {
				if item.Code != contract.CodeProviderTransientFailure ||
					item.DataFreshness != contract.FreshnessStale || !strings.Contains(item.Message, "retry") {
					t.Fatalf("diagnostic = %#v", item)
				}
				return
			}
		}
		t.Fatalf("missing adapter diagnostic: %#v", payload.Items)
	})
}

// Invariant: a provider is a problem only when the installation uses it and a check failed.
func TestDoctorProviderSeverity(t *testing.T) {
	t.Parallel()

	missingKey := func(enabled bool) compozyconfig.ProviderConfig {
		return compozyconfig.ProviderConfig{
			Command: "acme acp", AuthMode: compozyconfig.ProviderAuthModeBoundSecret, Enabled: new(enabled),
			CredentialSlots: []compozyconfig.ProviderCredentialSlot{{
				Name: "api_key", TargetEnv: "COMPOZY_TEST_ABSENT_KEY", SecretRef: "env:COMPOZY_TEST_ABSENT_KEY",
				Kind: "api_key", Required: true,
			}},
		}
	}
	for _, tc := range []struct {
		name   string
		health observe.Health
		title  string
		want   string
		status string
	}{
		{
			name: "Should inform about a provider that nothing uses", title: "Not set up",
			want: contract.SeverityInfo, status: contract.SeverityOK,
		},
		{
			name:   "Should report an error for the provider of an agent",
			health: observe.Health{AgentProbes: []acp.ProbeResult{{AgentName: "reviewer", Provider: "acme"}}},
			title:  "Provider auth needs attention", want: contract.SeverityError, status: contract.SeverityError,
		},
		{
			name:   "Should report an error for a provider with recent sessions",
			health: observe.Health{RecentUse: []store.SessionUse{{AgentName: "general", Provider: "acme"}}},
			title:  "Provider auth needs attention", want: contract.SeverityError, status: contract.SeverityError,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}
			cfg := compozyconfig.DefaultWithHome(homePaths)
			cfg.Defaults.Provider = "native"
			cfg.Providers["acme"] = missingKey(true)
			cfg.Providers["switched-off"] = missingKey(false)
			cfg.Providers["native"] = compozyconfig.ProviderConfig{
				Command: "native acp", AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
			}
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
				Config:    cfg,
				HomePaths: homePaths,
				Sessions:  &apitestutil.StubSessionManager{},
				Observer: apitestutil.StubObserver{HealthFn: func(context.Context) (observe.Health, error) {
					return tc.health, nil
				}},
				ProviderAuthCommandResolver: func(_ context.Context, command string, _ []string, _ string) (string, error) {
					return "/opt/bin/" + command, nil
				},
			})
			router := gin.New()
			router.GET("/doctor", handlers.GetDoctor)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet,
				"/doctor?only=provider", http.NoBody))
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d body = %s", response.Code, response.Body.String())
			}
			var payload contract.DoctorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Status != tc.status {
				t.Fatalf("doctor status = %q, want %q: %#v", payload.Status, tc.status, payload.Items)
			}
			items := make(map[string]contract.DiagnosticItem)
			for _, item := range payload.Items {
				items[item.ID] = item
			}
			acme := items["doctor.provider.acme"]
			if acme.Severity != tc.want || acme.Title != tc.title ||
				acme.Code != contract.CodeProviderCredentialUnresolved ||
				!strings.Contains(acme.Message, `"acme"`) ||
				acme.SuggestedCommand != "compozy provider auth status acme" {
				t.Fatalf("missing credential diagnostic = %#v", acme)
			}
			native := items["doctor.provider.native"]
			if native.Severity != contract.SeverityInfo || native.Title != "Sign-in not checked" ||
				native.SuggestedCommand != "compozy provider auth status native" {
				t.Fatalf("unverified default provider = %#v, want an unchecked sign-in", native)
			}
			if item, ok := items["doctor.provider.switched-off"]; ok {
				t.Fatalf("switched-off provider reported: %#v", item)
			}
		})
	}
}

// Invariant: session inventory failure cannot replace valid provider readiness diagnostics.
// Owner: doctor HTTP composition; canonical provider doctor suite.
func TestDoctorProviderSurvivesSessionInventoryFailure(t *testing.T) {
	t.Parallel()
	t.Run("Should retain provider diagnostics alongside the adapter probe error", func(t *testing.T) {
		t.Parallel()
		cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
		cfg.Providers = map[string]compozyconfig.ProviderConfig{"public": {
			Command: "public-provider acp", AuthMode: compozyconfig.ProviderAuthModeNone,
			NoneSecurity: compozyconfig.ProviderNoneSecurityPublicReadonly,
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			Config: cfg, Observer: apitestutil.StubObserver{},
			Sessions: &apitestutil.StubSessionManager{ListAllFn: func(context.Context) ([]*session.Info, error) {
				return nil, errors.New("session inventory unavailable")
			}},
		})
		router := gin.New()
		router.GET("/doctor", handlers.GetDoctor)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet,
			"/doctor?only=provider", http.NoBody))
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s", response.Code, response.Body.String())
		}
		var payload contract.DoctorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		var providerReady, inventoryFailed bool
		for _, item := range payload.Items {
			providerReady = providerReady || item.ID == "doctor.provider.public" &&
				item.Code == contract.CodeProviderAuthenticated
			inventoryFailed = inventoryFailed || item.Code == contract.CodeProbeFailed &&
				item.Severity == contract.SeverityError &&
				strings.Contains(item.Message, "session inventory unavailable")
		}
		if !providerReady || !inventoryFailed {
			t.Fatalf("missing independent diagnostics: %#v", payload.Items)
		}
	})
}
