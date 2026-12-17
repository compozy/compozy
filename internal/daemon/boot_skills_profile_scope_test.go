package daemon

import (
	"path/filepath"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	skillspkg "github.com/compozy/compozy/internal/skills"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// Invariant: the shared skills registry outlives one profile — every workspace and session reads
// from it, whatever profile they belong to. Its creation is therefore gated on the profile-free
// base, never on the remembered profile's layer: a profile that turns skills off must not strip
// the skills of every other profile. Owner: daemon boot; canonical suite: skills registry scope
// isolation.
func TestProfileDisablingSkillsKeepsOtherProfilesEnabled(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the other profile's skills enabled when one profile disables skills", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeDaemonFile(t, homePaths.ConfigFile, "[skills]\nenabled = true\n")
		writeDaemonFile(
			t,
			filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName),
			"[skills]\nenabled = false\n",
		)
		writeDaemonSkill(t, homePaths.SkillsDir, "shared-skill", "Available to every profile")

		d := newTestDaemon(t, homePaths, nil)

		// The profile-free base is the one that decides whether the shared registry exists.
		base, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if !base.Skills.Enabled {
			t.Fatal("the profile-free base reports skills disabled, want them enabled")
		}

		// The remembered profile's layer turns skills off for that profile alone.
		pv1Config, err := compozyconfig.LoadForHome(homePaths, compozyconfig.WithProfile("pv1"))
		if err != nil {
			t.Fatalf("LoadForHome(pv1) error = %v", err)
		}
		if pv1Config.Skills.Enabled {
			t.Fatal("pv1 resolved config reports skills enabled, want the profile layer to disable them")
		}

		// The registry is created from the profile-free base, so it exists even though the
		// remembered profile turns skills off.
		registry := skillspkg.NewRegistry(
			d.skillsRegistryConfig(&base),
			skillspkg.WithLogger(discardLogger()),
		)
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}

		pv1Skills, err := registry.ForWorkspace(t.Context(), &workspacepkg.ResolvedWorkspace{
			ID: "ws-pv1", RootDir: t.TempDir(), ProfileName: "pv1", Config: pv1Config,
		})
		if err != nil {
			t.Fatalf("ForWorkspace(pv1) error = %v", err)
		}
		if skill := mustFindDaemonSkill(t, pv1Skills, "shared-skill"); skill.Enabled {
			t.Fatal("pv1 kept the skill enabled, want its own profile layer to disable it")
		}

		// A profile that never turned skills off keeps its skills, even though the remembered
		// profile did.
		pv2Config, err := compozyconfig.LoadForHome(homePaths, compozyconfig.WithProfile("pv2"))
		if err != nil {
			t.Fatalf("LoadForHome(pv2) error = %v", err)
		}
		pv2Skills, err := registry.ForWorkspace(t.Context(), &workspacepkg.ResolvedWorkspace{
			ID: "ws-pv2", RootDir: t.TempDir(), ProfileName: "pv2", Config: pv2Config,
		})
		if err != nil {
			t.Fatalf("ForWorkspace(pv2) error = %v", err)
		}
		if skill := mustFindDaemonSkill(t, pv2Skills, "shared-skill"); !skill.Enabled {
			t.Fatal("pv2 lost the skill to the pv1 profile layer, want profiles isolated")
		}
	})
}

// Invariant: the boot applies the remembered profile before it creates the shared registry, so
// the registry's creation must read the profile-free base. A remembered profile that turns
// skills off must not leave the installation without a registry: the live updates that follow
// cannot rebuild a registry that was never created, so the skills of every other profile stay
// lost. Owner: daemon boot; canonical suite: skills registry scope isolation.
func TestBootCreatesSharedRegistryWhenRememberedProfileDisablesSkills(t *testing.T) {
	t.Parallel()

	t.Run("Should create the shared registry when the remembered profile disables skills", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeDaemonFile(t, homePaths.ConfigFile, "[skills]\nenabled = true\n")
		writeDaemonFile(
			t,
			filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName),
			"[skills]\nenabled = false\n",
		)
		writeDaemonSkill(t, homePaths.SkillsDir, "shared-skill", "Available to every profile")

		database := openDaemonTestGlobalDBAt(t, homePaths.DatabaseFile)
		manager, err := profilepkg.NewManager(
			profilepkg.WithStore(database), profilepkg.WithHomePaths(homePaths),
		)
		if err != nil {
			t.Fatalf("profile.NewManager() error = %v", err)
		}
		created, err := manager.Create(t.Context(), profilepkg.CreateInput{Name: "pv1"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := manager.PutSelection(t.Context(), profilepkg.Selection{
			Lens: profilepkg.SelectionLensGlobal, ProfileID: created.ID,
		}); err != nil {
			t.Fatalf("PutSelection() error = %v", err)
		}

		d := newTestDaemon(t, homePaths, nil)
		state := &bootState{
			cfg:      compozyconfig.DefaultWithHome(homePaths),
			profiles: manager,
			logger:   discardLogger(),
		}
		// The boot applies the remembered profile's layer before the registry is created.
		if err := applyBootRuntimeProfile(t.Context(), homePaths, manager, &state.cfg); err != nil {
			t.Fatalf("applyBootRuntimeProfile() error = %v", err)
		}
		if state.cfg.Skills.Enabled {
			t.Fatal("the boot config reports skills enabled, want the remembered profile to disable them")
		}
		state.profileFreeCfg = compozyconfig.DefaultWithHome(homePaths)

		if err := d.bootPromptProviders(t.Context(), state); err != nil {
			t.Fatalf("bootPromptProviders() error = %v", err)
		}
		if state.skillsRegistry == nil {
			t.Fatal(
				"bootPromptProviders() left the skills registry nil: the remembered profile disabled everyone's skills",
			)
		}
		if _, ok := state.skillsRegistry.Get("shared-skill"); !ok {
			t.Fatal("the shared registry does not carry the shared skill")
		}
	})
}

