package config

import (
	"testing"
	"time"
)

func TestSessionCheckpointsConfig(t *testing.T) {
	t.Parallel()
	t.Run("Should apply only user settings and reject workspace edits", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultWithHome(HomePaths{})
		if got := cfg.Session.Checkpoints; !got.Enabled || got.CaptureTimeout != 5*time.Second ||
			got.MaxUntrackedFileBytes != 2<<20 ||
			got.MaxCheckpointsPerSession != 100 ||
			got.Retention != 336*time.Hour {
			t.Fatalf("defaults = %+v", got)
		}
		overlay, err := loadConfigOverlayBytes(
			[]byte("[session.checkpoints]\nenabled=false\ncapture_timeout='500ms'\n"),
			"user",
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := applyConfigOverlay(&cfg, &overlay, RoleFieldSourceGlobal); err != nil {
			t.Fatal(err)
		}
		workspace, err := loadConfigOverlayBytes([]byte("[session.checkpoints]\nenabled=true\n"), "workspace")
		if err != nil {
			t.Fatal(err)
		}
		if err := applyConfigOverlay(&cfg, &workspace, RoleFieldSourceWorkspace); err != nil {
			t.Fatal(err)
		}
		if cfg.Session.Checkpoints.Enabled || cfg.Session.Checkpoints.CaptureTimeout != 500*time.Millisecond {
			t.Fatalf("effective = %+v", cfg.Session.Checkpoints)
		}
		editor := OverlayEditor{scope: WriteScopeWorkspace}
		if err := editor.SetValue([]string{"session", "checkpoints", "enabled"}, true); err == nil {
			t.Fatal("workspace override accepted")
		}
		if err := editor.SetTable(
			[]string{"session"},
			map[string]any{"checkpoints": map[string]any{"enabled": true}},
		); err == nil {
			t.Fatal("workspace parent override accepted")
		}
	})
	t.Run("Should enforce bounds even when capture is disabled", func(t *testing.T) {
		t.Parallel()
		for _, edit := range []func(*SessionCheckpointsConfig){
			func(c *SessionCheckpointsConfig) { c.CaptureTimeout = 499 * time.Millisecond },
			func(c *SessionCheckpointsConfig) { c.CaptureTimeout = 31 * time.Second },
			func(c *SessionCheckpointsConfig) { c.Retention = 0 },
			func(c *SessionCheckpointsConfig) { c.Retention = 2161 * time.Hour },
			func(c *SessionCheckpointsConfig) { c.MaxUntrackedFileBytes = 65535 },
			func(c *SessionCheckpointsConfig) { c.MaxUntrackedFileBytes = 65 << 20 },
			func(c *SessionCheckpointsConfig) { c.MaxCheckpointsPerSession = 9 },
			func(c *SessionCheckpointsConfig) { c.MaxCheckpointsPerSession = 1001 },
		} {
			cfg := defaultSessionConfig()
			cfg.Checkpoints.Enabled = false
			edit(&cfg.Checkpoints)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("invalid bounds accepted: %+v", cfg.Checkpoints)
			}
		}
	})
}
