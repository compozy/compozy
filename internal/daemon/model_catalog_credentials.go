package daemon

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerproxy"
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

type providerProxyRouteSnapshot struct {
	durableID string
	runtimeID string
}

type providerProxyRouteTracker struct {
	svc  *providerproxy.Service
	mu   sync.Mutex
	seen map[string]providerProxyRouteSnapshot
}

func newProviderProxyRouteTracker(svc *providerproxy.Service) *providerProxyRouteTracker {
	tracker := &providerProxyRouteTracker{
		svc:  svc,
		seen: make(map[string]providerProxyRouteSnapshot),
	}
	if svc == nil {
		return tracker
	}
	for _, provider := range svc.Status().Providers {
		id := compozyconfig.CanonicalProviderName(strings.TrimSpace(provider.ProviderID))
		if id == "" {
			continue
		}
		tracker.seen[id] = providerProxyRouteSnapshot{
			durableID: svc.ActiveRouteID(id),
			runtimeID: svc.ActiveRuntimeRouteID(id),
		}
	}
	return tracker
}

// Observe returns the new runtime route identity and true when a routed provider rotated its
// in-memory client key while keeping the same durable route identity.
func (t *providerProxyRouteTracker) Observe(providerID string) (string, bool) {
	if t == nil || t.svc == nil {
		return "", false
	}
	id := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	if id == "" {
		return "", false
	}
	status := t.svc.Status()
	current := providerProxyRouteSnapshot{
		durableID: t.svc.ActiveRouteID(id),
		runtimeID: t.svc.ActiveRuntimeRouteID(id),
	}
	t.mu.Lock()
	prev, hadPrev := t.seen[id]
	t.seen[id] = current
	t.mu.Unlock()
	if !hadPrev || prev.durableID == "" || current.durableID == "" {
		return "", false
	}
	if prev.durableID != current.durableID || prev.runtimeID == current.runtimeID {
		return "", false
	}
	if status.Error != nil && status.State != providerproxy.StateManagementKeyRefused {
		return "", false
	}
	return current.runtimeID, true
}

// RefreshProviderProxyRoute discovers the models of a provider again after a same-origin proxy
// client-key rotation, keeping the saved durable command fingerprint while bypassing stored
// freshness once in memory for the new runtime route.
func (r *modelCatalogRuntime) RefreshProviderProxyRoute(providerID, runtimeRouteID string) {
	if r == nil || r.workers == nil {
		return
	}
	id := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	runtimeRouteID = strings.TrimSpace(runtimeRouteID)
	if id == "" || runtimeRouteID == "" {
		return
	}
	r.liveSourcesMu.RLock()
	hasSource := r.liveSources[id] != nil
	r.liveSourcesMu.RUnlock()
	if !hasSource {
		return
	}
	complete, admitted := r.workers.Begin()
	if !admitted {
		return
	}
	go func() {
		defer complete()
		r.liveSourcesMu.RLock()
		source := r.liveSources[id]
		r.liveSourcesMu.RUnlock()
		if source == nil {
			return
		}
		for _, executionContext := range r.catalogExecutionContexts() {
			if r.ctx.Err() != nil {
				return
			}
			if !source.UsesProviderProxyForProfile(r.ctx, executionContext.ProfileID) {
				continue
			}
			if _, err := r.Refresh(r.ctx, modelcatalog.RefreshOptions{
				ProviderID:           id,
				SourceID:             source.ID(),
				ExecutionContext:     executionContext,
				InMemoryRouteVersion: runtimeRouteID,
			}); err != nil {
				// Refresh logs source failures and maintains the resulting retry schedule.
				continue
			}
		}
	}()
}
