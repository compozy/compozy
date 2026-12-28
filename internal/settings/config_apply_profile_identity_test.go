package settings

import (
	"path/filepath"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

// Invariant: the cached read view is keyed on the profile identity, not only its name. A
// profile deleted and recreated with the same name keeps the name but owns different
// overrides, so reusing the cached view would serve the deleted profile's config. Owner:
// Settings config-apply state; canonical suite: config_apply_profile_identity_test.go.
func TestActiveConfigRebuildsWhenProfileIdentityChangesWithSameName(t *testing.T) {
	t.Parallel()

	t.Run("Should rebuild the active view when the profile ID changes under the same name", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		profilePath := filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName)
		writeFile(t, profilePath, `
[defaults]
agent = "old-owner-agent"
`)
		resolver := &activeProfileStub{}
		resolver.setLayer(profilepkg.ActiveLayer{ProfileName: "pv1", ProfileID: "profile-old"})
		service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver})

		initial, err := service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig(initial) error = %v", err)
		}
		if got, want := initial.Defaults.Agent, "old-owner-agent"; got != want {
			t.Fatalf("initial active agent = %q, want %q", got, want)
		}

		// The profile is deleted and recreated with the same name, and the new owner's
		// layer carries different overrides.
		writeFile(t, profilePath, `
[defaults]
agent = "new-owner-agent"
`)
		resolver.setLayer(profilepkg.ActiveLayer{ProfileName: "pv1", ProfileID: "profile-new"})
		rebuilt, err := service.ActiveConfig(t.Context())
		if err != nil {
			t.Fatalf("ActiveConfig(recreated) error = %v", err)
		}
		if got, want := rebuilt.Defaults.Agent, "new-owner-agent"; got != want {
			t.Fatalf("rebuilt active agent = %q, want the new profile owner's %q", got, want)
		}
	})

	t.Run("Should rebuild the boot snapshot when the profile ID changes under the same name", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		profilePath := filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName)
		writeFile(t, profilePath, `
[defaults]
agent = "old-owner-agent"
`)
		resolver := &activeProfileStub{}
		resolver.setLayer(profilepkg.ActiveLayer{ProfileName: "pv1", ProfileID: "profile-old"})
		service := testService(t, homePaths, Dependencies{ActiveProfileResolver: resolver}).(*service)

		initial, _, err := service.ensureBootActiveConfigState(t.Context())
		if err != nil {
			t.Fatalf("ensureBootActiveConfigState(initial) error = %v", err)
		}
		if got, want := initial.config.Defaults.Agent, "old-owner-agent"; got != want {
			t.Fatalf("initial boot agent = %q, want %q", got, want)
		}

		writeFile(t, profilePath, `
[defaults]
agent = "new-owner-agent"
`)
		resolver.setLayer(profilepkg.ActiveLayer{ProfileName: "pv1", ProfileID: "profile-new"})
		rebuilt, _, err := service.ensureBootActiveConfigState(t.Context())
		if err != nil {
			t.Fatalf("ensureBootActiveConfigState(recreated) error = %v", err)
		}
		if got, want := rebuilt.config.Defaults.Agent, "new-owner-agent"; got != want {
			t.Fatalf("rebuilt boot agent = %q, want the new profile owner's %q", got, want)
		}
	})
}
