package modelcatalog

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

type testBoundCatalogRoute struct {
	id            string
	acpProviderID string
	apiType       string
	baseURL       string
	headers       map[string]string
}

func newTestBoundCodexCatalogRoute(headers map[string]string) acp.BoundProviderRoute {
	return &testBoundCatalogRoute{
		id:            "proxy-route-1",
		acpProviderID: "openai",
		apiType:       "openai",
		baseURL:       "http://127.0.0.1:8317/v1",
		headers:       maps.Clone(headers),
	}
}

func (r *testBoundCatalogRoute) Identity() string { return r.id }

func (r *testBoundCatalogRoute) SetRequest() acpsdk.UnstableSetProviderRequest {
	return acpsdk.UnstableSetProviderRequest{}
}

func (r *testBoundCatalogRoute) Bind(_ context.Context) (acp.PreparedProviderRoute, error) {
	return acp.PreparedProviderRoute{
		Request: acpsdk.UnstableSetProviderRequest{
			ProviderId: acpsdk.UnstableProviderId(r.acpProviderID),
			ApiType:    acpsdk.UnstableLlmProtocol(r.apiType),
			BaseUrl:    r.baseURL,
			Headers:    maps.Clone(r.headers),
		},
	}, nil
}

type stubCatalogRouteSource struct {
	route      acp.ProviderRoute
	err        error
	owners     map[string]string
	activeID   string
	routeCalls *atomic.Int32
}

func (s stubCatalogRouteSource) Route(_ context.Context, _ string) (acp.ProviderRoute, error) {
	if s.routeCalls != nil {
		s.routeCalls.Add(1)
	}
	return s.route, s.err
}

type stubProfileProviderConfigs struct {
	mu        sync.RWMutex
	overrides map[string]compozyconfig.ProviderConfig
	errs      map[string]error
}

func (s *stubProfileProviderConfigs) setOverride(profileID string, cfg compozyconfig.ProviderConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.overrides == nil {
		s.overrides = map[string]compozyconfig.ProviderConfig{}
	}
	s.overrides[profileID] = cfg
}

func (s *stubProfileProviderConfigs) ResolveProviderConfig(
	_ context.Context,
	_ string,
	profileID string,
	base compozyconfig.ProviderConfig,
) (compozyconfig.ProviderConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err, ok := s.errs[profileID]; ok {
		return compozyconfig.ProviderConfig{}, err
	}
	if override, ok := s.overrides[profileID]; ok {
		return override, nil
	}
	return base, nil
}

func (s stubCatalogRouteSource) ModelOwners() map[string]string {
	return s.owners
}

func (s stubCatalogRouteSource) ActiveRouteIdentity(_ string) string {
	return s.activeID
}

type rotatableCatalogRoute struct {
	durableID string
	runtimeID string
}

func (r *rotatableCatalogRoute) Identity() string        { return r.runtimeID }
func (r *rotatableCatalogRoute) DurableIdentity() string { return r.durableID }
func (r *rotatableCatalogRoute) SetRequest() acpsdk.UnstableSetProviderRequest {
	return acpsdk.UnstableSetProviderRequest{}
}
func (r *rotatableCatalogRoute) Bind(_ context.Context) (acp.PreparedProviderRoute, error) {
	return acp.PreparedProviderRoute{
		Request: acpsdk.UnstableSetProviderRequest{
			ProviderId: acpsdk.UnstableProviderId("openai"),
			ApiType:    acpsdk.UnstableLlmProtocol("openai"),
			BaseUrl:    "http://127.0.0.1:8317/v1",
		},
	}, nil
}

type rotatableCatalogRouteSource struct {
	mu        sync.RWMutex
	durableID string
	runtimeID string
	owners    map[string]string
}

func (s *rotatableCatalogRouteSource) setRuntimeID(runtimeID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runtimeID = runtimeID
}

func (s *rotatableCatalogRouteSource) Route(_ context.Context, _ string) (acp.ProviderRoute, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return &rotatableCatalogRoute{durableID: s.durableID, runtimeID: s.runtimeID}, nil
}

