package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerproxy"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

const (
	providerProxyAuthenticatedMessage = "Routed through the provider proxy."
	providerProxyAuthProbeTimeout     = 3 * time.Second
)

type providerProxyPoolSnapshotter interface {
	PoolSnapshot(string, string) (providerproxy.Pool, string, bool, bool)
}

var _ providerProxyPoolSnapshotter = (*providerproxy.Service)(nil)

func providerAuthModeAllowsProxy(mode compozyconfig.ProviderAuthMode) bool {
	return mode != compozyconfig.ProviderAuthModeBoundSecret && mode != compozyconfig.ProviderAuthModeNone
}

func (h *BaseHandlers) profileProviderOverlayConfig(
	ctx context.Context,
	selection resolvedProfileReadScope,
	base *compozyconfig.Config,
) (*compozyconfig.Config, error) {
	if selection.Scope.AllProfiles {
		return nil, nil
	}
	profileName := strings.TrimSpace(selection.ProfileName)
	if profileName == "" {
		if selection.Scope.ProfileID != store.DefaultProfileID {
			return nil, fmt.Errorf("provider profile overlay: resolve profile name: %w", profile.ErrUnavailable)
		}
		profileName = profileDefaultName
	}
	if err := compozyconfig.ValidateResourceProfileName(profileName); err != nil {
		return nil, fmt.Errorf("provider profile overlay %q: %w", profileName, err)
	}
	if strings.TrimSpace(h.HomePaths.ProfilesDir) == "" {
		return nil, nil
	}
	hasOverlay, err := compozyconfig.HasProviderUsageProfileOverlay(h.HomePaths, profileName)
	if err != nil {
		return nil, fmt.Errorf("check provider profile overlay %q: %w", profileName, err)
	}
	if !hasOverlay {
		return nil, nil
	}
	var baseCfg compozyconfig.Config
	if base != nil {
		baseCfg = *base
	} else {
		active, err := h.activeConfig(ctx)
		if err != nil {
			return nil, fmt.Errorf("load active config for profile overlay %q: %w", profileName, err)
		}
		baseCfg = active
	}
	overlaid := compozyconfig.CloneConfig(&baseCfg)
	if err := compozyconfig.ApplyProviderUsageProfile(h.HomePaths, profileName, &overlaid); err != nil {
		return nil, fmt.Errorf("apply provider profile overlay %q: %w", profileName, err)
	}
	// The auth mode decides whether the profile may use the proxy, so an unknown mode fails closed.
	for _, name := range slices.Sorted(maps.Keys(overlaid.Providers)) {
		if err := overlaid.Providers[name].AuthMode.Validate(fmt.Sprintf("providers.%s.auth_mode", name)); err != nil {
			return nil, fmt.Errorf("validate provider profile overlay %q: %w", profileName, err)
		}
	}
	return &overlaid, nil
}

func profileEffectiveProviderAuthMode(
	overlayCfg *compozyconfig.Config,
	providerName string,
	provider compozyconfig.ProviderConfig,
) compozyconfig.ProviderAuthMode {
	if overlayCfg == nil {
		return provider.EffectiveAuthMode()
	}
	overlaid, ok := overlayCfg.Providers[compozyconfig.CanonicalProviderName(providerName)]
	if !ok {
		return provider.EffectiveAuthMode()
	}
	if overlaid.AuthMode != "" {
		return overlaid.AuthMode
	}
	if len(overlaid.EffectiveCredentialSlots()) > 0 {
		return compozyconfig.ProviderAuthModeBoundSecret
	}
	return provider.EffectiveAuthMode()
}

func profileProviderAllowsProxy(
	overlayCfg *compozyconfig.Config,
	providerName string,
	provider compozyconfig.ProviderConfig,
) bool {
	if !providerAuthModeAllowsProxy(provider.EffectiveAuthMode()) {
		return false
	}
	return providerAuthModeAllowsProxy(profileEffectiveProviderAuthMode(overlayCfg, providerName, provider))
}

