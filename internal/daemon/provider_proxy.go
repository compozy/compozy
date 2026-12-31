package daemon

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerusage"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/vault"
)

const (
	providerProxyConfigKindKey         = "kind"
	defaultProviderProxyCleanupTimeout = 5 * time.Second
)

// WithProviderProxyCleanupTimeout overrides the detached cleanup deadline used when
// rolling back provider proxy secrets or syncing the active settings baseline.
func WithProviderProxyCleanupTimeout(timeout time.Duration) Option {
	return func(d *Daemon) {
		if timeout > 0 {
			d.providerProxyCleanupDelay = timeout
		}
	}
}

func (d *Daemon) proxyCleanupTimeout() time.Duration {
	if d != nil && d.providerProxyCleanupDelay > 0 {
		return d.providerProxyCleanupDelay
	}
	return defaultProviderProxyCleanupTimeout
}

type proxyBaselineSyncerKey struct{}

type settingsApplyLockRunner interface {
	RunWithApplyLock(context.Context, func(context.Context, settingspkg.ProviderProxyBaselineSyncer) error) error
}

func (d *Daemon) newProviderProxy(state *bootState) *providerproxy.Service {
	v := state.providerVault
	opt := providerproxy.Options{
		Config:    state.cfg.ProviderProxy,
		Providers: config.CloneConfig(&state.cfg).Providers,
		QuotaAvailable: func(
			family string,
			statusCode int,
			body, agyModelsBody []byte,
			blocks []providerproxy.Block,
		) bool {
			return providerusage.ProxyQuotaAvailable(
				family,
				statusCode,
				body,
				agyModelsBody,
				proxyAccountBlocks(blocks),
			)
		},
		Logger: state.logger,
		Now:    d.now,
		WithSaveLock: func(ctx context.Context, fn func(context.Context) error) error {
			return withSettingsApplyLock(ctx, state, fn)
		},
		Save: func(ctx context.Context, cfg config.ProviderProxyConfig, writes map[string]string) error {
			return d.saveProviderProxy(ctx, state, v, cfg, writes)
		},
	}
	if v != nil {
		opt.Resolve = func(ctx context.Context, ref string) (string, error) {
			return resolveProviderProxySecret(ctx, v, ref)
		}
	}
	return providerproxy.New(opt)
}

func withSettingsApplyLock(ctx context.Context, state *bootState, fn func(context.Context) error) error {
	if state == nil {
		return fn(ctx)
	}
	locker, ok := state.deps.Settings.(settingsApplyLockRunner)
	if !ok {
		return fn(ctx)
	}
	return locker.RunWithApplyLock(
		ctx,
		func(lockCtx context.Context, syncer settingspkg.ProviderProxyBaselineSyncer) error {
			return fn(context.WithValue(lockCtx, proxyBaselineSyncerKey{}, syncer))
		},
	)
}

func resolveProviderProxySecret(ctx context.Context, v *vault.Service, ref string) (string, error) {
	value, err := v.ResolveRef(ctx, ref)
	if ref == providerproxy.ManagementRef && errors.Is(err, vault.ErrSecretNotFound) {
		return "", nil
	}
	return value, err
}

func (d *Daemon) saveProviderProxy(
	ctx context.Context,
	state *bootState,
	v *vault.Service,
	cfg config.ProviderProxyConfig,
	writes map[string]string,
) error {
	return d.saveProviderProxyWith(ctx, state, v, cfg, writes, writeProviderProxyOverlay)
}

func (d *Daemon) saveProviderProxyWith(
	ctx context.Context,
	state *bootState,
	v *vault.Service,
	cfg config.ProviderProxyConfig,
	writes map[string]string,
	writeOverlay func(context.Context, config.HomePaths, config.WriteTarget, config.ProviderProxyConfig) error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := config.ResolveConfigWriteTarget(d.homePaths, "", config.WriteScopeUser, "")
	if err != nil {
		return err
	}
	rollback, err := syncProviderProxySecrets(ctx, v, writes, d.proxyCleanupTimeout())
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return rollback(err)
	}
	if err := writeOverlay(ctx, d.homePaths, target, cfg); err != nil {
		if config.IsOverlayCommittedCleanupError(err) {
			d.proxySaveLogger(state).WarnContext(
				ctx,
				"provider proxy overlay committed with post-commit cleanup error",
				"error", diagnostics.Redact(err.Error()),
			)
			return d.syncProviderProxyBaseline(ctx, state, cfg)
		}
		return rollback(err)
	}
	return d.syncProviderProxyBaseline(ctx, state, cfg)
}