func (s *rotatableCatalogRouteSource) ModelOwners() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return maps.Clone(s.owners)
}

func (s *rotatableCatalogRouteSource) DurableRouteIdentity(_ string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.durableID
}

func (s *rotatableCatalogRouteSource) ActiveRouteIdentity(_ string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.runtimeID
}

type recordingACPModelProbe struct {
	called     int
	lastReq    ACPModelProbeRequest
	inspection acp.SessionModelInspection
	err        error
}

func (p *recordingACPModelProbe) InspectModels(
	_ context.Context,
	req ACPModelProbeRequest,
) (acp.SessionModelInspection, error) {
	p.called++
	p.lastReq = req
	return p.inspection, p.err
}

type failingCodexModelProbe struct {
	called int
}

func (p *failingCodexModelProbe) InspectCodexModels(
	_ context.Context,
	_ DiscoveryCommandRequest,
) ([]CodexModelMetadata, error) {
	p.called++
	return nil, errors.New("native codex app-server must not run when routed")
}

func TestLiveProviderSourceProviderProxyRouting(t *testing.T) {
	t.Parallel()

	codexProvider := compozyconfig.BuiltinProviders()["codex"]

	t.Run("Should discover routed Codex through ACP instead of codex app-server and filter owners", func(t *testing.T) {
		t.Parallel()
		route := newTestBoundCodexCatalogRoute(map[string]string{"Authorization": "Bearer secret"})
		owners := map[string]string{
			"gpt-5.4":           "openai",
			"claude-sonnet-4-6": "anthropic",
			"claude-opus-4-6":   "anthropic",
		}
		acpProbe := &recordingACPModelProbe{
			inspection: acp.SessionModelInspection{
				Options: []acp.SessionConfigOption{{
					ID:             "model",
					Category:       "model",
					Kind:           acp.SessionConfigOptionKindSelect,
					CurrentValueID: "claude-sonnet-4-6",
					Values: []acp.SessionConfigOptionValue{
						{Value: "gpt-5.4", Label: "GPT-5.4"},
						{Value: "claude-sonnet-4-6", Label: "Claude Sonnet"},
						{Value: "claude-opus-4-6", Label: "Claude Opus"},
						{Value: "custom-model", Label: "Custom"},
					},
				}},
			},
		}
		binDir := writeCatalogBinaryFixture(t, "codex")
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		codexProbe := &failingCodexModelProbe{}
		source, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
			HomePaths:  homePaths,
			BaseEnv:    []string{"PATH=" + binDir, "HOME=" + t.TempDir()},
			ACPProbe:   acpProbe,
			CodexProbe: codexProbe,
			ProviderRouteSource: stubCatalogRouteSource{
				route:    route,
				owners:   owners,
				activeID: "proxy-route-1",
			},
			WorkingDir: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}

		rows, err := source.ListModels(t.Context(), ListOptions{Now: time.Now()})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		if codexProbe.called != 0 {
			t.Fatalf("native Codex probe called %d times, want 0", codexProbe.called)
		}
		if acpProbe.called != 1 || acpProbe.lastReq.ProviderRoute == nil {
			t.Fatalf("ACP probe called %d times with route %v", acpProbe.called, acpProbe.lastReq.ProviderRoute)
		}
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ModelID)
		}
		for _, want := range []string{"gpt-5.4", "claude-sonnet-4-6", "custom-model"} {
			if !slices.Contains(ids, want) {
				t.Fatalf("discovered models = %v, missing %q", ids, want)
			}
		}
		if slices.Contains(ids, "claude-opus-4-6") {
			t.Fatalf("discovered models = %v, should filter unselected anthropic model", ids)
		}
	})

	t.Run("Should fail routed discovery on proxy error without falling back to direct", func(t *testing.T) {
		t.Parallel()
		binDir := writeCatalogBinaryFixture(t, "codex")
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		acpProbe := &recordingACPModelProbe{}
		codexProbe := &failingCodexModelProbe{}
		wantErr := errors.New("provider proxy unreachable")
		source, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
			HomePaths:           homePaths,
			BaseEnv:             []string{"PATH=" + binDir, "HOME=" + t.TempDir()},
			ACPProbe:            acpProbe,
			CodexProbe:          codexProbe,
			ProviderRouteSource: stubCatalogRouteSource{err: wantErr},
			WorkingDir:          t.TempDir(),
		})
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		if _, err := source.ListModels(t.Context(), ListOptions{Now: time.Now()}); !errors.Is(err, wantErr) {
			t.Fatalf("ListModels() error = %v, want %v", err, wantErr)
		}
		if acpProbe.called != 0 || codexProbe.called != 0 {
			t.Fatalf("probes ran despite proxy route error: acp=%d codex=%d", acpProbe.called, codexProbe.called)
		}
	})

	t.Run("Should separate catalog execution fingerprints between direct and routed Codex", func(t *testing.T) {
		t.Parallel()
		directSource, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
			WorkingDir: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("direct NewLiveProviderSource() error = %v", err)
		}
		routedSource, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
			ProviderRouteSource: stubCatalogRouteSource{activeID: "proxy-route-1"},
			WorkingDir:          directSource.workingDir,
		})
		if err != nil {
			t.Fatalf("routed NewLiveProviderSource() error = %v", err)
		}
		directFP, err := directSource.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("direct CatalogExecutionFingerprint() error = %v", err)
		}
		routedFP, err := routedSource.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("routed CatalogExecutionFingerprint() error = %v", err)
		}
		if directFP == routedFP {
			t.Fatalf("direct and routed fingerprints collided: %q", directFP)
		}
	})

	t.Run(
		"Should keep durable catalog fingerprint across runtime route rotation and refresh once in memory",
		func(t *testing.T) {
			t.Parallel()
			binDir := writeCatalogBinaryFixture(t, "codex")
			homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}
			workingDir := t.TempDir()
			modelOption := func(id string) acp.SessionModelInspection {
				return acp.SessionModelInspection{
					Options: []acp.SessionConfigOption{{
						ID:             "model",
						Category:       "model",
						Kind:           acp.SessionConfigOptionKindSelect,
						CurrentValueID: id,
						Values:         []acp.SessionConfigOptionValue{{Value: id, Label: id}},
					}},
				}
			}
			acpProbe := &recordingACPModelProbe{inspection: modelOption("gpt-5.4")}
			routeSource := &rotatableCatalogRouteSource{
				durableID: "durable-route-origin-a",
				runtimeID: "durable-route-origin-a:1",
				owners:    map[string]string{"gpt-5.4": "openai", "gpt-5.4-rotated": "openai"},
			}
			boundOverride := boundSecretProvider("OPENAI_API_KEY", "env:OPENAI_API_KEY")
			source, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
				HomePaths:           homePaths,
				BaseEnv:             []string{"PATH=" + binDir, "HOME=" + t.TempDir()},
				ACPProbe:            acpProbe,
				CodexProbe:          &failingCodexModelProbe{},
				ProviderRouteSource: routeSource,
				ProfileProviders: &stubProfileProviderConfigs{
					overrides: map[string]compozyconfig.ProviderConfig{"profile-bound": boundOverride},
				},
				WorkingDir: workingDir,
			})
			if err != nil {
				t.Fatalf("NewLiveProviderSource() error = %v", err)
			}
			if !source.UsesProviderProxyForProfile(t.Context(), "profile-routed") {
				t.Fatal("UsesProviderProxyForProfile(profile-routed) = false, want true")
			}
			if source.UsesProviderProxyForProfile(t.Context(), "profile-bound") {
				t.Fatal("UsesProviderProxyForProfile(profile-bound) = true, want false")
			}
			otherOriginSource, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
				HomePaths: homePaths,
				ProviderRouteSource: &rotatableCatalogRouteSource{
					durableID: "durable-route-origin-b",
					runtimeID: "durable-route-origin-b:1",
				},
				WorkingDir: workingDir,
			})
			if err != nil {
				t.Fatalf("otherOriginSource NewLiveProviderSource() error = %v", err)
			}
			fpBefore, err := source.CatalogExecutionFingerprint()
			if err != nil {
				t.Fatalf("CatalogExecutionFingerprint(before) error = %v", err)
			}
			otherFP, err := otherOriginSource.CatalogExecutionFingerprint()
			if err != nil {
				t.Fatalf("CatalogExecutionFingerprint(other origin) error = %v", err)
			}
			if fpBefore == otherFP {
				t.Fatalf("different proxy origins collided on fingerprint %q", fpBefore)
			}

			memStore := newMemoryStore()
			svc := newTestService(t, memStore, []Source{source})
			now := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
			profileCtx := CatalogExecutionContext{Scope: ExecutionScopeProfile, ProfileID: "profile-routed"}
			workspaceCtx := CatalogExecutionContext{
				Scope:       ExecutionScopeWorkspace,
				ProfileID:   "profile-routed",
				WorkspaceID: "ws-1",
			}
			for _, execCtx := range []CatalogExecutionContext{profileCtx, workspaceCtx} {
				if _, err := svc.Refresh(t.Context(), RefreshOptions{
					ProviderID:       "codex",
					SourceID:         source.ID(),
					ExecutionContext: execCtx,
					Now:              now,
				}); err != nil {
					t.Fatalf("initial Refresh(%v) error = %v", execCtx.Scope, err)
				}
			}
			if acpProbe.called != 1 {
				t.Fatalf("initial ACP probe calls = %d, want 1", acpProbe.called)
			}

			// Rotate runtime route identity while keeping durable route identity unchanged.
			routeSource.setRuntimeID("durable-route-origin-a:2")
			acpProbe.inspection = modelOption("gpt-5.4-rotated")
			fpAfter, err := source.CatalogExecutionFingerprint()
			if err != nil {
				t.Fatalf("CatalogExecutionFingerprint(after) error = %v", err)
			}
			if fpAfter != fpBefore {
				t.Fatalf("fingerprint changed on same-origin runtime rotation: %q != %q", fpAfter, fpBefore)
			}

			// Refresh both scopes at the exact same timestamp (still fresh in store):
			// InMemoryRouteVersion bypasses stored freshness once and shares the new probe across scopes.
			for _, execCtx := range []CatalogExecutionContext{profileCtx, workspaceCtx} {
				if _, err := svc.Refresh(t.Context(), RefreshOptions{
					ProviderID:           "codex",
					SourceID:             source.ID(),
					ExecutionContext:     execCtx,
					InMemoryRouteVersion: "durable-route-origin-a:2",
					Now:                  now,
				}); err != nil {
					t.Fatalf("rotated Refresh(%v) error = %v", execCtx.Scope, err)
				}
			}
			if acpProbe.called != 2 {
				t.Fatalf(
					"ACP probe calls after client-key rotation = %d, want 2 (1 initial + 1 rotated)",
					acpProbe.called,
				)
			}
			for _, execCtx := range []CatalogExecutionContext{profileCtx, workspaceCtx} {
				models, err := svc.ListModels(t.Context(), ListOptions{
					ProviderID:       "codex",
					ExecutionContext: execCtx,
					View:             CatalogViewAll,
					Now:              now,
				})
				if err != nil {
					t.Fatalf("ListModels(%v) error = %v", execCtx.Scope, err)
				}
				if len(models) != 1 || models[0].ModelID != "gpt-5.4-rotated" {
					t.Fatalf("ListModels(%v) = %#v, want [gpt-5.4-rotated]", execCtx.Scope, models)
				}
			}
			if _, err := svc.Refresh(t.Context(), RefreshOptions{
				ProviderID:       "codex",
				SourceID:         source.ID(),
				ExecutionContext: profileCtx,
				Now:              now,
			}); err != nil {
				t.Fatalf("post-rotation fresh Refresh() error = %v", err)
			}
			if acpProbe.called != 2 {
				t.Fatalf("fresh post-rotation Refresh() ran extra probe: calls=%d, want 2", acpProbe.called)
			}
		},
	)

	t.Run("Should abort refresh when provider route toggles between planning and discovery", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name      string
			plannedID string
			liveRoute acp.ProviderRoute
		}{
			{
				name:      "Should abort when route toggles from routed to direct",
				plannedID: "proxy-route-1",
				liveRoute: nil,
			},
			{
				name:      "Should abort when route toggles from direct to routed",
				plannedID: "",
				liveRoute: newTestBoundCodexCatalogRoute(nil),
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				binDir := writeCatalogBinaryFixture(t, "codex")
				homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
				if err != nil {
					t.Fatalf("ResolveHomePathsFrom() error = %v", err)
				}
				acpProbe := &recordingACPModelProbe{}
				codexProbe := &failingCodexModelProbe{}
				source, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
					HomePaths:  homePaths,
					BaseEnv:    []string{"PATH=" + binDir, "HOME=" + t.TempDir()},
					ACPProbe:   acpProbe,
					CodexProbe: codexProbe,
					ProviderRouteSource: stubCatalogRouteSource{
						route:    tc.liveRoute,
						activeID: tc.plannedID,
					},
					WorkingDir: t.TempDir(),
				})
				if err != nil {
					t.Fatalf("NewLiveProviderSource() error = %v", err)
				}
				plannedFP, err := source.CatalogExecutionFingerprint()
				if err != nil {
					t.Fatalf("CatalogExecutionFingerprint() error = %v", err)
				}
				_, err = source.ListModels(t.Context(), ListOptions{
					ProviderID: "codex",
					Now:        time.Now(),
					ExecutionContext: CatalogExecutionContext{
						Scope:              ExecutionScopeGlobal,
						CommandFingerprint: plannedFP,
					},
				})
				if err == nil || !strings.Contains(err.Error(), "provider route changed") {
					t.Fatalf("ListModels() error = %v, want route changed rejection", err)
				}
				if acpProbe.called != 0 || codexProbe.called != 0 {
					t.Fatalf("probes ran after route toggle: acp=%d codex=%d", acpProbe.called, codexProbe.called)
				}
			})
		}
	})

	t.Run("Should keep profile bound_secret discovery direct even when global proxy is active", func(t *testing.T) {
		t.Parallel()
		var sawAuth atomic.Bool
		server := liveJSONServer(t, func(r *http.Request) string {
			if r.Header.Get("Authorization") == "Bearer sk-profile-bound" {
				sawAuth.Store(true)
			}
			return `{"data":[{"id":"gpt-5.4","name":"GPT-5.4"}]}`
		})
		boundOverride := boundSecretProvider("OPENAI_API_KEY", "env:OPENAI_API_KEY")
		boundOverride.Models.Discovery.Endpoint = server.URL

		var routeCalls atomic.Int32
		route := newTestBoundCodexCatalogRoute(nil)
		acpProbe := &recordingACPModelProbe{}
		source, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
			BaseEnv:         []string{"PATH=/bin"},
			SecretResolver:  mapSecretResolver{"env:OPENAI_API_KEY": "sk-profile-bound"},
			CredentialSlots: profileSlotResolver{"profile-bound": "env:OPENAI_API_KEY"},
			ACPProbe:        acpProbe,
			ProviderRouteSource: stubCatalogRouteSource{
				route:      route,
				activeID:   "proxy-route-1",
				routeCalls: &routeCalls,
			},
			ProfileProviders: &stubProfileProviderConfigs{
				overrides: map[string]compozyconfig.ProviderConfig{
					"profile-bound": boundOverride,
				},
			},
			WorkingDir: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		if source.UsesProfileCredentials() {
			t.Fatal("UsesProfileCredentials() = true for native_cli base provider, want false")
		}
		if !source.UsesProfileProviderConfig() {
			t.Fatal("UsesProfileProviderConfig() = false, want true when ProfileProviders is set")
		}
		if !source.UsesProfileCredentialsForProfile(t.Context(), "profile-bound") {
			t.Fatal("UsesProfileCredentialsForProfile(profile-bound) = false, want true")
		}
		if source.UsesProfileCredentialsForProfile(t.Context(), "profile-routed") {
			t.Fatal("UsesProfileCredentialsForProfile(profile-routed) = true, want false")
		}
		routedFP, err := source.CatalogExecutionFingerprintForProfile(t.Context(), "profile-routed")
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprintForProfile(routed) error = %v", err)
		}
		boundFP, err := source.CatalogExecutionFingerprintForProfile(t.Context(), "profile-bound")
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprintForProfile(bound) error = %v", err)
		}
		if routedFP == boundFP {
			t.Fatalf("profile bound_secret and routed fingerprints collided: %q", boundFP)
		}
		rows, err := source.ListModels(t.Context(), ListOptions{
			ProviderID: "codex",
			Now:        time.Now(),
			ExecutionContext: CatalogExecutionContext{
				Scope:              ExecutionScopeProfile,
				ProfileID:          "profile-bound",
				CommandFingerprint: boundFP,
			},
		})
		if err != nil {
			t.Fatalf("ListModels(profile-bound) error = %v", err)
		}
		if !sawAuth.Load() || len(rows) != 1 || rows[0].ModelID != "gpt-5.4" {
			t.Fatalf("bound_secret profile discovery failed: sawAuth=%v rows=%#v", sawAuth.Load(), rows)
		}
		if routeCalls.Load() != 0 || acpProbe.called != 0 {
			t.Fatalf("proxy/ACP ran for bound_secret profile: routes=%d acp=%d", routeCalls.Load(), acpProbe.called)
		}
	})

	t.Run(
		"Should fail closed on profile provider resolution error without calling proxy or probes",
		func(t *testing.T) {
			t.Parallel()
			var routeCalls atomic.Int32
			route := newTestBoundCodexCatalogRoute(nil)
			acpProbe := &recordingACPModelProbe{}
			codexProbe := &failingCodexModelProbe{}
			wantErr := errors.New("profile archived")
			source, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
				BaseEnv:    []string{"PATH=/bin"},
				ACPProbe:   acpProbe,
				CodexProbe: codexProbe,
				ProviderRouteSource: stubCatalogRouteSource{
					route:      route,
					activeID:   "proxy-route-1",
					routeCalls: &routeCalls,
				},
				ProfileProviders: &stubProfileProviderConfigs{
					errs: map[string]error{"profile-archived": wantErr},
				},
				WorkingDir: t.TempDir(),
			})
			if err != nil {
				t.Fatalf("NewLiveProviderSource() error = %v", err)
			}

			if _, err := source.CatalogExecutionFingerprintForProfile(t.Context(), "profile-archived"); !errors.Is(
				err, wantErr,
			) || !IsPermanentSourceFailure(err) {
				t.Fatalf("CatalogExecutionFingerprintForProfile() error = %v, want permanent %v", err, wantErr)
			}
			if err := source.ProfileDiscoveryPreflight(t.Context(), "profile-archived"); !errors.Is(
				err, wantErr,
			) || !IsPermanentSourceFailure(err) {
				t.Fatalf("ProfileDiscoveryPreflight() error = %v, want permanent %v", err, wantErr)
			}
			if _, err := source.ListModels(t.Context(), ListOptions{
				ProviderID: "codex",
				Now:        time.Now(),
				ExecutionContext: CatalogExecutionContext{
					Scope:     ExecutionScopeProfile,
					ProfileID: "profile-archived",
				},
			}); !errors.Is(err, wantErr) || !IsPermanentSourceFailure(err) {
				t.Fatalf("ListModels() error = %v, want permanent %v", err, wantErr)
			}
			if routeCalls.Load() != 0 || acpProbe.called != 0 || codexProbe.called != 0 {
				t.Fatalf(
					"unresolved profile triggered proxy/probes: routes=%d acp=%d codex=%d",
					routeCalls.Load(), acpProbe.called, codexProbe.called,
				)
			}
		},
	)
}

