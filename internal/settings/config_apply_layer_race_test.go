package settings

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

// racingActiveProfileResolver answers the first resolution with the layer before a rename,
// runs the rename move as that resolution returns, and answers later resolutions with the
// layer after the rename.
type racingActiveProfileResolver struct {
	mu      sync.Mutex
	calls   int
	first   profilepkg.ActiveLayer
	after   profilepkg.ActiveLayer
	onFirst func()
}

func (r *racingActiveProfileResolver) ActiveProfileLayer(
	context.Context,
) (profilepkg.ActiveLayer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.calls == 1 {
		if r.onFirst != nil {
			r.onFirst()
		}
		return r.first, nil
	}
	return r.after, nil
}

// Invariant: the active config read never publishes a global-only view built from a profile
// directory that a concurrent rename moved after the layer was resolved. The resolved
// identity and location are revalidated before publishing, so a moved layer retries with the
// new directory instead of dropping the profile overrides. Owner: Settings config-apply
// state; canonical suite: config_apply_layer_race_test.go.
func TestActiveConfigDoesNotPublishViewFromMovedLayerDirectory(t *testing.T) {
	t.Parallel()

	prepare := func(t *testing.T) (compozyconfig.HomePaths, func()) {
		t.Helper()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		writeFile(t, filepath.Join(homePaths.ProfilesDir, "growth", compozyconfig.ConfigName), `
[defaults]
agent = "growth-agent"
`)
		return homePaths, func() {
			if err := os.Rename(
				filepath.Join(homePaths.ProfilesDir, "growth"),
				filepath.Join(homePaths.ProfilesDir, "expansion"),
			); err != nil {
				t.Fatalf("rename profile directory error = %v", err)
			}
		}
	}
	layerBefore := profilepkg.ActiveLayer{ProfileName: "growth", ProfileID: "profile-one"}
	layerAfter := profilepkg.ActiveLayer{ProfileName: "expansion", ProfileID: "profile-one"}

	t.Run("Should refresh an initial view when the layer directory moves during resolution", func(t *testing.T) {
		t.Parallel()
		homePaths, move := prepare(t)
		resolver := &racingActiveProfileResolver{first: layerBefore, after: layerAfter, onFirst: move}
		service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver}).(*service)

		active, err := service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
		}
		if got, want := active.Defaults.Agent, "growth-agent"; got != want {
			t.Fatalf(
				"ActiveConfig().Defaults.Agent = %q, want %q from the renamed layer directory",
				got,
				want,
			)
		}
	})

	t.Run("Should refresh a switched view when the layer directory moves during resolution", func(t *testing.T) {
		t.Parallel()
		homePaths, move := prepare(t)
		resolver := &activeProfileStub{name: compozyconfig.DefaultProfileDirName}
		service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver}).(*service)
		if _, err := service.ActiveConfig(t.Context()); err != nil {
			t.Fatalf("ActiveConfig(initial) error = %v", err)
		}
		service.activeProfileResolver = &racingActiveProfileResolver{
			first: layerBefore, after: layerAfter, onFirst: move,
		}

		active, err := service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig() error = %v", err)
		}
		if got, want := active.Defaults.Agent, "growth-agent"; got != want {
			t.Fatalf(
				"ActiveConfig().Defaults.Agent = %q, want %q from the renamed layer directory",
				got,
				want,
			)
		}
	})
}
