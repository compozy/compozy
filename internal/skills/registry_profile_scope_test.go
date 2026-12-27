package skills

import (
	"strings"
	"testing"
	"testing/fstest"

	compozyconfig "github.com/compozy/compozy/internal/config"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// bundledRuntimeSkillFixture returns a bundled filesystem carrying one runtime skill.
//
// The bundled runtime skill is reserved by design: the canonical definition wins over any
// authored copy of the same name. That reservation must not become a way around the
// profile's own skills-off switch, so the fixture exercises both properties.
func bundledRuntimeSkillFixture() fstest.MapFS {
	return fstest.MapFS{
		"compozy/SKILL.md": &fstest.MapFile{Data: []byte(strings.Join([]string{
			"---",
			"name: compozy",
			"description: Current runtime skill",
			"metadata:",
			"  compozy:",
			"    kind: runtime",
			"    bundled: true",
			"---",
			"Read references/terminal.md before terminal work.",
		}, "\n"))},
		"compozy/references/terminal.md": &fstest.MapFile{Data: []byte("Current terminal contract")},
	}
}

// skillsScopeConfig returns the skills section a scope carries, with the section marked as
// loaded so it states a choice instead of reading as a scope that never carried a layer.
//
// The default configuration states the choice already, so a scope that turned skills off
// carries the same section with the switch flipped — exactly what a profile layer leaves
// behind.
func skillsScopeConfig(enabled bool) compozyconfig.Config {
	cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
	cfg.Skills.Enabled = enabled
	return cfg
}

// Invariant: the profile's own skills-off switch reaches every skill the agent prompt can
// carry, including the bundled runtime skill the registry protects most strongly. The
// reserved runtime skill wins over any authored copy of its name, so the switch has to land
// after that restore — otherwise a profile that turned skills off still receives the
// runtime skill in the agent prompt. Owner: skills registry; canonical suite: skills registry
// scope isolation.
func TestProfileSkillsOffReachesTheBundledRuntimeSkill(t *testing.T) {
	t.Parallel()

	t.Run("Should disable the bundled runtime skill for a skills-off profile", func(t *testing.T) {
		t.Parallel()

		registry := newTestRegistry(t, RegistryConfig{BundledFS: bundledRuntimeSkillFixture()})
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}

		off := &workspacepkg.ResolvedWorkspace{
			ID: "ws-skills-off", ProfileName: "pv1", Config: skillsScopeConfig(false),
		}
		effective, err := registry.ForAgentDefSession(
			t.Context(), off, compozyconfig.AgentDef{Name: "coder"}, "sess-skills-off",
		)
		if err != nil {
			t.Fatalf("ForAgentDefSession() error = %v", err)
		}
		runtime := findSkill(t, effective, "compozy")
		if runtime.Enabled {
			t.Fatalf(
				"bundled runtime skill Enabled = true, want the profile's skills-off switch to disable it: %#v",
				runtime,
			)
		}
		if catalog := BuildCatalog(effective); strings.Contains(catalog, `name="compozy"`) {
			t.Fatalf("agent catalog = %q, want no bundled runtime skill for a skills-off profile", catalog)
		}
	})

	t.Run("Should keep the bundled runtime skill for a skills-on profile", func(t *testing.T) {
		t.Parallel()

		registry := newTestRegistry(t, RegistryConfig{BundledFS: bundledRuntimeSkillFixture()})
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}

		// A profile that never turned skills off keeps the reserved runtime skill: the
		// reservation is the design, and only the explicit switch may remove it.
		on := &workspacepkg.ResolvedWorkspace{
			ID: "ws-skills-on", ProfileName: "pv2", Config: skillsScopeConfig(true),
		}
		effectiveOn, err := registry.ForAgentDefSession(
			t.Context(), on, compozyconfig.AgentDef{Name: "coder"}, "sess-skills-on",
		)
		if err != nil {
			t.Fatalf("ForAgentDefSession() error = %v", err)
		}
		runtimeOn := findSkill(t, effectiveOn, "compozy")
		if !runtimeOn.Enabled {
			t.Fatalf("bundled runtime skill Enabled = false, want the reserved skill to stay enabled")
		}
		if runtimeOn.Source != SourceBundled {
			t.Fatalf("bundled runtime skill Source = %v, want the bundled source", runtimeOn.Source)
		}
		if catalog := BuildCatalog(effectiveOn); !strings.Contains(catalog, `name="compozy"`) {
			t.Fatalf("agent catalog = %q, want the reserved runtime skill for a skills-on profile", catalog)
		}
	})
}

