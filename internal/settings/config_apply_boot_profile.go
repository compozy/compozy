package settings

import (
	"context"
	"fmt"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

// ensureBootActiveConfigState prepares the boot snapshot the way the boot does: an
// unresolved profile layer leaves the boot running with the global layer.
func (s *service) ensureBootActiveConfigState(ctx context.Context) (activeSnapshot, error) {
	layer, err := s.bootProfileLayer(ctx)
	if err != nil {
		return activeSnapshot{}, err
	}
	s.activeConfig.mu.Lock()
	defer s.activeConfig.mu.Unlock()
	if s.activeConfig.initialized && s.activeConfig.profileName == layer.ProfileName {
		return s.activeConfigSnapshotLocked(), nil
	}
	if !s.activeConfig.initialized {
		return s.initializeActiveConfigLocked(ctx, layer)
	}
	return s.switchActiveProfileLocked(ctx, layer)
}

// bootProfileLayer resolves the active profile for the boot. An unresolved layer is not an
// error here: the boot already applied the readable layer onto the config it captured, and
// the operator's only recovery is a command that needs a running daemon.
func (s *service) bootProfileLayer(ctx context.Context) (profilepkg.ActiveLayer, error) {
	if s.activeProfileResolver == nil {
		return profilepkg.ActiveLayer{}, nil
	}
	layer, err := s.activeProfileResolver.ActiveProfileLayer(ctx)
	if err != nil {
		return profilepkg.ActiveLayer{}, fmt.Errorf("settings: resolve active profile: %w", err)
	}
	if layer.Unresolved {
		return profilepkg.ActiveLayer{}, nil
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
