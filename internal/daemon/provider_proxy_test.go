package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/vault"
)

type countingConfigRuntimeApplier struct {
	calls atomic.Int32
}

func (a *countingConfigRuntimeApplier) ApplyActiveConfig(
	_ context.Context,
	_ *compozyconfig.Config,
) []settingspkg.ApplyFailure {
	a.calls.Add(1)
	return nil
}

func TestSaveProviderProxyRollbackSafety(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve a concurrent Vault rotation when a proxy save fails", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		home := testHomePaths(t)
		db := openDaemonTestGlobalDB(t)
		secrets, err := vault.NewService(db, vault.NewFileKeyProvider(t.TempDir(), nil))
		if err != nil {
			t.Fatalf("vault.NewService() error = %v", err)
		}
		if _, err := secrets.PutSecret(ctx, providerproxy.ClientRef, "", "old-client-key"); err != nil {
			t.Fatal(err)
		}
		if _, err := secrets.PutSecret(ctx, providerproxy.ManagementRef, "", "old-mgmt-key"); err != nil {
			t.Fatal(err)
		}
		d := &Daemon{homePaths: home}
		cfg := compozyconfig.DefaultProviderProxyConfig()
		cfg.Enabled = true
		cfg.BaseURL = "http://127.0.0.1:8317"
		cfg.ClientKeyRef = providerproxy.ClientRef
		cfg.ManagementKeyRef = providerproxy.ManagementRef

		forcedErr := errors.New("forced config overlay failure")
		err = d.saveProviderProxyWith(
			ctx,
			nil,
			secrets,
			cfg,
			map[string]string{
				providerproxy.ClientRef:     "candidate-client-key",
				providerproxy.ManagementRef: "old-mgmt-key",
			},
			func(compozyconfig.HomePaths, compozyconfig.WriteTarget, compozyconfig.ProviderProxyConfig) error {
				got, resolveErr := secrets.ResolveRef(ctx, providerproxy.ClientRef)
				if resolveErr != nil || got != "candidate-client-key" {
					t.Fatalf("expected candidate key before rotation, got %q err=%v", got, resolveErr)
				}
				if _, putErr := secrets.PutSecret(
					ctx,
					providerproxy.ClientRef,
					"",
					"rotated-client-key",
				); putErr != nil {
					t.Fatalf("concurrent client rotation failed: %v", putErr)
				}
				if _, putErr := secrets.PutSecret(
					ctx,
					providerproxy.ManagementRef,
					"",
					"rotated-mgmt-key",
				); putErr != nil {
					t.Fatalf("concurrent management rotation failed: %v", putErr)
				}
				return forcedErr
			},
		)
		if !errors.Is(err, forcedErr) {
			t.Fatalf("saveProviderProxyWith() error = %v, want %v", err, forcedErr)
		}
		gotClient, err := secrets.ResolveRef(ctx, providerproxy.ClientRef)
		if err != nil || gotClient != "rotated-client-key" {
			t.Fatalf("ClientRef = %q (err=%v), want rotated-client-key", gotClient, err)
		}
		gotMgmt, err := secrets.ResolveRef(ctx, providerproxy.ManagementRef)
		if err != nil || gotMgmt != "rotated-mgmt-key" {
			t.Fatalf("ManagementRef = %q (err=%v), want rotated-mgmt-key", gotMgmt, err)
		}
	})

	t.Run("Should restore prior Vault secret when a proxy save fails without concurrent rotation", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		home := testHomePaths(t)
		db := openDaemonTestGlobalDB(t)
		secrets, err := vault.NewService(db, vault.NewFileKeyProvider(t.TempDir(), nil))
		if err != nil {
			t.Fatalf("vault.NewService() error = %v", err)
		}
		if _, err := secrets.PutSecret(ctx, providerproxy.ClientRef, "", "old-client-key"); err != nil {
			t.Fatal(err)
		}
		d := &Daemon{homePaths: home}
		cfg := compozyconfig.DefaultProviderProxyConfig()
		cfg.Enabled = true
		cfg.BaseURL = "http://127.0.0.1:8317"
		cfg.ClientKeyRef = providerproxy.ClientRef
		forcedErr := errors.New("forced config overlay failure")
		err = d.saveProviderProxyWith(
			ctx,
			nil,
			secrets,
			cfg,
			map[string]string{providerproxy.ClientRef: "candidate-client-key"},
			func(compozyconfig.HomePaths, compozyconfig.WriteTarget, compozyconfig.ProviderProxyConfig) error {
				return forcedErr
			},
		)
		if !errors.Is(err, forcedErr) {
			t.Fatalf("saveProviderProxyWith() error = %v, want %v", err, forcedErr)
		}
		gotClient, err := secrets.ResolveRef(ctx, providerproxy.ClientRef)
		if err != nil || gotClient != "old-client-key" {
			t.Fatalf("ClientRef = %q (err=%v), want old-client-key", gotClient, err)
		}
	})

	t.Run("Should preserve concurrent Vault rotation across atomic CAS rollback races", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		keyDir := t.TempDir()
		svcA, err := vault.NewService(db, vault.NewFileKeyProvider(keyDir, nil))
		if err != nil {
			t.Fatalf("vault.NewService(A) error = %v", err)
		}
		svcB, err := vault.NewService(db, vault.NewFileKeyProvider(keyDir, nil))
		if err != nil {
			t.Fatalf("vault.NewService(B) error = %v", err)
		}
		if _, err := svcA.PutSecret(ctx, providerproxy.ClientRef, "", "initial-key"); err != nil {
			t.Fatal(err)
		}
		for round := range 25 {
			candidate := fmt.Sprintf("candidate-%d", round)
			rotated := fmt.Sprintf("rotated-%d", round)
			rb, changed, err := svcA.SwapSecret(ctx, providerproxy.ClientRef, "", candidate)
			if err != nil || !changed {
				t.Fatalf("round %d SwapSecret() changed=%v err=%v", round, changed, err)
			}
			start := make(chan struct{})
			var wg sync.WaitGroup
			var revertErr, putErr error
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				_, revertErr = svcA.RevertSecret(ctx, rb)
			}()
			go func() {
				defer wg.Done()
				<-start
				_, putErr = svcB.PutSecret(ctx, providerproxy.ClientRef, "", rotated)
			}()
			close(start)
			wg.Wait()
			if revertErr != nil || putErr != nil {
				t.Fatalf("round %d revertErr=%v putErr=%v", round, revertErr, putErr)
			}
			got, err := svcB.ResolveRef(ctx, providerproxy.ClientRef)
			if err != nil || got != rotated {
				t.Fatalf("round %d ClientRef = %q (err=%v), want %q", round, got, err, rotated)
			}
		}
	})

	t.Run("Should preserve untouched Vault secret on partial proxy writes and treat missing management ref as optional",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			home := testHomePaths(t)
			db := openDaemonTestGlobalDB(t)
			secrets, err := vault.NewService(db, vault.NewFileKeyProvider(t.TempDir(), nil))
			if err != nil {
				t.Fatalf("vault.NewService() error = %v", err)
			}
			if _, err := secrets.PutSecret(ctx, providerproxy.ClientRef, "", "saved-client"); err != nil {
				t.Fatal(err)
			}
			gotMgmt, err := resolveProviderProxySecret(ctx, secrets, providerproxy.ManagementRef)
			if err != nil || gotMgmt != "" {
				t.Fatalf("missing ManagementRef = %q (err=%v), want empty nil", gotMgmt, err)
			}
			d := &Daemon{homePaths: home}
			cfg := compozyconfig.DefaultProviderProxyConfig()
			cfg.Enabled = true
			cfg.BaseURL = "http://127.0.0.1:8317"
			cfg.ClientKeyRef = providerproxy.ClientRef
			cfg.ManagementKeyRef = providerproxy.ManagementRef
			noopOverlay := func(
				compozyconfig.HomePaths,
				compozyconfig.WriteTarget,
				compozyconfig.ProviderProxyConfig,
			) error {
				return nil
			}
			if err := d.saveProviderProxyWith(
				ctx,
				nil,
				secrets,
				cfg,
				map[string]string{providerproxy.ManagementRef: "added-mgmt"},
				noopOverlay,
			); err != nil {
				t.Fatalf("saveProviderProxyWith(mgmt only) error = %v", err)
			}
			if err := d.saveProviderProxyWith(
				ctx,
				nil,
				secrets,
				cfg,
				map[string]string{providerproxy.ClientRef: "rotated-client"},
				noopOverlay,
			); err != nil {
				t.Fatalf("saveProviderProxyWith(client only) error = %v", err)
			}
			gotClient, err := secrets.ResolveRef(ctx, providerproxy.ClientRef)
			if err != nil || gotClient != "rotated-client" {
				t.Fatalf("ClientRef = %q (err=%v), want rotated-client", gotClient, err)
			}
			gotMgmt, err = secrets.ResolveRef(ctx, providerproxy.ManagementRef)
			if err != nil || gotMgmt != "added-mgmt" {
				t.Fatalf("ManagementRef = %q (err=%v), want added-mgmt", gotMgmt, err)
			}
		},
	)
}

