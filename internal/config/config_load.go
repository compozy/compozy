package config

import (
	"context"
	"errors"
	"fmt"

	"os"
	"strings"
)

type loadOptions struct {
	windowManagerWarning        func(string, bool)
	workspaceRoot               string
	profileName                 string
	skipDotEnv                  bool
	skipValidate                bool
	skipWorkspaceOverlayFiles   bool
	allowPendingProviderDefault bool
}

type envLookup func(string) (string, bool)

func processEnvLookup(key string) (string, bool) {
	return os.LookupEnv(key)
}

func layeredEnvLookup(primary envLookup, fallback envLookup) envLookup {
	return func(key string) (string, bool) {
		if primary != nil {
			if value, ok := primary(key); ok {
				return value, true
			}
		}
		if fallback != nil {
			return fallback(key)
		}
		return "", false
	}
}

// LoadOption customizes configuration loading.
type LoadOption func(*loadOptions)

// WithWorkspaceRoot loads the optional workspace overlay from `<root>/.compozy/config.toml`.
// When omitted, Load applies only the built-in defaults and the global Compozy home config.
func WithWorkspaceRoot(root string) LoadOption {
	return func(opts *loadOptions) {
		opts.workspaceRoot = root
	}
}

// WithProfile loads the personal and workspace layers bound to one active profile name.
func WithProfile(name string) LoadOption {
	return func(opts *loadOptions) {
		opts.profileName = name
	}
}

// WithoutWorkspaceOverlayFiles keeps workspace environment lookup while omitting workspace config files.
func WithoutWorkspaceOverlayFiles() LoadOption {
	return func(opts *loadOptions) {
		opts.skipWorkspaceOverlayFiles = true
	}
}

func withoutDotEnv() LoadOption {
	return func(opts *loadOptions) {
		opts.skipDotEnv = true
	}
}

func withoutValidation() LoadOption {
	return func(opts *loadOptions) {
		opts.skipValidate = true
	}
}

// WithPendingProviderDefault keeps a configuration whose default provider is disabled. The
// combination only validates once a restart applies the defaults.provider change that owns
// it, so a reader that must see the pending state loads it instead of failing.
func WithPendingProviderDefault() LoadOption {
	return func(opts *loadOptions) {
		opts.allowPendingProviderDefault = true
	}
}

// Load reads defaults, global config, optional profile layers, and the optional workspace overlay.
// Workspace overlays are loaded only when WithWorkspaceRoot supplies an explicit root.
//
// The entry point predates the context-aware loaders and carries no context of its own, so it
// is the compatibility boundary that owns the context of this read. A caller that owns a
// request must use LoadForHomeContext instead.
func Load(opts ...LoadOption) (Config, error) {
	options := loadOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	ctx := context.Background()
	workspaceRoot, err := resolveWorkspaceRoot(options.workspaceRoot)
	if err != nil {
		return Config{}, err
	}

	lookup := processEnvLookup
	var preloadedDotEnv preloadedDotEnvState
	if !options.skipDotEnv {
		if strings.TrimSpace(workspaceRoot) != "" {
			state, ok := captureRegularFileState(WorkspaceDotEnvFile(workspaceRoot))
			preloadedDotEnv = preloadedDotEnvState{
				present:   true,
				cacheable: ok,
				state:     state,
			}
		}
		dotenvLookup, err := loadDotEnvLookupContext(ctx, workspaceRoot)
		if err != nil {
			return Config{}, err
		}
		if preloadedDotEnv.present && preloadedDotEnv.cacheable && !preloadedDotEnv.state.matches() {
			preloadedDotEnv.cacheable = false
		}
		lookup = layeredEnvLookup(processEnvLookup, dotenvLookup)
	}

	homePaths, err := resolveHomePaths(lookup)
	if err != nil {
		return Config{}, err
	}

	return loadWithHomeCached(
		ctx,
		homePaths,
		workspaceRoot,
		options,
		lookup,
		true,
		preloadedDotEnv,
	)
}

