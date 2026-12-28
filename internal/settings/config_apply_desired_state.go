package settings

import (
	"context"
	"fmt"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

// profileView overlays one profile layer on the supplied base without re-reading the global
// file. A profile with no layer returns the base unchanged.
//
// The caller's context owns the profile read, so a canceled request stops the read instead
// of completing it.
//
// An unresolved layer never loads: the profile's overrides would be dropped without a
// trace, so the read fails and names the operation that reserves the profile.
//
// profileView is strict: a layer that cannot be read or does not validate fails the read.
// Mutations projecting over a profile use it, so a change the profile view rejects is
// refused before it is written. The returned flag marks a view that must not be cached as
// final: the profile owns no layer directory yet, so the global-only view would keep
// serving after the directory lands.
func (s *service) profileView(
	ctx context.Context,
	base *compozyconfig.Config,
	layer profilepkg.ActiveLayer,
) (compozyconfig.Config, bool, error) {
	return s.profileViewMode(ctx, base, layer, false)
}

// readProfileView is the runtime read path. While the boot snapshot is the global fallback
// and no layer read has succeeded yet, a layer that cannot be read at all still serves the
// global base — the operator's recovery path needs a running daemon even when the remembered
// profile is broken — and the view is marked non-cacheable so the next read retries the
// layer. Once a layer reads successfully, later read failures surface instead of silently
// serving the global base. A layer that reads but does not validate always fails like the
// strict view: serving the global base instead would silently drop overrides the profile
// declared.
func (s *service) readProfileView(
	ctx context.Context,
	base *compozyconfig.Config,
	layer profilepkg.ActiveLayer,
) (compozyconfig.Config, bool, error) {
	return s.profileViewMode(ctx, base, layer, true)
}

func (s *service) profileViewMode(
	ctx context.Context,
	base *compozyconfig.Config,
	layer profilepkg.ActiveLayer,
	allowBootFallback bool,
) (compozyconfig.Config, bool, error) {
	if err := layer.UnresolvedError(); err != nil {
		return compozyconfig.Config{}, false, fmt.Errorf("settings: apply active profile: %w", err)
	}
	// Deep-clone before the overlay: applying a profile layer writes nested maps, and the
	// cached global base must stay immutable.
	view := compozyconfig.CloneConfig(base)
	if strings.TrimSpace(layer.ProfileName) == "" {
		return view, false, nil
	}
	layerResult, err := compozyconfig.ApplyProfileLayerWithPresence(
		ctx, s.homePaths, layer.ProfileName, &view,
	)
	if err != nil {
		if ctx != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return compozyconfig.Config{}, false, fmt.Errorf("settings: apply active profile: %w", ctxErr)
			}
		}
		if allowBootFallback && s.bootProfile != nil && s.bootProfile.Fallback &&
			!s.profileRecovered.Load() {
			return compozyconfig.CloneConfig(base), true, nil
		}
		return compozyconfig.Config{}, false, fmt.Errorf("settings: apply active profile: %w", err)
	}
	if err := view.Validate(); err != nil {
		return compozyconfig.Config{}, false, fmt.Errorf("settings: validate active profile config: %w", err)
	}
	if !layerResult.Present || !compozyconfig.ProfileLayerPresent(ctx, s.homePaths, layer.ProfileName) {
		return view, true, nil
	}
	s.profileRecovered.Store(true)
	return view, false, nil
}

// desiredStateForProfile loads the desired global and profile-aware snapshots. The global layer
// is always read on its own so callers can detect pending global divergence under an overlay.
//
// The caller's context owns the profile read of the view.
func (s *service) desiredStateForProfile(
	ctx context.Context,
	layer profilepkg.ActiveLayer,
) (desiredConfigState, error) {
	return s.desiredStateWithProfileView(ctx, layer, s.readProfileView)
}

// bootDesiredStateForProfile loads the desired snapshot the boot reconciliation compares
// against, using the layer and fallback the daemon actually applied at boot.
func (s *service) bootDesiredStateForProfile(
	ctx context.Context,
	layer profilepkg.ActiveLayer,
) (desiredConfigState, error) {
	return s.desiredStateWithProfileView(ctx, layer, s.bootProfileView)
}

func (s *service) desiredStateWithProfileView(
	ctx context.Context,
	layer profilepkg.ActiveLayer,
	viewProfile profileViewBuilder,
) (desiredConfigState, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return desiredConfigState{}, fmt.Errorf("settings: load desired config: %w", err)
		}
	}
	global, err := compozyconfig.LoadForHome(s.homePaths)
	if err != nil {
		return desiredConfigState{}, fmt.Errorf("settings: load desired config: %w", err)
	}
	globalHash, err := hashConfigSnapshot(&global)
	if err != nil {
		return desiredConfigState{}, err
	}
	view, profileFallback, err := viewProfile(ctx, &global, layer)
	if err != nil {
		return desiredConfigState{}, err
	}
	viewHash, err := hashConfigSnapshot(&view)
	if err != nil {
		return desiredConfigState{}, err
	}
	return desiredConfigState{
		global:          global,
		globalHash:      globalHash,
		view:            view,
		viewHash:        viewHash,
		profileName:     layer.ProfileName,
		profileFallback: profileFallback,
	}, nil
}

