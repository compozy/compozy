package cli

import (
	"context"

	compozyconfig "github.com/compozy/compozy/internal/config"
	authproviders "github.com/compozy/compozy/internal/providers"
)

const providerProxyRouteNotCheckedMessage = "route not checked"

func isConfiguredForProviderProxy(
	cfg *compozyconfig.Config,
	providerName string,
	provider compozyconfig.ProviderConfig,
) bool {
	if cfg == nil || !cfg.ProviderProxy.Enabled {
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
	if options.local && options.probe {
		return providerAuthStatusRecord{}, cliErrorf(
			"cli: --local cannot probe provider %q while it routes through the provider proxy; "+
				"omit --local to probe through the daemon, or pass --no-probe",
			providerName,
		)
	}
	if options.probe && options.daemonProbe != nil {
		response, err := options.daemonProbe(ctx, providerName)
		if err == nil {
			if daemonProbeMatches(record, response) {
				return applyDaemonProviderAuthProbe(record, response), nil
			}
		} else if ctxErr := ctx.Err(); ctxErr != nil {
			return providerAuthStatusRecord{}, ctxErr
		}
	}
	record.State = string(authproviders.ProviderAuthStateUnknown)
	record.Code = ""
	record.Message = providerProxyRouteNotCheckedMessage
	record.Login.RecommendedAction = authproviders.ProviderFailureActionInspect
	return record, nil
}
