package config

import (
	"strings"
	"testing"
)

// Suite: the session surface replay configuration.
// Invariant: the durable surface replay page size is configuration-backed, its
// default matches the previous constant, and the read limit and the termination
// check can never diverge because both read the same value. The daemon reads the
// page size once from its global configuration, so a workspace overlay that sets
// it is refused instead of silently ignored.
// Owning layer: internal/config. Canonical suite: this file.
func TestSessionSurfaceConfig(t *testing.T) {
	t.Parallel()

	t.Run("Should default the replay page size to the previous constant", func(t *testing.T) {
		t.Parallel()
		if got := DefaultSessionSurfaceConfig().ReplayPageSize; got != 500 {
			t.Fatalf("default replay page size = %d, want 500", got)
		}
		if got := (SessionSurfaceConfig{}).Normalize().ReplayPageSize; got != 500 {
			t.Fatalf("normalized replay page size = %d, want 500", got)
		}
	})

	t.Run("Should keep an explicit replay page size", func(t *testing.T) {
		t.Parallel()
		if got := (SessionSurfaceConfig{ReplayPageSize: 64}).Normalize().ReplayPageSize; got != 64 {
			t.Fatalf("normalized replay page size = %d, want 64", got)
		}
	})

	for _, tc := range []struct {
		name    string
		size    int
		wantErr string
	}{
		{name: "Should accept the minimum page size", size: 10},
		{name: "Should accept the maximum page size", size: 10000},
		{
			name: "Should reject a page size below the minimum", size: 9,
			wantErr: "session.surface.replay_page_size must be between 10 and 10000: 9",
		},
		{
			name: "Should reject a page size above the maximum", size: 10001,
			wantErr: "session.surface.replay_page_size must be between 10 and 10000: 10001",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := SessionSurfaceConfig{ReplayPageSize: tc.size}.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

// Suite: the session surface replay bound is daemon-wide.
// Invariant: the daemon reads the replay page size once from its global
// configuration, so a workspace overlay that sets it is refused instead of
// validating a value the replay never reads.
// Owning layer: internal/config. Canonical suite: this file.
func TestSessionSurfaceConfigIsDaemonWide(t *testing.T) {
	t.Parallel()

	t.Run("Should reject surface replay bounds in a workspace overlay", func(t *testing.T) {
		t.Parallel()
		_, err := loadWorkspaceConfigOverlayBytes(
			[]byte("[session.surface]\nreplay_page_size = 64\n"),
			"workspace.toml",
		)
		if err == nil || !strings.Contains(err.Error(), "session.surface settings are global-only") {
			t.Fatalf("workspace overlay error = %v, want global-only rejection", err)
		}
	})

	t.Run("Should restrict surface replay bound writes to global scope", func(t *testing.T) {
		t.Parallel()
		for _, path := range []string{"session.surface.replay_page_size"} {
			parts := strings.Split(path, ".")
			if err := ValidateConfigWriteScope(WriteScopeUser, parts); err != nil {
				t.Fatalf("ValidateConfigWriteScope(user, %s) error = %v", path, err)
			}
			if err := ValidateConfigWriteScope(WriteScopeWorkspace, parts); err == nil ||
				!strings.Contains(err.Error(), "global-only") {
				t.Fatalf("workspace write error = %v, want global-only denial for %s", err, path)
			}
		}
	})
}
