package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestWriteRejectsIntroducedDisabledDefaultProvider covers a write that disables the
// effective default provider.
//
// Invariant: a write that introduces the disabled default provider is refused, so the
// file never carries a combination the next boot would reject. A combination that was
// already on disk stays writable, and the operator resolves it with a restart.
// Owner: config persistence; canonical suite: config_test.go.
func TestWriteRejectsIntroducedDisabledDefaultProvider(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse a write that disables the effective default provider", func(t *testing.T) {
		t.Parallel()
		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		writeFile(t, homePaths.ConfigFile, "[defaults]\nprovider = \"codex\"\n")
		target, err := ResolveConfigWriteTarget(homePaths, "", WriteScopeUser, "")
		if err != nil {
			t.Fatalf("ResolveConfigWriteTarget() error = %v", err)
		}
		_, err = EditConfigOverlay(homePaths, "", target, func(editor *OverlayEditor) error {
			return editor.SetValue([]string{"providers", "codex", "enabled"}, false)
		})
		if !errors.Is(err, ErrProviderDefaultDisableRejected) {
			t.Fatalf("EditConfigOverlay() error = %v, want ErrProviderDefaultDisableRejected", err)
		}
		persisted, readErr := os.ReadFile(homePaths.ConfigFile)
		if readErr != nil {
			t.Fatalf("ReadFile(config.toml) error = %v", readErr)
		}
		if string(persisted) != "[defaults]\nprovider = \"codex\"\n" {
			t.Fatalf("config.toml = %q, want the refused write to leave the file untouched", persisted)
		}
	})

	t.Run("Should keep a pending combination writable for an unrelated edit", func(t *testing.T) {
		t.Parallel()
		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		// The pending combination is already on disk: the default provider is disabled
		// while another provider waits to become the default.
		writeFile(t, homePaths.ConfigFile, "[defaults]\nprovider = \"codex\"\n\n"+
			"[providers.custom]\ncommand = \"custom-agent\"\n\n[providers.codex]\nenabled = false\n")
		target, err := ResolveConfigWriteTarget(homePaths, "", WriteScopeUser, "")
		if err != nil {
			t.Fatalf("ResolveConfigWriteTarget() error = %v", err)
		}
		if _, err := EditConfigOverlay(homePaths, "", target, func(editor *OverlayEditor) error {
			return editor.SetValue([]string{"limits", "max_concurrent_agents"}, 12)
		}); err != nil {
			t.Fatalf("EditConfigOverlay(unrelated edit) error = %v", err)
		}
	})

	t.Run("Should refuse moving the pending default to another disabled provider", func(t *testing.T) {
		t.Parallel()
		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		original := "[defaults]\nprovider = \"codex\"\n\n" +
			"[providers.custom]\ncommand = \"custom-agent\"\n\n[providers.codex]\nenabled = false\n"
		writeFile(t, homePaths.ConfigFile, original)
		target, err := ResolveConfigWriteTarget(homePaths, "", WriteScopeUser, "")
		if err != nil {
			t.Fatalf("ResolveConfigWriteTarget() error = %v", err)
		}
		_, err = EditConfigOverlay(homePaths, "", target, func(editor *OverlayEditor) error {
			if setErr := editor.SetValue([]string{"defaults", "provider"}, "custom"); setErr != nil {
				return setErr
			}
			return editor.SetValue([]string{"providers", "custom", "enabled"}, false)
		})
		if !errors.Is(err, ErrProviderDefaultDisableRejected) {
			t.Fatalf(
				"EditConfigOverlay(new disabled default) error = %v, want ErrProviderDefaultDisableRejected",
				err,
			)
		}
		persisted, readErr := os.ReadFile(homePaths.ConfigFile)
		if readErr != nil {
			t.Fatalf("ReadFile(config.toml) error = %v", readErr)
		}
		if string(persisted) != original {
			t.Fatalf(
				"config.toml = %q, want the refused write to leave the file untouched",
				persisted,
			)
		}
	})
}
