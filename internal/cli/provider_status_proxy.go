package cli

import (
	"context"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerauth"
	"github.com/compozy/compozy/internal/providerproxy"
	authproviders "github.com/compozy/compozy/internal/providers"
)

const (
	providerProxyRouteNotCheckedMessage = "route not checked"
	providerProxyAuthenticatedMessage   = "Routed through the provider proxy."
	providerProxyErrorCodePrefix        = "provider_proxy_"
)

type daemonProxyRouteResolution int

const (
	daemonProxyRouteConfirmed daemonProxyRouteResolution = iota
	daemonProxyRouteDirectFallback
	daemonProxyRouteStale
)

type routedProviderAuthStatusInput struct {
	cfg          *compozyconfig.Config
	providerName string
	provider     compozyconfig.ProviderConfig
	probeEnv     *authproviders.ProbeEnv
	credentials  []providerCredentialStatusItem
	sessionEnv   []authproviders.CredentialStatus
	options      providerAuthStatusOptions
}

func isConfiguredForProviderProxy(
	cfg *compozyconfig.Config,
	providerName string,
	provider compozyconfig.ProviderConfig,
) bool {
	if cfg == nil || !cfg.ProviderProxy.Enabled {
		return false
	}
	id := compozyconfig.CanonicalProviderName(providerName)
	switch id {
	case providerproxy.ProviderClaude, providerproxy.ProviderCodex:
	case providerproxy.ProviderAgy:
		// A custom agy command stays direct (matches providerproxy.Service).
		if provider.Command != "" && !provider.CommandIsBuiltin {
			return false
		}
	default:
		return false
	}
	if cfg.ProviderProxy.Providers[id] != providerproxy.RouteAutomatic {
		return false
	}
	mode := provider.EffectiveAuthMode()
	return mode != compozyconfig.ProviderAuthModeBoundSecret && mode != compozyconfig.ProviderAuthModeNone
}

func localDaemonProviderProxyStatus(
	deps commandDeps,
	runtime *runtimeContext,
) func(context.Context) (providerproxy.Status, bool, error) {
	return func(ctx context.Context) (providerproxy.Status, bool, error) {
		target, err := resolveLocalClientTarget(deps, runtime.HomePaths)
		if err != nil {
			return providerproxy.Status{}, false, err
		}
		client, err := newClientForTarget(deps, target)
		if err != nil {
			return providerproxy.Status{}, false, err
		}
		if client == nil {
			return providerproxy.Status{}, false, cliErrorf("cli: daemon client unavailable")
		}
		proxy, ok := client.(proxyClient)
		if !ok {
			return providerproxy.Status{}, false, nil
		}
		status, err := proxy.ProviderProxy(ctx, statusCommandKey, nil)
		if err != nil {
			return providerproxy.Status{}, true, err
		}
		return status, true, nil
	}
}

