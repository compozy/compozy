package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerproxy"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/gin-gonic/gin"
)

const providerProxyAuthenticatedMessage = "Routed through the provider proxy."

type providerProxyRouteProber interface {
	Route(context.Context, string) (*providerproxy.Route, error)
	Pool(string, string) (providerproxy.Pool, bool)
}

type providerProxyActiveRouteReader interface {
	ActiveRouteID(string) string
}

func providerAuthModeAllowsProxy(mode compozyconfig.ProviderAuthMode) bool {
	return mode != compozyconfig.ProviderAuthModeBoundSecret && mode != compozyconfig.ProviderAuthModeNone
}

func (h *BaseHandlers) profileProviderAllowsProxy(
	ctx context.Context,
	selection resolvedProfileReadScope,
	providerName string,
	provider compozyconfig.ProviderConfig,
) bool {
	if !providerAuthModeAllowsProxy(provider.EffectiveAuthMode()) {
		return false
	}
	if selection.Scope.AllProfiles || strings.TrimSpace(selection.ProfileName) == "" {
		return true
	}
	hasOverlay, err := compozyconfig.HasProviderUsageProfileOverlay(h.HomePaths, selection.ProfileName)
	if err != nil || !hasOverlay {
		return true
	}
	active, err := h.activeConfig(ctx)
	if err != nil {
		return true
	}
	cfg := compozyconfig.CloneConfig(&active)
	if err := compozyconfig.ApplyProviderUsageProfile(h.HomePaths, selection.ProfileName, &cfg); err != nil {
		return true
	}
	resolved, err := cfg.ResolveProvider(providerName)
	if err != nil {
		return true
	}
	return providerAuthModeAllowsProxy(resolved.EffectiveAuthMode())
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
	providerName string,
	provider compozyconfig.ProviderConfig,
) bool {
	if h.ProviderProxy == nil || !h.profileProviderAllowsProxy(c.Request.Context(), selection, providerName, provider) {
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
	if prober, ok := h.ProviderProxy.(providerProxyRouteProber); ok {
		route, routeErr := prober.Route(ctx, id)
		if routeErr != nil {
			return providerProxyErrorClassification(routeErr, nil), "", true
		}
		if route == nil {
			return authproviders.Classification{}, "", false
		}
		pool, stillRouted := prober.Pool(id, "")
		if !stillRouted {
			return authproviders.Classification{}, "", false
		}
		return providerProxyPoolClassification(providerName, pool), route.ID, true
	}
	checked, checkErr := h.ProviderProxy.Check(ctx)
	if checkErr != nil && checked.State != "management_key_refused" {
		return providerProxyErrorClassification(checkErr, checked.Error), "", true
	}
	item, stillRouted := providerProxyRoutedProviderStatus(checked, providerName)
	if !stillRouted {
		return authproviders.Classification{}, "", false
	}
	var routeID string
	if reader, ok := h.ProviderProxy.(providerProxyActiveRouteReader); ok {
		routeID = reader.ActiveRouteID(id)
	}
	return providerProxyPoolClassification(providerName, item.Pool), routeID, true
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
