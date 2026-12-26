package config

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCaptureConfig(t *testing.T) {
	t.Parallel()
	t.Run("Should keep automatic capture off until the global overlay enables it", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultWithHome(HomePaths{})
		if cfg.Observability.Capture.Enabled {
			t.Fatal("automatic capture enabled by default")
		}
		path := filepath.Join(t.TempDir(), "config.toml")
		writeFile(t, path, `[observability.capture]
enabled = true
cpu_percent = 150
sustained = "15s"
seconds = 3
heap = true
cooldown = "1h"
max_count = 2
max_bytes = 33554432
`)
		if err := applyWorkspaceConfigOverlayFile(
			path,
			&cfg,
		); err == nil ||
			!strings.Contains(err.Error(), "observability.capture") {
			t.Fatalf("workspace error = %v", err)
		}
		if err := ApplyConfigOverlayFile(path, &cfg); err != nil {
			t.Fatal(err)
		}
		want := CaptureConfig{
			Enabled:    true,
			CPUPercent: 150,
			Sustained:  15 * time.Second,
			Seconds:    3,
			Heap:       true,
			Cooldown:   time.Hour,
			MaxCount:   2,
			MaxBytes:   32 << 20,
		}
		if got := cfg.Observability.Capture; got != want || got.Validate() != nil {
			t.Fatalf("capture = %+v", got)
		}
	})
	t.Run("Should reject unbounded or empty limits", func(t *testing.T) {
		t.Parallel()
		for _, edit := range []func(*CaptureConfig){
			func(c *CaptureConfig) { c.CPUPercent = 0 }, func(c *CaptureConfig) { c.Sustained = 0 },
			func(c *CaptureConfig) { c.Seconds = 121 }, func(c *CaptureConfig) { c.Cooldown = -1 },
			func(c *CaptureConfig) { c.MaxCount = 0 }, func(c *CaptureConfig) { c.MaxBytes = 1 << 31 },
		} {
			c := defaultCaptureConfig()
			edit(&c)
			if c.Validate() == nil {
				t.Errorf("accepted %+v", c)
			}
		}
	})
}
