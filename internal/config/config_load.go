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
		dotenvLookup, err := loadDotEnvLookup(workspaceRoot)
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
func LoadForHome(homePaths HomePaths, opts ...LoadOption) (Config, error) {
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

	return loadWithHomeCached(homePaths, workspaceRoot, options, nil, false, preloadedDotEnvState{})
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

type preloadedDotEnvState struct {
	present   bool
	cacheable bool
	state     cachedFileState
}

func loadWithHomeCached(
	homePaths HomePaths,
	workspaceRoot string,
	options loadOptions,
	preloadedLookup envLookup,
	hasPreloadedLookup bool,
	preloadedDotEnv preloadedDotEnvState,
) (Config, error) {
	trimmedProfile := strings.TrimSpace(options.profileName)
	canCache := options.windowManagerWarning == nil
	cacheKey := configLoadCacheKey{
		homePaths:                 homePaths,
		workspaceRoot:             workspaceRoot,
		profileName:               trimmedProfile,
		skipWorkspaceOverlayFiles: options.skipWorkspaceOverlayFiles,
		skipValidate:              options.skipValidate,
		skipDotEnv:                options.skipDotEnv,
	}
	if canCache {
		if cached, ok := defaultConfigLoadCache.get(cacheKey); ok {
			return cached, nil
		}
	}

	var (
		files     []cachedFileState
		recorder  *envRecorder
		cacheable bool
	)
	if canCache {
		files, cacheable = captureConfigLoadFiles(
			homePaths,
			workspaceRoot,
			trimmedProfile,
			options.skipWorkspaceOverlayFiles,
			options.skipDotEnv,
			preloadedDotEnv,
		)
	}
	procLookup := processEnvLookup
	if cacheable {
		recorder = newEnvRecorder()
		procLookup = recorder.lookup
	}

	lookup, err := resolveCachedEnvLookup(
		workspaceRoot,
		options.skipDotEnv,
		preloadedLookup,
		hasPreloadedLookup,
		cacheable,
		procLookup,
	)
	if err != nil {
		return Config{}, err
	}

	cfg, err := loadWithHomeTracked(
		context.Background(),
		homePaths,
		workspaceRoot,
		trimmedProfile,
		options.skipWorkspaceOverlayFiles,
		options.skipValidate,
		procLookup,
		lookup,
		options.windowManagerWarning,
		&cacheable,
	)
	if err != nil {
		return Config{}, err
	}
	if cacheable && recorder != nil && allCachedFilesMatch(files) {
		defaultConfigLoadCache.put(cacheKey, files, recorder.snapshot(), &cfg)
	}
	return cfg, nil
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
		dotenvLookup, err := loadDotEnvLookup(workspaceRoot)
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
		processEnvLookup,
		lookup,
		options.windowManagerWarning,
		nil,
	)
}

func resolveCachedEnvLookup(
	workspaceRoot string,
	skipDotEnv bool,
	preloadedLookup envLookup,
	hasPreloadedLookup bool,
	cacheable bool,
	procLookup envLookup,
) (envLookup, error) {
	if !hasPreloadedLookup {
		if skipDotEnv {
			return procLookup, nil
		}
		dotenvLookup, err := loadDotEnvLookup(workspaceRoot)
		if err != nil {
			return nil, err
		}
		return layeredEnvLookup(procLookup, dotenvLookup), nil
	}
	if !cacheable {
		return preloadedLookup, nil
	}
	// Record process env lookups performed through preloadedLookup (from Load).
	return func(key string) (string, bool) {
		if value, ok := procLookup(key); ok {
			return value, true
		}
		return preloadedLookup(key)
	}, nil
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
			return Config{}, fmt.Errorf("validate config: %w", err)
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
