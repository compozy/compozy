package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const profileConfigKeyDeniedCode = "profile_config_key_denied"

var profileOverlayDeniedRoots = []string{
	"http",
	daemonConfigKey,
	"log",
	"database",
	toolSurfaceShellKey,
	desktopConfigKey,
	toolSurfaceMarketplaceKey,
	observabilityConfigKey,
	vaultConfigKey,
	"credentials",
	"provider_proxy",
	ProviderUsageConfigKey,
	ProviderAdaptersConfigKey,
	"client",
}

var profileOverlayDeniedPaths = [][]string{
	{"window_manager", "global_shortcuts"},
	{"terminal", "max_per_daemon"},
	{nativeAppsConfigKey},
	{browserConfigKey, "executable_path"},
	{browserConfigKey, "sandbox"},
	{browserConfigKey, "cookie_import_enabled"},
	{browserConfigKey, "vault_allowed_origins"},
	{browserConfigKey, remoteConfigKey},
	{browserConfigKey, "max_tabs_daemon"},
	{browserConfigKey, "max_browser_processes"},
	{browserConfigKey, browserRenderDensityKey},
	{browserConfigKey, browserStreamMaxFPSKey},
	toolSurfaceToolsClarifyTimeoutSegments,
	mcpStdioConfigSegments,
	mcpStatusProbeTimeoutSegments,
	mcpToolCallTimeoutSegments,
	sessionSpawnSegments,
	sessionMaxHopsSegments,
	remotePushSegments,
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
	overlay, err := loadConfigOverlayBytes(contents, source)
	if err != nil {
		return configOverlay{}, err
	}
	if overlay.NativeApps != nil {
		return configOverlay{}, profileOverlayPathError([]string{nativeAppsConfigKey})
	}
	if key := overlay.Browser.globalKey(); key != "" {
		denied := profileOverlayPathError([]string{browserConfigKey, key})
		return configOverlay{}, fmt.Errorf("profile config %q: %w", source, denied)
	}
	// Inline session tables can hide nested keys from the path check above.
	if overlay.Session.Messaging.MaxHops != nil {
		denied := profileOverlayPathError(sessionMaxHopsSegments)
		return configOverlay{}, fmt.Errorf("profile config %q: %w", source, denied)
	}
	if overlay.Session.Spawn != (sessionSpawnOverlay{}) {
		denied := profileOverlayPathError(sessionSpawnSegments)
		return configOverlay{}, fmt.Errorf("profile config %q: %w", source, denied)
	}
	if push := overlay.Remote.Push; push.Enabled != nil || push.Preview != nil || push.ReminderDelays != nil ||
		push.Notices != nil || push.QuietHours != nil {
		denied := profileOverlayPathError(remotePushSegments)
		return configOverlay{}, fmt.Errorf("profile config %q: %w", source, denied)
	}
	return overlay, nil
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
