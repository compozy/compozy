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
	"github.com/compozy/compozy/internal/providerproxy"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/gin-gonic/gin"
)

const providerProxyAuthenticatedMessage = "Routed through the provider proxy."

type providerProxyRouteProber interface {
	Route(context.Context, string) (*providerproxy.Route, error)
	Pool(string, string) (providerproxy.Pool, bool)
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
	providerName string,
	provider compozyconfig.ProviderConfig,
) bool {
	if h.ProviderProxy == nil {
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
	id := compozyconfig.CanonicalProviderName(providerName)
	if prober, ok := h.ProviderProxy.(providerProxyRouteProber); ok {
		route, routeErr := prober.Route(c.Request.Context(), id)
		if routeErr != nil {
			h.respondProviderAuthStatus(
				c, providerName, provider, providerProxyErrorClassification(routeErr, nil), &env,
			)
			return true
		}
		if route == nil {
			return false
		}
		pool, stillRouted := prober.Pool(id, "")
		if !stillRouted {
			return false
		}
		h.respondProviderAuthStatus(
			c, providerName, provider, providerProxyPoolClassification(providerName, pool), &env,
		)
		return true
	}
	checked, checkErr := h.ProviderProxy.Check(c.Request.Context())
	if checkErr != nil && checked.State != "management_key_refused" {
		h.respondProviderAuthStatus(
			c, providerName, provider, providerProxyErrorClassification(checkErr, checked.Error), &env,
		)
		return true
	}
	item, stillRouted := providerProxyRoutedProviderStatus(checked, providerName)
	if !stillRouted {
		return false
	}
	h.respondProviderAuthStatus(
		c, providerName, provider, providerProxyPoolClassification(providerName, item.Pool), &env,
	)
	return true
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
