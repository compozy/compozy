package config

import (
	"errors"
	"os"
)

// ApplyProviderUsageProfile applies only the validated profile layer to an active
// daemon config snapshot, without reloading unrelated desired machine settings.
func ApplyProviderUsageProfile(home HomePaths, profileName string, cfg *Config) error {
	if err := ValidateResourceProfileName(profileName); err != nil {
		return err
	}
	return applyProfileConfigOverlayFile(profileConfigFile(home, profileName), cfg, RoleFieldSourceProfile)
}

// HasProviderUsageProfileOverlay reports whether profileName has an on-disk profile
// config file that must be overlaid before resolving provider usage targets.
func HasProviderUsageProfileOverlay(home HomePaths, profileName string) (bool, error) {
	if err := ValidateResourceProfileName(profileName); err != nil {
		return false, err
	}
	_, err := os.Lstat(profileConfigFile(home, profileName))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return true, nil
}
