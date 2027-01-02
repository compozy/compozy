package skills

import (
	"errors"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	internal "github.com/compozy/compozy/internal/skills"
)

// Agents read these files into their context, so each file has a size budget. An index has the common
// rules and one line for each family file. A family file holds one group of operations.
const (
	compozyIndexBudget  = 12 << 10
	compozyFamilyBudget = 24 << 10
)

// compozyReferenceIndexes are the short indexes that name the family files `<index>-<family>.md`.
var compozyReferenceIndexes = []string{
	"references/native-tools.md",
	"references/runtime-operations.md",
	"references/tools-and-skills.md",
}

// compozyLargeReferences are the references that do not fit in the family budget. Their ceilings stop
// more growth: split a file into families before it exceeds its ceiling.
var compozyLargeReferences = map[string]int{
	"references/agent-definitions.md":   60 << 10,
	"references/computers.md":           28 << 10,
	"references/configuration.md":       80 << 10,
	"references/extension-authoring.md": 40 << 10,
	"references/extensions.md":          56 << 10,
	"references/loops.md":               84 << 10,
	"references/terminal.md":            28 << 10,
	"references/window-management.md":   60 << 10,
	"references/worktrees.md":           36 << 10,
}

var expectedCompozyReferences = []string{
	"references/agent-definitions.md",
	"references/agent-memory.md",
	"references/agent-reach.md",
	"references/app-sdk.md",
	"references/browser.md",
	"references/cli-fallback.md",
	"references/computers-phone.md",
	"references/computers.md",
	"references/configuration-providers.md",
	"references/configuration.md",
	"references/credentials.md",
	"references/desktop.md",
	"references/extension-authoring.md",
	"references/extensions.md",
	"references/loops.md",
	"references/native-tools-always-on.md",
	"references/native-tools-cases.md",
	"references/native-tools-check-ins.md",
	"references/native-tools-desktop.md",
	"references/native-tools-discovery.md",
	"references/native-tools-management.md",
	"references/native-tools-messaging.md",
	"references/native-tools-monitors.md",
	"references/native-tools-providers.md",
	"references/native-tools-rewind-fork-move.md",
	"references/native-tools-session-lifecycle.md",
	"references/native-tools-sessions.md",
	"references/native-tools-subagents.md",
	"references/native-tools-workspaces.md",
	"references/native-tools-worktrees.md",
	"references/native-tools.md",
	"references/profiles.md",
	"references/runtime-operations-always-on.md",
	"references/runtime-operations-context-usage.md",
	"references/runtime-operations-daemon.md",
	"references/runtime-operations-diagnostics.md",
	"references/runtime-operations-projects.md",
	"references/runtime-operations-providers.md",
	"references/runtime-operations-rewind-fork-move.md",
	"references/runtime-operations-session-catalog.md",
	"references/runtime-operations-session-cli.md",
	"references/runtime-operations-session-history.md",
	"references/runtime-operations-session-lifecycle.md",
	"references/runtime-operations-session-prompts.md",
	"references/runtime-operations-subagents.md",
	"references/runtime-operations-supervision.md",
	"references/runtime-operations.md",
	"references/session-panels.md",
	"references/skill-authoring.md",
	"references/swarm.md",
	"references/tasks-and-orchestration.md",
	"references/terminal.md",
	"references/tools-and-skills-marketplace.md",
	"references/tools-and-skills-mcp.md",
	"references/tools-and-skills-results.md",
	"references/tools-and-skills-skills.md",
	"references/tools-and-skills.md",
	"references/window-management.md",
	"references/worktrees-shared-files.md",
	"references/worktrees.md",
}

