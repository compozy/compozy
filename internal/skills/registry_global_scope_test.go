package skills

import (
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// Invariant: the installation-wide skills switch reaches every scope that carries no
// configuration layer of its own. The shared registry exists whenever any scope can have
// skills enabled, so a scope without a layer must not inherit "enabled" from that fact: the
// installation's own choice still applies to it. Owner: skills registry; canonical suite:
// skills registry global scope.
func TestGlobalSkillsSwitchReachesScopesWithoutALayer(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should keep skills off for a default profile read when the installation turned them off",
		func(t *testing.T) {
			t.Parallel()

			// The installation turned skills off, and another profile turned them on, so the shared
			// registry exists for that profile. A default-profile read carries no layer of its own,
			// so it inherits the installation's choice.
			registry := newTestRegistry(t, RegistryConfig{
				BundledFS:     bundledRuntimeSkillFixture(),
				SkillsEnabled: new(false),
			})
			if err := registry.LoadAll(t.Context()); err != nil {
				t.Fatalf("LoadAll() error = %v", err)
			}

			effective, err := registry.ForAgentDefSession(
				t.Context(),
				nil,
				compozyconfig.AgentDef{Name: "coder"},
				"sess-global-skills-off",
			)
			if err != nil {
				t.Fatalf("ForAgentDefSession() error = %v", err)
			}
			runtime := findSkill(t, effective, "compozy")
			if runtime.Enabled {
				t.Fatalf(
					"bundled runtime skill Enabled = true, want the installation's skills-off switch to disable it: %#v",
					runtime,
				)
			}
		},
	)

	t.Run("Should keep skills on for a default profile read when the installation left them on", func(t *testing.T) {
		t.Parallel()

		registry := newTestRegistry(t, RegistryConfig{
			BundledFS:     bundledRuntimeSkillFixture(),
			SkillsEnabled: new(true),
		})
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}

		effective, err := registry.ForAgentDefSession(
			t.Context(),
			nil,
			compozyconfig.AgentDef{Name: "coder"},
			"sess-global-skills-on",
		)
		if err != nil {
			t.Fatalf("ForAgentDefSession() error = %v", err)
		}
		runtime := findSkill(t, effective, "compozy")
		if !runtime.Enabled {
			t.Fatalf("bundled runtime skill Enabled = false, want the installation's skills-on switch to keep it")
		}
	})

	t.Run("Should keep a scope that states its own choice independent of the installation", func(t *testing.T) {
		t.Parallel()

		// The installation turned skills off, but this scope's own layer turns them on: the
		// scope's choice wins for that scope, and the installation's choice does not reach it.
		registry := newTestRegistry(t, RegistryConfig{
			BundledFS:     bundledRuntimeSkillFixture(),
			SkillsEnabled: new(false),
		})
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}

		on := &workspacepkg.ResolvedWorkspace{
			ID: "ws-skills-on", ProfileName: "pv2", Config: skillsScopeConfig(true),
		}
		effective, err := registry.ForAgentDefSession(
			t.Context(), on, compozyconfig.AgentDef{Name: "coder"}, "sess-scope-skills-on",
		)
		if err != nil {
			t.Fatalf("ForAgentDefSession() error = %v", err)
		}
		runtime := findSkill(t, effective, "compozy")
		if !runtime.Enabled {
			t.Fatalf("bundled runtime skill Enabled = false, want the scope's own skills-on switch to keep it")
		}
	})
}
