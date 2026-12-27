package config

import (
	"context"
	"fmt"
	"strings"
)

type preloadedDotEnvState struct {
	present   bool
	cacheable bool
	state     cachedFileState
}

// loadDotEnvLookupContext reads the workspace .env file and honors the caller's context.
//
// The read is I/O, so the caller's context owns it: a canceled caller stops before the file
// is touched instead of parsing a document nobody asked for. The context-free
// loadDotEnvLookup stays the compatibility entry point for the callers that own no context.
func loadDotEnvLookupContext(ctx context.Context, workspaceRoot string) (envLookup, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return nil, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("load .env file: %w", err)
	}
	return loadDotEnvLookup(workspaceRoot)
}

func loadWithHomeCached(
	ctx context.Context,
	homePaths HomePaths,
	workspaceRoot string,
	options loadOptions,
	preloadedLookup envLookup,
	hasPreloadedLookup bool,
	preloadedDotEnv preloadedDotEnvState,
) (Config, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmedProfile := strings.TrimSpace(options.profileName)
	canCache := options.windowManagerWarning == nil
	cacheKey := configLoadCacheKey{
		homePaths:                   homePaths,
		workspaceRoot:               workspaceRoot,
		profileName:                 trimmedProfile,
		skipWorkspaceOverlayFiles:   options.skipWorkspaceOverlayFiles,
		skipValidate:                options.skipValidate,
		skipDotEnv:                  options.skipDotEnv,
		allowPendingProviderDefault: options.allowPendingProviderDefault,
	}
	if canCache {
		if cached, ok := defaultConfigLoadCache.getWithContext(ctx, &cacheKey); ok {
			return cached, nil
		}
	}

	files, cacheable, procLookup, recorder := prepareCachedLoad(
		ctx,
		homePaths,
		workspaceRoot,
		trimmedProfile,
		options,
		canCache,
		preloadedDotEnv,
	)

	lookup, err := resolveCachedEnvLookup(
		ctx,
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
		ctx,
		homePaths,
		workspaceRoot,
		trimmedProfile,
		options.skipWorkspaceOverlayFiles,
		options.skipValidate,
		options.allowPendingProviderDefault,
		procLookup,
		lookup,
		options.windowManagerWarning,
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

// prepareCachedLoad captures the tracked files of one cached load and the environment lookup
// the load records. The recorder is only installed when the load can be cached, so an
// uncacheable load keeps the plain process lookup.
func prepareCachedLoad(
	ctx context.Context,
	homePaths HomePaths,
	workspaceRoot string,
	trimmedProfile string,
	options loadOptions,
	canCache bool,
	preloadedDotEnv preloadedDotEnvState,
) ([]cachedFileState, bool, envLookup, *envRecorder) {
	var (
		files     []cachedFileState
		cacheable bool
	)
	if canCache {
		files, cacheable = captureConfigLoadFiles(
			ctx,
			homePaths,
			workspaceRoot,
			trimmedProfile,
			options.skipWorkspaceOverlayFiles,
			options.skipDotEnv,
			preloadedDotEnv,
		)
	}
	procLookup := processEnvLookup
	if !cacheable {
		return files, cacheable, procLookup, nil
	}
	recorder := newEnvRecorder()
	return files, cacheable, recorder.lookup, recorder
}

func resolveCachedEnvLookup(
	ctx context.Context,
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
		dotenvLookup, err := loadDotEnvLookupContext(ctx, workspaceRoot)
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
