package main

import (
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/windowmanager"
)

func TestRawSnapshotOptions(t *testing.T) {
	t.Parallel()

	t.Run("Should reject every explicitly supplied layout-building flag", func(t *testing.T) {
		t.Parallel()
		for _, option := range []struct{ name, value string }{
			{"session-window", "session"},
			{"knowledge-window", "knowledge"},
			{"floating", ""},
			{"minimized", "window"},
			{"snapped", "left,right"},
			{"pinned", "window"},
			{"x", "0.55"},
			{"y", "0.1"},
			{"width", "0.4"},
			{"height", "0.7"},
		} {
			t.Run("Should reject --"+option.name, func(t *testing.T) {
				t.Parallel()
				_, err := parseOptions([]string{
					"--home", t.TempDir(),
					"--workspace", string(windowmanager.GlobalDesktopWorkspaceID),
					"--raw-snapshot", "broken-v5.json",
					"--" + option.name, option.value,
				})
				if err == nil || !strings.Contains(err.Error(), "cannot be combined with layout-building flags") ||
					!strings.Contains(err.Error(), "--"+option.name) {
					t.Fatalf("parseOptions error = %v, want a conflict naming --%s", err, option.name)
				}
			})
		}
	})

	t.Run("Should reject invalid raw mode selections", func(t *testing.T) {
		t.Parallel()
		for _, test := range []struct {
			name  string
			flags []string
			want  string
		}{
			{name: "key without file", flags: []string{"--raw-key", "legacy"}, want: "--raw-key requires --raw-snapshot"},
			{name: "empty file", flags: []string{"--raw-snapshot", ""}, want: "--raw-snapshot requires a file"},
			{name: "unknown key", flags: []string{"--raw-snapshot", "broken-v5.json", "--raw-key", "other"}, want: "--raw-key must be snapshot or legacy"},
		} {
			t.Run("Should reject "+test.name, func(t *testing.T) {
				t.Parallel()
				args := []string{"--home", t.TempDir(), "--workspace", string(windowmanager.GlobalDesktopWorkspaceID)}
				_, err := parseOptions(append(args, test.flags...))
				if err == nil || err.Error() != test.want {
					t.Fatalf("parseOptions error = %v, want %q", err, test.want)
				}
			})
		}
	})
}
