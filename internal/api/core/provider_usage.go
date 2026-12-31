package core

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	config "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerusage"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/gin-gonic/gin"
)

// ListProviderUsage reads only the profile-scoped cache.
func (h *BaseHandlers) ListProviderUsage(c *gin.Context) {
	options, ok := h.providerUsagePayloadOptions(c)
	if !ok {
		return
	}
	profile, ok := h.providerUsageProfile(c)
	if !ok || !h.requireProviderUsage(c) {
		return
	}
	envelope, err := h.ProviderUsage.Envelope(c.Request.Context(), profile)
	if err == nil {
		envelope, err = ProviderUsageView(envelope, c.Param("provider_id"), &h.Config)
	}
	if err != nil {
		h.respondProviderUsageError(c, err)
		return
	}
	c.JSON(http.StatusOK, ProviderUsageEnvelopePayloadWithOptions(envelope, options))
}

// FilterProviderUsage preserves the envelope shape for a single provider read.
func FilterProviderUsage(envelope providerusage.Envelope, providerID string) (providerusage.Envelope, error) {
	for _, target := range envelope.Targets {
		if target.ProviderID == providerID {
			envelope.Targets = []providerusage.Snapshot{target}
			envelope.Tray = nil
			return envelope, nil
		}
	}
	return providerusage.Envelope{}, providerusage.NewUsageError(providerusage.ErrorCodeProviderNotFound, providerID)
}

func (h *BaseHandlers) RefreshProviderUsage(c *gin.Context) {
	options, ok := h.providerUsagePayloadOptions(c)
	if !ok {
		return
	}
	var input contract.ProviderUsageRefreshRequest
	if err := c.ShouldBindJSON(&input); err != nil && !errors.Is(err, io.EOF) {
		h.respondProviderUsageError(c, invalidProviderUsageRequest("invalid provider usage refresh request"))
		return
	}
	req, err := ProviderUsageRefreshInput(input)
	if err != nil {
		h.respondProviderUsageError(c, err)
		return
	}
	// Resolve the body directly: middleware may already have cached Gin's query values.
	profile, ok := h.providerUsageProfileFor(c, input.Profile)
	if !ok || !h.requireProviderUsage(c) {
		return
	}
	req.ProfileID = profile
	req.Intent = providerUsageIntent(c, req.Intent)
	envelope, err := h.ProviderUsage.Refresh(c.Request.Context(), req)
	if err != nil {
		h.respondProviderUsageError(c, err)
		return
	}
	envelope.Targets = slices.DeleteFunc(envelope.Targets, func(t providerusage.Snapshot) bool {
		return t.Status == providerusage.StatusDisabled
	})
	c.JSON(http.StatusOK, ProviderUsageEnvelopePayloadWithOptions(envelope, options))
}

// ProviderUsageRefreshInput validates transport bounds before duration conversion.
func ProviderUsageRefreshInput(input contract.ProviderUsageRefreshRequest) (providerusage.RefreshRequest, error) {
	wait := int64(15000)
	if input.WaitMS != nil {
		wait = *input.WaitMS
	}
	if wait < 0 || wait > 30000 {
		return providerusage.RefreshRequest{}, invalidProviderUsageRequest("wait_ms must be between 0 and 30000")
	}
	if input.MaxAgeSeconds < 0 {
		return providerusage.RefreshRequest{}, invalidProviderUsageRequest("max_age_seconds must be ≥ 0")
	}
	if input.MaxAgeSeconds > math.MaxInt64/int64(time.Second) {
		return providerusage.RefreshRequest{}, invalidProviderUsageRequest("max_age_seconds is too large")
	}
	intent := providerusage.Intent(input.Intent)
	if intent == "" {
		intent = providerusage.IntentBackground
	}
	if intent != providerusage.IntentBackground && intent != providerusage.IntentExplicit {
		return providerusage.RefreshRequest{}, invalidProviderUsageRequest("intent must be background or explicit")
	}
	return providerusage.RefreshRequest{
		ProfileID: input.Profile, ProviderIDs: input.ProviderIDs,
		MaxAge: time.Duration(input.MaxAgeSeconds) * time.Second,
		Wait:   time.Duration(wait) * time.Millisecond, Intent: intent,
	}, nil
}

