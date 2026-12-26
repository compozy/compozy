package speccycle

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

// Suite owns the published resource inventory, agent kinds and portable payload contract.
func TestEmbeddedResources(t *testing.T) {
	t.Parallel()
	t.Run("Should read test ownership from the shipped slice examples", func(t *testing.T) {
		t.Parallel()
		for _, path := range []string{"skills/cy-create-spec/SKILL.md", "agents/spec_conductor/AGENT.md"} {
			data, err := fs.ReadFile(FS(), path)
			if err != nil {
				t.Fatal(err)
			}
			plan, ok := parsePlan(string(data))
			if !ok || len(plan) != 2 || !plan[0].TestsKnown || !plan[1].TestsKnown ||
				!overviewIDs(plan[0].Tests)["UT-001"] ||
				!overviewIDs(plan[1].Tests)["IT-001"] {
				t.Fatalf("plan from %s = %#v, valid %t", path, plan, ok)
			}
		}
	})
	t.Run("Should resolve the four published agent kinds and the always-on level", func(t *testing.T) {
		t.Parallel()
		icons := map[string]string{
			"spec_conductor": "list-checks", "code_implementer": "code-xml", "reviewer": "scan-eye",
		}
		for name, kind := range map[string]string{
			"orchestrator":     "always_on",
			"spec_conductor":   "on_demand",
			"code_implementer": "on_demand",
			"reviewer":         "on_demand",
		} {
			data, err := fs.ReadFile(FS(), "agents/"+name+"/AGENT.md")
			if err != nil {
				t.Fatal(err)
			}
			agent, err := compozyconfig.ParseAgentDef(data)
			if err != nil {
				t.Fatal(err)
			}
			if agent.Name != name || agent.Kind != kind {
				t.Fatalf("agent = %s/%s, want %s/%s", agent.Name, agent.Kind, name, kind)
			}
			// #1200: shipped always-on agents run unattended at auto, which degrades
			// to approve-edits on a provider without a reviewer mode.
			if kind == "always_on" && agent.Permissions != string(compozyconfig.PermissionModeAuto) {
				t.Fatalf("%s permissions = %q, want auto", name, agent.Permissions)
			}
			// #1259: an on-demand built-in reads as part of the app, a bare icon without its plate;
			// an always-on built-in keeps its generated face like every other always-on agent.
			appearance, err := agent.ResolveAppearance()
			if err != nil {
				t.Fatalf("%s appearance: %v", name, err)
			}
			if kind == "always_on" && (appearance["avatar"] != "generated" || appearance["seed"] != name) ||
				kind == "on_demand" && (appearance["avatar"] != "icon" || appearance["icon"] != icons[name] ||
					appearance["background"] != "none") {
				t.Fatalf("%s (%s) appearance = %#v", name, kind, appearance)
			}
		}
	})
	t.Run("Should publish four agents three skills and the described panel provider", func(t *testing.T) {
		t.Parallel()
		manifest, err := extensionpkg.LoadManifest(".")
		if err != nil {
			t.Fatal(err)
		}
		tool, exists := manifest.Resources.Tools["render_overview"]
		if !exists || tool.ConcurrencySafe {
			t.Fatal("overview publication must be serialized")
		}
		definition, err := Describe()
		if err != nil {
			t.Fatal(err)
		}
		if len(manifest.Resources.Tools) != len(definition.Tools) || len(definition.Tools) != 3 ||
			len(manifest.Resources.Loops) != 0 || !slices.Equal(manifest.Capabilities.Provides, definition.Provides) {
			t.Fatalf("manifest does not mirror provider: %+v", manifest.Resources)
		}
		if len(definition.Resources.SessionPanels) != 1 ||
			definition.Resources.SessionPanels[0].Source.Tool != panelReadTool {
			t.Fatalf("provider session panels = %+v", definition.Resources.SessionPanels)
		}
		for dir, want := range map[string][]string{
			"agents": {"code_implementer", "orchestrator", "reviewer", "spec_conductor"},
			"skills": {"cy-create-spec", "cy-spec-page", "git-rebase"},
		} {
			entries, err := fs.ReadDir(FS(), dir)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			if !slices.Equal(names, want) {
				t.Fatalf("%s = %v, want %v", dir, names, want)
			}
		}
		if _, err := fs.Stat(FS(), "loops"); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("loops stat = %v, want absent", err)
		}
	})
	t.Run("Should keep shipped agents and skills portable", func(t *testing.T) {
		t.Parallel()
		err := fs.WalkDir(FS(), ".", func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || !strings.HasPrefix(path, "agents/") && !strings.HasPrefix(path, "skills/") {
				return nil
			}
			data, err := fs.ReadFile(FS(), path)
			if err != nil {
				return err
			}
			for _, forbidden := range []string{
				"CodeRabbit", "Greptile", "React Doctor", "make gate", "gpt-", "claude-", "gh pr",
			} {
				if strings.Contains(string(data), forbidden) {
					t.Errorf("%s contains project-specific %q", path, forbidden)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}
