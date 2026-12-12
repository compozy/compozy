package daemon

import (
	"path/filepath"
	"slices"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	skillspkg "github.com/compozy/compozy/internal/skills"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// Invariant: the shared skills registry base never carries the remembered profile's skills layer,
// so a profile's disabled skills stay inside the scopes resolved under that profile. Owner: daemon
// boot; canonical suite: skills registry scope isolation.
func TestSkillsRegistryConfigKeepsProfileSkillsScoped(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	writeDaemonFile(t, homePaths.ConfigFile, "[skills]\ndisabled_skills = [\"global-only\"]\n")
	writeDaemonFile(
		t,
		filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName),
		"[skills]\ndisabled_skills = [\"review\"]\n",
	)
	writeDaemonSkill(t, homePaths.SkillsDir, "global-only", "Disabled for every profile")
	writeDaemonSkill(t, homePaths.SkillsDir, "review", "Disabled only by pv1")

	d := newTestDaemon(t, homePaths, nil)
	base, err := compozyconfig.LoadForHome(homePaths)
	if err != nil {
		t.Fatalf("LoadForHome() error = %v", err)
	}

	registryConfig := d.skillsRegistryConfig(&base)
	if got, want := registryConfig.DisabledSkills, []string{"global-only"}; !slices.Equal(got, want) {
		t.Fatalf("skillsRegistryConfig() DisabledSkills = %#v, want the profile-free base %#v", got, want)
	}

	registry := skillspkg.NewRegistry(registryConfig, skillspkg.WithLogger(discardLogger()))
	if err := registry.LoadAll(t.Context()); err != nil {
		t.Fatalf("LoadAll() error = %v", err)
	}

	pv1Config, err := compozyconfig.LoadForHome(homePaths, compozyconfig.WithProfile("pv1"))
	if err != nil {
		t.Fatalf("LoadForHome(pv1) error = %v", err)
	}
	if got, want := pv1Config.Skills.DisabledSkills, []string{"review"}; !slices.Equal(got, want) {
		t.Fatalf("pv1 resolved DisabledSkills = %#v, want %#v", got, want)
	}
	pv2Config, err := compozyconfig.LoadForHome(homePaths, compozyconfig.WithProfile("pv2"))
	if err != nil {
		t.Fatalf("LoadForHome(pv2) error = %v", err)
	}
	if got, want := pv2Config.Skills.DisabledSkills, []string{"global-only"}; !slices.Equal(got, want) {
		t.Fatalf("pv2 resolved DisabledSkills = %#v, want %#v", got, want)
	}

	pv1Skills, err := registry.ForWorkspace(t.Context(), &workspacepkg.ResolvedWorkspace{
		ID: "ws-pv1", RootDir: t.TempDir(), ProfileName: "pv1", Config: pv1Config,
	})
	if err != nil {
		t.Fatalf("ForWorkspace(pv1) error = %v", err)
	}
	pv2Skills, err := registry.ForWorkspace(t.Context(), &workspacepkg.ResolvedWorkspace{
		ID: "ws-pv2", RootDir: t.TempDir(), ProfileName: "pv2", Config: pv2Config,
	})
	if err != nil {
		t.Fatalf("ForWorkspace(pv2) error = %v", err)
	}

	if skill := mustFindDaemonSkill(t, pv1Skills, "review"); skill.Enabled {
		t.Fatal("pv1 kept review enabled, want its profile layer to disable it")
	}
	if skill := mustFindDaemonSkill(t, pv2Skills, "review"); !skill.Enabled {
		t.Fatal("pv2 lost review to the pv1 profile layer, want profiles isolated")
	}
	for _, skills := range [][]*skillspkg.Skill{pv1Skills, pv2Skills} {
		if skill := mustFindDaemonSkill(t, skills, "global-only"); skill.Enabled {
			t.Fatal("global-only skill stayed enabled, want the global base to disable it everywhere")
		}
	}
}

func mustFindDaemonSkill(t *testing.T, skills []*skillspkg.Skill, name string) *skillspkg.Skill {
	t.Helper()

	for _, skill := range skills {
		if skill != nil && skill.Meta.Name == name {
			return skill
		}
	}
	t.Fatalf("skill %q not found in %#v", name, skills)
	return nil
}
