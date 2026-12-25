package config

import (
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
	warning := options.windowManagerWarning
	cacheKey := configLoadCacheKey{
		homePaths:                 homePaths,
		workspaceRoot:             workspaceRoot,
		profileName:               trimmedProfile,
		skipWorkspaceOverlayFiles: options.skipWorkspaceOverlayFiles,
		skipValidate:              options.skipValidate,
		skipDotEnv:                options.skipDotEnv,
		warningSink:               warning != nil,
	}
	if cached, ok := defaultConfigLoadCache.get(&cacheKey); ok {
		cached.WindowManager.retiredKeyWarning = windowManagerWarningOnce(warning)
		return cached, nil
	}

	files, cacheable := captureConfigLoadFiles(
		homePaths,
		workspaceRoot,
		trimmedProfile,
		options.skipWorkspaceOverlayFiles,
		options.skipDotEnv,
		preloadedDotEnv,
	)
	if warning != nil {
		// A load that warned must run again, so that each caller receives its warnings.
		warning = func(key string, translated bool) {
			cacheable = false
			options.windowManagerWarning(key, translated)
		}
	}
	var recorder *envRecorder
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
		homePaths,
		workspaceRoot,
		trimmedProfile,
		options.skipWorkspaceOverlayFiles,
		options.skipValidate,
		procLookup,
		lookup,
		warning,
		&cacheable,
	)
	if err != nil {
		return Config{}, err
	}
	if cacheable && recorder != nil && allCachedFilesMatch(files) {
		defaultConfigLoadCache.put(&cacheKey, files, recorder.snapshot(), &cfg)
	}
	return cfg, nil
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
	homePaths HomePaths,
	workspaceRoot string,
	profileName string,
	skipWorkspaceOverlayFiles bool,
	skipValidate bool,
	lookup envLookup,
	warning func(string, bool),
) (Config, error) {
	return loadWithHomeTracked(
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
	cfg := DefaultWithHome(homePaths)
	cfg.WindowManager.retiredKeyWarning = windowManagerWarningOnce(warning)
	// The daemon applies the same layer at boot, so config inspection reports what it exports with. Process
	// environment only: OTel export is operator policy, never set from a workspace .env file.
	ApplyOTelEnvironment(&cfg, func(key string) string {
		value, _ := procLookup(key)
		return value
	})
	if err := applyGlobalConfigOverlayFileTracked(homePaths.ConfigFile, &cfg, cacheable); err != nil {
		return Config{}, fmt.Errorf("load global config: %w", err)
	}
	if err := ApplyConfigMCPSidecarFile(globalMCPJSONFile(homePaths), &cfg); err != nil {
		return Config{}, fmt.Errorf("load global MCP JSON: %w", err)
	}
	profileName = strings.TrimSpace(profileName)
	if profileName != "" {
		if err := ValidateResourceProfileName(profileName); err != nil {
			return Config{}, fmt.Errorf("load profile config: %w", err)
		}
		if err := applyProfileConfigOverlayFileTracked(
			profileConfigFile(homePaths, profileName),
			&cfg,
			RoleFieldSourceProfile,
			cacheable,
		); err != nil {
			return Config{}, fmt.Errorf("load profile config: %w", err)
		}
		if err := ApplyConfigMCPSidecarFile(profileMCPJSONFile(homePaths, profileName), &cfg); err != nil {
			return Config{}, fmt.Errorf("load profile MCP JSON: %w", err)
		}
	}
	if !skipWorkspaceOverlayFiles && hasDistinctWorkspaceOverlay(homePaths, workspaceRoot) {
		if err := applyWorkspaceOverlayLayersTracked(workspaceRoot, profileName, &cfg, cacheable); err != nil {
			return Config{}, err
		}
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

	return cfg, nil
}

func applyWorkspaceOverlayLayersTracked(
	workspaceRoot string,
	profileName string,
	cfg *Config,
	cacheable *bool,
) error {
	if err := applyWorkspaceConfigOverlayFileTracked(workspaceConfigFile(workspaceRoot), cfg, cacheable); err != nil {
		return fmt.Errorf("load workspace config: %w", err)
	}
	if err := ApplyConfigMCPSidecarFile(workspaceMCPJSONFile(workspaceRoot), cfg); err != nil {
		return fmt.Errorf("load workspace MCP JSON: %w", err)
	}
	if profileName == "" {
		return nil
	}
	if err := applyProfileConfigOverlayFileTracked(
		workspaceProfileConfigFile(workspaceRoot, profileName),
		cfg,
		RoleFieldSourceWorkspaceProfile,
		cacheable,
	); err != nil {
		return fmt.Errorf("load workspace profile config: %w", err)
	}
	if err := ApplyConfigMCPSidecarFile(workspaceProfileMCPJSONFile(workspaceRoot, profileName), cfg); err != nil {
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
