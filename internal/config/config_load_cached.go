package config

import (
	"context"
	"strings"
)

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
