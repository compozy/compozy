package skills

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"

	internal "github.com/compozy/compozy/internal/skills"
)

var expectedCompozyReferences = []string{
	"references/agent-definitions.md",
	"references/agent-memory.md",
	"references/app-sdk.md",
	"references/browser.md",
	"references/cli-fallback.md",
	"references/computers.md",
	"references/configuration.md",
	"references/desktop.md",
	"references/extension-authoring.md",
	"references/extensions.md",
	"references/loops.md",
	"references/native-tools.md",
	"references/profiles.md",
	"references/runtime-operations.md",
	"references/session-panels.md",
	"references/skill-authoring.md",
	"references/swarm.md",
	"references/tasks-and-orchestration.md",
	"references/terminal.md",
	"references/tools-and-skills.md",
	"references/window-management.md",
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
			if !strings.Contains(content, reference) {
				t.Fatalf("reference %s is unreachable from the router", reference)
			}
		}
		for _, token := range []string{
			"compozy__skill_view", "compozy__tool_artifact_read", "data_base64", "next_offset",
			"compozy__monitor_create", "compozy__terminal_exec", "still_running", "terminal_id",
			"never bypass withheld capabilities", "A delegated assignment or role label alone grants no Task claim",
		} {
			if !strings.Contains(content, token) {
				t.Fatalf("router lost required control boundary %q", token)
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
		})
	}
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
