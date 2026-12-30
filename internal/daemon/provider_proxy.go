package daemon

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/vault"
)

func (d *Daemon) newProviderProxy(state *bootState) *providerproxy.Service {
	v := state.providerVault
	opt := providerproxy.Options{
		Config:    state.cfg.ProviderProxy,
		Providers: config.CloneConfig(&state.cfg).Providers,
		Logger:    state.logger,
		Now:       d.now,
	}
	if v != nil {
		opt.Resolve = func(ctx context.Context, ref string) (string, error) {
			value, err := v.ResolveRef(ctx, ref)
			if ref == providerproxy.ManagementRef && errors.Is(err, vault.ErrSecretNotFound) {
				return "", nil
			}
			return value, err
		}
	}
	opt.Save = func(ctx context.Context, cfg config.ProviderProxyConfig, writes map[string]string) error {
		target, err := config.ResolveConfigWriteTarget(d.homePaths, "", config.WriteScopeUser, "")
		if err != nil {
			return err
		}
		if v == nil && len(writes) > 0 {
			return vault.ErrSecretNotFound
		}
		prior := map[string]string{}
		for ref := range writes {
			value, e := v.ResolveRef(ctx, ref)
			if e != nil && !errors.Is(e, vault.ErrSecretNotFound) {
				return e
			}
			prior[ref] = value
		}
		apply := func(ctx context.Context, ref, value string) error {
			if value != "" {
				_, e := v.PutSecret(ctx, ref, "", value)
				return e
			}
			e := v.DeleteSecret(ctx, ref)
			if errors.Is(e, vault.ErrSecretNotFound) {
				return nil
			}
			return e
		}
		rollback := func(cause error) error {
			undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			for ref, value := range prior {
				cause = errors.Join(cause, apply(undo, ref, value))
			}
			return cause
		}
		for ref, value := range writes {
			if prior[ref] != value {
				if e := apply(ctx, ref, value); e != nil {
					return rollback(e)
				}
			}
		}
		_, err = config.EditConfigOverlay(d.homePaths, "", target, func(ed *config.OverlayEditor) error {
			path := []string{"provider_proxy"}
			if ed.HasPath(path) {
				if e := ed.Delete(path); e != nil {
					return e
				}
			}
			if cfg.BaseURL == "" {
				return nil
			}
			if e := ed.SetTable(path, map[string]any{
				"enabled": cfg.Enabled, "kind": cfg.Kind, "base_url": cfg.BaseURL,
				"client_key_ref": cfg.ClientKeyRef, "management_key_ref": cfg.ManagementKeyRef,
				"recheck_accounts": cfg.RecheckAccounts, "resume_sessions": cfg.ResumeSessions,
			}); e != nil {
				return e
			}
			routes := map[string]any{}
			for id, r := range cfg.Providers {
				routes[id] = r
			}
			return ed.SetTable([]string{"provider_proxy", "providers"}, routes)
		})
		if err != nil {
			return rollback(err)
		}
		return nil
	}
	return providerproxy.New(opt)
}
