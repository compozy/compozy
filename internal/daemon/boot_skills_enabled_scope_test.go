package daemon

import (
	"path/filepath"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

// bootSkillsScopeState builds the boot state the skills registry gate reads: the profile-free
// global base and the boot config the remembered profile's layer is applied to.
func bootSkillsScopeState(
	t *testing.T,
	homePaths compozyconfig.HomePaths,
	manager *profilepkg.Manager,
) *bootState {
	t.Helper()
	base, err := compozyconfig.LoadForHome(homePaths)
	if err != nil {
		t.Fatalf("LoadForHome() error = %v", err)
	}
	state := &bootState{
		cfg:            base,
		profileFreeCfg: compozyconfig.CloneConfig(&base),
		profiles:       manager,
		logger:         discardLogger(),
	}
	// The boot applies the remembered profile's layer before the registry is created.
	if err := applyBootRuntimeProfile(t.Context(), homePaths, manager, &state.cfg); err != nil {
		t.Fatalf("applyBootRuntimeProfile() error = %v", err)
	}
	return state
}

// bootSkillsScopeProfileManager creates one profile and makes it the remembered selection.
func bootSkillsScopeProfileManager(
	t *testing.T,
	homePaths compozyconfig.HomePaths,
	name string,
) *profilepkg.Manager {
	t.Helper()
	database := openDaemonTestGlobalDBAt(t, homePaths.DatabaseFile)
	manager, err := profilepkg.NewManager(
		profilepkg.WithStore(database), profilepkg.WithHomePaths(homePaths),
	)
	if err != nil {
		t.Fatalf("profile.NewManager() error = %v", err)
	}
	created, err := manager.Create(t.Context(), profilepkg.CreateInput{Name: name})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := manager.PutSelection(t.Context(), profilepkg.Selection{
		Lens: profilepkg.SelectionLensGlobal, ProfileID: created.ID,
	}); err != nil {
		t.Fatalf("PutSelection() error = %v", err)
	}
	return manager
}

// Invariant: the shared skills registry outlives one profile, so it must exist whenever SOME
// scope can have skills enabled. A profile that turns skills on while the global base keeps
// them off must still get its skills: the registry is shared, so it is built from a
// profile-free base and every scope applies its own effective switch in its own projection.
// Owner: daemon boot; canonical suite: boot skills enabled scope.
func TestBootCreatesSharedRegistryWhenAProfileEnablesSkills(t *testing.T) {
	t.Parallel()

	t.Run("Should create the shared registry when only a profile enables skills", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeDaemonFile(t, homePaths.ConfigFile, "[skills]\nenabled = false\n")
		writeDaemonFile(
			t,
			filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName),
			"[skills]\nenabled = true\n",
		)
		writeDaemonSkill(t, homePaths.SkillsDir, "shared-skill", "Available to the skills-on profile")

		manager := bootSkillsScopeProfileManager(t, homePaths, "pv1")
		state := bootSkillsScopeState(t, homePaths, manager)
		if state.profileFreeCfg.Skills.Enabled {
			t.Fatal("the profile-free base reports skills enabled, want them disabled")
		}
		if !state.cfg.Skills.Enabled {
			t.Fatal("the boot config reports skills disabled, want the remembered profile to enable them")
		}

		d := newTestDaemon(t, homePaths, nil)
		if err := d.bootPromptProviders(t.Context(), state); err != nil {
			t.Fatalf("bootPromptProviders() error = %v", err)
		}
		if state.skillsRegistry == nil {
			t.Fatal(
				"bootPromptProviders() left the skills registry nil: " +
					"a profile that enables skills lost them because the global base keeps them off",
			)
		}
		if _, ok := state.skillsRegistry.Get("shared-skill"); !ok {
			t.Fatal("the shared registry does not carry the shared skill")
		}
	})

	t.Run("Should keep the registry out when no scope enables skills", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeDaemonFile(t, homePaths.ConfigFile, "[skills]\nenabled = false\n")
		writeDaemonFile(
			t,
			filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName),
			"[skills]\nenabled = false\n",
		)

		manager := bootSkillsScopeProfileManager(t, homePaths, "pv1")
		state := bootSkillsScopeState(t, homePaths, manager)
		if state.cfg.Skills.Enabled {
			t.Fatal("the boot config reports skills enabled, want every scope to keep them off")
		}

		d := newTestDaemon(t, homePaths, nil)
		if err := d.bootPromptProviders(t.Context(), state); err != nil {
			t.Fatalf("bootPromptProviders() error = %v", err)
		}
		if state.skillsRegistry != nil {
			t.Fatal("bootPromptProviders() created a skills registry, want none when every scope keeps skills off")
		}
	})
}