func buildRoutedProviderAuthStatus(
	ctx context.Context,
	input *routedProviderAuthStatusInput,
) (providerAuthStatusRecord, bool, error) {
	record := providerAuthStatusRecord{
		SessionEnv:    providerCredentialStatusItems(input.sessionEnv),
		Provider:      input.providerName,
		DisplayName:   strings.TrimSpace(input.provider.DisplayName),
		AuthMode:      string(input.provider.EffectiveAuthMode()),
		EnvPolicy:     string(input.provider.EffectiveEnvPolicy()),
		HomePolicy:    string(input.provider.EffectiveHomePolicy()),
		StatusCommand: strings.TrimSpace(input.provider.AuthStatusCmd),
		Credentials:   input.credentials,
	}
	// Routed sessions only need the launch executable; direct auth status helpers are unused.
	launchCLI, err := authproviders.LaunchCommandStatus(ctx, input.provider, input.probeEnv)
	if err != nil {
		return providerAuthStatusRecord{}, false, err
	}
	if launchCLI != nil && strings.TrimSpace(launchCLI.Error) != "" {
		record.State = string(authproviders.ProviderAuthStateUnknown)
		record.Message = strings.TrimSpace(launchCLI.Error)
		record.Login = authproviders.DescribeProviderLogin(input.provider, launchCLI, authproviders.Classification{
			State:   authproviders.ProviderAuthStateUnknown,
			Message: record.Message,
			Kind:    authproviders.ProviderFailureUnknown,
			Action:  authproviders.ProviderFailureActionInspect,
		})
		return record, false, nil
	}
	if launchCLI != nil && launchCLI.Command != "" && !launchCLI.Present {
		missing := routedMissingCLIClassification(input.providerName, launchCLI)
		record.State = string(missing.State)
		record.Code = missing.Code
		record.Message = missing.Message
		record.Login = authproviders.DescribeProviderLogin(input.provider, launchCLI, missing)
		return record, false, nil
	}
	record.Login = authproviders.DescribeProviderLogin(input.provider, launchCLI, authproviders.Classification{
		State:  authproviders.ProviderAuthStateUnknown,
		Action: authproviders.ProviderFailureActionInspect,
	})
	return probeRoutedProviderAuthStatus(ctx, input.cfg, input.providerName, record, input.options)
}

func routedMissingCLIClassification(
	providerName string,
	launchCLI *providerNativeCLIStatusRecord,
) authproviders.Classification {
	action := authproviders.ProviderFailureActionInstallCLI
	message := providerauth.StandaloneAgyCommandHint(providerName, launchCLI)
	if message != "" {
		action = authproviders.ProviderFailureActionInspect
	} else {
		message = providerNativeCLIMissingMessage(providerName, launchCLI)
	}
	return authproviders.Classification{
		State:   authproviders.ProviderAuthStateMissingCLI,
		Code:    contract.CodeProviderCLIMissing,
		Message: message,
		Kind:    authproviders.ProviderFailureCLIMissing,
		Action:  action,
	}
}

func probeRoutedProviderAuthStatus(
	ctx context.Context,
	cfg *compozyconfig.Config,
	providerName string,
	record providerAuthStatusRecord,
	options providerAuthStatusOptions,
) (providerAuthStatusRecord, bool, error) {
	if options.local && options.probe {
		return probeLocalRoutedProviderAuthStatus(ctx, cfg, providerName, options)
	}
	if !options.probe || options.daemonProbe == nil {
		return routeNotCheckedProviderAuthStatus(record), false, nil
	}
	routeCheck, err := checkDaemonProxyRouteBeforeProbe(ctx, cfg, providerName, options)
	if err != nil {
		return providerAuthStatusRecord{}, false, err
	}
	if routeCheck.directFallback {
		return providerAuthStatusRecord{}, true, nil
	}
	if routeCheck.routeUnchecked {
		return routeNotCheckedProviderAuthStatus(record), false, nil
	}
	response, err := options.daemonProbe(ctx, providerName)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return providerAuthStatusRecord{}, false, ctxErr
		}
		return routeNotCheckedProviderAuthStatus(record), false, nil
	}
	if daemonProxyProbeMatches(record, response, routeCheck.proxyConfirmed) {
		return applyDaemonProviderAuthProbe(record, response), false, nil
	}
	return routeNotCheckedProviderAuthStatus(record), false, nil
}

type daemonProxyRouteCheck struct {
	proxyConfirmed bool
	directFallback bool
	routeUnchecked bool
}