// LoadForHome reads defaults, global config, optional profile layers, and the optional workspace
// overlay using the supplied Compozy home layout instead of the ambient process home.
//
// The entry point predates the context-aware loaders and carries no context of its own, so it
// is the compatibility boundary that owns the context of this read. A caller that owns a
// request must use LoadForHomeContext instead.
func LoadForHome(homePaths HomePaths, opts ...LoadOption) (Config, error) {
	options := loadOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	ctx := context.Background()
	workspaceRoot, err := resolveWorkspaceRoot(options.workspaceRoot)
	if err != nil {
		return Config{}, err
	}

	return loadWithHomeCached(ctx, homePaths, workspaceRoot, options, nil, false, preloadedDotEnvState{})
}

// LoadForHomeContext reads the same layers as LoadForHome and honors the caller's context while
// it loads them. A caller that owns a request must use this variant so a canceled request stops
// the file reads instead of running them to completion.
//
// The load never serves a cached snapshot: the request owns its lifetime, so it reads the layers
// it asked for and stops at the next boundary once its context is canceled.
func LoadForHomeContext(ctx context.Context, homePaths HomePaths, opts ...LoadOption) (Config, error) {
	options := loadOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}

	workspaceRoot, err := resolveWorkspaceRoot(options.workspaceRoot)
	if err != nil {
		return Config{}, err
	}

	if err := ctx.Err(); err != nil {
		return Config{}, fmt.Errorf("load global config: %w", err)
	}

	return loadWithHomeContext(ctx, homePaths, workspaceRoot, options)
}

// loadWithHomeContext loads the layers for a caller that owns a request. It never consults the
// load cache: a canceled request must stop at the next layer boundary instead of receiving a
// snapshot it never asked for.
func loadWithHomeContext(
	ctx context.Context,
	homePaths HomePaths,
	workspaceRoot string,
	options loadOptions,
) (Config, error) {
	lookup := processEnvLookup
	if !options.skipDotEnv {
		dotenvLookup, err := loadDotEnvLookupContext(ctx, workspaceRoot)
		if err != nil {
			return Config{}, err
		}
		lookup = layeredEnvLookup(processEnvLookup, dotenvLookup)
	}

	return loadWithHomeTracked(
		ctx,
		homePaths,
		workspaceRoot,
		strings.TrimSpace(options.profileName),
		options.skipWorkspaceOverlayFiles,
		options.skipValidate,
		options.allowPendingProviderDefault,
		processEnvLookup,
		lookup,
		options.windowManagerWarning,
		nil,
	)
}

func loadWithHome(
	ctx context.Context,
	homePaths HomePaths,
	workspaceRoot string,
	profileName string,
	skipWorkspaceOverlayFiles bool,
	skipValidate bool,
	lookup envLookup,
	warning func(string, bool),
) (Config, error) {
	return loadWithHomeTracked(
		ctx,
		homePaths,
		workspaceRoot,
		profileName,
		skipWorkspaceOverlayFiles,
		skipValidate,
		false,
		processEnvLookup,
		lookup,
		warning,
		nil,
	)
}

func loadWithHomeTracked(
	ctx context.Context,
	homePaths HomePaths,
	workspaceRoot string,
	profileName string,
	skipWorkspaceOverlayFiles bool,
	skipValidate bool,
	allowPendingProviderDefault bool,
	procLookup envLookup,
	lookup envLookup,
	warning func(string, bool),
	cacheable *bool,
) (Config, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := DefaultWithHome(homePaths)
	cfg.WindowManager.retiredKeyWarning = windowManagerWarningOnce(warning)
	// The daemon applies the same layer at boot, so config inspection reports what it exports with. Process
	// environment only: OTel export is operator policy, never set from a workspace .env file.
	ApplyOTelEnvironment(&cfg, func(key string) string {
		value, _ := procLookup(key)
		return value
	})
	if err := applyConfigLayers(
		ctx,
		&cfg,
		homePaths,
		workspaceRoot,
		profileName,
		skipWorkspaceOverlayFiles,
		cacheable,
	); err != nil {
		return Config{}, err
	}
	if err := normalizeConfigPaths(&cfg); err != nil {
		return Config{}, err
	}
	ApplyMarketplaceCatalogEnvironment(&cfg, func(key string) string {
		value, _ := lookup(key)
		return value
	})

	if !skipValidate {
		if err := cfg.validateWithEnv(lookup); err != nil {
			defaultDisableErr, isDefaultDisable := errors.AsType[*ProviderDefaultDisableError](err)
			if !allowPendingProviderDefault || !isDefaultDisable || defaultDisableErr.PendingDefault {
				return Config{}, fmt.Errorf("validate config: %w", err)
			}
			// The default provider is disabled while another provider waits to become the
			// default. The combination only validates after the restart that applies it,
			// so the reader keeps the pending state instead of failing.
		}
	}

	// The last checkpoint: a load that was canceled while it ran must not report success.
	if err := ctx.Err(); err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}

	return cfg, nil
}

