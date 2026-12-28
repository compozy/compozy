package config

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Invariant: a profile's config layer lives in the profile's directory. A rename updates the
// database name before it moves that directory, so a read in that window sees a missing
// directory and produces the global-only view — which is indistinguishable from a profile
// that declares nothing. Caching that view would keep serving the global settings after the
// rename completed, so the load must stay uncacheable. Owner: config loader; canonical suite:
// profile layer cache.
func TestConfigLoadDoesNotCacheMissingProfileLayer(t *testing.T) {
	t.Parallel()

	t.Run("Should not store a cache entry for a missing profile layer", func(t *testing.T) {
		t.Parallel()

		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		writeConfigFixture(t, homePaths.ConfigFile, "[defaults]\nagent = \"global-v1\"\n")

		// The profile directory does not exist yet: the read resolves the global layer alone.
		cfg, err := LoadForHome(homePaths, WithProfile("expansion"))
		if err != nil {
			t.Fatalf("LoadForHome(missing profile layer) error = %v", err)
		}
		if cfg.Defaults.Agent != "global-v1" {
			t.Fatalf("agent = %q, want the global layer while the profile directory is absent", cfg.Defaults.Agent)
		}

		// The capture decision under test: captureConfigLoadFiles refuses to capture the
		// profile layer of a profile whose directory is absent, so no entry may exist for
		// that cache key. The returned value alone cannot prove it — the map is the only
		// witness, and the map is read under the cache lock because the suite runs in
		// parallel.
		key := configLoadCacheKey{homePaths: homePaths, profileName: "expansion"}
		defaultConfigLoadCache.mu.RLock()
		_, stored := defaultConfigLoadCache.entries[key]
		defaultConfigLoadCache.mu.RUnlock()
		if stored {
			t.Fatal("the missing profile layer was cached: the uncacheable load window is not enforced")
		}
	})

	t.Run("Should resolve the profile layer after the rename completes", func(t *testing.T) {
		t.Parallel()

		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		writeConfigFixture(t, homePaths.ConfigFile, "[defaults]\nagent = \"global-v1\"\n")

		// The profile directory does not exist yet: the read resolves the global layer alone.
		if _, err := LoadForHome(homePaths, WithProfile("expansion")); err != nil {
			t.Fatalf("LoadForHome(missing profile layer) error = %v", err)
		}

		// The rename completes and the directory carries the profile's layer.
		profileDir := filepath.Join(homePaths.ProfilesDir, "expansion")
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			t.Fatalf("MkdirAll(%q) error = %v", profileDir, err)
		}
		writeConfigFixture(t, filepath.Join(profileDir, ConfigName), "[defaults]\nagent = \"profile-v1\"\n")

		// The next read must resolve the profile's layer instead of reusing the cached view.
		after, err := LoadForHome(homePaths, WithProfile("expansion"))
		if err != nil {
			t.Fatalf("LoadForHome(after the rename) error = %v", err)
		}
		if after.Defaults.Agent != "profile-v1" {
			t.Fatalf(
				"agent = %q, want the profile layer: the missing-directory view stayed cached",
				after.Defaults.Agent,
			)
		}
	})
}

// Invariant: a profile that owns its directory keeps its cached view, so the cache still
// serves the profile's layer without rereading it. The missing-directory rule must not
// disable caching for every profile. Owner: config loader; canonical suite: profile layer
// cache.
func TestConfigLoadCachesPresentProfileLayer(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the cached view of a present profile layer", func(t *testing.T) {
		t.Parallel()

		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		writeConfigFixture(t, homePaths.ConfigFile, "[defaults]\nagent = \"global-v1\"\n")
		profileDir := filepath.Join(homePaths.ProfilesDir, "expansion")
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			t.Fatalf("MkdirAll(%q) error = %v", profileDir, err)
		}
		writeConfigFixture(t, filepath.Join(profileDir, ConfigName), "[defaults]\nagent = \"profile-v1\"\n")

		cfg, err := LoadForHome(homePaths, WithProfile("expansion"))
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if cfg.Defaults.Agent != "profile-v1" {
			t.Fatalf("agent = %q, want the profile layer", cfg.Defaults.Agent)
		}

		key := configLoadCacheKey{homePaths: homePaths, profileName: "expansion"}
		if _, ok := defaultConfigLoadCache.getWithContext(context.Background(), &key); !ok {
			t.Fatal("the present profile layer was not cached: the missing-directory rule is too broad")
		}
	})
}

