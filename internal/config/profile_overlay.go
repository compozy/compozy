package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const profileConfigKeyDeniedCode = "profile_config_key_denied"

var profileOverlayDeniedRoots = []string{
	"http", "daemon", "log", "database", toolSurfaceShellKey, desktopConfigKey,
	toolSurfaceMarketplaceKey, "observability", vaultConfigKey, ProviderUsageConfigKey, "client",
}

var profileOverlayDeniedPaths = [][]string{
	{"window_manager", "global_shortcuts"},
	{"terminal", "max_per_daemon"},
	toolSurfaceToolsClarifyTimeoutSegments,
	mcpStdioConfigSegments,
	mcpStatusProbeTimeoutSegments,
}

// ApplyProfileLayer layers one active profile's config and MCP sidecar declarations onto an
// already-loaded daemon config snapshot, then normalizes paths. It never rereads the global
// config file, so a caller rebuilding a read view cannot pick up pending global writes.
func ApplyProfileLayer(home HomePaths, profileName string, cfg *Config) error {
	if cfg == nil {
		return errors.New("config: destination config is required")
	}
	if err := ValidateResourceProfileName(profileName); err != nil {
		return err
	}
	if err := applyProfileConfigOverlayFile(
		profileConfigFile(home, profileName),
		cfg,
		RoleFieldSourceProfile,
	); err != nil {
		return err
	}
	if err := ApplyConfigMCPSidecarFile(profileMCPJSONFile(home, profileName), cfg); err != nil {
		return err
	}
	return normalizeConfigPaths(cfg)
}

func applyProfileConfigOverlayFile(path string, dst *Config, source string) error {
	return applyProfileConfigOverlayFileTracked(path, dst, source, nil)
}

func applyProfileConfigOverlayFileTracked(path string, dst *Config, source string, cacheable *bool) error {
	if dst == nil {
		return errors.New("config: destination config is required")
	}
	overlay, migrated, err := loadPersistedConfigOverlayTracked(path, loadProfileConfigOverlayBytes, false)
	if err != nil {
		return err
	}
	if migrated && cacheable != nil {
		*cacheable = false
	}
	return applyConfigOverlayTracked(dst, &overlay, source, cacheable)
}

func loadProfileConfigOverlayForWrite(path string, target WriteTarget, rendered []byte) (configOverlay, error) {
	if target.isConfigTarget() && samePath(target.path, path) {
		return loadProfileConfigOverlayBytes(rendered, path)
	}
	return loadPersistedConfigOverlayLocked(path, loadProfileConfigOverlayBytes)
}

func loadProfileConfigOverlayBytes(contents []byte, source string) (configOverlay, error) {
	if err := validateProfileOverlayContent(contents); err != nil {
		return configOverlay{}, fmt.Errorf("profile config %q: %w", source, err)
	}
	return loadConfigOverlayBytes(contents, source)
}

func validateProfileOverlayContent(contents []byte) error {
	document, err := parseOverlayDocument(contents)
	if err != nil {
		return err
	}
	for _, expression := range document.expressions {
		if len(expression.path) == 0 {
			continue
		}
		if err := profileOverlayPathError(expression.path); err != nil {
			return err
		}
	}
	return nil
}

func validateProfileMutationPath(path []string) error {
	return profileOverlayPathError(path)
}

func profileOverlayPathError(path []string) error {
	if len(path) == 0 || !profileOverlayPathDenied(path) {
		return nil
	}
	return ValidationError{
		Code: profileConfigKeyDeniedCode,
		Path: strings.Join(path, "."),
		Message: "is machine-only; profile overlays deny: " + profileOverlayDeniedGuidance() +
			"; write this key with --scope user",
	}
}

func profileOverlayPathDenied(path []string) bool {
	if len(path) == 0 {
		return false
	}
	if slices.Contains(profileOverlayDeniedRoots, path[0]) {
		return true
	}
	for _, deniedPath := range profileOverlayDeniedPaths {
		if len(path) >= len(deniedPath) && slices.Equal(path[:len(deniedPath)], deniedPath) {
			return true
		}
	}
	return false
}

func profileOverlayDeniedGuidance() string {
	paths := slices.Clone(profileOverlayDeniedRoots)
	for _, path := range profileOverlayDeniedPaths {
		paths = append(paths, strings.Join(path, "."))
	}
	return strings.Join(paths, ", ")
}
