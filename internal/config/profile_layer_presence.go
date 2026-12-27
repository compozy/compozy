package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// ProfileLayerDirectory returns the directory that owns one profile's config layer.
//
// The layer lives in the profile's directory, so the directory is what a rename moves and
// what a create makes. A caller that needs to know whether a profile owns a layer yet reads
// this path instead of assuming one.
func ProfileLayerDirectory(home HomePaths, profileName string) string {
	return filepath.Join(home.ProfilesDir, strings.TrimSpace(profileName))
}

// ProfileLayerPresent reports whether one profile's config layer directory exists.
//
// A profile that owns no directory has no layer to apply: a rename that has not moved the
// directory yet, or a create that has not made it. A read in that window sees an empty
// layer that only looks final, so it must not keep that view — otherwise the global layer
// keeps serving after the profile's own layer lands.
//
// An empty profile name owns no layer, and the caller decides what that means for its
// own scope.
//
// The stat is I/O, so the caller's context owns it: a canceled caller stops before the
// filesystem is touched.
func ProfileLayerPresent(ctx context.Context, home HomePaths, profileName string) bool {
	trimmed := strings.TrimSpace(profileName)
	if trimmed == "" {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return false
	}
	info, err := os.Stat(ProfileLayerDirectory(home, trimmed))
	if err != nil {
		return false
	}
	return info.IsDir()
}

// ProfileLayerDirectoryPresent reports whether one explicit profile layer directory exists.
//
// A caller that resolves the layer itself — a rename that failed after the database
// carried the new name leaves the layer under the previous directory — checks the
// directory it actually resolved instead of a name that no longer points at it.
//
// The stat is I/O, so the caller's context owns it: a canceled caller stops before the
// filesystem is touched.
func ProfileLayerDirectoryPresent(ctx context.Context, dir string) bool {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return false
	}
	info, err := os.Stat(trimmed)
	if err != nil {
		return false
	}
	return info.IsDir()
}