func (d *Daemon) proxySaveLogger(state *bootState) *slog.Logger {
	if state != nil && state.logger != nil {
		return state.logger
	}
	if d != nil && d.logger != nil {
		return d.logger
	}
	return slog.Default()
}

func (d *Daemon) syncProviderProxyBaseline(
	ctx context.Context,
	state *bootState,
	cfg config.ProviderProxyConfig,
) error {
	if state == nil {
		return nil
	}
	undoCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), d.proxyCleanupTimeout())
	defer cancel()
	if syncer, ok := ctx.Value(proxyBaselineSyncerKey{}).(settingspkg.ProviderProxyBaselineSyncer); ok {
		if err := syncer.SyncActiveProviderProxy(undoCtx, cfg); err != nil {
			return err
		}
	} else if locker, ok := state.deps.Settings.(settingsApplyLockRunner); ok {
		if err := locker.RunWithApplyLock(
			undoCtx,
			func(syncCtx context.Context, syncer settingspkg.ProviderProxyBaselineSyncer) error {
				return syncer.SyncActiveProviderProxy(syncCtx, cfg)
			},
		); err != nil {
			return err
		}
	}
	d.mu.Lock()
	nextCfg := config.CloneConfig(&d.config)
	if cfg.BaseURL == "" {
		nextCfg.ProviderProxy = config.DefaultProviderProxyConfig()
	} else {
		nextCfg.ProviderProxy = cfg
		nextCfg.ProviderProxy.Providers = maps.Clone(cfg.Providers)
	}
	d.config = nextCfg
	state.activeCfg.Store(&nextCfg)
	d.mu.Unlock()
	return nil
}

func syncProviderProxySecrets(
	ctx context.Context,
	v *vault.Service,
	writes map[string]string,
	cleanupTimeout time.Duration,
) (func(error) error, error) {
	if v == nil && len(writes) > 0 {
		return nil, vault.ErrSecretNotFound
	}
	if cleanupTimeout <= 0 {
		cleanupTimeout = defaultProviderProxyCleanupTimeout
	}
	applied := make([]*vault.SecretRollback, 0, len(writes))
	rollback := func(cause error) error {
		undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()
		for _, rb := range applied {
			if _, err := v.RevertSecret(undo, rb); err != nil {
				cause = errors.Join(cause, err)
			}
		}
		return cause
	}
	for ref, value := range writes {
		rb, changed, err := v.SwapSecret(ctx, ref, "", value)
		if err != nil {
			return nil, rollback(err)
		}
		if changed {
			applied = append(applied, rb)
		}
	}
	return rollback, nil
}

func writeProviderProxyOverlay(
	ctx context.Context,
	homePaths config.HomePaths,
	target config.WriteTarget,
	cfg config.ProviderProxyConfig,
) error {
	return config.WithConfigOverlayLock(ctx, homePaths, func(lock *config.OverlayWriteLock) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := lock.EditConfigOverlay("", target, func(ed *config.OverlayEditor) error {
			path := []string{"provider_proxy"}
			if ed.HasPath(path) {
				if err := ed.Delete(path); err != nil {
					return err
				}
			}
			if cfg.BaseURL == "" {
				return nil
			}
			if err := ed.SetTable(path, map[string]any{
				"enabled":                  cfg.Enabled,
				providerProxyConfigKindKey: cfg.Kind,
				"base_url":                 cfg.BaseURL,
				"client_key_ref":           cfg.ClientKeyRef,
				"management_key_ref":       cfg.ManagementKeyRef,
				"recheck_accounts":         cfg.RecheckAccounts,
				"resume_sessions":          cfg.ResumeSessions,
			}); err != nil {
				return err
			}
			routes := map[string]any{}
			for id, r := range cfg.Providers {
				routes[id] = r
			}
			return ed.SetTable([]string{"provider_proxy", "providers"}, routes)
		})
		return err
	})
}
