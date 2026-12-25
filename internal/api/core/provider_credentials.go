package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profile"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/vault"
	"github.com/gin-gonic/gin"
)

const profileProviderSecretOwner = "providers"

// providerCredentialRefresher discovers the models of a provider again after a profile changed its key.
type providerCredentialRefresher interface {
	RefreshProviderCredentials(profileID, providerID string, changedAt time.Time)
}

// profileCredentialProvider gives the provider with the credentials that sessions of the selected
// profile use. A read of all profiles keeps the credentials of the user. A profile without a
// resolved name is an error, so its status never describes the key of the user.
func (h *BaseHandlers) profileCredentialProvider(
	ctx context.Context,
	selection resolvedProfileReadScope,
	providerName string,
	provider compozyconfig.ProviderConfig,
) (compozyconfig.ProviderConfig, error) {
	slots := provider.EffectiveCredentialSlots()
	if selection.Scope.AllProfiles || selection.Scope.ProfileID == store.DefaultProfileID || len(slots) == 0 {
		return provider, nil
	}
	if strings.TrimSpace(selection.ProfileName) == "" {
		return compozyconfig.ProviderConfig{}, fmt.Errorf(
			"provider %q credentials: resolve profile name: %w", providerName, profile.ErrUnavailable,
		)
	}
	resolved, err := authproviders.ProfileCredentialSlots(ctx, providerName, selection.ProfileName, slots, h.Vault)
	if err != nil {
		return compozyconfig.ProviderConfig{}, err
	}
	provider.CredentialSlots = resolved
	return provider, nil
}

// requestProfileProvider resolves the provider of the request with the credentials of the selected
// profile. It writes the error response and reports false when it cannot.
func (h *BaseHandlers) requestProfileProvider(
	c *gin.Context,
) (resolvedProfileReadScope, string, compozyconfig.ProviderConfig, bool) {
	selection, err := h.resolveProfileReadSelection(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return resolvedProfileReadScope{}, "", compozyconfig.ProviderConfig{}, false
	}
	cfg, err := h.profileProviderConfig(c.Request.Context(), selection)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return resolvedProfileReadScope{}, "", compozyconfig.ProviderConfig{}, false
	}
	providerName, provider, err := resolveProvider(&cfg, c.Param("provider_id"))
	if err != nil {
		h.respondProviderResolutionError(c, err, strings.TrimSpace(c.Param("provider_id")))
		return resolvedProfileReadScope{}, "", compozyconfig.ProviderConfig{}, false
	}
	provider, err = h.profileCredentialProvider(c.Request.Context(), selection, providerName, provider)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return resolvedProfileReadScope{}, "", compozyconfig.ProviderConfig{}, false
	}
	return selection, providerName, provider, true
}

// refreshProfileProviderModels starts a new model discovery when the changed secret is the key of a
// provider that one profile owns. The secret is already stored, so a failure here is only logged.
func (h *BaseHandlers) refreshProfileProviderModels(ctx context.Context, ref string) {
	catalog, ok := h.ModelCatalog.(providerCredentialRefresher)
	if !ok {
		return
	}
	owner, err := vault.ParseProfileSecretRef(ref)
	if err != nil || owner.OwnerKind != profileProviderSecretOwner {
		return
	}
	changedAt := h.nowUTC()
	selected, err := h.profileService().GetByName(context.WithoutCancel(ctx), owner.ProfileName)
	if err != nil {
		if !errors.Is(err, profile.ErrNotFound) && h.Logger != nil {
			h.Logger.Warn("api: refresh models after a profile credential change",
				"profile", owner.ProfileName, "provider", owner.Owner, "error", err)
		}
		return
	}
	catalog.RefreshProviderCredentials(selected.ID, owner.Owner, changedAt)
}