func (h *BaseHandlers) handleProfileAndRoutedProviderAuthProbe(
	c *gin.Context,
	selection resolvedProfileReadScope,
	providerName string,
	provider compozyconfig.ProviderConfig,
) bool {
	overlayCfg, err := h.profileProviderOverlayConfig(c.Request.Context(), selection, nil)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, err, h.MaskInternalErrors)
		return true
	}
	if provider.EffectiveAuthMode() == compozyconfig.ProviderAuthModeNone {
		classification := authproviders.Classification{
			State:   authproviders.ProviderAuthStateNone,
			Message: authproviders.ProviderAuthNoAuthRequiredMessage,
		}
		h.respondProviderAuthStatus(c, providerName, provider, classification, nil)
		return true
	}
	return h.probeRoutedProviderAuth(c, selection, overlayCfg, providerName, provider)
}

func providerProxyRoutedProviderStatus(
	status providerproxy.Status,
	providerName string,
) (providerproxy.ProviderStatus, bool) {
	id := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerName))
	if id == "" {
		return providerproxy.ProviderStatus{}, false
	}
	for _, item := range status.Providers {
		if item.ProviderID == id && item.ActiveRoute == "proxy" {
			return item, true
		}
	}
	return providerproxy.ProviderStatus{}, false
}

func providerProxyErrorClassification(err error, fallback *providerproxy.Problem) authproviders.Classification {
	var problem *providerproxy.Problem
	if err != nil {
		if matched, ok := errors.AsType[*providerproxy.Problem](err); ok {
			problem = matched
		}
	}
	if problem == nil {
		problem = fallback
	}
	code := contract.CodeProviderProxyUnreachable
	message := "The provider proxy does not answer."
	if problem != nil {
		if trimmed := strings.TrimSpace(problem.Code); trimmed != "" {
			code = trimmed
		}
		if trimmed := strings.TrimSpace(problem.Message); trimmed != "" {
			message = trimmed
		}
	} else if err != nil && strings.TrimSpace(err.Error()) != "" {
		message = strings.TrimSpace(err.Error())
	}
	return authproviders.Classification{
		State:   authproviders.ProviderAuthStateUnknown,
		Code:    code,
		Message: message,
		Kind:    authproviders.ProviderFailureUnknown,
		Action:  authproviders.ProviderFailureActionInspect,
	}
}

func providerProxyPoolClassification(providerName string, pool providerproxy.Pool) authproviders.Classification {
	if pool.Status == providerproxy.NoAccount {
		return authproviders.Classification{
			State:   authproviders.ProviderAuthStateNeedsLogin,
			Code:    contract.CodeProviderProxyNoAccount,
			Message: fmt.Sprintf("No %s account in the proxy is signed in.", providerName),
			Kind:    authproviders.ProviderFailureNotAuthenticated,
			Action:  authproviders.ProviderFailureActionInspect,
		}
	}
	return authproviders.Classification{
		State:   authproviders.ProviderAuthStateAuthenticated,
		Message: providerProxyAuthenticatedMessage,
		Kind:    authproviders.ProviderFailureNone,
		Action:  authproviders.ProviderFailureActionNone,
	}
}

// probeRoutedProviderAuth reports provider proxy readiness without running local sign-in probes.
func (h *BaseHandlers) probeRoutedProviderAuth(
	c *gin.Context,
	selection resolvedProfileReadScope,
	overlayCfg *compozyconfig.Config,
	providerName string,
	provider compozyconfig.ProviderConfig,
) bool {
	if h.ProviderProxy == nil {
		return false
	}
	if !profileProviderAllowsProxy(overlayCfg, providerName, provider) {
		return false
	}
	if _, routed := providerProxyRoutedProviderStatus(h.ProviderProxy.Status(), providerName); !routed {
		return false
	}
	env, err := h.providerProbeEnv(providerName, provider)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, err, h.MaskInternalErrors)
		return true
	}
	declared, err := authproviders.ClassifyDeclared(c.Request.Context(), provider, &env)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, err, h.MaskInternalErrors)
		return true
	}
	if declared.State == authproviders.ProviderAuthStateMissingCLI {
		h.respondProviderAuthStatus(c, providerName, provider, declared, &env)
		return true
	}
	startedAt := h.nowUTC()
	classification, routeID, stillRouted := h.classifyRoutedProviderAuthProbe(c.Request.Context(), providerName)
	if !stillRouted {
		return false
	}
	h.observeRoutedProviderAuthProbe(
		c.Request.Context(), selection.Scope, providerName, provider, routeID, classification, startedAt,
	)
	h.respondProviderAuthStatus(c, providerName, provider, classification, &env)
	return true
}