func TestSaveProviderProxySettingsBaseline(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should advance active settings baseline without re-entering apply or absorbing unrelated edits",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			home := testHomePaths(t)
			if err := os.WriteFile(home.ConfigFile, []byte("[log]\nlevel = \"info\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			db := openDaemonTestGlobalDB(t)
			profiles, err := profilepkg.NewManager(
				profilepkg.WithStore(db),
				profilepkg.WithHomePaths(home),
				profilepkg.WithLogger(discardLogger()),
			)
			if err != nil {
				t.Fatal(err)
			}
			applier := &countingConfigRuntimeApplier{}
			settingsSvc, err := settingspkg.NewService(home, settingspkg.Dependencies{
				ProfileResolver:         profiles,
				AttentionWorkspaceMutes: db,
				ApplyRecords:            settingspkg.NewConfigApplyRecordRepository(db.DB(), time.Now),
				RuntimeApplier:          applier,
			})
			if err != nil {
				t.Fatal(err)
			}
			initial, err := settingsSvc.ActiveConfig(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if initial.Log.Level != "info" {
				t.Fatalf("initial Log.Level = %q, want info", initial.Log.Level)
			}
			// Introduce an unrelated unapplied edit on disk before the proxy save.
			if err := os.WriteFile(home.ConfigFile, []byte("[log]\nlevel = \"debug\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			secrets, err := vault.NewService(db, vault.NewFileKeyProvider(t.TempDir(), nil))
			if err != nil {
				t.Fatal(err)
			}
			d := &Daemon{homePaths: home, config: initial}
			state := &bootState{cfg: initial}
			state.activeCfg.Store(&initial)
			state.deps.Settings = settingsSvc

			connected := compozyconfig.DefaultProviderProxyConfig()
			connected.Enabled = true
			connected.BaseURL = "http://127.0.0.1:8317"
			connected.ClientKeyRef = providerproxy.ClientRef
			connected.Providers = map[string]string{providerproxy.ProviderCodex: providerproxy.RouteAutomatic}
			if err := d.saveProviderProxy(
				ctx,
				state,
				secrets,
				connected,
				map[string]string{providerproxy.ClientRef: "client-key-val"},
			); err != nil {
				t.Fatalf("saveProviderProxy() error = %v", err)
			}
			if got := applier.calls.Load(); got != 0 {
				t.Fatalf("ApplyActiveConfig() calls = %d, want 0 (no synchronous re-entry)", got)
			}
			active, err := settingsSvc.ActiveConfig(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if active.ProviderProxy.BaseURL != connected.BaseURL {
				t.Fatalf(
					"ActiveConfig().ProviderProxy.BaseURL = %q, want %q",
					active.ProviderProxy.BaseURL,
					connected.BaseURL,
				)
			}
			if active.Log.Level != "info" {
				t.Fatalf("ActiveConfig().Log.Level = %q, want info (must not absorb unrelated edit)", active.Log.Level)
			}
			res, err := settingsSvc.Reload(settingspkg.WithReloadPath(ctx, "log.level"))
			if err != nil {
				t.Fatalf("path-limited Reload(log.level) error = %v, want nil", err)
			}
			if !res.Applied {
				t.Fatalf("Reload(log.level) Applied = false, want true")
			}
			afterReload, err := settingsSvc.ActiveConfig(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if afterReload.Log.Level != "debug" || afterReload.ProviderProxy.BaseURL != connected.BaseURL {
				t.Fatalf("unexpected active config after reload: %+v", afterReload)
			}
			// Disconnect and confirm a subsequent path-limited reload still succeeds.
			if err := d.saveProviderProxy(
				ctx,
				state,
				secrets,
				compozyconfig.DefaultProviderProxyConfig(),
				map[string]string{providerproxy.ClientRef: "", providerproxy.ManagementRef: ""},
			); err != nil {
				t.Fatalf("saveProviderProxy(disconnect) error = %v", err)
			}
			if err := os.WriteFile(home.ConfigFile, []byte("[log]\nlevel = \"warn\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := settingsSvc.Reload(settingspkg.WithReloadPath(ctx, "log.level")); err != nil {
				t.Fatalf("path-limited Reload(log.level) after disconnect error = %v", err)
			}
		},
	)

	t.Run("Should avoid partial save when caller cancels before or after overlay commit", func(t *testing.T) {
		t.Parallel()
		baseCtx := t.Context()
		home := testHomePaths(t)
		if err := os.WriteFile(home.ConfigFile, []byte("[log]\nlevel = \"info\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		db := openDaemonTestGlobalDB(t)
		profiles, err := profilepkg.NewManager(
			profilepkg.WithStore(db),
			profilepkg.WithHomePaths(home),
			profilepkg.WithLogger(discardLogger()),
		)
		if err != nil {
			t.Fatal(err)
		}
		settingsSvc, err := settingspkg.NewService(home, settingspkg.Dependencies{
			ProfileResolver:         profiles,
			AttentionWorkspaceMutes: db,
			ApplyRecords:            settingspkg.NewConfigApplyRecordRepository(db.DB(), time.Now),
		})
		if err != nil {
			t.Fatal(err)
		}
		initial, err := settingsSvc.ActiveConfig(baseCtx)
		if err != nil {
			t.Fatal(err)
		}
		secrets, err := vault.NewService(db, vault.NewFileKeyProvider(t.TempDir(), nil))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := secrets.PutSecret(baseCtx, providerproxy.ClientRef, "", "old-key"); err != nil {
			t.Fatal(err)
		}
		d := &Daemon{homePaths: home, config: initial}
		state := &bootState{cfg: initial}
		state.activeCfg.Store(&initial)
		state.deps.Settings = settingsSvc

		connected := compozyconfig.DefaultProviderProxyConfig()
		connected.Enabled = true
		connected.BaseURL = "http://127.0.0.1:8317"
		connected.ClientKeyRef = providerproxy.ClientRef
		connected.Providers = map[string]string{providerproxy.ProviderCodex: providerproxy.RouteAutomatic}

		canceledCtx, cancelBefore := context.WithCancel(baseCtx)
		cancelBefore()
		overlayCalled := false
		err = d.saveProviderProxyWith(
			canceledCtx,
			state,
			secrets,
			connected,
			map[string]string{providerproxy.ClientRef: "cand-before"},
			func(compozyconfig.HomePaths, compozyconfig.WriteTarget, compozyconfig.ProviderProxyConfig) error {
				overlayCalled = true
				return nil
			},
		)
		if !errors.Is(err, context.Canceled) || overlayCalled {
			t.Fatalf(
				"pre-canceled save err=%v overlayCalled=%v, want context.Canceled without overlay",
				err,
				overlayCalled,
			)
		}
		if got, resolveErr := secrets.ResolveRef(
			baseCtx,
			providerproxy.ClientRef,
		); resolveErr != nil ||
			got != "old-key" {
			t.Fatalf("ClientRef = %q (err=%v), want old-key", got, resolveErr)
		}

		postCtx, cancelAfter := context.WithCancel(baseCtx)
		err = d.saveProviderProxyWith(
			postCtx,
			state,
			secrets,
			connected,
			map[string]string{providerproxy.ClientRef: "cand-after"},
			func(hp compozyconfig.HomePaths, tgt compozyconfig.WriteTarget, c compozyconfig.ProviderProxyConfig) error {
				if writeErr := writeProviderProxyOverlay(hp, tgt, c); writeErr != nil {
					return writeErr
				}
				cancelAfter()
				return nil
			},
		)
		if err != nil {
			t.Fatalf("saveProviderProxyWith(post-overlay cancel) error = %v", err)
		}
		active, err := settingsSvc.ActiveConfig(baseCtx)
		if err != nil {
			t.Fatal(err)
		}
		if active.ProviderProxy.BaseURL != connected.BaseURL {
			t.Fatalf(
				"ActiveConfig().ProviderProxy.BaseURL = %q, want %q",
				active.ProviderProxy.BaseURL,
				connected.BaseURL,
			)
		}
		raw, err := os.ReadFile(home.ConfigFile)
		if err != nil {
			t.Fatal(err)
		}
		updated := strings.Replace(string(raw), `"info"`, `"debug"`, 1)
		if err := os.WriteFile(home.ConfigFile, []byte(updated), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := settingsSvc.Reload(settingspkg.WithReloadPath(baseCtx, "log.level")); err != nil {
			t.Fatalf("Reload(log.level) after post-overlay cancel error = %v", err)
		}
	})

	t.Run(
		"Should not deadlock or diverge when settings apply and provider proxy mutations run concurrently",
		func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			home := testHomePaths(t)
			if err := os.WriteFile(
				home.ConfigFile,
				[]byte("[defaults]\nprovider = \"claude\"\n[log]\nlevel = \"info\"\n"),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			db := openDaemonTestGlobalDB(t)
			profiles, err := profilepkg.NewManager(
				profilepkg.WithStore(db),
				profilepkg.WithHomePaths(home),
				profilepkg.WithLogger(discardLogger()),
			)
			if err != nil {
				t.Fatal(err)
			}
			secrets, err := vault.NewService(db, vault.NewFileKeyProvider(t.TempDir(), nil))
			if err != nil {
				t.Fatal(err)
			}
			initial, err := compozyconfig.LoadForHome(home)
			if err != nil {
				t.Fatal(err)
			}
			d := &Daemon{homePaths: home, config: initial}
			state := &bootState{
				cfg:           initial,
				logger:        discardLogger(),
				logLevel:      new(slog.LevelVar),
				providerVault: secrets,
			}
			state.activeCfg.Store(&initial)
			settingsSvc, err := settingspkg.NewService(home, settingspkg.Dependencies{
				ProfileResolver:         profiles,
				AttentionWorkspaceMutes: db,
				ApplyRecords:            settingspkg.NewConfigApplyRecordRepository(db.DB(), time.Now),
				RuntimeApplier:          daemonSettingsRuntimeApplier{daemon: d, state: state},
			})
			if err != nil {
				t.Fatal(err)
			}
			state.deps.Settings = settingsSvc
			state.providerProxy = d.newProviderProxy(state)
			if _, err := settingsSvc.ActiveConfig(ctx); err != nil {
				t.Fatal(err)
			}

			upstream := proxytest.New(t)
			start := make(chan struct{})
			errCh := make(chan error, 2)
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				for i := range 12 {
					if _, err := state.providerProxy.Connect(ctx, providerproxy.ConnectRequest{
						BaseURL:       upstream.URL,
						ClientKey:     upstream.ClientKey,
						ManagementKey: upstream.ManagementKey,
					}); err != nil {
						errCh <- fmt.Errorf("connect %d: %w", i, err)
						return
					}
					recheck := i%2 == 0
					if _, err := state.providerProxy.Update(ctx, providerproxy.Patch{
						RecheckAccounts: &recheck,
					}); err != nil {
						errCh <- fmt.Errorf("update %d: %w", i, err)
						return
					}
					if i%3 == 0 {
						if _, err := state.providerProxy.Disconnect(ctx); err != nil {
							errCh <- fmt.Errorf("disconnect %d: %w", i, err)
							return
						}
					}
				}
			}()
			go func() {
				defer wg.Done()
				<-start
				for i := range 12 {
					if _, _, err := settingsSvc.SetProviderEnabled(ctx, "codex", i%2 == 0); err != nil {
						errCh <- fmt.Errorf("SetProviderEnabled %d: %w", i, err)
						return
					}
				}
			}()
			close(start)
			wg.Wait()
			close(errCh)
			for err := range errCh {
				t.Fatal(err)
			}
			diskCfg, err := compozyconfig.LoadForHome(home)
			if err != nil {
				t.Fatal(err)
			}
			activeCfg, err := settingsSvc.ActiveConfig(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(activeCfg.ProviderProxy, diskCfg.ProviderProxy) {
				t.Fatalf(
					"active ProviderProxy = %+v, disk ProviderProxy = %+v",
					activeCfg.ProviderProxy,
					diskCfg.ProviderProxy,
				)
			}
			if st := state.providerProxy.Status(); st.BaseURL != diskCfg.ProviderProxy.BaseURL ||
				st.Enabled != diskCfg.ProviderProxy.Enabled {
				t.Fatalf("service status = %+v, disk ProviderProxy = %+v", st, diskCfg.ProviderProxy)
			}
		},
	)
}
