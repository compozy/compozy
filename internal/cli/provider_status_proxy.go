package cli

import (
	"context"

	compozyconfig "github.com/compozy/compozy/internal/config"
	authproviders "github.com/compozy/compozy/internal/providers"
)

const providerProxyRouteNotCheckedMessage = "route not checked"

func isConfiguredForProviderProxy(
	cfg compozyconfig.Config,
	providerName string,
	provider compozyconfig.ProviderConfig,
) bool {
	if !cfg.ProviderProxy.Enabled {
		return false
	}
	id := compozyconfig.CanonicalProviderName(providerName)
	if id != "claude" && id != "codex" {
		return false
	}
	if cfg.ProviderProxy.Providers[id] != "automatic" {
		return false
	}
	mode := provider.EffectiveAuthMode()
	return mode != compozyconfig.ProviderAuthModeBoundSecret && mode != compozyconfig.ProviderAuthModeNone
}

func probeRoutedProviderAuthStatus(
	ctx context.Context,
	providerName string,
	record providerAuthStatusRecord,
	options providerAuthStatusOptions,
) (providerAuthStatusRecord, error) {
	if options.probe && options.daemonProbe != nil {
		if response, err := options.daemonProbe(ctx, providerName); err == nil {
			return applyDaemonProviderAuthProbe(record, response), nil
		}
	}
	record.State = string(authproviders.ProviderAuthStateUnknown)
	record.Code = ""
	record.Message = providerProxyRouteNotCheckedMessage
	record.Login.RecommendedAction = authproviders.ProviderFailureActionInspect
	return record, nil
}