// Invariant: the workspace projection and the agent projection resolve the same trio —
// the bundled runtime skill, the scope's own skills-off switch, and the agent's own
// disabled list — in the same order. The switch lands last on both paths, so a scope that
// turned skills off loses the reserved runtime skill on the workspace path exactly as it
// does on the agent path. Owner: skills registry; canonical suite: skills registry scope
// isolation.
func TestProfileSkillsOffReachesTheBundledRuntimeSkillOnEveryProjection(t *testing.T) {
	t.Parallel()

	t.Run("Should drop the bundled runtime skill from every projection of a skills-off scope", func(t *testing.T) {
		t.Parallel()

		registry := newTestRegistry(t, RegistryConfig{BundledFS: bundledRuntimeSkillFixture()})
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}

		off := &workspacepkg.ResolvedWorkspace{
			ID: "ws-triplet-off", ProfileName: "pv1", Config: skillsScopeConfig(false),
		}

		workspaceSkills, err := registry.ForWorkspace(t.Context(), off)
		if err != nil {
			t.Fatalf("ForWorkspace() error = %v", err)
		}
		if runtime := findSkill(t, workspaceSkills, "compozy"); runtime.Enabled {
			t.Fatalf(
				"workspace projection kept the bundled runtime skill enabled: %#v",
				runtime,
			)
		}

		agentSkills, err := registry.ForAgentDefSession(
			t.Context(), off, compozyconfig.AgentDef{Name: "coder"}, "sess-triplet-off",
		)
		if err != nil {
			t.Fatalf("ForAgentDefSession() error = %v", err)
		}
		if runtime := findSkill(t, agentSkills, "compozy"); runtime.Enabled {
			t.Fatalf(
				"agent projection kept the bundled runtime skill enabled: %#v",
				runtime,
			)
		}

		candidates, err := registry.CommandCandidatesForAgentDefSession(
			t.Context(), off, compozyconfig.AgentDef{Name: "coder"}, "sess-triplet-off",
		)
		if err != nil {
			t.Fatalf("CommandCandidatesForAgentDefSession() error = %v", err)
		}
		for _, candidate := range candidates {
			if candidate.Skill == nil || candidate.Skill.Meta.Name != "compozy" {
				continue
			}
			if candidate.Available {
				t.Fatalf(
					"command candidate for %q Available = true, want the profile's skills-off switch to remove it",
					candidate.Skill.Meta.Name,
				)
			}
		}
	})
}

// Invariant: one profile that turns skills off never reaches another profile's skills. The
// switch is scoped to the profile that declared it, so the reserved runtime skill and every
// other skill stay enabled for a profile that never declared the switch. Owner: skills
// registry; canonical suite: skills registry scope isolation.
func TestProfileSkillsOffDoesNotReachAnotherProfile(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the other profile's bundled runtime skill enabled", func(t *testing.T) {
		t.Parallel()

		registry := newTestRegistry(t, RegistryConfig{BundledFS: bundledRuntimeSkillFixture()})
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}

		off := &workspacepkg.ResolvedWorkspace{
			ID: "ws-isolated-off", ProfileName: "pv1", Config: skillsScopeConfig(false),
		}
		if _, err := registry.ForAgentDefSession(
			t.Context(), off, compozyconfig.AgentDef{Name: "coder"}, "sess-isolated-off",
		); err != nil {
			t.Fatalf("ForAgentDefSession() error = %v", err)
		}

		on := &workspacepkg.ResolvedWorkspace{
			ID: "ws-isolated-on", ProfileName: "pv2", Config: skillsScopeConfig(true),
		}
		effective, err := registry.ForAgentDefSession(
			t.Context(), on, compozyconfig.AgentDef{Name: "coder"}, "sess-isolated-on",
		)
		if err != nil {
			t.Fatalf("ForAgentDefSession() error = %v", err)
		}
		if runtime := findSkill(t, effective, "compozy"); !runtime.Enabled {
			t.Fatal("another profile lost the bundled runtime skill, want the switch scoped to its own profile")
		}
	})
}