// Invariant: a scope that carries no configuration layer of its own inherits the shared base,
// so an absent layer never reads as "skills are off". A synthetic resolved scope has no
// configuration, and the zero value of the skills section says nothing about it. Owner: daemon
// boot; canonical suite: skills registry scope isolation.
func TestScopeWithoutConfigLayerKeepsSkillsEnabled(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the skills of a scope without a config layer enabled", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeDaemonFile(t, homePaths.ConfigFile, "[skills]\nenabled = true\n")
		writeDaemonSkill(t, homePaths.SkillsDir, "shared-skill", "Available to every profile")

		d := newTestDaemon(t, homePaths, nil)
		base, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		registry := skillspkg.NewRegistry(
			d.skillsRegistryConfig(&base),
			skillspkg.WithLogger(discardLogger()),
		)
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}

		skills, err := registry.ForWorkspace(t.Context(), &workspacepkg.ResolvedWorkspace{
			ID: "ws-synthetic", RootDir: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("ForWorkspace(synthetic) error = %v", err)
		}
		if skill := mustFindDaemonSkill(t, skills, "shared-skill"); !skill.Enabled {
			t.Fatal("a scope without a config layer lost its skills, want the shared base to apply")
		}
	})
}

// Invariant: the profile's skills-off switch reaches the agent prompt, not only the workspace
// projection. The agent projection restores the reserved bundled runtime skill after the base
// set is built, so the switch has to land after that restore: a profile that turned skills off
// must not receive the bundled runtime skill in its agent prompt, while a profile that never
// declared the switch keeps it. Owner: daemon boot; canonical suite: skills registry scope
// isolation.
func TestProfileDisablingSkillsKeepsTheBundledRuntimeSkillOutOfTheAgentPrompt(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the bundled runtime skill out of the skills-off profile's agent prompt", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		writeDaemonFile(t, homePaths.ConfigFile, "[skills]\nenabled = true\n")
		writeDaemonFile(
			t,
			filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName),
			"[skills]\nenabled = false\n",
		)

		d := newTestDaemon(t, homePaths, nil)
		base, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		registry := skillspkg.NewRegistry(
			d.skillsRegistryConfig(&base),
			skillspkg.WithLogger(discardLogger()),
		)
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}

		pv1Config, err := compozyconfig.LoadForHome(homePaths, compozyconfig.WithProfile("pv1"))
		if err != nil {
			t.Fatalf("LoadForHome(pv1) error = %v", err)
		}
		pv1AgentSkills, err := registry.ForAgentDef(t.Context(), &workspacepkg.ResolvedWorkspace{
			ID: "ws-pv1-agent", RootDir: t.TempDir(), ProfileName: "pv1", Config: pv1Config,
		}, compozyconfig.AgentDef{Name: "coder"})
		if err != nil {
			t.Fatalf("ForAgentDef(pv1) error = %v", err)
		}
		if skill := mustFindDaemonSkill(t, pv1AgentSkills, bundledCompozySkillName); skill.Enabled {
			t.Fatal(
				"pv1 kept the bundled runtime skill enabled in the agent prompt, want its profile layer to disable it",
			)
		}
		if catalog := skillspkg.BuildCatalog(pv1AgentSkills); strings.Contains(catalog, bundledCompozySkillName) {
			t.Fatalf("pv1 agent catalog = %q, want no bundled runtime skill for a skills-off profile", catalog)
		}

		// A profile that never declared the switch keeps the reserved runtime skill.
		pv2Config, err := compozyconfig.LoadForHome(homePaths, compozyconfig.WithProfile("pv2"))
		if err != nil {
			t.Fatalf("LoadForHome(pv2) error = %v", err)
		}
		pv2AgentSkills, err := registry.ForAgentDef(t.Context(), &workspacepkg.ResolvedWorkspace{
			ID: "ws-pv2-agent", RootDir: t.TempDir(), ProfileName: "pv2", Config: pv2Config,
		}, compozyconfig.AgentDef{Name: "coder"})
		if err != nil {
			t.Fatalf("ForAgentDef(pv2) error = %v", err)
		}
		if skill := mustFindDaemonSkill(t, pv2AgentSkills, bundledCompozySkillName); !skill.Enabled {
			t.Fatal("pv2 lost the bundled runtime skill, want the switch scoped to the profile that declared it")
		}
	})
}