// Invariant: the cached view of a profile whose directory disappears must not be served.
// The directory is the profile's layer, so a layer that is gone has no view to serve. Owner:
// config loader; canonical suite: profile layer cache.
func TestConfigLoadDoesNotServeProfileLayerAfterDirectoryDisappears(t *testing.T) {
	t.Parallel()

	t.Run("Should not serve the cached view of a removed profile directory", func(t *testing.T) {
		t.Parallel()

		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		writeConfigFixture(t, homePaths.ConfigFile, "[defaults]\nagent = \"global-v1\"\n")
		profileDir := filepath.Join(homePaths.ProfilesDir, "expansion")
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			t.Fatalf("MkdirAll(%q) error = %v", profileDir, err)
		}
		writeConfigFixture(t, filepath.Join(profileDir, ConfigName), "[defaults]\nagent = \"profile-v1\"\n")

		if _, err := LoadForHome(homePaths, WithProfile("expansion")); err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if err := os.RemoveAll(profileDir); err != nil {
			t.Fatalf("RemoveAll(%q) error = %v", profileDir, err)
		}

		cfg, err := LoadForHome(homePaths, WithProfile("expansion"))
		if err != nil {
			t.Fatalf("LoadForHome(after the directory disappeared) error = %v", err)
		}
		if cfg.Defaults.Agent != "global-v1" {
			t.Fatalf(
				"agent = %q, want the global layer: the removed profile layer was still served",
				cfg.Defaults.Agent,
			)
		}

		// The serving decision under test: the cache must not serve the entry of a profile
		// whose directory is gone. The returned value alone cannot prove it — the miss is
		// the only witness.
		key := configLoadCacheKey{homePaths: homePaths, profileName: "expansion"}
		if _, ok := defaultConfigLoadCache.getWithContext(context.Background(), &key); ok {
			t.Fatal("the cached view of the removed profile directory was served")
		}
	})
}

// Invariant: an empty profile directory still owns a layer, so its cached view is a real
// view — but once the directory is gone there is nothing left to serve, and the tracked
// files of an empty layer cannot witness that on their own. Owner: config loader; canonical
// suite: profile layer cache.
func TestConfigLoadDoesNotServeEmptyProfileLayerAfterDirectoryDisappears(t *testing.T) {
	t.Parallel()

	t.Run("Should not serve the cached view of a removed empty profile directory", func(t *testing.T) {
		t.Parallel()

		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		writeConfigFixture(t, homePaths.ConfigFile, "[defaults]\nagent = \"global-v1\"\n")
		profileDir := filepath.Join(homePaths.ProfilesDir, "expansion")
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			t.Fatalf("MkdirAll(%q) error = %v", profileDir, err)
		}

		// The directory carries no config file, so the tracked files stay absent: the
		// serving decision is the only thing that can reject the entry.
		if _, err := LoadForHome(homePaths, WithProfile("expansion")); err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		key := configLoadCacheKey{homePaths: homePaths, profileName: "expansion"}
		if _, ok := defaultConfigLoadCache.getWithContext(context.Background(), &key); !ok {
			t.Fatal("the empty profile layer was not cached: the present-directory rule is too narrow")
		}

		if err := os.RemoveAll(profileDir); err != nil {
			t.Fatalf("RemoveAll(%q) error = %v", profileDir, err)
		}

		if _, ok := defaultConfigLoadCache.getWithContext(context.Background(), &key); ok {
			t.Fatal("the cached view of the removed empty profile directory was served")
		}
	})
}

// writeConfigFixture writes one config file, creating its directory.
func writeConfigFixture(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}
