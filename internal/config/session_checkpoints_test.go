package config

import (
	"strings"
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
		const userOnly = "session.checkpoints must be set in user config"
		editor := OverlayEditor{scope: WriteScopeWorkspace}
		if err := editor.SetValue([]string{"session", "checkpoints", "enabled"}, true); err == nil ||
			!strings.Contains(err.Error(), userOnly) {
			t.Fatalf("workspace checkpoint setting error = %v", err)
		}
		if err := editor.SetTable(
			[]string{"session"},
			map[string]any{"checkpoints": map[string]any{"enabled": true}},
		); err == nil || !strings.Contains(err.Error(), userOnly) {
			t.Fatalf("workspace session table error = %v", err)
		}
	})
	t.Run("Should enforce bounds even when capture is disabled", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			bound, field string
			edit         func(*SessionCheckpointsConfig)
		}{
			{"below", "capture_timeout", func(c *SessionCheckpointsConfig) { c.CaptureTimeout = 499 * time.Millisecond }},
			{"above", "capture_timeout", func(c *SessionCheckpointsConfig) { c.CaptureTimeout = 31 * time.Second }},
			{"below", "retention", func(c *SessionCheckpointsConfig) { c.Retention = 0 }},
			{"above", "retention", func(c *SessionCheckpointsConfig) { c.Retention = 2161 * time.Hour }},
			{"below", "max_untracked_file_bytes", func(c *SessionCheckpointsConfig) { c.MaxUntrackedFileBytes = 65535 }},
			{"above", "max_untracked_file_bytes", func(c *SessionCheckpointsConfig) { c.MaxUntrackedFileBytes = 65 << 20 }},
			{"below", "max_checkpoints_per_session", func(c *SessionCheckpointsConfig) { c.MaxCheckpointsPerSession = 9 }},
			{"above", "max_checkpoints_per_session", func(c *SessionCheckpointsConfig) { c.MaxCheckpointsPerSession = 1001 }},
		} {
			t.Run("Should reject values "+tc.bound+" the "+tc.field+" bound", func(t *testing.T) {
				t.Parallel()
				cfg := defaultSessionConfig()
				cfg.Checkpoints.Enabled = false
				tc.edit(&cfg.Checkpoints)
				if err := cfg.Validate(); err == nil ||
					!strings.Contains(err.Error(), "session.checkpoints."+tc.field) {
					t.Fatalf("bounds error for %s = %v", tc.field, err)
				}
			})
		}
	})
}
