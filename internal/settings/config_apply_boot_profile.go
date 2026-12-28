package settings

import (
	"context"
	"fmt"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

// BootProfileState carries the config the daemon applied at boot and the fallback decision
// it made when an unresolved profile layer could not be applied. Settings initialization
// preserves the boot snapshot when the boot chose the global fallback.
type BootProfileState struct {
	Global   compozyconfig.Config
	Config   compozyconfig.Config
	Fallback bool
}

// ensureBootActiveConfigState prepares the boot snapshot the way the boot does: an
// unresolved profile layer leaves the boot running with the global layer. It returns the
// layer it resolved so the boot reload reads the same layer directory the snapshot carries.
func (s *service) ensureBootActiveConfigState(
	ctx context.Context,
) (activeSnapshot, profilepkg.ActiveLayer, error) {
	return s.ensureProfileConfigStateWithLayer(
		ctx, s.bootProfileLayer, s.bootDesiredStateForProfile, s.bootProfileView,
	)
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
		// The boot applied the layer the profile still owns, from the directory the
		// journaled step names. The settings read keeps that layer, so the reconciled
		// snapshot matches the config the daemon runs.
		layer.ProfileName = strings.TrimSpace(layer.ProfileName)
		if layer.ProfileName == "" {
			return profilepkg.ActiveLayer{}, nil
		}
		return layer, nil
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
