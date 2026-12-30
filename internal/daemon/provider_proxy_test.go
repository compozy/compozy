package daemon

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerproxy"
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
}
