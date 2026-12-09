package config

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSessionMoveConfig(t *testing.T) {
	t.Parallel()
	t.Run("Should load daemon-wide bounds and preserve explicit empty ignored folders", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultWithHome(HomePaths{})
		if cfg.Session.Move.PhaseTimeout != 10*time.Minute ||
			!slices.Equal(cfg.Session.Move.IgnoredRegenerable, []string{
				"node_modules", ".venv", "venv", "target", "dist", "build", ".next", ".turbo", ".cache",
			}) {
			t.Fatalf("move defaults = %#v", cfg.Session.Move)
		}
		user, err := loadConfigOverlayBytes(
			[]byte("[session.move]\nphase_timeout = '15m'\nretention = '0s'\nignored_regenerable = []\n"),
			"user",
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := applyConfigOverlay(&cfg, &user, RoleFieldSourceGlobal); err != nil {
			t.Fatal(err)
		}
		workspace, err := loadConfigOverlayBytes([]byte("[session.move]\nphase_timeout = '1m'\n"), "workspace")
		if err != nil {
			t.Fatal(err)
		}
		if err := applyConfigOverlay(&cfg, &workspace, RoleFieldSourceWorkspace); err != nil {
			t.Fatal(err)
		}
		if err := cfg.Session.Move.Validate(); err != nil {
			t.Fatal(err)
		}
		if move := cfg.Session.Move; move.PhaseTimeout != 15*time.Minute || move.Retention != 0 ||
			len(move.IgnoredRegenerable) != 0 {
			t.Fatalf("effective move config = %#v", move)
		}
	})
	t.Run("Should reject a phase timeout past the monitor retry window", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultSessionMoveConfig()
		cfg.PhaseTimeout = 15*time.Minute + time.Second
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "session.move.phase_timeout") {
			t.Fatalf("move config validation = %v", err)
		}
	})
}
