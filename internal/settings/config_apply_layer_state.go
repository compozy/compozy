package settings

import (
	"context"
	"fmt"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

type profileLayerResolver func(context.Context) (profilepkg.ActiveLayer, error)

type desiredConfigStateLoader func(
	context.Context, profilepkg.ActiveLayer,
) (desiredConfigState, error)

type profileViewBuilder func(
	context.Context, *compozyconfig.Config, profilepkg.ActiveLayer,
) (compozyconfig.Config, bool, error)

// ensureProfileConfigStateWithLayer resolves the active profile layer and returns the
// snapshot for it. A rename can move the profile's layer between the resolution and the
// overlay read, so the resolved identity and location are revalidated before publishing;
// a changed layer retries from a fresh resolution instead of publishing a global-only view
// built from a directory that has moved away.
func (s *service) ensureProfileConfigStateWithLayer(
	ctx context.Context,
	resolve profileLayerResolver,
	loadDesired desiredConfigStateLoader,
	viewLayer profileViewBuilder,
) (activeSnapshot, profilepkg.ActiveLayer, error) {
	unlock, err := s.lockProfileTransition(ctx)
	if err != nil {
		return activeSnapshot{}, profilepkg.ActiveLayer{}, err
	}
	defer unlock()

	for {
		layer, err := resolve(ctx)
		if err != nil {
			return activeSnapshot{}, profilepkg.ActiveLayer{}, err
		}
		snapshot, retry, err := s.ensureProfileConfigStateForLayer(
			ctx, layer, resolve, loadDesired, viewLayer,
		)
		if err != nil {
			return activeSnapshot{}, profilepkg.ActiveLayer{}, err
		}
		if !retry {
			return snapshot, layer, nil
		}
	}
}

func (s *service) lockProfileTransition(ctx context.Context) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case s.profileTransitionMu <- struct{}{}:
		return func() { <-s.profileTransitionMu }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("settings: wait for profile transition: %w", ctx.Err())
	}
}

func (s *service) ensureProfileConfigStateForLayer(
	ctx context.Context,
	layer profilepkg.ActiveLayer,
	resolve profileLayerResolver,
	loadDesired desiredConfigStateLoader,
	viewLayer profileViewBuilder,
) (activeSnapshot, bool, error) {
	s.activeConfig.mu.Lock()
	defer s.activeConfig.mu.Unlock()
	if s.activeConfig.initialized &&
		s.activeConfig.profileName == layer.ProfileName &&
		s.activeConfig.profileID == layer.ProfileID &&
		s.activeConfig.layerUnresolved == layer.Unresolved &&
		s.activeConfig.layerDirectory == layer.LayerDirectory &&
		!s.activeConfig.profileFallback {
		return s.activeConfigSnapshotLocked(), false, nil
	}
	if !s.activeConfig.initialized {
		return s.initializeActiveConfigLocked(ctx, layer, resolve, loadDesired)
	}
	return s.switchActiveProfileLocked(ctx, layer, resolve, viewLayer)
}

func (s *service) activeProfileLayerChanged(
	ctx context.Context,
	previous profilepkg.ActiveLayer,
	resolve profileLayerResolver,
) (bool, error) {
	current, err := resolve(ctx)
	if err != nil {
		return false, err
	}
	return activeProfileLayerIdentityChanged(previous, current), nil
}

// activeProfileLayerIdentityChanged reports whether the resolved profile identity or the
// directory its layer lives at changed, so the view read for the earlier layer must not be
// published for the current one.
func activeProfileLayerIdentityChanged(
	first profilepkg.ActiveLayer,
	second profilepkg.ActiveLayer,
) bool {
	return first.ProfileID != second.ProfileID ||
		first.ProfileName != second.ProfileName ||
		first.Unresolved != second.Unresolved ||
		first.LayerDirectory != second.LayerDirectory
}