// applyConfigLayers overlays the global, profile, workspace and workspace-profile layers onto cfg.
// It checks the caller's context before every layer, so a canceled request stops at the next
// boundary instead of running the remaining reads to completion.
func applyConfigLayers(
	ctx context.Context,
	cfg *Config,
	homePaths HomePaths,
	workspaceRoot string,
	profileName string,
	skipWorkspaceOverlayFiles bool,
	cacheable *bool,
) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("load global config: %w", err)
	}
	if err := applyGlobalConfigOverlayFileTracked(homePaths.ConfigFile, cfg, cacheable); err != nil {
		return fmt.Errorf("load global config: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("load global MCP JSON: %w", err)
	}
	if err := ApplyConfigMCPSidecarFile(globalMCPJSONFile(homePaths), cfg); err != nil {
		return fmt.Errorf("load global MCP JSON: %w", err)
	}
	profileName = strings.TrimSpace(profileName)
	if profileName != "" {
		if err := ValidateResourceProfileName(profileName); err != nil {
			return fmt.Errorf("load profile config: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("load profile config: %w", err)
		}
		if err := applyProfileConfigOverlayFileTracked(
			profileConfigFile(homePaths, profileName),
			cfg,
			RoleFieldSourceProfile,
			cacheable,
		); err != nil {
			return fmt.Errorf("load profile config: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("load profile MCP JSON: %w", err)
		}
		if err := ApplyConfigMCPSidecarFile(profileMCPJSONFile(homePaths, profileName), cfg); err != nil {
			return fmt.Errorf("load profile MCP JSON: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("load workspace config: %w", err)
	}
	if skipWorkspaceOverlayFiles || !hasDistinctWorkspaceOverlay(homePaths, workspaceRoot) {
		return nil
	}
	return applyWorkspaceConfigLayers(ctx, cfg, workspaceRoot, profileName, cacheable)
}

// applyWorkspaceConfigLayers overlays the workspace and workspace-profile layers onto cfg, checking
// the caller's context before every layer. The workspace-profile overlay needs its own checkpoint:
// it is read after the workspace MCP sidecar, and a malformed overlay would otherwise turn a
// cancellation into a parse error.
func applyWorkspaceConfigLayers(
	ctx context.Context,
	cfg *Config,
	workspaceRoot string,
	profileName string,
	cacheable *bool,
) error {
	if err := applyWorkspaceConfigOverlayFileTracked(
		workspaceConfigFile(workspaceRoot),
		cfg,
		cacheable,
	); err != nil {
		return fmt.Errorf("load workspace config: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("load workspace MCP JSON: %w", err)
	}
	if err := ApplyConfigMCPSidecarFile(workspaceMCPJSONFile(workspaceRoot), cfg); err != nil {
		return fmt.Errorf("load workspace MCP JSON: %w", err)
	}
	if strings.TrimSpace(profileName) == "" {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("load workspace profile config: %w", err)
	}
	if err := applyProfileConfigOverlayFileTracked(
		workspaceProfileConfigFile(workspaceRoot, profileName),
		cfg,
		RoleFieldSourceWorkspaceProfile,
		cacheable,
	); err != nil {
		return fmt.Errorf("load workspace profile config: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("load workspace profile MCP JSON: %w", err)
	}
	if err := ApplyConfigMCPSidecarFile(
		workspaceProfileMCPJSONFile(workspaceRoot, profileName),
		cfg,
	); err != nil {
		return fmt.Errorf("load workspace profile MCP JSON: %w", err)
	}
	return nil
}

func windowManagerWarningOnce(warning func(string, bool)) func(string, bool) {
	if warning == nil {
		return nil
	}
	seen := make(map[string]bool)
	return func(key string, translated bool) {
		if seen[key] {
			return
		}
		seen[key] = true
		warning(key, translated)
	}
}