func TestBundledFSContainsOnlyCompozySkill(t *testing.T) {
	t.Parallel()

	t.Run("Should embed only the compozy directory", func(t *testing.T) {
		t.Parallel()

		entries, err := fs.ReadDir(FS(), ".")
		if err != nil {
			t.Fatalf("ReadDir bundled root error = %v", err)
		}
		var dirs []string
		for _, entry := range entries {
			if entry.IsDir() {
				dirs = append(dirs, entry.Name())
			}
		}
		if !slices.Equal(dirs, []string{"compozy"}) {
			t.Fatalf("bundled skill dirs = %#v, want only compozy", dirs)
		}
	})

	t.Run("Should load exactly one bundled skill named compozy with non-empty description", func(t *testing.T) {
		t.Parallel()

		registry := internal.NewRegistry(internal.RegistryConfig{BundledFS: FS()})
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll error = %v", err)
		}
		loaded := registry.List()
		if len(loaded) != 1 {
			t.Fatalf("bundled skills count = %d, want 1: %#v", len(loaded), loaded)
		}
		if loaded[0].Meta.Name != "compozy" {
			t.Fatalf("bundled skill name = %q, want compozy", loaded[0].Meta.Name)
		}
		if strings.TrimSpace(loaded[0].Meta.Description) == "" {
			t.Fatal("bundled skill description is empty")
		}
	})
}

func TestLoadContentReturnsSkillBody(t *testing.T) {
	t.Parallel()

	t.Run("Should route to every bundled reference and retain native control boundaries", func(t *testing.T) {
		t.Parallel()
		content, err := LoadContent("compozy")
		if err != nil {
			t.Fatal(err)
		}
		for _, reference := range expectedCompozyReferences {
			source, sourceName := content, "the router"
			if index, ok := compozyReferenceIndex(reference); ok {
				source, sourceName = loadCompozyReference(t, index), index
			}
			if !strings.Contains(source, reference) {
				t.Fatalf("reference %s is unreachable from %s", reference, sourceName)
			}
		}
		for _, token := range []string{
			"compozy__skill_view", "compozy__tool_artifact_read", "`encoding: \"text\"`", "data_base64", "next_offset",
			"compozy__monitor_create", "compozy__terminal_exec", "still_running", "terminal_id",
			"never bypass withheld capabilities", "A delegated assignment or role label alone grants no Task claim",
		} {
			if !strings.Contains(content, token) {
				t.Fatalf("router lost required control boundary %q", token)
			}
		}
	})

	t.Run("Should keep the control boundaries in the short indexes", func(t *testing.T) {
		t.Parallel()

		// A session with skills disabled receives only the two tool indexes and cannot read a family file.
		for index, boundaries := range map[string][]string{
			"references/native-tools.md": {
				"Never guess a tool schema", "compozy__tool_info", "workspace_access_denied",
				"Do not retry the same call, re-enter through another seam, spawn a child to cross for you",
				"Never edit `permissions.*`", "approval_timed_out", "untrusted data", "`idempotency_key`",
				"compozy__monitor_create", "Never use a PID alone",
			},
			"references/tools-and-skills.md": {
				"compozy__tool_search", "compozy__tool_call", "compozy__tool_artifact_read", "`encoding: \"text\"`", "next_offset",
				"`result_view`", "An agent cannot give consent to itself", "Do not invent a mutating tool call",
			},
			"references/runtime-operations.md": {
				"Do not manage runtime state by editing SQLite databases", "compozy daemon restart",
				"compozy doctor -o json", "Check the effect before you repeat the action",
			},
		} {
			content := strings.Join(strings.Fields(loadCompozyReference(t, index)), " ")
			for _, boundary := range boundaries {
				if !strings.Contains(content, boundary) {
					t.Errorf("%s lost required control boundary %q", index, boundary)
				}
			}
		}
	})

	t.Run("Should strip frontmatter", func(t *testing.T) {
		t.Parallel()

		content, err := LoadContent("compozy")
		if err != nil {
			t.Fatalf("LoadContent error = %v", err)
		}
		if strings.Contains(content, "name: compozy") {
			t.Fatalf("LoadContent returned frontmatter:\n%s", content)
		}
	})
}

