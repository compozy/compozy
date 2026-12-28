package settings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

func TestProfileTransitionWaitObservesCancellation(t *testing.T) {
	t.Parallel()

	t.Run("Should return when context is canceled while waiting for profile transition", func(t *testing.T) {
		t.Parallel()
		lock := make(chan struct{}, 1)
		lock <- struct{}{}
		service := &service{profileTransitionMu: lock}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		if _, err := service.lockProfileTransition(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("lockProfileTransition() error = %v, want context.Canceled", err)
		}
	})
}

// racingActiveProfileResolver answers the first resolution with the layer before a rename,
// runs the rename move as that resolution returns, and answers later resolutions with the
// layer after the rename.
type racingActiveProfileResolver struct {
	mu       sync.Mutex
	calls    int
	first    profilepkg.ActiveLayer
	after    profilepkg.ActiveLayer
	onFirst  func()
	onSecond func()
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
	if r.calls == 2 && r.onSecond != nil {
		r.onSecond()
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

// Invariant: Reload must not apply a profile view read while its directory is being renamed.
// It re-resolves the layer after the read and retries with the new identity before runtime
// reconciliation. Owner: Settings config-apply state; canonical suite: config_apply_layer_race_test.go.
func TestReloadRevalidatesProfileLayerAfterReadingDesiredConfig(t *testing.T) {
	t.Parallel()

	t.Run("Should retry reload after the active profile directory is renamed", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		oldDir := filepath.Join(homePaths.ProfilesDir, "growth")
		newDir := filepath.Join(homePaths.ProfilesDir, "expansion")
		writeFile(t, filepath.Join(oldDir, compozyconfig.ConfigName), `
[skills]
disabled_skills = ["profile-skill"]
`)
		initialResolver := &activeProfileStub{}
		initialResolver.setLayer(profilepkg.ActiveLayer{ProfileName: "growth", ProfileID: "profile-one"})
		applier := &fakeConfigRuntimeApplier{}
		db, err := openSettingsTestGlobalDB(t.Context(), t, homePaths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		service := testService(t, homePaths, Dependencies{
			ActiveProfileResolver: initialResolver,
			ApplyRecords:          NewConfigApplyRecordRepository(db.DB(), nil),
			RuntimeApplier:        applier,
		}).(*service)
		if _, err := service.ActiveConfig(t.Context()); err != nil {
			t.Fatalf("ActiveConfig(initial) error = %v", err)
		}
		service.activeProfileResolver = &racingActiveProfileResolver{
			first: profilepkg.ActiveLayer{ProfileName: "growth", ProfileID: "profile-one"},
			after: profilepkg.ActiveLayer{ProfileName: "expansion", ProfileID: "profile-one"},
			onSecond: func() {
				if err := os.Rename(oldDir, newDir); err != nil {
					t.Fatalf("rename profile directory error = %v", err)
				}
				writeFile(t, filepath.Join(newDir, compozyconfig.ConfigName), `
[skills]
disabled_skills = ["profile-skill-after-rename"]
`)
			},
		}

		result, err := service.Reload(t.Context())
		if err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
		if !result.Applied || len(applier.snapshots) != 1 {
			t.Fatalf("Reload() = %#v, runtime snapshots = %d, want applied after retry", result, len(applier.snapshots))
		}
		if got := applier.snapshots[0].Skills.DisabledSkills; len(got) != 1 || got[0] != "profile-skill-after-rename" {
			t.Fatalf("runtime disabled skills = %#v, want the profile layer read after rename", got)
		}
	})
}