func (h *BaseHandlers) providerUsagePayloadOptions(c *gin.Context) (ProviderUsagePayloadOptions, bool) {
	switch strings.TrimSpace(c.Query("account_names")) {
	case "", "masked":
		return ProviderUsagePayloadOptions{}, true
	case "full":
		_, remote := remotehost.PrincipalFromContext(c.Request.Context())
		return ProviderUsagePayloadOptions{FullAccountNames: projectOperator(c) && !remote}, true
	default:
		h.respondProviderUsageError(c, invalidProviderUsageRequest("account_names must be masked or full"))
		return ProviderUsagePayloadOptions{}, false
	}
}

func providerUsageIntent(c *gin.Context, requested providerusage.Intent) providerusage.Intent {
	if hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) {
		return providerusage.IntentBackground
	}
	if _, ok := remotehost.PrincipalFromContext(c.Request.Context()); ok {
		return providerusage.IntentBackground
	}
	if _, ok := AppTokenFromContext(c.Request.Context()); ok {
		return providerusage.IntentBackground
	}
	return requested
}

func (h *BaseHandlers) providerUsageProfile(c *gin.Context) (string, bool) {
	return h.providerUsageProfileFor(c, c.Query("profile"))
}

func (h *BaseHandlers) providerUsageProfileFor(c *gin.Context, selector string) (string, bool) {
	all, err := parseBoolQuery(c, "all_profiles")
	if err != nil || all {
		h.respondProviderUsageError(c, invalidProviderUsageRequest(
			"provider usage is per profile; all_profiles is not supported",
		))
		return "", false
	}
	selection, err := h.resolveProfileReadSelectionWithSelector(c, "", selector)
	if err != nil {
		if domain, ok := errors.AsType[*profilepkg.Error](err); ok {
			mapped := *domain
			switch mapped.Code {
			case "profile_session_conflict":
				mapped.Message, mapped.Action = "profile does not match the session's profile", "omit profile"
			case string(providerusage.ErrorCodeProfileNotFound):
				mapped.Message = fmt.Sprintf("profile %q not found", strings.TrimSpace(selector))
				mapped.Action = "choose an existing profile"
			}
			err = &mapped
		}
		h.respondProfileReadScopeError(c, err)
		return "", false
	}
	return selection.Scope.ProfileID, true
}

func (h *BaseHandlers) requireProviderUsage(c *gin.Context) bool {
	if h.ProviderUsage != nil {
		return true
	}
	c.JSON(http.StatusServiceUnavailable, contract.ErrorPayload{
		Error: "provider usage is unavailable", Code: "provider_usage_unavailable",
	})
	return false
}

func invalidProviderUsageRequest(message string) *providerusage.UsageError {
	return &providerusage.UsageError{Code: providerusage.ErrorCodeInvalidRequest, Message: message}
}

func (h *BaseHandlers) respondProviderUsageError(c *gin.Context, err error) {
	usage, ok := errors.AsType[*providerusage.UsageError](err)
	if !ok {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	status := http.StatusInternalServerError
	switch usage.Code {
	case providerusage.ErrorCodeInvalidRequest:
		status = http.StatusBadRequest
	case providerusage.ErrorCodeProviderNotFound:
		status = http.StatusNotFound
	case providerusage.ErrorCodeProviderUsageDisabled:
		status = http.StatusConflict
	}
	c.JSON(FailureStatus(c, status, err), contract.ErrorPayload{Error: usage.Message, Code: string(usage.Code)})
}

// ProviderUsageView hides opt-outs in aggregate views while keeping the explicit
// provider diagnostic read available, including when the master switch is off.
func ProviderUsageView(
	envelope providerusage.Envelope, providerID string, cfg *config.Config,
) (providerusage.Envelope, error) {
	if providerID == "" {
		envelope.Targets = slices.DeleteFunc(envelope.Targets, func(t providerusage.Snapshot) bool {
			return t.Status == providerusage.StatusDisabled
		})
		return envelope, nil
	}
	if !envelope.Enabled {
		if _, builtin := config.BuiltinProviders()[providerID]; builtin || cfg.Providers[providerID].Command != "" {
			provider, err := cfg.ResolveProvider(providerID)
			if err != nil {
				return providerusage.Envelope{}, err
			}
			snapshot := providerusage.Snapshot{
				ProviderID:   providerID,
				ProviderName: provider.DisplayName,
				Status:       providerusage.StatusDisabled,
				Error:        providerusage.NewUsageError(providerusage.ErrorCodeDisabled, providerID),
			}
			if family := config.ProviderUsageFamily(providerID, provider, nil); family != providerID {
				snapshot.CollectorID = family
			}
			envelope.Targets = []providerusage.Snapshot{snapshot}
			envelope.Tray = nil
			return envelope, nil
		}
	}
	return FilterProviderUsage(envelope, providerID)
}