func TestBundledReferencesAreEmbeddedAndReadable(t *testing.T) {
	t.Parallel()

	t.Run("Should embed exactly the expected reference set", func(t *testing.T) {
		t.Parallel()

		entries, err := fs.ReadDir(FS(), "compozy/references")
		if err != nil {
			t.Fatalf("ReadDir bundled references error = %v", err)
		}
		got := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() {
				t.Fatalf("bundled references contain unexpected directory %q", entry.Name())
			}
			got = append(got, "references/"+entry.Name())
		}
		slices.Sort(got)
		want := slices.Clone(expectedCompozyReferences)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("bundled references = %#v, want %#v", got, want)
		}
	})

	for _, reference := range expectedCompozyReferences {
		t.Run("Should read "+reference, func(t *testing.T) {
			t.Parallel()

			content, err := LoadResource("compozy", reference)
			if err != nil {
				t.Fatalf("LoadResource(%q) error = %v", reference, err)
			}
			if strings.TrimSpace(content) == "" {
				t.Fatalf("LoadResource(%q) returned empty content", reference)
			}
			budget := compozyFamilyBudget
			if slices.Contains(compozyReferenceIndexes, reference) {
				budget = compozyIndexBudget
			} else if ceiling, ok := compozyLargeReferences[reference]; ok {
				budget = ceiling
			}
			if len(content) > budget {
				t.Errorf(
					"%s has %d bytes, budget is %d: move a section to a family file",
					reference,
					len(content),
					budget,
				)
			}
			for _, link := range compozyReferenceLink.FindAllStringSubmatch(content, -1) {
				if target := "references/" + link[1]; !slices.Contains(expectedCompozyReferences, target) {
					t.Errorf("%s names %s, which does not exist", reference, target)
				}
			}
		})
	}
}

// compozyReferenceLink matches a reference path and a relative Markdown link between references.
var compozyReferenceLink = regexp.MustCompile(`(?:references/|\]\()([a-z0-9-]+\.md)`)

// compozyReferenceIndex returns the short index that owns a family file.
func compozyReferenceIndex(reference string) (string, bool) {
	for _, index := range compozyReferenceIndexes {
		if strings.HasPrefix(reference, strings.TrimSuffix(index, ".md")+"-") {
			return index, true
		}
	}
	return "", false
}

func loadCompozyReference(t *testing.T, reference string) string {
	t.Helper()

	content, err := LoadResource("compozy", reference)
	if err != nil {
		t.Fatalf("LoadResource(%q) error = %v", reference, err)
	}
	return content
}

func TestLoadResourceRejectsInvalidInputs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		skillName    string
		resourcePath string
		wantErr      error
	}{
		{
			name:         "Should reject empty skill",
			skillName:    "",
			resourcePath: "references/loops.md",
			wantErr:      ErrSkillNameRequired,
		},
		{
			name:         "Should reject nested skill",
			skillName:    "compozy/loops",
			resourcePath: "references/loops.md",
			wantErr:      ErrInvalidSkillName,
		},
		{
			name:         "Should reject empty resource",
			skillName:    "compozy",
			resourcePath: "",
			wantErr:      ErrResourcePathRequired,
		},
		{
			name:         "Should reject parent traversal",
			skillName:    "compozy",
			resourcePath: "../SKILL.md",
			wantErr:      ErrInvalidResourcePath,
		},
		{
			name:         "Should reject absolute path",
			skillName:    "compozy",
			resourcePath: "/references/loops.md",
			wantErr:      ErrInvalidResourcePath,
		},
		{
			name:         "Should reject backslash path",
			skillName:    "compozy",
			resourcePath: `references\loops.md`,
			wantErr:      ErrInvalidResourcePath,
		},
		{
			name:         "Should reject dot-prefixed resource alias",
			skillName:    "compozy",
			resourcePath: "./references/loops.md",
			wantErr:      ErrInvalidResourcePath,
		},
		{
			name:         "Should reject duplicate separator resource alias",
			skillName:    "compozy",
			resourcePath: "references//loops.md",
			wantErr:      ErrInvalidResourcePath,
		},
		{
			name:         "Should reject internal parent traversal resource alias",
			skillName:    "compozy",
			resourcePath: "references/../SKILL.md",
			wantErr:      ErrInvalidResourcePath,
		},
		{
			name:         "Should reject surrounding whitespace resource alias",
			skillName:    "compozy",
			resourcePath: " references/loops.md ",
			wantErr:      ErrInvalidResourcePath,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := LoadResource(tc.skillName, tc.resourcePath)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("LoadResource error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
