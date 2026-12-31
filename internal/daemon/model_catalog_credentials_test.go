package daemon

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

type stubCatalogProfileNames struct {
	names map[string]string
	errs  map[string]error
}

func (s stubCatalogProfileNames) ProfileName(_ context.Context, profileID string) (string, error) {
	if err, ok := s.errs[profileID]; ok {
		return "", err
	}
	if name, ok := s.names[profileID]; ok {
		return name, nil
	}
	return "", profile.ErrNotFound
}

func TestModelCatalogCredentialSlotsResolveProviderConfig(t *testing.T) {
	t.Parallel()

	base := compozyconfig.BuiltinProviders()["claude"]

	t.Run("Should return base config for the default profile without an overlay", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		slots := modelCatalogCredentialSlots{homePaths: homePaths}
		got, err := slots.ResolveProviderConfig(t.Context(), "claude", store.DefaultProfileID, base)
		if err != nil {
			t.Fatalf("ResolveProviderConfig(default) error = %v", err)
		}
		if got.EffectiveAuthMode() != base.EffectiveAuthMode() {
			t.Fatalf("EffectiveAuthMode() = %q, want %q", got.EffectiveAuthMode(), base.EffectiveAuthMode())
		}
	})

	t.Run("Should fail closed for missing archived unavailable or unconfigured profiles", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		slots := modelCatalogCredentialSlots{
			homePaths: homePaths,
			profiles: stubCatalogProfileNames{
				errs: map[string]error{
					"profile-missing":     profile.ErrNotFound,
					"profile-archived":    profile.ErrArchived,
					"profile-unavailable": profile.ErrUnavailable,
				},
			},
		}
		for _, tc := range []struct {
			profileID string
			want      error
		}{
			{"profile-missing", profile.ErrNotFound},
			{"profile-archived", profile.ErrArchived},
			{"profile-unavailable", profile.ErrUnavailable},
		} {
			if _, err := slots.ResolveProviderConfig(
				t.Context(),
				"claude",
				tc.profileID,
				base,
			); !errors.Is(
				err,
				tc.want,
			) {
				t.Fatalf("ResolveProviderConfig(%s) error = %v, want %v", tc.profileID, err, tc.want)
			}
		}

		noProfiles := modelCatalogCredentialSlots{homePaths: homePaths}
		if _, err := noProfiles.ResolveProviderConfig(
			t.Context(), "claude", "profile-any", base,
		); !errors.Is(err, profile.ErrNotFound) {
			t.Fatalf("ResolveProviderConfig(nil profiles) error = %v, want ErrNotFound", err)
		}
	})

	t.Run("Should apply valid profile overlay and reject invalid profile overlay", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		workOverlay := strings.Join([]string{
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
		for name, content := range map[string]string{
			"work":     workOverlay,
			"broken":   "[providers.claude]\nauth_mode = \"bogus_mode\"\n",
			"no-slots": "[providers.claude]\nauth_mode = \"bound_secret\"\n",
		} {
			dir := filepath.Join(homePaths.ProfilesDir, name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, compozyconfig.ConfigName), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		slots := modelCatalogCredentialSlots{
			homePaths: homePaths,
			profiles: stubCatalogProfileNames{
				names: map[string]string{
					"profile-work":     "work",
					"profile-broken":   "broken",
					"profile-no-slots": "no-slots",
				},
			},
		}
		overlaid, err := slots.ResolveProviderConfig(t.Context(), "claude", "profile-work", base)
		if err != nil {
			t.Fatalf("ResolveProviderConfig(work) error = %v", err)
		}
		if overlaid.EffectiveAuthMode() != compozyconfig.ProviderAuthModeBoundSecret {
			t.Fatalf("work auth mode = %q, want bound_secret", overlaid.EffectiveAuthMode())
		}
		if len(overlaid.CredentialSlots) != 1 {
			t.Fatalf("work credential_slots len = %d, want 1", len(overlaid.CredentialSlots))
		}
		slot := overlaid.CredentialSlots[0]
		if slot.Name != "api_key" || slot.TargetEnv != "TEST_CLAUDE_API_KEY" ||
			slot.SecretRef != "env:TEST_CLAUDE_API_KEY" || !slot.Required {
			t.Fatalf("work credential slot = %+v, want required api_key/TEST_CLAUDE_API_KEY", slot)
		}
		if base.EffectiveAuthMode() == compozyconfig.ProviderAuthModeBoundSecret || len(base.CredentialSlots) != 0 {
			t.Fatal("ResolveProviderConfig mutated base config")
		}
		if _, err := slots.ResolveProviderConfig(
			t.Context(),
			"claude",
			"profile-broken",
			base,
		); !errors.Is(err, compozyconfig.ErrProviderUnavailable) ||
			!strings.Contains(err.Error(), "providers.claude.auth_mode") {
			t.Fatalf(
				"ResolveProviderConfig(broken) error = %v, want ErrProviderUnavailable mentioning providers.claude.auth_mode",
				err,
			)
		}
		if _, err := slots.ResolveProviderConfig(
			t.Context(),
			"claude",
			"profile-no-slots",
			base,
		); !errors.Is(err, compozyconfig.ErrProviderUnavailable) ||
			!strings.Contains(err.Error(), "providers.claude.credential_slots") {
			t.Fatalf(
				"ResolveProviderConfig(no-slots) error = %v, want ErrProviderUnavailable mentioning providers.claude.credential_slots",
				err,
			)
		}
	})

	t.Run(
		"Should preserve builtin command provenance unless the profile overlay overrides command",
		func(t *testing.T) {
			t.Parallel()
			homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			openCodeBase := compozyconfig.BuiltinProviders()["opencode"]
			if !openCodeBase.CommandIsBuiltin {
				t.Fatal("builtin opencode provider CommandIsBuiltin = false, want true")
			}
			for name, content := range map[string]string{
				"env-only": "[providers.opencode]\nenv_policy = \"isolated\"\n",
				"custom-cmd": "[providers.opencode]\n" +
					`command = "OPENCODE_CONFIG=/tmp/work.json opencode acp"` + "\n",
				"same-cmd": "[providers.opencode]\n" +
					`command = "` + openCodeBase.Command + `"` + "\n",
			} {
				dir := filepath.Join(homePaths.ProfilesDir, name)
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(
					filepath.Join(dir, compozyconfig.ConfigName),
					[]byte(content),
					0o600,
				); err != nil {
					t.Fatal(err)
				}
			}
			slots := modelCatalogCredentialSlots{
				homePaths: homePaths,
				profiles: stubCatalogProfileNames{
					names: map[string]string{
						"profile-env-only":   "env-only",
						"profile-custom-cmd": "custom-cmd",
						"profile-same-cmd":   "same-cmd",
					},
				},
			}

			envOnly, err := slots.ResolveProviderConfig(
				t.Context(),
				"opencode",
				"profile-env-only",
				openCodeBase,
			)
			if err != nil {
				t.Fatalf("ResolveProviderConfig(env-only) error = %v", err)
			}
			if !envOnly.CommandIsBuiltin {
				t.Fatal("env-only overlay cleared CommandIsBuiltin, want true")
			}
			if envOnly.EffectiveEnvPolicy() != compozyconfig.ProviderEnvPolicyIsolated {
				t.Fatalf("env-only env_policy = %q, want isolated", envOnly.EffectiveEnvPolicy())
			}

			customCmd, err := slots.ResolveProviderConfig(
				t.Context(),
				"opencode",
				"profile-custom-cmd",
				openCodeBase,
			)
			if err != nil {
				t.Fatalf("ResolveProviderConfig(custom-cmd) error = %v", err)
			}
			if customCmd.CommandIsBuiltin {
				t.Fatal("custom-cmd overlay preserved CommandIsBuiltin, want false")
			}
			if customCmd.Command != "OPENCODE_CONFIG=/tmp/work.json opencode acp" {
				t.Fatalf("custom-cmd Command = %q", customCmd.Command)
			}

			sameCmd, err := slots.ResolveProviderConfig(
				t.Context(),
				"opencode",
				"profile-same-cmd",
				openCodeBase,
			)
			if err != nil {
				t.Fatalf("ResolveProviderConfig(same-cmd) error = %v", err)
			}
			if sameCmd.CommandIsBuiltin {
				t.Fatal("explicit same-cmd overlay preserved CommandIsBuiltin, want false")
			}
		},
	)
}

type rotatableDaemonCatalogACPProbe struct {
	mu      sync.Mutex
	modelID string
	calls   int
}

func (p *rotatableDaemonCatalogACPProbe) setModelID(modelID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.modelID = modelID
}

func (p *rotatableDaemonCatalogACPProbe) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func (p *rotatableDaemonCatalogACPProbe) InspectModels(
	_ context.Context,
	_ modelcatalog.ACPModelProbeRequest,
) (acp.SessionModelInspection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	return acp.SessionModelInspection{
		Options: []acp.SessionConfigOption{{
			ID:             "model",
			Category:       "model",
			Kind:           acp.SessionConfigOptionKindSelect,
			CurrentValueID: p.modelID,
			Values:         []acp.SessionConfigOptionValue{{Value: p.modelID, Label: p.modelID}},
		}},
	}, nil
}

func savedNonGlobalCatalogFingerprints(ctx context.Context, t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(
		ctx,
		`SELECT DISTINCT command_fingerprint
		   FROM model_catalog_execution_contexts
		  WHERE scope <> 'global'
		  ORDER BY command_fingerprint`,
	)
	if err != nil {
		t.Fatalf("query saved catalog fingerprints: %v", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			t.Errorf("close fingerprint rows: %v", closeErr)
		}
	}()
	var fps []string
	for rows.Next() {
		var fp string
		if err := rows.Scan(&fp); err != nil {
			t.Fatalf("scan catalog fingerprint: %v", err)
		}
		fps = append(fps, fp)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate catalog fingerprints: %v", err)
	}
	return fps
}

func TestModelCatalogProviderProxyDurableFingerprintAndKeyRotation(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should keep saved command fingerprint equal across daemon restart and refresh once on client key rotation",
		func(t *testing.T) {
			t.Parallel()

			ctx := testutil.Context(t)
			upstream := proxytest.New(t)
			upstream.Set("/v1/models", proxytest.Response{
				Status: http.StatusOK,
				Body:   `{"data":[{"id":"gpt-5.4","owned_by":"openai"},{"id":"gpt-5.4-rotated","owned_by":"openai"}]}`,
			})
			home := testHomePaths(t)
			database := openDaemonTestGlobalDB(t)
			workingDir := t.TempDir()
			binDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(binDir, "codex"), []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatalf("write fake codex binary: %v", err)
			}
			baseEnv := []string{"PATH=" + binDir, "HOME=" + t.TempDir()}

			cfg := testConfig(t, home)
			cfg.ProviderProxy = compozyconfig.ProviderProxyConfig{
				Enabled:          true,
				Kind:             "cliproxyapi",
				BaseURL:          upstream.URL,
				ClientKeyRef:     providerproxy.ClientRef,
				ManagementKeyRef: providerproxy.ManagementRef,
				Providers:        map[string]string{"codex": providerproxy.RouteAutomatic},
			}

			var keyMu sync.RWMutex
			savedClientKey := upstream.ClientKey
			start := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
			clock := func() time.Time { return start }

			type daemonCatalogFixture struct {
				proxy    *providerproxy.Service
				source   *modelcatalog.LiveProviderSource
				runtime  *modelCatalogRuntime
				probe    *rotatableDaemonCatalogACPProbe
				shutdown func()
			}
			bootFixture := func(modelID string) *daemonCatalogFixture {
				d := newTestDaemon(t, home, &cfg)
				proxySvc := providerproxy.New(providerproxy.Options{
					Config:    cfg.ProviderProxy,
					Providers: cfg.Providers,
					Resolve: func(_ context.Context, ref string) (string, error) {
						switch ref {
						case providerproxy.ClientRef:
							keyMu.RLock()
							defer keyMu.RUnlock()
							return savedClientKey, nil
						case providerproxy.ManagementRef:
							return upstream.ManagementKey, nil
						default:
							return "", nil
						}
					},
					Save: func(_ context.Context, _ compozyconfig.ProviderProxyConfig, writes map[string]string) error {
						if next, ok := writes[providerproxy.ClientRef]; ok {
							keyMu.Lock()
							savedClientKey = next
							keyMu.Unlock()
						}
						return nil
					},
				})
				state := &bootState{cfg: cfg, logger: discardLogger(), providerProxy: proxySvc}
				state.agyBridge = d.newAgyBridge(state)
				probe := &rotatableDaemonCatalogACPProbe{modelID: modelID}
				source, err := modelcatalog.NewLiveProviderSource(
					"codex",
					cfg.Providers["codex"],
					&modelcatalog.LiveProviderSourcesConfig{
						HomePaths:           home,
						BaseEnv:             baseEnv,
						ACPProbe:            probe,
						ProviderRouteSource: daemonProviderRouteSource(proxySvc, state.agyBridge),
						WorkingDir:          workingDir,
					},
				)
				if err != nil {
					t.Fatalf("NewLiveProviderSource(codex) error = %v", err)
				}
				service, err := modelcatalog.NewService(
					database,
					[]modelcatalog.Source{source},
					modelcatalog.MergeOptions{},
				)
				if err != nil {
					t.Fatalf("NewService() error = %v", err)
				}
				runtime, err := newModelCatalogRuntime(ctx, service, discardLogger(), clock, time.Minute)
				if err != nil {
					t.Fatalf("newModelCatalogRuntime() error = %v", err)
				}
				runtime.disableBackgroundRefresh = true
				runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"codex": source}
				state.modelCatalog = runtime
				var cleanup bootCleanup
				d.bindProviderProxySubscribers(state, &cleanup)
				var stopOnce sync.Once
				shutdown := func() {
					stopOnce.Do(func() {
						for _, fn := range slices.Backward(cleanup.fns) {
							if err := fn(testutil.Context(t)); err != nil {
								t.Errorf("subscriber cleanup error = %v", err)
							}
						}
						if err := runtime.Shutdown(testutil.Context(t)); err != nil {
							t.Errorf("runtime.Shutdown() error = %v", err)
						}
						if err := state.agyBridge.Close(testutil.Context(t)); err != nil {
							t.Errorf("agyBridge.Close() error = %v", err)
						}
					})
				}
				t.Cleanup(shutdown)
				return &daemonCatalogFixture{
					proxy:    proxySvc,
					source:   source,
					runtime:  runtime,
					probe:    probe,
					shutdown: shutdown,
				}
			}

			// Daemon 1: cold-boot Poll keeps client route generation stable and does not refresh early.
			d1 := bootFixture("gpt-5.4")
			if _, err := d1.proxy.Poll(ctx); err != nil {
				t.Fatalf("d1 proxy.Poll() error = %v", err)
			}
			if got := d1.probe.callCount(); got != 0 {
				t.Fatalf("d1 cold-boot Poll triggered %d catalog probes, want 0", got)
			}
			defaultCtx := modelcatalog.CatalogExecutionContext{
				Scope:     modelcatalog.ExecutionScopeProfile,
				ProfileID: store.DefaultProfileID,
			}
			workspaceCtx := modelcatalog.CatalogExecutionContext{
				Scope:       modelcatalog.ExecutionScopeWorkspace,
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: "ws-1",
			}
			if _, err := d1.runtime.Refresh(ctx, modelcatalog.RefreshOptions{
				ProviderID:       "codex",
				SourceID:         d1.source.ID(),
				ExecutionContext: defaultCtx,
			}); err != nil {
				t.Fatalf("d1 initial default Refresh() error = %v", err)
			}
			if _, err := d1.runtime.Refresh(ctx, modelcatalog.RefreshOptions{
				ProviderID:       "codex",
				SourceID:         d1.source.ID(),
				ExecutionContext: workspaceCtx,
			}); err != nil {
				t.Fatalf("d1 initial workspace Refresh() error = %v", err)
			}
			if got := d1.probe.callCount(); got != 1 {
				t.Fatalf("d1 initial probe calls = %d, want 1", got)
			}
			savedBefore := savedNonGlobalCatalogFingerprints(ctx, t, database.DB())
			if len(savedBefore) != 1 || savedBefore[0] == "" {
				t.Fatalf("d1 saved fingerprints = %v, want 1 non-empty durable fingerprint", savedBefore)
			}

			// An unrelated pool status change notifies subscribers without triggering a catalog refresh.
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: http.StatusOK,
				Body: `{"files":[{"provider":"codex","name":"example","auth_index":"fixture-index",` +
					`"unavailable":true,"id_token":{"chatgpt_account_id":"fixture-private"}}]}`,
			})
			if _, err := d1.proxy.Poll(ctx); err != nil {
				t.Fatalf("d1 pool-change Poll() error = %v", err)
			}
			if got := d1.probe.callCount(); got != 1 {
				t.Fatalf("pool-change Poll triggered catalog refresh: calls=%d, want 1", got)
			}

			// Rotating the client key in the running daemon starts one in-memory refresh across scopes
			// without changing the saved command_fingerprint.
			refreshed := make(chan modelcatalog.CatalogExecutionContext, 4)
			d1.runtime.afterRefreshMu.Lock()
			d1.runtime.afterRefresh = func(_ context.Context, opts modelcatalog.RefreshOptions) {
				if opts.InMemoryRouteVersion != "" {
					refreshed <- opts.ExecutionContext
				}
			}
			d1.runtime.afterRefreshMu.Unlock()

			d1.probe.setModelID("gpt-5.4-rotated")
			const rotatedKey = "rotated-catalog-client-key"
			upstream.SetClientKey(rotatedKey)
			if _, err := d1.proxy.Connect(ctx, providerproxy.ConnectRequest{
				BaseURL:       upstream.URL,
				ClientKey:     rotatedKey,
				KeysFromVault: true,
			}); err != nil {
				t.Fatalf("d1 Connect(rotated key) error = %v", err)
			}
			for range 2 {
				scope := testutil.Receive(t, "proxy key rotation catalog refresh", 10*time.Second, refreshed)
				if scope.ProfileID != store.DefaultProfileID {
					t.Fatalf("refreshed scope = %#v, want default profile", scope)
				}
			}
			if got := d1.probe.callCount(); got != 2 {
				t.Fatalf("probe calls after client-key rotation = %d, want 2 (1 initial + 1 rotation)", got)
			}
			for _, execCtx := range []modelcatalog.CatalogExecutionContext{defaultCtx, workspaceCtx} {
				models, err := d1.runtime.ListModels(ctx, modelcatalog.ListOptions{
					ProviderID:       "codex",
					View:             modelcatalog.CatalogViewAll,
					ExecutionContext: execCtx,
				})
				if err != nil {
					t.Fatalf("d1 ListModels(%v) error = %v", execCtx.Scope, err)
				}
				if got := catalogModelIDs(models, "codex"); !slices.Equal(got, []string{"gpt-5.4-rotated"}) {
					t.Fatalf("d1 ListModels(%v) = %v, want [gpt-5.4-rotated]", execCtx.Scope, got)
				}
			}
			savedAfterRotation := savedNonGlobalCatalogFingerprints(ctx, t, database.DB())
			if !slices.Equal(savedAfterRotation, savedBefore) {
				t.Fatalf(
					"saved fingerprints drifted on client-key rotation: got %v, want %v",
					savedAfterRotation,
					savedBefore,
				)
			}
			d1.shutdown()

			// Daemon 2: restart against the same DB computes the exact same saved fingerprint
			// and serves the persisted rotated catalog without triggering an extra probe.
			d2 := bootFixture("gpt-5.4-unexpected")
			if _, err := d2.proxy.Poll(ctx); err != nil {
				t.Fatalf("d2 proxy.Poll() error = %v", err)
			}
			d2FP, err := d2.source.CatalogExecutionFingerprint()
			if err != nil {
				t.Fatalf("d2 CatalogExecutionFingerprint() error = %v", err)
			}
			if d2FP != savedBefore[0] {
				t.Fatalf("d2 fingerprint after restart = %q, want %q", d2FP, savedBefore[0])
			}
			if got := d2.probe.callCount(); got != 0 {
				t.Fatalf("d2 cold-boot Poll triggered %d probes, want 0", got)
			}
			for _, execCtx := range []modelcatalog.CatalogExecutionContext{defaultCtx, workspaceCtx} {
				models, err := d2.runtime.ListModels(ctx, modelcatalog.ListOptions{
					ProviderID:       "codex",
					View:             modelcatalog.CatalogViewAll,
					ExecutionContext: execCtx,
				})
				if err != nil {
					t.Fatalf("d2 ListModels(%v) error = %v", execCtx.Scope, err)
				}
				if got := catalogModelIDs(models, "codex"); !slices.Equal(got, []string{"gpt-5.4-rotated"}) {
					t.Fatalf("d2 ListModels(%v) = %v, want [gpt-5.4-rotated]", execCtx.Scope, got)
				}
			}
			if got := d2.probe.callCount(); got != 0 {
				t.Fatalf("d2 fresh restart read ran %d probes, want 0", got)
			}
			savedAfterRestart := savedNonGlobalCatalogFingerprints(ctx, t, database.DB())
			if !slices.Equal(savedAfterRestart, savedBefore) {
				t.Fatalf(
					"saved fingerprints after restart = %v, want %v",
					savedAfterRestart,
					savedBefore,
				)
			}
		},
	)
}
