package config

import (
	"context"
	"fmt"

	"os"
	"strings"
)

type loadOptions struct {
	windowManagerWarning      func(string, bool)
	workspaceRoot             string
	profileName               string
	skipDotEnv                bool
	skipValidate              bool
	skipWorkspaceOverlayFiles bool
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

// Load reads defaults, global config, optional profile layers, and the optional workspace overlay.
// Workspace overlays are loaded only when WithWorkspaceRoot supplies an explicit root.
func Load(opts ...LoadOption) (Config, error) {
	options := loadOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	workspaceRoot, err := resolveWorkspaceRoot(options.workspaceRoot)
	if err != nil {
		return Config{}, err
	}

	lookup := processEnvLookup
	if !options.skipDotEnv {
		dotenvLookup, err := loadDotEnvLookup(workspaceRoot)
		if err != nil {
			return Config{}, err
		}
		lookup = layeredEnvLookup(processEnvLookup, dotenvLookup)
	}

	homePaths, err := resolveHomePaths(lookup)
	if err != nil {
		return Config{}, err
	}

	return loadWithHome(
		context.Background(),
		homePaths,
		workspaceRoot,
		options.profileName,
		options.skipWorkspaceOverlayFiles,
		options.skipValidate,
		lookup,
		options.windowManagerWarning,
	)
}

// LoadForHome reads defaults, global config, optional profile layers, and the optional workspace
// overlay using the supplied Compozy home layout instead of the ambient process home.
func LoadForHome(homePaths HomePaths, opts ...LoadOption) (Config, error) {
	return LoadForHomeContext(context.Background(), homePaths, opts...)
}

// LoadForHomeContext reads the same layers as LoadForHome and honors the caller's context while
// it loads them. A caller that owns a request must use this variant so a canceled request stops
// the file reads instead of running them to completion.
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

	lookup := processEnvLookup
	if !options.skipDotEnv {
		dotenvLookup, err := loadDotEnvLookup(workspaceRoot)
		if err != nil {
			return Config{}, err
		}
		lookup = layeredEnvLookup(processEnvLookup, dotenvLookup)
	}

	if err := ctx.Err(); err != nil {
		return Config{}, fmt.Errorf("load global config: %w", err)
	}

	return loadWithHome(
		ctx,
		homePaths,
		workspaceRoot,
		options.profileName,
		options.skipWorkspaceOverlayFiles,
		options.skipValidate,
		lookup,
		options.windowManagerWarning,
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
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := DefaultWithHome(homePaths)
	cfg.WindowManager.retiredKeyWarning = windowManagerWarningOnce(warning)
	// The daemon applies the same layer at boot, so config inspection reports what it exports with. Process
	// environment only: OTel export is operator policy, never set from a workspace .env file.
	ApplyOTelEnvironment(&cfg, func(key string) string {
		value, _ := processEnvLookup(key)
		return value
	})
	if err := applyConfigLayers(
		ctx,
		&cfg,
		homePaths,
		workspaceRoot,
		profileName,
		skipWorkspaceOverlayFiles,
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
			return Config{}, fmt.Errorf("validate config: %w", err)
		}
	}

	// The last checkpoint: a load that was canceled while it ran must not report success.
	if err := ctx.Err(); err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}

	return cfg, nil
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
) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("load global config: %w", err)
	}
	if err := ApplyConfigOverlayFile(homePaths.ConfigFile, cfg); err != nil {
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
		if err := applyProfileConfigOverlayFile(
			profileConfigFile(homePaths, profileName),
			cfg,
			RoleFieldSourceProfile,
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
	return applyWorkspaceConfigLayers(ctx, cfg, workspaceRoot, profileName)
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
) error {
	if err := applyWorkspaceConfigOverlayFile(workspaceConfigFile(workspaceRoot), cfg); err != nil {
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
	if err := applyProfileConfigOverlayFile(
		workspaceProfileConfigFile(workspaceRoot, profileName),
		cfg,
		RoleFieldSourceWorkspaceProfile,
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