// currentDesiredConfigHash loads the desired config with the active profile layer, so the hash
// and every consumer of the desired snapshot see the same effective config.
func (s *service) currentDesiredConfigHash(ctx context.Context) (string, compozyconfig.Config, error) {
	layer, err := s.activeProfileLayer(ctx)
	if err != nil {
		return "", compozyconfig.Config{}, err
	}
	desired, err := s.desiredStateForProfile(ctx, layer)
	if err != nil {
		return "", compozyconfig.Config{}, err
	}
	return desired.viewHash, desired.view, nil
}

// activeProfileLayer resolves the installation profile that contributes a config layer.
//
// An unresolved layer is an error: the profile's overrides cannot be read, so the read must
// fail loudly instead of degrading to a global-only view that looks final.
func (s *service) activeProfileLayer(ctx context.Context) (profilepkg.ActiveLayer, error) {
	if s.activeProfileResolver == nil {
		return profilepkg.ActiveLayer{}, nil
	}
	layer, err := s.activeProfileResolver.ActiveProfileLayer(ctx)
	if err != nil {
		return profilepkg.ActiveLayer{}, fmt.Errorf("settings: resolve active profile: %w", err)
	}
	if err := layer.UnresolvedError(); err != nil {
		return profilepkg.ActiveLayer{}, fmt.Errorf("settings: resolve active profile: %w", err)
	}
	layer.ProfileName = strings.TrimSpace(layer.ProfileName)
	if layer.ProfileName == "" || layer.ProfileName == compozyconfig.DefaultProfileDirName {
		return profilepkg.ActiveLayer{}, nil
	}
	if err := compozyconfig.ValidateResourceProfileName(layer.ProfileName); err != nil {
		return profilepkg.ActiveLayer{}, fmt.Errorf("settings: validate active profile: %w", err)
	}
	return layer, nil
}

// bootProfileView overlays the layer an unresolved profile still owns. The boot applied
// that layer from the directory the journaled step names, so the settings read uses the
// same directory: the reconciled snapshot matches the config the daemon runs.
//
// When the boot chose to preserve the global configuration because the journaled directory
// could not be read or validated, settings initialization preserves the actual boot snapshot
// instead of failing startup: the operator's recovery path needs a running daemon. A
// canceled boot still returns its context error, and a readable layer whose application
// fails still returns that failure rather than a silent global fallback.
func (s *service) bootProfileView(
	ctx context.Context,
	base *compozyconfig.Config,
	layer profilepkg.ActiveLayer,
) (compozyconfig.Config, bool, error) {
	if s.bootProfile != nil && s.bootProfile.Fallback {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return compozyconfig.Config{}, false, fmt.Errorf("settings: apply active profile: %w", err)
			}
		}
		snapshot := compozyconfig.CloneConfig(&s.bootProfile.Config)
		if err := snapshot.Validate(); err != nil {
			return compozyconfig.Config{}, false, fmt.Errorf("settings: validate boot profile config: %w", err)
		}
		return snapshot, true, nil
	}
	if !layer.Unresolved {
		return s.profileView(ctx, base, layer)
	}
	view := compozyconfig.CloneConfig(base)
	directory := strings.TrimSpace(layer.LayerDirectory)
	if directory == "" {
		return view, false, nil
	}
	if err := compozyconfig.ApplyProfileLayerFromDirectory(ctx, directory, &view); err != nil {
		return compozyconfig.Config{}, false, fmt.Errorf("settings: apply active profile layer: %w", err)
	}
	if err := view.Validate(); err != nil {
		return compozyconfig.Config{}, false, fmt.Errorf("settings: validate active profile config: %w", err)
	}
	return view, !compozyconfig.ProfileLayerDirectoryPresent(ctx, directory), nil
}

// activeLayerFromState rebuilds the resolved layer of an active snapshot.
//
// The snapshot only carries the profile's name and identity, and it only exists because the
// read that produced it resolved the layer successfully: an unresolved layer fails the read
// before any snapshot is published or reused. The mutation paths therefore read the layer
// of the profile the snapshot names.
func activeLayerFromState(state *activeSnapshot) profilepkg.ActiveLayer {
	if state == nil {
		return profilepkg.ActiveLayer{}
	}
	return profilepkg.ActiveLayer{ProfileName: state.profileName, ProfileID: state.profileID}
}
