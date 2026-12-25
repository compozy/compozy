package daemon

import (
	"context"
	"fmt"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
)

type modelCatalogProfileNames interface {
	ProfileName(ctx context.Context, profileID string) (string, error)
}

// modelCatalogCredentialSlots gives live discovery the credentials that sessions of the profile use.
type modelCatalogCredentialSlots struct {
	profiles modelCatalogProfileNames
	metadata providers.VaultRefResolver
}

var _ modelcatalog.ProviderCredentialSlotResolver = modelCatalogCredentialSlots{}

func newModelCatalogCredentialSlots(state *bootState) modelCatalogCredentialSlots {
	resolver := modelCatalogCredentialSlots{}
	if state == nil {
		return resolver
	}
	if state.profiles != nil {
		resolver.profiles = state.profiles
	}
	if state.providerVault != nil {
		resolver.metadata = state.providerVault
	}
	return resolver
}

// ResolveCredentialSlots fails for a profile that does not exist. Discovery then sends no key at all.
func (s modelCatalogCredentialSlots) ResolveCredentialSlots(
	ctx context.Context,
	providerID string,
	profileID string,
	slots []compozyconfig.ProviderCredentialSlot,
) ([]compozyconfig.ProviderCredentialSlot, error) {
	if profileID == store.DefaultProfileID {
		return slots, nil
	}
	if s.profiles == nil {
		return nil, fmt.Errorf("daemon: resolve model catalog profile %q: %w", profileID, profile.ErrNotFound)
	}
	name, err := s.profiles.ProfileName(ctx, profileID)
	if err != nil {
		return nil, fmt.Errorf("daemon: resolve model catalog profile %q: %w", profileID, err)
	}
	return providers.ProfileCredentialSlots(ctx, providerID, name, slots, s.metadata)
}

// RefreshProviderCredentials discovers the models of a provider again after a profile changed its own key.
// A result that is older than the change belongs to the previous account, so no scope accepts it as fresh.
func (r *modelCatalogRuntime) RefreshProviderCredentials(profileID, providerID string, changedAt time.Time) {
	if r == nil {
		return
	}
	r.liveSourcesMu.RLock()
	source := r.liveSources[providerID]
	r.liveSourcesMu.RUnlock()
	if !source.UsesProfileCredentials() {
		return
	}
	r.refreshProfileLiveSource(profileID, modelcatalog.RefreshOptions{
		ProviderID:    providerID,
		SourceID:      source.ID(),
		DiscardBefore: changedAt,
	})
}
