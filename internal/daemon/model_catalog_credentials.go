package daemon

import (
	"context"
	"fmt"
	"strings"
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

// modelCatalogCredentialSlots gives live discovery the credentials and provider overrides of one profile.
type modelCatalogCredentialSlots struct {
	homePaths compozyconfig.HomePaths
	profiles  modelCatalogProfileNames
	metadata  providers.VaultRefResolver
}

var (
	_ modelcatalog.ProviderCredentialSlotResolver = (*modelCatalogCredentialSlots)(nil)
	_ modelcatalog.ProfileProviderConfigResolver  = (*modelCatalogCredentialSlots)(nil)
)

func newModelCatalogCredentialSlots(homePaths compozyconfig.HomePaths, state *bootState) *modelCatalogCredentialSlots {
	resolver := &modelCatalogCredentialSlots{homePaths: homePaths}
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

func (s *modelCatalogCredentialSlots) resolveProfileName(
	ctx context.Context,
	profileID string,
) (string, error) {
	trimmedProfileID := strings.TrimSpace(profileID)
	if trimmedProfileID == store.DefaultProfileID {
		return daemonDefaultProfileName, nil
	}
	if s == nil || s.profiles == nil {
		return "", fmt.Errorf("daemon: resolve model catalog profile %q: %w", trimmedProfileID, profile.ErrNotFound)
	}
	name, err := s.profiles.ProfileName(ctx, trimmedProfileID)
	if err != nil {
		return "", fmt.Errorf("daemon: resolve model catalog profile %q: %w", trimmedProfileID, err)
	}
	profileName := strings.TrimSpace(name)
	if profileName == "" {
		return "", fmt.Errorf("daemon: resolve model catalog profile %q: %w", trimmedProfileID, profile.ErrUnavailable)
	}
	return profileName, nil
}

// ResolveProviderConfig applies the profile's provider config overlay (for example auth_mode = "bound_secret")
// without mutating the shared base configuration. Unresolved profiles fail closed so discovery never
// falls back to the global proxy route without knowing the profile's effective auth mode.
func (s *modelCatalogCredentialSlots) ResolveProviderConfig(
	ctx context.Context,
	providerID string,
	profileID string,
	base compozyconfig.ProviderConfig,
) (compozyconfig.ProviderConfig, error) {
	profileName, err := s.resolveProfileName(ctx, profileID)
	if err != nil {
		return compozyconfig.ProviderConfig{}, err
	}
	if err := compozyconfig.ValidateResourceProfileName(profileName); err != nil {
		return compozyconfig.ProviderConfig{}, fmt.Errorf(
			"daemon: validate model catalog profile %q: %w",
			profileName,
			err,
		)
	}
	if s == nil || strings.TrimSpace(s.homePaths.ProfilesDir) == "" {
		return base, nil
	}
	hasOverlay, err := compozyconfig.HasProviderUsageProfileOverlay(s.homePaths, profileName)
	if err != nil {
		return compozyconfig.ProviderConfig{}, fmt.Errorf(
			"daemon: check model catalog profile %q overlay: %w",
			profileName,
			err,
		)
	}
	if !hasOverlay {
		return base, nil
	}
	canonicalProviderID := compozyconfig.CanonicalProviderName(providerID)
	cfg := compozyconfig.Config{
		Providers: map[string]compozyconfig.ProviderConfig{
			canonicalProviderID: compozyconfig.CloneProviderConfig(base),
		},
	}
	if err := compozyconfig.ApplyProviderUsageProfile(s.homePaths, profileName, &cfg); err != nil {
		return compozyconfig.ProviderConfig{}, fmt.Errorf(
			"daemon: load model catalog profile %q overlay: %w",
			profileName,
			err,
		)
	}
	preserveBuiltinCommand := base.CommandIsBuiltin && cfg.Providers[canonicalProviderID].CommandIsBuiltin
	resolved, err := cfg.ResolveProvider(providerID)
	if err != nil {
		return compozyconfig.ProviderConfig{}, fmt.Errorf(
			"daemon: resolve model catalog profile %q provider %q: %w",
			profileName,
			providerID,
			err,
		)
	}
	if preserveBuiltinCommand {
		resolved.CommandIsBuiltin = true
	}
	return resolved, nil
}

// ResolveCredentialSlots fails for a profile that does not exist. Discovery then sends no key at all.
func (s *modelCatalogCredentialSlots) ResolveCredentialSlots(
	ctx context.Context,
	providerID string,
	profileID string,
	slots []compozyconfig.ProviderCredentialSlot,
) ([]compozyconfig.ProviderCredentialSlot, error) {
	if profileID == store.DefaultProfileID {
		return slots, nil
	}
	if s == nil || s.profiles == nil {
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
	ctx := r.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if source == nil || !source.UsesProfileCredentialsForProfile(ctx, profileID) {
		return
	}
	r.refreshProfileLiveSource(profileID, modelcatalog.RefreshOptions{
		ProviderID:    providerID,
		SourceID:      source.ID(),
		DiscardBefore: changedAt,
	})
}