func probeLocalRoutedProviderAuthStatus(
	ctx context.Context,
	cfg *compozyconfig.Config,
	providerName string,
	options providerAuthStatusOptions,
) (providerAuthStatusRecord, bool, error) {
	if options.daemonProxyStatus != nil && cfg != nil &&
		compozyconfig.CanonicalProviderName(providerName) == providerproxy.ProviderAgy {
		proxyStatus, supported, statusErr := options.daemonProxyStatus(ctx)
		if statusErr == nil && supported &&
			resolveDaemonProxyRoute(
				cfg.ProviderProxy,
				proxyStatus,
				providerName,
			) == daemonProxyRouteDirectFallback {
			return providerAuthStatusRecord{}, true, nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return providerAuthStatusRecord{}, false, ctxErr
		}
	}
	return providerAuthStatusRecord{}, false, cliErrorf(
		"cli: --local cannot probe provider %q while it routes through the provider proxy; "+
			"omit --local to probe through the daemon, or pass --no-probe",
		providerName,
	)
}

func checkDaemonProxyRouteBeforeProbe(
	ctx context.Context,
	cfg *compozyconfig.Config,
	providerName string,
	options providerAuthStatusOptions,
) (daemonProxyRouteCheck, error) {
	if options.daemonProxyStatus == nil || cfg == nil {
		return daemonProxyRouteCheck{}, nil
	}
	proxyStatus, supported, statusErr := options.daemonProxyStatus(ctx)
	if statusErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return daemonProxyRouteCheck{}, ctxErr
		}
		return daemonProxyRouteCheck{routeUnchecked: true}, nil
	}
	if !supported {
		return daemonProxyRouteCheck{}, nil
	}
	switch resolveDaemonProxyRoute(cfg.ProviderProxy, proxyStatus, providerName) {
	case daemonProxyRouteDirectFallback:
		return daemonProxyRouteCheck{directFallback: true}, nil
	case daemonProxyRouteStale:
		return daemonProxyRouteCheck{routeUnchecked: true}, nil
	case daemonProxyRouteConfirmed:
		return daemonProxyRouteCheck{proxyConfirmed: true}, nil
	default:
		return daemonProxyRouteCheck{}, nil
	}
}

func resolveDaemonProxyRoute(
	cfg compozyconfig.ProviderProxyConfig,
	status providerproxy.Status,
	providerName string,
) daemonProxyRouteResolution {
	if !status.Enabled || !sameProviderProxyAddress(cfg.BaseURL, status.BaseURL) {
		return daemonProxyRouteStale
	}
	id := compozyconfig.CanonicalProviderName(providerName)
	for _, item := range status.Providers {
		if item.ProviderID != id {
			continue
		}
		if item.Route != providerproxy.RouteAutomatic {
			return daemonProxyRouteStale
		}
		if item.ActiveRoute == providerproxy.ActiveRouteProxy {
			return daemonProxyRouteConfirmed
		}
		if id == providerproxy.ProviderAgy &&
			item.ActiveRoute == providerproxy.RouteDirect &&
			!item.CommandOverride &&
			slices.Contains(status.Warnings, providerproxy.WarningAgyNoModels) {
			return daemonProxyRouteDirectFallback
		}
		return daemonProxyRouteStale
	}
	return daemonProxyRouteStale
}

func sameProviderProxyAddress(configured, daemon string) bool {
	return strings.TrimRight(strings.TrimSpace(configured), "/") ==
		strings.TrimRight(strings.TrimSpace(daemon), "/")
}

func daemonProxyProbeMatches(
	record providerAuthStatusRecord,
	response contract.ProviderAuthProbeResponse,
	proxyConfirmed bool,
) bool {
	if !daemonProbeMatches(record, response) || response.Probe != nil {
		return false
	}
	status := response.AuthStatus
	if strings.HasPrefix(status.Code, providerProxyErrorCodePrefix) ||
		status.Message == providerProxyAuthenticatedMessage {
		return true
	}
	return proxyConfirmed && status.State == string(authproviders.ProviderAuthStateMissingCLI)
}

func routeNotCheckedProviderAuthStatus(record providerAuthStatusRecord) providerAuthStatusRecord {
	record.State = string(authproviders.ProviderAuthStateUnknown)
	record.Code = ""
	record.Message = providerProxyRouteNotCheckedMessage
	record.Login.RecommendedAction = authproviders.ProviderFailureActionInspect
	return record
}
