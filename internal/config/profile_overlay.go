package config

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

const profileConfigKeyDeniedCode = "profile_config_key_denied"

var profileOverlayDeniedRoots = []string{
	"http", daemonConfigKey, "log", "database", toolSurfaceShellKey, desktopConfigKey,
	toolSurfaceMarketplaceKey, observabilityConfigKey, vaultConfigKey, "credentials", ProviderUsageConfigKey,
	ProviderAdaptersConfigKey, "client",
}

var profileOverlayDeniedPaths = [][]string{
	{"window_manager", "global_shortcuts"},
	{"terminal", "max_per_daemon"},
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
	remotePushSegments,
}

// ApplyProfileLayer layers one active profile's config and MCP sidecar declarations onto an
// already-loaded daemon config snapshot, then normalizes paths. It never rereads the global
// config file, so a caller rebuilding a read view cannot pick up pending global writes.
//
// The caller's context owns the read: the layer stops at the next boundary once the context
// is canceled, and a canceled read never reports success.
func ApplyProfileLayer(ctx context.Context, home HomePaths, profileName string, cfg *Config) error {
	if cfg == nil {
		return errors.New("config: destination config is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("validate profile name: %w", err)
	}
	if err := ValidateResourceProfileName(profileName); err != nil {
		return fmt.Errorf("validate profile name: %w", err)
	}
	return applyProfileLayerOverlay(
		ctx,
		profileConfigFile(home, profileName),
		profileMCPJSONFile(home, profileName),
		cfg,
	)
}

// ProfileLayerResult reports what one profile layer read produced.
type ProfileLayerResult struct {
	// Present is true when the profile's layer directory exists.
	Present bool
}

// ApplyProfileLayerWithPresence layers one active profile's config layer onto the supplied
// config and reports whether the profile's layer directory exists.
//
// The presence is read BEFORE the overlay is applied, so a directory that vanishes between
// the two reads is reported as missing instead of leaving an empty layer that only looks
// final. A caller that owns the layer's location decides what a missing directory means:
// the profile owns no layer, or the layer moved away from the name it was read under.
func ApplyProfileLayerWithPresence(
	ctx context.Context,
	home HomePaths,
	profileName string,
	cfg *Config,
) (ProfileLayerResult, error) {
	result := ProfileLayerResult{}
	if ctx == nil {
		ctx = context.Background()
	}
	if trimmed := strings.TrimSpace(profileName); trimmed != "" {
		result.Present = ProfileLayerPresent(ctx, home, trimmed)
	}
	if err := ApplyProfileLayer(ctx, home, profileName, cfg); err != nil {
		return result, err
	}
	return result, nil
}

// ApplyProfileLayerFromDirectory layers the config and MCP sidecar declarations that one
// explicit profile layer directory carries onto the supplied config.
//
// A caller that knows where the layer actually lives reads it through this function. A
// rename that failed after the database carried the new name leaves the layer under the
// previous directory, and that directory is the only place the profile's overrides still
// exist.
//
// The directory must exist: a missing directory means the layer is not there, and an empty
// overlay would silently drop the profile's overrides instead of reporting the loss.
func ApplyProfileLayerFromDirectory(ctx context.Context, dir string, cfg *Config) error {
	if cfg == nil {
		return errors.New("config: destination config is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return errors.New("config: profile layer directory is required")
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("load profile config overlay: %w", err)
	}
	if !ProfileLayerDirectoryPresent(ctx, trimmed) {
		return fmt.Errorf(
			"load profile config overlay: profile layer directory %q does not exist",
			trimmed,
		)
	}
	return applyProfileLayerOverlay(
		ctx,
		filepath.Join(trimmed, ConfigName),
		filepath.Join(trimmed, MCPJSONName),
		cfg,
	)
}

// applyProfileLayerOverlay applies one profile layer's config file and MCP sidecar onto the
// supplied config, then normalizes the paths the overlay carried.
//
// The caller's context owns the read: every stage stops at the next boundary once the
// context is canceled, and a canceled read never reports success.
func applyProfileLayerOverlay(ctx context.Context, configPath, mcpPath string, cfg *Config) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("load profile config overlay: %w", err)
	}
	if err := applyProfileConfigOverlayFile(configPath, cfg, RoleFieldSourceProfile); err != nil {
		return fmt.Errorf("load profile config overlay: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("load profile MCP sidecar: %w", err)
	}
	if err := ApplyConfigMCPSidecarFile(mcpPath, cfg); err != nil {
		return fmt.Errorf("load profile MCP sidecar: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("normalize profile config paths: %w", err)
	}
	if err := normalizeConfigPaths(cfg); err != nil {
		return fmt.Errorf("normalize profile config paths: %w", err)
	}
	// The last checkpoint: a read canceled while it ran must not report success.
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("load profile config: %w", err)
	}
	return nil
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
	if key := overlay.Browser.globalKey(); key != "" {
		denied := profileOverlayPathError([]string{browserConfigKey, key})
		return configOverlay{}, fmt.Errorf("profile config %q: %w", source, denied)
	}
	// An inline table such as session = { spawn = { ... } } passes the path check above.
	if overlay.Session.Spawn != (sessionSpawnOverlay{}) {
		denied := profileOverlayPathError(sessionSpawnSegments)
		return configOverlay{}, fmt.Errorf("profile config %q: %w", source, denied)
	}
	if overlay.Remote.Push.Enabled != nil || overlay.Remote.Push.Preview != nil {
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