func TestLiveProviderSourceProfileRefreshFingerprint(t *testing.T) {
	t.Parallel()

	t.Run("Should discover OpenCode with profile command override and abort on mid-refresh change", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		executor := &fakeDiscoveryExecutor{}
		executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
			if slices.Equal(req.Args, []string{"--version"}) {
				return DiscoveryCommandResult{Stdout: "opencode v1.18.33\n"}, nil
			}
			return DiscoveryCommandResult{Stdout: "anthropic/claude-sonnet-4-6\n"}, nil
		}
		baseProvider := compozyconfig.BuiltinProviders()["opencode"]
		profileProvider := compozyconfig.CloneProviderConfig(baseProvider)
		profileProvider.Command = "OPENCODE_CONFIG=/profile/opencode.json opencode acp"
		profileProvider.CommandIsBuiltin = false
		profiles := &stubProfileProviderConfigs{
			overrides: map[string]compozyconfig.ProviderConfig{
				"profile-opencode": profileProvider,
			},
		}
		source, err := NewLiveProviderSource("opencode", baseProvider, &LiveProviderSourcesConfig{
			HomePaths:        homePaths,
			BaseEnv:          openCodeFixtureEnv(t),
			CommandExecutor:  executor,
			ProfileProviders: profiles,
			WorkingDir:       t.TempDir(),
		})
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		plannedFP, err := source.CatalogExecutionFingerprintForProfile(t.Context(), "profile-opencode")
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprintForProfile() error = %v", err)
		}
		baseFP, err := source.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprint() error = %v", err)
		}
		if plannedFP == baseFP {
			t.Fatalf("profile OpenCode fingerprint collided with base fingerprint: %q", plannedFP)
		}
		rows, err := source.ListModels(t.Context(), ListOptions{
			ProviderID: "opencode",
			Now:        time.Now(),
			ExecutionContext: CatalogExecutionContext{
				Scope:              ExecutionScopeProfile,
				ProfileID:          "profile-opencode",
				CommandFingerprint: plannedFP,
			},
		})
		if err != nil {
			t.Fatalf("ListModels(profile-opencode) error = %v", err)
		}
		if got := rowModelIDs(rows); !slices.Equal(got, []string{"anthropic/claude-sonnet-4-6"}) {
			t.Fatalf("rowModelIDs() = %#v, want [anthropic/claude-sonnet-4-6]", got)
		}
		reqs := executor.allRequests(t)
		if len(reqs) != 2 || envValue(reqs[0].Env, "OPENCODE_CONFIG") != "/profile/opencode.json" {
			t.Fatalf("requests = %#v, want 2 calls with profile OPENCODE_CONFIG", reqs)
		}

		changedProvider := compozyconfig.CloneProviderConfig(profileProvider)
		changedProvider.Command = "OPENCODE_CONFIG=/profile/other.json opencode acp"
		profiles.setOverride("profile-opencode", changedProvider)
		_, err = source.ListModels(t.Context(), ListOptions{
			ProviderID: "opencode",
			Now:        time.Now(),
			ExecutionContext: CatalogExecutionContext{
				Scope:              ExecutionScopeProfile,
				ProfileID:          "profile-opencode",
				CommandFingerprint: plannedFP,
			},
		})
		if err == nil || !strings.Contains(err.Error(), "OpenCode discovery invocation changed during refresh") {
			t.Fatalf("ListModels(changed OpenCode) error = %v, want invocation changed rejection", err)
		}
		if len(executor.allRequests(t)) != 2 {
			t.Fatalf("executor ran after OpenCode profile change: len=%d, want 2", len(executor.allRequests(t)))
		}
	})

	t.Run("Should abort HTTP discovery when profile endpoint changes mid-refresh", func(t *testing.T) {
		t.Parallel()
		var serverACalls, serverBCalls atomic.Int32
		serverA := liveJSONServer(t, func(*http.Request) string {
			serverACalls.Add(1)
			return `{"data":[{"id":"gpt-5.4","name":"GPT-5.4"}]}`
		})
		serverB := liveJSONServer(t, func(*http.Request) string {
			serverBCalls.Add(1)
			return `{"data":[{"id":"gpt-5.4-mini","name":"GPT-5.4 Mini"}]}`
		})
		overrideA := boundSecretProvider("OPENAI_API_KEY", "env:OPENAI_API_KEY")
		overrideA.Models.Discovery.Endpoint = serverA.URL
		overrideB := boundSecretProvider("OPENAI_API_KEY", "env:OPENAI_API_KEY")
		overrideB.Models.Discovery.Endpoint = serverB.URL
		profiles := &stubProfileProviderConfigs{
			overrides: map[string]compozyconfig.ProviderConfig{"profile-http": overrideA},
		}
		source, err := NewLiveProviderSource(
			"codex",
			compozyconfig.BuiltinProviders()["codex"],
			&LiveProviderSourcesConfig{
				BaseEnv:          []string{"PATH=/bin"},
				SecretResolver:   mapSecretResolver{"env:OPENAI_API_KEY": "sk-profile-http"},
				CredentialSlots:  profileSlotResolver{"profile-http": "env:OPENAI_API_KEY"},
				ProfileProviders: profiles,
				WorkingDir:       t.TempDir(),
			},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		plannedFP, err := source.CatalogExecutionFingerprintForProfile(t.Context(), "profile-http")
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprintForProfile() error = %v", err)
		}
		profiles.setOverride("profile-http", overrideB)
		_, err = source.ListModels(t.Context(), ListOptions{
			ProviderID: "codex",
			Now:        time.Now(),
			ExecutionContext: CatalogExecutionContext{
				Scope:              ExecutionScopeProfile,
				ProfileID:          "profile-http",
				CommandFingerprint: plannedFP,
			},
		})
		if err == nil || !strings.Contains(err.Error(), "discovery configuration changed during refresh") {
			t.Fatalf("ListModels(changed HTTP endpoint) error = %v, want configuration changed rejection", err)
		}
		if serverACalls.Load() != 0 || serverBCalls.Load() != 0 {
			t.Fatalf(
				"HTTP probes ran after profile change: serverA=%d serverB=%d",
				serverACalls.Load(),
				serverBCalls.Load(),
			)
		}
	})

	t.Run("Should abort custom command discovery when profile command changes mid-refresh", func(t *testing.T) {
		t.Parallel()
		executor := &fakeDiscoveryExecutor{}
		baseProvider := compozyconfig.BuiltinProviders()["opencode"]
		overrideA := compozyconfig.CloneProviderConfig(baseProvider)
		overrideA.Models.Discovery.Command = "custom-models --profile a"
		overrideB := compozyconfig.CloneProviderConfig(baseProvider)
		overrideB.Models.Discovery.Command = "custom-models --profile b"
		profiles := &stubProfileProviderConfigs{
			overrides: map[string]compozyconfig.ProviderConfig{"profile-cmd": overrideA},
		}
		source, err := NewLiveProviderSource("opencode", baseProvider, &LiveProviderSourcesConfig{
			BaseEnv:          []string{"PATH=/bin"},
			CommandExecutor:  executor,
			ProfileProviders: profiles,
			WorkingDir:       t.TempDir(),
		})
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		plannedFP, err := source.CatalogExecutionFingerprintForProfile(t.Context(), "profile-cmd")
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprintForProfile() error = %v", err)
		}
		profiles.setOverride("profile-cmd", overrideB)
		_, err = source.ListModels(t.Context(), ListOptions{
			ProviderID: "opencode",
			Now:        time.Now(),
			ExecutionContext: CatalogExecutionContext{
				Scope:              ExecutionScopeProfile,
				ProfileID:          "profile-cmd",
				CommandFingerprint: plannedFP,
			},
		})
		if err == nil || !strings.Contains(err.Error(), "discovery configuration changed during refresh") {
			t.Fatalf("ListModels(changed custom command) error = %v, want configuration changed rejection", err)
		}
		if len(executor.allRequests(t)) != 0 {
			t.Fatalf("custom command ran after profile change: len=%d, want 0", len(executor.allRequests(t)))
		}
	})
}