func (h *BaseHandlers) classifyRoutedProviderAuthProbe(
	ctx context.Context,
	providerName string,
) (authproviders.Classification, string, bool) {
	id := compozyconfig.CanonicalProviderName(providerName)
	pollCtx, cancel := context.WithTimeout(ctx, providerProxyAuthProbeTimeout)
	defer cancel()

	// Use Poll (not Check) so repeated auth probes never clear a refused management key gate.
	checked, checkErr := h.ProviderProxy.Poll(pollCtx)
	if checkErr != nil && checked.State != providerproxy.StateManagementKeyRefused {
		if errors.Is(checkErr, context.DeadlineExceeded) && ctx.Err() == nil {
			baseURL := checked.BaseURL
			if baseURL == "" {
				baseURL = h.ProviderProxy.Status().BaseURL
			}
			return providerProxyErrorClassification(
				nil,
				providerproxy.ProblemForState(providerproxy.StateUnreachable, baseURL),
			), "", true
		}
		return providerProxyErrorClassification(checkErr, checked.Error), "", true
	}
	item, stillRouted := providerProxyRoutedProviderStatus(checked, providerName)
	if !stillRouted {
		return authproviders.Classification{}, "", false
	}
	if snapshotter, ok := h.ProviderProxy.(providerProxyPoolSnapshotter); ok {
		pool, routeID, _, snapRouted := snapshotter.PoolSnapshot(id, "")
		if !snapRouted {
			return authproviders.Classification{}, "", false
		}
		return providerProxyPoolClassification(providerName, pool), routeID, true
	}
	return providerProxyPoolClassification(providerName, item.Pool), "", true
}

func (h *BaseHandlers) observeRoutedProviderAuthProbe(
	ctx context.Context,
	scope profile.ReadScope,
	providerName string,
	provider compozyconfig.ProviderConfig,
	proxyRouteID string,
	classification authproviders.Classification,
	startedAt time.Time,
) {
	if ctx.Err() != nil || classification.State != authproviders.ProviderAuthStateAuthenticated {
		return
	}
	if h.OnProviderAuthSuccess != nil {
		h.OnProviderAuthSuccess()
	}
	if scope.AllProfiles || strings.TrimSpace(proxyRouteID) == "" {
		return
	}
	if recovery, ok := h.Sessions.(ProviderAuthRecoverer); ok {
		recovery.ProviderAuthenticationReady(
			scope.ProfileID,
			providerName,
			authproviders.AuthenticationRouteFingerprintForProxy(providerName, provider, proxyRouteID),
		)
	}
	if catalog, ok := h.ModelCatalog.(providerLiveAuthRecoverer); ok {
		catalog.RetryProviderLiveFailures(scope.ProfileID, providerName, startedAt)
	}
}

func (h *BaseHandlers) routedProviderInventoryClassification(
	providerName string,
) (authproviders.Classification, time.Time, bool) {
	if h.ProviderProxy == nil {
		return authproviders.Classification{}, time.Time{}, false
	}
	status := h.ProviderProxy.Status()
	item, routed := providerProxyRoutedProviderStatus(status, providerName)
	if !routed {
		return authproviders.Classification{}, time.Time{}, false
	}
	var checkedAt time.Time
	if status.CheckedAt != nil {
		checkedAt = status.CheckedAt.UTC()
	}
	if status.Error != nil && status.State != "management_key_refused" {
		return providerProxyErrorClassification(nil, status.Error), checkedAt, true
	}
	return providerProxyPoolClassification(providerName, item.Pool), checkedAt, true
}
