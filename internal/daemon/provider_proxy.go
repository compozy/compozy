package daemon

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/vault"
)

const providerProxyConfigKindKey = "kind"

type proxySecretWrite struct {
	prior   string
	written string
}

type providerProxyBaselineSyncer interface {
	SyncActiveProviderProxy(context.Context, config.ProviderProxyConfig) error
}

func (d *Daemon) newProviderProxy(state *bootState) *providerproxy.Service {
	v := state.providerVault
	opt := providerproxy.Options{
		Config:    state.cfg.ProviderProxy,
		Providers: config.CloneConfig(&state.cfg).Providers,
		Logger:    state.logger,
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
	writeOverlay func(config.HomePaths, config.WriteTarget, config.ProviderProxyConfig) error,
) error {
	target, err := config.ResolveConfigWriteTarget(d.homePaths, "", config.WriteScopeUser, "")
	if err != nil {
		return err
	}
	rollback, err := syncProviderProxySecrets(ctx, v, writes)
	if err != nil {
		return err
	}
	if err := writeOverlay(d.homePaths, target, cfg); err != nil {
		return rollback(err)
	}
	return d.syncProviderProxyBaseline(ctx, state, cfg)
}

func (d *Daemon) syncProviderProxyBaseline(
	ctx context.Context,
	state *bootState,
	cfg config.ProviderProxyConfig,
) error {
	if state == nil {
		return nil
	}
	if syncer, ok := state.deps.Settings.(providerProxyBaselineSyncer); ok {
		if err := syncer.SyncActiveProviderProxy(ctx, cfg); err != nil {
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
) (func(error) error, error) {
	if v == nil && len(writes) > 0 {
		return nil, vault.ErrSecretNotFound
	}
	applied := map[string]proxySecretWrite{}
	rollback := func(cause error) error {
		undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		for ref, change := range applied {
			current, err := v.ResolveRef(undo, ref)
			if err != nil && !errors.Is(err, vault.ErrSecretNotFound) {
				cause = errors.Join(cause, err)
				continue
			}
			if current != change.written {
				continue
			}
			cause = errors.Join(cause, applyProviderProxySecret(undo, v, ref, change.prior))
		}
		return cause
	}
	for ref, value := range writes {
		prev, err := v.ResolveRef(ctx, ref)
		if err != nil && !errors.Is(err, vault.ErrSecretNotFound) {
			return nil, rollback(err)
		}
		if prev == value {
			continue
		}
		if err := applyProviderProxySecret(ctx, v, ref, value); err != nil {
			return nil, rollback(err)
		}
		applied[ref] = proxySecretWrite{prior: prev, written: value}
	}
	return rollback, nil
}

func applyProviderProxySecret(ctx context.Context, v *vault.Service, ref, value string) error {
	if value != "" {
		_, err := v.PutSecret(ctx, ref, "", value)
		return err
	}
	err := v.DeleteSecret(ctx, ref)
	if errors.Is(err, vault.ErrSecretNotFound) {
		return nil
	}
	return err
}

func writeProviderProxyOverlay(
	homePaths config.HomePaths,
	target config.WriteTarget,
	cfg config.ProviderProxyConfig,
) error {
	_, err := config.EditConfigOverlay(homePaths, "", target, func(ed *config.OverlayEditor) error {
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
}
