package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Invariant: the profile layer is read on behalf of a request, so a canceled request must stop
// the read instead of completing it and reporting a layer nobody asked for. Owner: config
// profile overlay; canonical suite: profile layer context.
func TestApplyProfileLayerHonorsCancellation(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse a canceled context before reading the profile layer", func(t *testing.T) {
		t.Parallel()

		homePaths := configLoadTestHome(t)
		writeFile(t, profileConfigFile(homePaths, "pv1"), "[defaults]\nagent = \"profile-agent\"\n")
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		cfg := DefaultWithHome(homePaths)
		err := ApplyProfileLayer(ctx, homePaths, "pv1", &cfg)
		assertProfileLayerCanceled(t, err, "validate profile name")
	})

	t.Run("Should wrap the profile name validation failure with its operation", func(t *testing.T) {
		t.Parallel()

		homePaths := configLoadTestHome(t)
		cfg := DefaultWithHome(homePaths)
		err := ApplyProfileLayer(t.Context(), homePaths, "../escape", &cfg)
		if err == nil {
			t.Fatal("ApplyProfileLayer(invalid profile name) error = nil, want a validation failure")
		}
		if !strings.Contains(err.Error(), "validate profile name") {
			t.Fatalf(
				"ApplyProfileLayer(invalid profile name) error = %v, want the validate stage label",
				err,
			)
		}
		if !strings.Contains(err.Error(), "resource profile name") {
			t.Fatalf(
				"ApplyProfileLayer(invalid profile name) error = %v, want the wrapped validation cause",
				err,
			)
		}
	})

	t.Run("Should wrap the config overlay failure with its operation", func(t *testing.T) {
		t.Parallel()

		homePaths := configLoadTestHome(t)
		// A machine-only key is denied by the profile overlay, so the overlay read fails
		// without depending on a parser error.
		writeFile(t, profileConfigFile(homePaths, "pv1"), "[daemon]\nsocket = \"/tmp/compozy.sock\"\n")

		cfg := DefaultWithHome(homePaths)
		err := ApplyProfileLayer(t.Context(), homePaths, "pv1", &cfg)
		if err == nil {
			t.Fatal("ApplyProfileLayer(denied overlay key) error = nil, want an overlay failure")
		}
		if !strings.Contains(err.Error(), "load profile config overlay") {
			t.Fatalf(
				"ApplyProfileLayer(denied overlay key) error = %v, want the overlay stage label",
				err,
			)
		}
	})

	t.Run("Should wrap the MCP sidecar failure with its operation", func(t *testing.T) {
		t.Parallel()

		homePaths := configLoadTestHome(t)
		writeFile(t, profileMCPJSONFile(homePaths, "pv1"), "{\"mcpServers\": ")

		cfg := DefaultWithHome(homePaths)
		err := ApplyProfileLayer(t.Context(), homePaths, "pv1", &cfg)
		if err == nil {
			t.Fatal("ApplyProfileLayer(malformed MCP sidecar) error = nil, want a parse failure")
		}
		if !strings.Contains(err.Error(), "load profile MCP sidecar") {
			t.Fatalf(
				"ApplyProfileLayer(malformed MCP sidecar) error = %v, want the sidecar stage label",
				err,
			)
		}
	})

	t.Run("Should still apply the profile layer when the context is live", func(t *testing.T) {
		t.Parallel()

		homePaths := configLoadTestHome(t)
		writeFile(t, profileConfigFile(homePaths, "pv1"), "[defaults]\nagent = \"profile-agent\"\n")

		cfg := DefaultWithHome(homePaths)
		if err := ApplyProfileLayer(t.Context(), homePaths, "pv1", &cfg); err != nil {
			t.Fatalf("ApplyProfileLayer(live) error = %v", err)
		}
		if got, want := cfg.Defaults.Agent, "profile-agent"; got != want {
			t.Fatalf("ApplyProfileLayer(live).Defaults.Agent = %q, want %q", got, want)
		}
	})
}

// Invariant: the profile layer presence check is I/O, so a canceled caller must not touch the
// filesystem and must not report a layer it never saw. Owner: config profile layer presence;
// canonical suite: profile layer context.
func TestProfileLayerPresentHonorsCancellation(t *testing.T) {
	t.Parallel()

	t.Run("Should report no layer for a canceled context", func(t *testing.T) {
		t.Parallel()

		homePaths := configLoadTestHome(t)
		profileDir := filepath.Join(homePaths.ProfilesDir, "pv1")
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			t.Fatalf("MkdirAll(%q) error = %v", profileDir, err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		if ProfileLayerPresent(ctx, homePaths, "pv1") {
			t.Fatal("ProfileLayerPresent(canceled) = true, want the canceled read to report no layer")
		}
	})

	t.Run("Should report the layer of a present profile", func(t *testing.T) {
		t.Parallel()

		homePaths := configLoadTestHome(t)
		profileDir := filepath.Join(homePaths.ProfilesDir, "pv1")
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			t.Fatalf("MkdirAll(%q) error = %v", profileDir, err)
		}

		if !ProfileLayerPresent(t.Context(), homePaths, "pv1") {
			t.Fatal("ProfileLayerPresent(present profile) = false, want the layer to be reported")
		}
	})
}

// Invariant: the cached load path reads the profile layer and the workspace .env file on
// behalf of a caller, so a canceled caller must stop those reads instead of running them to
// completion. Owner: config cached load; canonical suite: profile layer context.
func TestCachedLoadHonorsCancellation(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse a canceled context before the cached load reads any layer", func(t *testing.T) {
		t.Parallel()

		homePaths := configLoadTestHome(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := loadWithHomeCached(ctx, homePaths, "", loadOptions{}, nil, false, preloadedDotEnvState{})
		if err == nil {
			t.Fatal("loadWithHomeCached(canceled) error = nil, want a cancellation failure")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("loadWithHomeCached(canceled) error = %v, want context.Canceled", err)
		}
	})
}

// assertProfileLayerCanceled asserts that a canceled profile read reports the stage it
// stopped at while keeping the cancellation matchable with errors.Is, so wrapping cannot
// hide the caller's cancellation.
func assertProfileLayerCanceled(t *testing.T, err error, stage string) {
	t.Helper()

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ApplyProfileLayer(canceled) error = %v, want context.Canceled", err)
	}
	if got := err.Error(); !strings.Contains(got, stage) {
		t.Fatalf("ApplyProfileLayer(canceled) error = %v, want the %q stage", got, stage)
	}
}
