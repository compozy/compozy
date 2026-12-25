package daemon

import (
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/resources"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// Invariant: a problem is visible once, and a new attempt starts only when it can succeed.
// Owner: the held source tracker.
func TestHeldSourceTracker(t *testing.T) {
	t.Parallel()

	project := func(name string, root string, message string) heldSource {
		return heldProject(&workspacepkg.Workspace{ID: "ws-" + name, Name: name, RootDir: root}, errors.New(message))
	}

	t.Run("Should show one entry for a project that several publishers hold", func(t *testing.T) {
		t.Parallel()

		logs := &hookTestLogHandler{}
		tracker := newHeldSourceTracker(slog.New(logs), nil)
		root := t.TempDir()
		tracker.report(t.Context(), "hooks", heldSources{project("site", root, "resolve: invalid value")})
		tracker.report(t.Context(), "loops", heldSources{project("site", root, "load: invalid value")})
		if held := tracker.HeldSourceDiagnostics(); len(held) != 1 || held[0].Path != root {
			t.Fatalf("held sources = %#v, want one entry for %q", held, root)
		}
		tracker.report(t.Context(), "hooks", nil)
		if held := tracker.HeldSourceDiagnostics(); len(held) != 1 {
			t.Fatalf("held sources = %#v, want the project of the other publisher", held)
		}
		tracker.report(t.Context(), "loops", nil)
		if held := tracker.HeldSourceDiagnostics(); len(held) != 0 {
			t.Fatalf("held sources = %#v, want none", held)
		}
		if warned, released := logs.count(slog.LevelWarn, "daemon: source held back"),
			logs.count(slog.LevelInfo, "daemon: source no longer held back"); warned != 1 || released != 1 {
			t.Fatalf("log lines = %d warnings and %d releases, want one of each", warned, released)
		}
	})

	t.Run("Should show one entry with each project that has the same cause", func(t *testing.T) {
		t.Parallel()

		tracker := newHeldSourceTracker(discardLogger(), nil)
		tracker.report(t.Context(), "hooks", heldSources{
			project("site", t.TempDir(), "user config: invalid value"),
			project("shop", t.TempDir(), "user config: invalid value"),
		})
		held := tracker.HeldSourceDiagnostics()
		if len(held) != 1 || !strings.Contains(held[0].Message, "site") || !strings.Contains(held[0].Message, "shop") {
			t.Fatalf("held sources = %#v, want one entry with both projects", held)
		}
	})

	t.Run("Should ask for a new attempt after a file change or a growing delay", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
		root, home := t.TempDir(), t.TempDir()
		userConfig := filepath.Join(home, "config.toml")
		tracker := newHeldSourceTracker(discardLogger(), func() time.Time { return now }, userConfig)
		requireDue := func(step string, want bool) {
			t.Helper()
			if got := tracker.due(); got != want {
				t.Fatalf("due() after %s = %v, want %v", step, got, want)
			}
		}
		requireDue("a start without problems", false)

		held := heldSources{project("site", root, "invalid value")}
		tracker.report(t.Context(), "hooks", held)
		requireDue("the first report", false)
		writeDaemonFile(t, heldProjectFiles(root)[1], "[skills]\n")
		requireDue("a change of the project config", true)
		requireDue("no further change", false)
		writeDaemonFile(t, userConfig, "[skills]\n")
		requireDue("a change of the user config", true)

		tracker.report(t.Context(), "hooks", held)
		now = now.Add(heldSourceRetryBase)
		requireDue("the first delay", true)
		now = now.Add(heldSourceRetryBase)
		requireDue("the first delay again", false)
		now = now.Add(heldSourceRetryBase)
		requireDue("the double delay", true)

		tracker.report(t.Context(), "hooks", nil)
		now = now.Add(heldSourceRetryMax)
		requireDue("the repair", false)
	})

	t.Run("Should keep the records of a held project and of its profiles only", func(t *testing.T) {
		t.Parallel()

		held := heldSources{project("site", t.TempDir(), "invalid value")}
		for _, tc := range []struct {
			scope resources.ResourceScope
			owner *resources.ResourceOwner
			want  bool
		}{
			{scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-site"}, want: true},
			{scope: resources.ResourceScope{
				Kind: resources.ResourceScopeKindWorkspaceProfile, ID: "ws-site@pf:work",
			}, want: true},
			{scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-shop"}},
			{scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser}},
			{
				scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-site"},
				owner: extensionOwner("tools"),
			},
		} {
			if got := held.leavesOut(tc.scope, tc.owner); got != tc.want {
				t.Fatalf("held scope %#v with owner %#v = %v, want %v", tc.scope, tc.owner, got, tc.want)
			}
		}
	})

	t.Run("Should keep the records of an extension that does not load completely", func(t *testing.T) {
		t.Parallel()

		held := heldSources{
			{kind: heldSourceHook, name: "guard-kit/guard", extension: "guard-kit"},
			{kind: heldSourceExtension, name: "unreadable-kit"},
			project("site", t.TempDir(), "invalid value"),
		}
		scope := resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-site"}
		for name, want := range map[string]bool{"guard-kit": true, "unreadable-kit": true, "healthy-kit": false} {
			if got := held.keepsRecord(scope, *extensionOwner(name)); got != want {
				t.Fatalf("keepsRecord(%q) = %v, want %v", name, got, want)
			}
		}
	})
}
