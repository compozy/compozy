package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/BurntSushi/toml"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/frontmatter"
	"github.com/compozy/compozy/internal/reasoning"
	"github.com/compozy/compozy/internal/resources"
	speedpkg "github.com/compozy/compozy/internal/speed"
)

func TestAgentDefinitionLifecycleHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should classify global workspace additional and unknown definition roots", func(t *testing.T) {
		t.Parallel()
		home, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		workspaceRoot := t.TempDir()
		additionalRoot := t.TempDir()
		tests := []struct {
			name          string
			path          string
			wantOrigin    AgentOrigin
			wantWorkspace string
		}{
			{
				name:       "global",
				path:       filepath.Join(home.AgentsDir, "coder", AgentDefinitionFileName),
				wantOrigin: AgentOriginGlobal,
			},
			{
				name:          "workspace",
				path:          filepath.Join(workspaceRoot, DirName, AgentsDirName, "coder", AgentDefinitionFileName),
				wantOrigin:    AgentOriginWorkspace,
				wantWorkspace: workspaceRoot,
			},
			{
				name:          "additional",
				path:          filepath.Join(additionalRoot, DirName, AgentsDirName, "coder", AgentDefinitionFileName),
				wantOrigin:    AgentOriginWorkspace,
				wantWorkspace: additionalRoot,
			},
			{name: "unknown", path: filepath.Join(t.TempDir(), "coder", AgentDefinitionFileName)},
		}
		for _, tc := range tests {
			t.Run("Should classify "+tc.name, func(t *testing.T) {
				t.Parallel()
				origin, workspace := AgentOriginFor(home, tc.path)
				if origin != tc.wantOrigin || workspace != tc.wantWorkspace {
					t.Fatalf(
						"AgentOriginFor(%q) = (%q, %q), want (%q, %q)",
						tc.path,
						origin,
						workspace,
						tc.wantOrigin,
						tc.wantWorkspace,
					)
				}
			})
		}
	})

	t.Run("Should render and digest semantic definitions canonically", func(t *testing.T) {
		t.Parallel()
		draft := AgentDefinitionDraft{
			Name:       "coder",
			Provider:   "codex",
			Speed:      speedpkg.SpeedFast,
			ACPOptions: []ACPOptionSelection{{ID: "thinking", BoolValue: new(true)}},
			Tools:      []string{"compozy__zeta", "compozy__alpha", "compozy__zeta"},
			Toolsets:   []string{"compozy__tasks", "compozy__catalog"},
			DenyTools:  []string{"compozy__write_*", "compozy__delete_*"},
			Skills:     AgentSkillsConfig{Disabled: []string{"zeta", "alpha"}},
			MCPServers: []MCPServer{{
				Name:      "zeta",
				Transport: MCPServerTransportStdio,
				Command:   "zeta",
				Env:       map[string]string{"ZETA": "2", "ALPHA": "1"},
				SecretEnv: map[string]string{"TOKEN_Z": "env:TOKEN_Z", "TOKEN_A": "env:TOKEN_A"},
			}, {
				Name:      "alpha",
				Transport: MCPServerTransportHTTP,
				URL:       "https://example.test/mcp",
				Auth: MCPAuthConfig{
					Registration: MCPAuthRegistrationPreRegistered,
					IssuerURL:    "https://example.test",
					ClientID:     "client",
					Scopes:       []string{"write", "read"},
				},
			}},
			Prompt: "Operate.",
		}
		first, firstAgent, err := RenderAgentDefinition(draft)
		if err != nil {
			t.Fatalf("RenderAgentDefinition(first) error = %v", err)
		}
		second, secondAgent, err := RenderAgentDefinition(draft)
		if err != nil {
			t.Fatalf("RenderAgentDefinition(second) error = %v", err)
		}
		if !bytes.Equal(first, second) {
			t.Fatalf("repeated render differs:\nfirst=%s\nsecond=%s", first, second)
		}
		if !slices.Equal(firstAgent.Tools, []string{"compozy__alpha", "compozy__zeta"}) ||
			!slices.Equal(secondAgent.Skills.Disabled, []string{"alpha", "zeta"}) {
			t.Fatalf("canonical agent ordering = %#v", firstAgent)
		}
		firstOptions := firstAgent.ACPOptionsValue()
		if firstAgent.SpeedValue() != speedpkg.SpeedFast || len(firstOptions) != 1 ||
			firstOptions[0].ID != "thinking" || firstOptions[0].BoolValue == nil ||
			!*firstOptions[0].BoolValue {
			t.Fatalf("canonical runtime defaults = %#v", firstAgent)
		}
		firstDigest, err := AgentDefinitionDigest(firstAgent)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest(first) error = %v", err)
		}
		secondDigest, err := AgentDefinitionDigest(secondAgent)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest(second) error = %v", err)
		}
		if firstDigest != secondDigest {
			t.Fatalf("equal definition digests = %q and %q", firstDigest, secondDigest)
		}
		changed := CloneAgentDef(firstAgent)
		changed.Prompt = "Changed."
		changedDigest, err := AgentDefinitionDigest(changed)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest(changed) error = %v", err)
		}
		if changedDigest == firstDigest {
			t.Fatalf("changed digest = %q, want different from %q", changedDigest, firstDigest)
		}
	})

	t.Run("Should remove the complete authored directory and report a repeated delete", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), AgentsDirName, "coder")
		agentsRoot := filepath.Dir(dir)
		path := filepath.Join(dir, AgentDefinitionFileName)
		writeFile(t, path, "definition")
		writeFile(t, filepath.Join(dir, "SOUL.md"), "soul")
		writeFile(t, filepath.Join(dir, "HEARTBEAT.md"), "heartbeat")
		writeFile(t, filepath.Join(dir, "mcp.json"), "{}")
		if err := DeleteAgentDefinition(agentsRoot, path); err != nil {
			t.Fatalf("DeleteAgentDefinition() error = %v", err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(deleted directory) error = %v, want os.ErrNotExist", err)
		}
		if err := DeleteAgentDefinition(agentsRoot, path); !errors.Is(err, ErrAgentDefinitionNotFound) ||
			!strings.Contains(err.Error(), path) {
			t.Fatalf("DeleteAgentDefinition(repeat) error = %v", err)
		}
	})

	t.Run("Should reject a shallow definition path without removing its parent", func(t *testing.T) {
		t.Parallel()
		parent := t.TempDir()
		definitionPath := filepath.Join(parent, AgentDefinitionFileName)
		sentinelPath := filepath.Join(parent, "sentinel")
		writeFile(t, definitionPath, "definition")
		writeFile(t, sentinelPath, "preserve")

		if err := DeleteAgentDefinition(filepath.Join(parent, AgentsDirName), definitionPath); err == nil ||
			!strings.Contains(err.Error(), "invalid agent definition delete target") {
			t.Fatalf("DeleteAgentDefinition(shallow path) error = %v, want invalid delete target", err)
		}
		if _, err := os.Stat(parent); err != nil {
			t.Fatalf("os.Stat(parent after rejected delete) error = %v", err)
		}
		if got, err := os.ReadFile(sentinelPath); err != nil || string(got) != "preserve" {
			t.Fatalf("sentinel after rejected delete = %q, error = %v", got, err)
		}
	})

	t.Run("Should reject symlinked deletion ancestry", func(t *testing.T) {
		t.Parallel()
		realAgentDir := filepath.Join(t.TempDir(), AgentsDirName, "coder")
		realDefinitionPath := filepath.Join(realAgentDir, AgentDefinitionFileName)
		sentinelPath := filepath.Join(realAgentDir, "sentinel")
		writeFile(t, realDefinitionPath, "definition")
		writeFile(t, sentinelPath, "preserve")

		t.Run("Should reject a symlinked agents directory", func(t *testing.T) {
			t.Parallel()
			linkedRoot := t.TempDir()
			linkedAgentsDir := filepath.Join(linkedRoot, AgentsDirName)
			if err := os.Symlink(filepath.Dir(realAgentDir), linkedAgentsDir); err != nil {
				t.Fatalf("os.Symlink(agents directory) error = %v", err)
			}
			linkedDefinitionPath := filepath.Join(linkedAgentsDir, "coder", AgentDefinitionFileName)
			if err := DeleteAgentDefinition(linkedAgentsDir, linkedDefinitionPath); err == nil ||
				!strings.Contains(err.Error(), "agents root") ||
				!strings.Contains(err.Error(), "must be a real directory") {
				t.Fatalf("DeleteAgentDefinition(symlinked agents directory) error = %v", err)
			}
			if _, err := os.Stat(sentinelPath); err != nil {
				t.Fatalf("os.Stat(sentinel after symlinked agents delete) error = %v", err)
			}
		})

		t.Run("Should reject a symlinked agent directory", func(t *testing.T) {
			t.Parallel()
			linkedAgentsDir := filepath.Join(t.TempDir(), AgentsDirName)
			if err := os.MkdirAll(linkedAgentsDir, 0o700); err != nil {
				t.Fatalf("os.MkdirAll(linked agents directory) error = %v", err)
			}
			linkedAgentDir := filepath.Join(linkedAgentsDir, "coder")
			if err := os.Symlink(realAgentDir, linkedAgentDir); err != nil {
				t.Fatalf("os.Symlink(agent directory) error = %v", err)
			}
			linkedDefinitionPath := filepath.Join(linkedAgentDir, AgentDefinitionFileName)
			if err := DeleteAgentDefinition(linkedAgentsDir, linkedDefinitionPath); err == nil ||
				!strings.Contains(err.Error(), "agent directory") ||
				!strings.Contains(err.Error(), "must be a real directory") {
				t.Fatalf("DeleteAgentDefinition(symlinked agent directory) error = %v", err)
			}
			if _, err := os.Stat(sentinelPath); err != nil {
				t.Fatalf("os.Stat(sentinel after symlinked agent delete) error = %v", err)
			}
		})
	})

	t.Run("Should reject invalid lifecycle paths before mutation", func(t *testing.T) {
		t.Parallel()
		validDraft := AgentDefinitionDraft{Name: "valid", Provider: "codex", Prompt: "Valid."}
		if _, err := CreateAgentDefFile("", validDraft, false); err == nil ||
			!strings.Contains(err.Error(), "agent definition path is required") {
			t.Fatalf("CreateAgentDefFile(empty path) error = %v, want required path", err)
		}
		invalidDraft := validDraft
		invalidDraft.Name = ""
		if _, err := CreateAgentDefFile(
			filepath.Join(t.TempDir(), AgentDefinitionFileName),
			invalidDraft,
			false,
		); !errors.Is(err, ErrInvalidAgentDefinition) {
			t.Fatalf("CreateAgentDefFile(invalid draft) error = %v, want ErrInvalidAgentDefinition", err)
		}
		if _, _, err := RenderAgentDefinition(invalidDraft); !errors.Is(err, ErrInvalidAgentDefinition) {
			t.Fatalf("RenderAgentDefinition(invalid draft) error = %v, want ErrInvalidAgentDefinition", err)
		}
		if _, err := AgentDefinitionDigest(AgentDef{}); !errors.Is(err, ErrInvalidAgentDefinition) {
			t.Fatalf("AgentDefinitionDigest(invalid definition) error = %v, want ErrInvalidAgentDefinition", err)
		}
		existingPath := filepath.Join(t.TempDir(), AgentDefinitionFileName)
		if _, err := CreateAgentDefFile(existingPath, validDraft, false); err != nil {
			t.Fatalf("CreateAgentDefFile(existing setup) error = %v", err)
		}
		if _, err := CreateAgentDefFile(existingPath, validDraft, false); !errors.Is(err, ErrAgentDefinitionExists) {
			t.Fatalf("CreateAgentDefFile(existing) error = %v, want ErrAgentDefinitionExists", err)
		}
		parentFile := filepath.Join(t.TempDir(), "parent-file")
		writeFile(t, parentFile, "not a directory")
		parentDefinitionPath := filepath.Join(parentFile, AgentDefinitionFileName)
		if _, err := CreateAgentDefFile(parentDefinitionPath, validDraft, false); err == nil ||
			!strings.Contains(err.Error(), "open config parent directory") {
			t.Fatalf("CreateAgentDefFile(non-directory parent) error = %v, want parent-open error", err)
		}
		if origin, workspace := AgentOriginFor(HomePaths{}, "not-an-agent.md"); origin != "" || workspace != "" {
			t.Fatalf("AgentOriginFor(invalid path) = (%q, %q), want empty classification", origin, workspace)
		}
		if err := DeleteAgentDefinition(filepath.Join(t.TempDir(), AgentsDirName), "not-an-agent.md"); err == nil ||
			!strings.Contains(err.Error(), "invalid agent definition source path") {
			t.Fatalf("DeleteAgentDefinition(invalid path) error = %v, want invalid source path", err)
		}
		agentsRoot := filepath.Join(t.TempDir(), AgentsDirName)
		directoryDefinition := filepath.Join(agentsRoot, "coder", AgentDefinitionFileName)
		if err := os.MkdirAll(directoryDefinition, 0o700); err != nil {
			t.Fatalf("MkdirAll(directory definition) error = %v", err)
		}
		if err := DeleteAgentDefinition(agentsRoot, directoryDefinition); err == nil ||
			!strings.Contains(err.Error(), "must be a regular file") {
			t.Fatalf("DeleteAgentDefinition(directory) error = %v, want regular-file error", err)
		}

		sourcePath := filepath.Join(t.TempDir(), "source", AgentDefinitionFileName)
		source, err := CreateAgentDefFile(sourcePath, AgentDefinitionDraft{
			Name: "source", Provider: "codex", Prompt: "Source.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile(source) error = %v", err)
		}
		draft := AgentDefinitionDraftFromDef(source)
		draft.Name = "target"
		if _, err := DuplicateAgentDefinition(AgentDef{}, t.TempDir(), draft); err == nil ||
			!strings.Contains(err.Error(), "invalid source agent definition path") {
			t.Fatalf("DuplicateAgentDefinition(invalid source) error = %v", err)
		}
		if _, err := DuplicateAgentDefinition(source, "", draft); err == nil ||
			!strings.Contains(err.Error(), "duplicate target directory is required") {
			t.Fatalf("DuplicateAgentDefinition(empty target) error = %v", err)
		}
		symlinkPath := filepath.Join(filepath.Dir(sourcePath), "AGENT.link")
		if err := os.Symlink(AgentDefinitionFileName, symlinkPath); err != nil {
			t.Fatalf("Symlink(AGENT.link) error = %v", err)
		}
		symlinkTarget := filepath.Join(t.TempDir(), "target")
		if _, err := DuplicateAgentDefinition(source, symlinkTarget, draft); err == nil ||
			!strings.Contains(err.Error(), "must not be a symlink") {
			t.Fatalf("DuplicateAgentDefinition(symlink sibling) error = %v", err)
		}
		if _, err := os.Stat(symlinkTarget); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(failed symlink target) error = %v, want os.ErrNotExist", err)
		}
	})

	t.Run("Should duplicate overrides and copy siblings without modifying the source", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		sourceDir := filepath.Join(root, "source")
		sourcePath := filepath.Join(sourceDir, AgentDefinitionFileName)
		sourceDraft := AgentDefinitionDraft{Name: "source", Provider: "codex", Prompt: "Source."}
		source, err := CreateAgentDefFile(sourcePath, sourceDraft, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile(source) error = %v", err)
		}
		siblings := map[string][]byte{
			"SOUL.md":          []byte("soul\n"),
			"HEARTBEAT.md":     []byte("heartbeat\n"),
			"mcp.json":         []byte(`{"servers":{"github":{"secret_env":{"TOKEN":"secret"}}}}`),
			"notes/context.md": []byte("nested context\n"),
		}
		for name, contents := range siblings {
			writeFile(t, filepath.Join(sourceDir, name), string(contents))
		}
		sourceBefore, err := os.ReadFile(sourcePath)
		if err != nil {
			t.Fatalf("ReadFile(source before) error = %v", err)
		}
		targetDir := filepath.Join(root, "target")
		targetDraft := AgentDefinitionDraftFromDef(source)
		targetDraft.Name = "target"
		targetDraft.Model = "gpt-5"
		duplicate, err := DuplicateAgentDefinition(source, targetDir, targetDraft)
		if err != nil {
			t.Fatalf("DuplicateAgentDefinition() error = %v", err)
		}
		if duplicate.Name != "target" || duplicate.Model != "gpt-5" {
			t.Fatalf("duplicate = %#v, want target with model override", duplicate)
		}
		for name, want := range siblings {
			got, err := os.ReadFile(filepath.Join(targetDir, name))
			if err != nil {
				t.Fatalf("ReadFile(target %s) error = %v", name, err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("target %s = %q, want %q", name, got, want)
			}
		}
		sourceAfter, err := os.ReadFile(sourcePath)
		if err != nil {
			t.Fatalf("ReadFile(source after) error = %v", err)
		}
		if !bytes.Equal(sourceBefore, sourceAfter) {
			t.Fatalf("source changed:\nbefore=%s\nafter=%s", sourceBefore, sourceAfter)
		}
		if _, err := DuplicateAgentDefinition(
			source,
			targetDir,
			targetDraft,
		); !errors.Is(
			err,
			ErrAgentDefinitionExists,
		) {
			t.Fatalf("DuplicateAgentDefinition(existing) error = %v, want ErrAgentDefinitionExists", err)
		}
	})

	t.Run("Should resolve concurrent duplicate names without clobbering the winner", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		sourcePath := filepath.Join(root, "source", AgentDefinitionFileName)
		source, err := CreateAgentDefFile(sourcePath, AgentDefinitionDraft{
			Name: "source", Provider: "codex", Prompt: "Source.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile(source) error = %v", err)
		}
		writeFile(t, filepath.Join(filepath.Dir(sourcePath), "SOUL.md"), "soul\n")

		targetDir := filepath.Join(root, "target")
		start := make(chan struct{})
		results := make(chan error, 2)
		var workers sync.WaitGroup
		for _, model := range []string{"gpt-5", "gpt-5-mini"} {
			workers.Go(func() {
				<-start
				draft := AgentDefinitionDraftFromDef(source)
				draft.Name = "target"
				draft.Model = model
				_, duplicateErr := DuplicateAgentDefinition(source, targetDir, draft)
				results <- duplicateErr
			})
		}
		close(start)
		workers.Wait()
		close(results)

		successes := 0
		conflicts := 0
		for result := range results {
			switch {
			case result == nil:
				successes++
			case errors.Is(result, ErrAgentDefinitionExists):
				conflicts++
			default:
				t.Fatalf("DuplicateAgentDefinition(concurrent) error = %v", result)
			}
		}
		if successes != 1 || conflicts != 1 {
			t.Fatalf("concurrent duplicate outcomes = (%d successes, %d conflicts), want (1, 1)", successes, conflicts)
		}
		loaded, err := LoadAgentDefFile(filepath.Join(targetDir, AgentDefinitionFileName))
		if err != nil {
			t.Fatalf("LoadAgentDefFile(target) error = %v", err)
		}
		if loaded.Model != "gpt-5" && loaded.Model != "gpt-5-mini" {
			t.Fatalf("target model = %q, want one complete winning definition", loaded.Model)
		}
		soulBody, err := os.ReadFile(filepath.Join(targetDir, "SOUL.md"))
		if err != nil {
			t.Fatalf("ReadFile(target SOUL.md) error = %v", err)
		}
		if string(soulBody) != "soul\n" {
			t.Fatalf("target SOUL.md = %q, want complete sibling copy", soulBody)
		}
	})
}

func TestSkillSourcePresetPolicy(t *testing.T) {
	t.Parallel()

	t.Run("Should expose the exact closed preset table", func(t *testing.T) {
		t.Parallel()

		got := SkillSourcePresets()
		want := []SkillSourcePreset{
			{
				Slug: SkillSourceCompozy, Label: "Compozy", AlwaysOn: true,
				WorkspaceNativeReaders: []string{}, GlobalNativeReaders: []string{},
			},
			{
				Slug: SkillSourceAgents, Label: "Agents", WorkspaceRel: ".agents/skills",
				GlobalPath: "~/.agents/skills", WorkspaceNativeReaders: []string{},
				GlobalNativeReaders: []string{}, DefaultOn: true,
			},
			{
				Slug: SkillSourceClaude, Label: "Claude", WorkspaceRel: ".claude/skills",
				GlobalPath: "~/.claude/skills", WorkspaceNativeReaders: []string{"claude"},
				GlobalNativeReaders: []string{"claude"},
			},
		}
		if !slices.EqualFunc(got, want, func(left SkillSourcePreset, right SkillSourcePreset) bool {
			return left.Slug == right.Slug && left.Label == right.Label &&
				left.WorkspaceRel == right.WorkspaceRel && left.GlobalPath == right.GlobalPath &&
				slices.Equal(left.WorkspaceNativeReaders, right.WorkspaceNativeReaders) &&
				slices.Equal(left.GlobalNativeReaders, right.GlobalNativeReaders) &&
				left.AlwaysOn == right.AlwaysOn && left.DefaultOn == right.DefaultOn
		}) {
			t.Fatalf("SkillSourcePresets() = %#v, want %#v", got, want)
		}
	})

	t.Run("Should reject an unknown preset with valid choices and a suggestion", func(t *testing.T) {
		t.Parallel()

		err := ValidateSkillSources([]string{"agnets"})
		validation, validationOK := errors.AsType[*SkillSourceValidationError](err)
		if !validationOK {
			t.Fatalf("ValidateSkillSources() error = %v, want SkillSourceValidationError", err)
		}
		if validation.Code != "unknown_skill_source" || validation.Suggestion != SkillSourceAgents ||
			!slices.Equal(validation.Valid, []string{SkillSourceAgents, SkillSourceClaude}) {
			t.Fatalf("ValidateSkillSources() error = %#v, want unknown source metadata", validation)
		}
		for _, fragment := range []string{`unknown skill source preset "agnets"`, "valid: agents, claude", `agents`} {
			if !strings.Contains(err.Error(), fragment) {
				t.Fatalf("ValidateSkillSources() error = %q, want fragment %q", err, fragment)
			}
		}
	})

	t.Run("Should allocate sanitized custom slugs deterministically", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		first := filepath.Join(root, "a", "Team Skills")
		second := filepath.Join(root, "b", "Team Skills")
		third := filepath.Join(root, "Audit Tools")
		forward := CustomSourceSlugs([]string{first, second})
		reversed := CustomSourceSlugs([]string{second, first})
		if !maps.Equal(forward, reversed) {
			t.Fatalf("CustomSourceSlugs() order changed allocation: %#v != %#v", forward, reversed)
		}
		firstCanonical := canonicalSkillSourcePath(first)
		secondCanonical := canonicalSkillSourcePath(second)
		if forward[firstCanonical] == forward[secondCanonical] ||
			!strings.HasPrefix(forward[firstCanonical], "team-skills-") ||
			!strings.HasPrefix(forward[secondCanonical], "team-skills-") {
			t.Fatalf("CustomSourceSlugs() collision allocation = %#v", forward)
		}
		expanded := CustomSourceSlugs([]string{second, third, first})
		if expanded[firstCanonical] != forward[firstCanonical] ||
			expanded[secondCanonical] != forward[secondCanonical] {
			t.Fatalf("CustomSourceSlugs() changed colliding slugs after unrelated addition: %#v", expanded)
		}
		if got := expanded[canonicalSkillSourcePath(third)]; got != "audit-tools" {
			t.Fatalf("CustomSourceSlugs() sanitized slug = %q, want audit-tools", got)
		}
	})

	t.Run("Should reject duplicate roots and non-workspace relative paths", func(t *testing.T) {
		t.Parallel()

		duplicate := SkillsConfig{
			Sources:       []string{SkillSourceAgents},
			CustomSources: []string{"~/.agents/skills"},
		}
		err := duplicate.ValidateForScope(WriteScopeUser)
		validation, validationOK := errors.AsType[*SkillSourceValidationError](err)
		if !validationOK || validation.Code != "duplicate_skill_source" ||
			validation.ExistingSource != SkillSourceAgents {
			t.Fatalf("ValidateForScope(duplicate) error = %#v", err)
		}

		relative := SkillsConfig{CustomSources: []string{"./rel/path"}}
		err = relative.ValidateForScope(WriteScopeUser)
		validation, validationOK = errors.AsType[*SkillSourceValidationError](err)
		if !validationOK || validation.Code != "invalid_source_path" ||
			!strings.Contains(err.Error(), "workspace-relative paths require workspace scope") {
			t.Fatalf("ValidateForScope(relative) error = %#v", err)
		}
		if err := relative.ValidateForScope(WriteScopeWorkspace); err != nil {
			t.Fatalf("ValidateForScope(workspace relative) error = %v", err)
		}
	})
}

func TestSkillRootResolutionAndIdentity(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve defaults enabled presets custom roots and compozy last", func(t *testing.T) {
		t.Parallel()

		operatorHome := t.TempDir()
		homePaths, err := ResolveHomePathsFrom(filepath.Join(operatorHome, DirName))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		workspaceRoot := t.TempDir()
		workspaceID := "workspace-stable"
		workspace := WorkspaceDiscoveryRoot{
			Dir: workspaceRoot, Source: WorkspaceDiscoverySourceWorkspace, WorkspaceID: workspaceID,
		}
		defaults := DefaultWithHome(homePaths).Skills

		global := ResolveGlobalSkillRoots(&defaults, homePaths)
		if got, want := rootSlugs(global), []string{SkillSourceAgents, SkillSourceCompozy}; !slices.Equal(got, want) {
			t.Fatalf("ResolveGlobalSkillRoots(default) slugs = %q, want %q", got, want)
		}
		if got, want := global[0].Dir, canonicalSkillSourcePath(
			filepath.Join(operatorHome, ".agents", "skills"),
		); got != want {
			t.Fatalf("agents global dir = %q, want %q", got, want)
		}
		workspaceRoots := workspace.SkillsDirs(&defaults)
		if got, want := rootSlugs(
			workspaceRoots,
		), []string{
			SkillSourceAgents,
			SkillSourceCompozy,
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("SkillsDirs(default) slugs = %q, want %q", got, want)
		}
		if workspaceRoots[0].ResourceScope.Kind != resources.ResourceScopeKindWorkspace ||
			workspaceRoots[0].WorkspaceID != workspaceID {
			t.Fatalf("workspace root ownership = %#v", workspaceRoots[0])
		}

		customDir := filepath.Join(operatorHome, "Team Skills")
		configured := defaults
		configured.Sources = []string{SkillSourceAgents, SkillSourceClaude}
		configured.CustomSources = []string{customDir}
		global = ResolveGlobalSkillRoots(&configured, homePaths)
		if got, want := rootSlugs(
			global,
		), []string{
			SkillSourceAgents,
			SkillSourceClaude,
			"team-skills",
			SkillSourceCompozy,
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("ResolveGlobalSkillRoots(configured) slugs = %q, want %q", got, want)
		}
		if global[2].Kind != RootKindCustom || !filepath.IsAbs(global[2].Dir) {
			t.Fatalf("custom global root = %#v, want absolute custom root", global[2])
		}
		if global[2].ResourceScope.Kind != resources.ResourceScopeKindUser || global[2].WorkspaceID != "" {
			t.Fatalf("custom global root ownership = %#v, want user scope without workspace id", global[2])
		}
		workspaceConfigured := workspace.SkillsDirs(&configured)
		if got, want := rootSlugs(workspaceConfigured), []string{
			SkillSourceAgents, SkillSourceClaude, "team-skills", SkillSourceCompozy,
		}; !slices.Equal(got, want) {
			t.Fatalf("SkillsDirs(configured) slugs = %q, want %q", got, want)
		}
		if workspaceConfigured[2].Kind != RootKindCustom ||
			workspaceConfigured[2].ResourceScope.Kind != resources.ResourceScopeKindWorkspace ||
			workspaceConfigured[2].WorkspaceID != workspaceID {
			t.Fatalf("workspace custom root ownership = %#v, want workspace scope", workspaceConfigured[2])
		}

		empty := SkillsConfig{Sources: []string{}, CustomSources: []string{}}
		if got := rootSlugs(
			ResolveGlobalSkillRoots(&empty, homePaths),
		); !slices.Equal(
			got,
			[]string{SkillSourceCompozy},
		) {
			t.Fatalf("ResolveGlobalSkillRoots(empty) slugs = %q", got)
		}
		if got := rootSlugs(workspace.SkillsDirs(&empty)); !slices.Equal(got, []string{SkillSourceCompozy}) {
			t.Fatalf("SkillsDirs(empty) slugs = %q", got)
		}
	})

	t.Run("Should resolve profile and workspace-profile source conventions", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		profileRoot := t.TempDir()
		customProfileRoot := filepath.Join(t.TempDir(), "profile-tools")
		profileConfig := SkillsConfig{
			Sources:       []string{SkillSourceAgents, SkillSourceClaude},
			CustomSources: []string{customProfileRoot},
		}
		profile := WorkspaceDiscoveryRoot{
			Dir: profileRoot, Source: WorkspaceDiscoverySourceProfile,
			ProfileID: "profile-marketing", ResourceScopeID: "profile-marketing",
		}
		profileRoots := profile.SkillsDirs(&profileConfig)
		if got, want := rootSlugs(profileRoots), []string{
			SkillSourceAgents, SkillSourceClaude, "profile-tools", SkillSourceCompozy,
		}; !slices.Equal(got, want) {
			t.Fatalf("profile root slugs = %q, want %q", got, want)
		}
		for _, root := range profileRoots {
			if root.ResourceScope.Kind != resources.ResourceScopeKindProfile || root.ProfileID != "profile-marketing" {
				t.Fatalf("profile root ownership = %#v", root)
			}
		}

		workspaceProfileConfig := SkillsConfig{
			Sources:       []string{SkillSourceAgents, SkillSourceClaude},
			CustomSources: []string{"team-tools"},
		}
		workspaceProfile := WorkspaceDiscoveryRoot{
			Dir:           filepath.Join(workspaceRoot, DirName, ProfilesDirName, "marketing"),
			WorkspaceRoot: workspaceRoot,
			Source:        WorkspaceDiscoverySourceWorkspaceProfile,
			ProfileID:     "profile-marketing", WorkspaceID: "workspace-stable",
			ResourceScopeID: "workspace-stable@pf:marketing",
		}
		workspaceProfileRoots := workspaceProfile.SkillsDirs(&workspaceProfileConfig)
		if got, want := rootSlugs(workspaceProfileRoots), []string{
			SkillSourceAgents, SkillSourceClaude, "team-tools", SkillSourceCompozy,
		}; !slices.Equal(got, want) {
			t.Fatalf("workspace-profile root slugs = %q, want %q", got, want)
		}
		if got, want := workspaceProfileRoots[2].Dir, canonicalSkillSourcePath(
			filepath.Join(workspaceRoot, "team-tools"),
		); got != want {
			t.Fatalf("workspace-profile custom dir = %q, want %q", got, want)
		}
		for _, root := range workspaceProfileRoots {
			if root.ResourceScope.Kind != resources.ResourceScopeKindWorkspaceProfile ||
				root.ProfileID != "profile-marketing" || root.WorkspaceID != "workspace-stable" {
				t.Fatalf("workspace-profile root ownership = %#v", root)
			}
		}
	})

	t.Run("Should keep root identity stable under ordering and display changes", func(t *testing.T) {
		t.Parallel()

		base := SkillRootSpec{
			Dir: filepath.Join(t.TempDir(), "skills"), Kind: RootKindCustom,
			ResourceScope: resources.ResourceScope{Kind: resources.ResourceScopeKindProfile, ID: "presentation-name"},
			ProfileID:     "profile-stable",
		}
		changedDisplay := base
		changedDisplay.SourceSlug = "different-display"
		changedDisplay.ResourceScope.ID = "renamed-presentation"
		if base.RootID() != changedDisplay.RootID() {
			t.Fatalf("RootID() changed with display-only fields: %q != %q", base.RootID(), changedDisplay.RootID())
		}
		restarted := SkillRootSpec{
			Dir: base.Dir, SourceSlug: base.SourceSlug, Kind: base.Kind,
			ResourceScope: base.ResourceScope, ProfileID: base.ProfileID, WorkspaceID: base.WorkspaceID,
		}
		if base.RootID() != restarted.RootID() {
			t.Fatalf("RootID() changed across equivalent reconstruction: %q != %q", base.RootID(), restarted.RootID())
		}
		otherProfile := base
		otherProfile.ProfileID = "profile-other"
		if base.RootID() == otherProfile.RootID() {
			t.Fatal("RootID() matched roots owned by different profiles")
		}
		workspaceOwned := base
		workspaceOwned.ResourceScope = resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspace,
			ID:   "workspace-a",
		}
		workspaceOwned.ProfileID = ""
		workspaceOwned.WorkspaceID = "workspace-a"
		if base.RootID() == workspaceOwned.RootID() {
			t.Fatal("RootID() matched roots in different resource scopes")
		}

		collisionRoot := t.TempDir()
		firstPath := filepath.Join(collisionRoot, "a", "team-skills")
		secondPath := filepath.Join(collisionRoot, "b", "team-skills")
		beforeCollision := SkillRootSpec{
			Dir: firstPath, SourceSlug: "team-skills", Kind: RootKindCustom,
			ResourceScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		}
		reallocated := beforeCollision
		reallocated.SourceSlug = CustomSourceSlugs([]string{firstPath, secondPath})[canonicalSkillSourcePath(firstPath)]
		if beforeCollision.RootID() != reallocated.RootID() {
			t.Fatalf(
				"RootID() changed after display slug reallocation: %q != %q",
				beforeCollision.RootID(),
				reallocated.RootID(),
			)
		}

		beforeRename := base
		afterRename := base
		afterRename.Dir = filepath.Join(filepath.Dir(base.Dir), "renamed-profile", "skills")
		if beforeRename.ProfileID != afterRename.ProfileID || beforeRename.RootID() == afterRename.RootID() {
			t.Fatalf(
				"profile rename identity/path result = (%q, %q), want stable owner and regenerated root",
				beforeRename.RootID(),
				afterRename.RootID(),
			)
		}
	})
}

func rootSlugs(roots []SkillRootSpec) []string {
	result := make([]string, len(roots))
	for index := range roots {
		result[index] = roots[index].SourceSlug
	}
	return result
}

func TestDuplicateAgentDefinitionWritesThroughTheHeldTargetParentAfterPathReplacement(t *testing.T) {
	t.Parallel()
	t.Run("Should duplicate only below the opened target parent", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("symlink permissions vary on Windows")
		}

		root := t.TempDir()
		sourcePath := filepath.Join(root, "source", AgentDefinitionFileName)
		source, err := CreateAgentDefFile(sourcePath, AgentDefinitionDraft{
			Name: "source", Provider: "codex", Prompt: "Source.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile(source) error = %v", err)
		}
		writeFile(t, filepath.Join(filepath.Dir(sourcePath), "SOUL.md"), "source soul\n")

		liveParent := filepath.Join(root, "live")
		archivedParent := filepath.Join(root, "archived")
		externalParent := filepath.Join(root, "external")
		if err := os.MkdirAll(liveParent, 0o700); err != nil {
			t.Fatalf("os.MkdirAll(live parent) error = %v", err)
		}
		if err := os.MkdirAll(externalParent, 0o700); err != nil {
			t.Fatalf("os.MkdirAll(external parent) error = %v", err)
		}
		sentinelPath := filepath.Join(externalParent, "target", AgentDefinitionFileName)
		writeFile(t, sentinelPath, "external sentinel\n")

		sourceDirectory, err := fileutil.OpenDirectory(filepath.Dir(source.SourcePath))
		if err != nil {
			t.Fatalf("fileutil.OpenDirectory(source) error = %v", err)
		}
		defer func() {
			if closeErr := sourceDirectory.Close(); closeErr != nil {
				t.Errorf("source Directory.Close() error = %v", closeErr)
			}
		}()
		targetParent, err := fileutil.OpenDirectory(liveParent)
		if err != nil {
			t.Fatalf("fileutil.OpenDirectory(target parent) error = %v", err)
		}
		defer func() {
			if closeErr := targetParent.Close(); closeErr != nil {
				t.Errorf("target Directory.Close() error = %v", closeErr)
			}
		}()
		if err := os.Rename(liveParent, archivedParent); err != nil {
			t.Fatalf("os.Rename(live parent) error = %v", err)
		}
		if err := os.Symlink(externalParent, liveParent); err != nil {
			t.Fatalf("os.Symlink(external parent) error = %v", err)
		}

		draft := AgentDefinitionDraftFromDef(source)
		draft.Name = "target"
		contents, _, err := RenderAgentDefinition(draft)
		if err != nil {
			t.Fatalf("RenderAgentDefinition(target) error = %v", err)
		}
		if err := duplicateAgentDefinitionInDirectories(
			sourceDirectory,
			targetParent,
			"target",
			filepath.Join(liveParent, "target"),
			contents,
		); err != nil {
			t.Fatalf("duplicateAgentDefinitionInDirectories() error = %v", err)
		}
		assertConfigSentinelUnchanged(t, sentinelPath, "external sentinel\n")
		if _, err := os.Stat(filepath.Join(archivedParent, "target", AgentDefinitionFileName)); err != nil {
			t.Fatalf("os.Stat(archived duplicate definition) error = %v", err)
		}
		if got, err := os.ReadFile(
			filepath.Join(archivedParent, "target", "SOUL.md"),
		); err != nil ||
			string(got) != "source soul\n" {
			t.Fatalf("archived duplicate SOUL.md = %q, error = %v", got, err)
		}
	})
}

func TestDeleteAgentDefinitionRemovesThroughTheHeldRootAfterPathReplacement(t *testing.T) {
	t.Parallel()
	t.Run("Should remove only below the opened agents root", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("symlink permissions vary on Windows")
		}

		root := t.TempDir()
		agentsRoot := filepath.Join(root, AgentsDirName)
		archivedRoot := filepath.Join(root, "archived-agents")
		externalRoot := filepath.Join(root, "external-agents")
		definitionPath := filepath.Join(agentsRoot, "coder", AgentDefinitionFileName)
		writeFile(t, definitionPath, "definition\n")
		writeFile(t, filepath.Join(agentsRoot, "coder", "SOUL.md"), "remove\n")
		externalSentinel := filepath.Join(externalRoot, "coder", "sentinel")
		writeFile(t, externalSentinel, "external sentinel\n")
		target, err := resolveAgentDeleteTarget(agentsRoot, definitionPath)
		if err != nil {
			t.Fatalf("resolveAgentDeleteTarget() error = %v", err)
		}

		directory, err := fileutil.OpenDirectory(agentsRoot)
		if err != nil {
			t.Fatalf("fileutil.OpenDirectory(agents root) error = %v", err)
		}
		defer func() {
			if closeErr := directory.Close(); closeErr != nil {
				t.Errorf("agents Directory.Close() error = %v", closeErr)
			}
		}()
		if err := os.Rename(agentsRoot, archivedRoot); err != nil {
			t.Fatalf("os.Rename(agents root) error = %v", err)
		}
		if err := os.Symlink(externalRoot, agentsRoot); err != nil {
			t.Fatalf("os.Symlink(external agents root) error = %v", err)
		}

		if err := deleteAgentDefinitionFromRoot(directory, target); err != nil {
			t.Fatalf("deleteAgentDefinitionFromRoot() error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(archivedRoot, "coder")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(archived definition) error = %v, want %v", err, os.ErrNotExist)
		}
		assertConfigSentinelUnchanged(t, externalSentinel, "external sentinel\n")
	})
}

func TestParseAgentDefValidFrontmatterAndBody(t *testing.T) {
	t.Parallel()

	t.Run("Should parse supported frontmatter and body", func(t *testing.T) {
		t.Parallel()

		agent, err := ParseAgentDef([]byte(`---
name: coder
provider: claude
model: claude-opus
reasoning_effort: max
speed: fast
acp_options:
  - id: context
    value_id: 1m
  - id: thinking
    bool_value: true
tools: ["compozy__skill_view", "mcp__github__*"]
toolsets: ["compozy__catalog"]
deny_tools: ["compozy__task_*"]
permissions: approve-reads
mcp_servers:
  - name: github
    command: npx
    args: ["-y", "@modelcontextprotocol/server-github"]
---

You are a senior Go engineer.
`))
		if err != nil {
			t.Fatalf("ParseAgentDef() error = %v", err)
		}

		if agent.Name != "coder" || agent.Provider != "claude" || agent.Model != "claude-opus" ||
			agent.ReasoningEffort != providerReasoningMaxKey || agent.SpeedValue() != speedpkg.SpeedFast {
			t.Fatalf("ParseAgentDef() = %#v", agent)
		}
		agentOptions := agent.ACPOptionsValue()
		if len(agentOptions) != 2 || agentOptions[0].ID != "context" ||
			agentOptions[0].ValueID != "1m" || agentOptions[0].BoolValue != nil ||
			agentOptions[1].ID != "thinking" || agentOptions[1].ValueID != "" ||
			agentOptions[1].BoolValue == nil || !*agentOptions[1].BoolValue {
			t.Fatalf("ParseAgentDef() ACPOptions = %#v", agentOptions)
		}
		if len(agent.Tools) != 2 {
			t.Fatalf("ParseAgentDef() Tools = %#v", agent.Tools)
		}
		if got, want := strings.Join(agent.Toolsets, ","), "compozy__catalog"; got != want {
			t.Fatalf("ParseAgentDef() Toolsets = %#v, want %q", agent.Toolsets, want)
		}
		if got, want := strings.Join(agent.DenyTools, ","), "compozy__task_*"; got != want {
			t.Fatalf("ParseAgentDef() DenyTools = %#v, want %q", agent.DenyTools, want)
		}
		if !strings.Contains(agent.Prompt, "senior Go engineer") {
			t.Fatalf("ParseAgentDef() Prompt = %q", agent.Prompt)
		}
		if len(agent.MCPServers) != 1 || agent.MCPServers[0].Name != "github" {
			t.Fatalf("ParseAgentDef() MCPServers = %#v", agent.MCPServers)
		}
	})
	t.Run("Should decode an ordered fallback chain from YAML and TOML frontmatter", func(t *testing.T) { // UT-005
		t.Parallel()

		const command = "CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp"
		want := []RoleFallback{
			{Provider: "claude", Model: "opus-4-8", Command: command},
			{Provider: "cursor", Model: "grok-4.6", ReasoningEffort: "high"},
		}
		for _, testCase := range []struct {
			name    string
			content string
		}{
			{
				name: "yaml",
				content: `---
name: reviewer
provider: claude
fallback_chain:
  - provider: claude
    model: opus-4-8
    command: "` + command + `"
  - provider: cursor
    model: grok-4.6
    reasoning_effort: high
---

You review pull requests.
`,
			},
			{
				name: "toml",
				content: `---
name = "reviewer"
provider = "claude"

[[fallback_chain]]
provider = "claude"
model = "opus-4-8"
command = "` + command + `"

[[fallback_chain]]
provider = "cursor"
model = "grok-4.6"
reasoning_effort = "high"
---

You review pull requests.
`,
			},
		} {
			t.Run("Should decode "+testCase.name, func(t *testing.T) {
				t.Parallel()

				agent, err := ParseAgentDef([]byte(testCase.content))
				if err != nil {
					t.Fatalf("ParseAgentDef(%s) error = %v", testCase.name, err)
				}
				if !reflect.DeepEqual(agent.FallbackChain, want) {
					t.Fatalf(
						"ParseAgentDef(%s).FallbackChain = %#v, want %#v",
						testCase.name,
						agent.FallbackChain,
						want,
					)
				}
				cloned := CloneAgentDef(agent)
				cloned.FallbackChain[0].Command = "changed"
				if agent.FallbackChain[0].Command != command {
					t.Fatalf("CloneAgentDef shares the fallback chain: %#v", agent.FallbackChain)
				}
			})
		}
	})

	t.Run("Should round-trip the fallback chain through rendering and the digest", func(t *testing.T) {
		t.Parallel()

		draft := AgentDefinitionDraft{
			Name:     "reviewer",
			Provider: "claude",
			Prompt:   "You review pull requests.",
			FallbackChain: []RoleFallback{
				{
					Provider: "claude",
					Model:    "opus-4-8",
					Command:  "CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp",
				},
			},
		}
		contents, agent, err := RenderAgentDefinition(draft)
		if err != nil {
			t.Fatalf("RenderAgentDefinition() error = %v", err)
		}
		if !strings.Contains(string(contents), "fallback_chain:") || len(agent.FallbackChain) != 1 {
			t.Fatalf("RenderAgentDefinition() = %q / %#v, want the chain persisted", contents, agent.FallbackChain)
		}
		withChain, err := AgentDefinitionDigest(agent)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest(with chain) error = %v", err)
		}
		agent.FallbackChain = nil
		withoutChain, err := AgentDefinitionDigest(agent)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest(without chain) error = %v", err)
		}
		if withChain == withoutChain {
			t.Fatal("AgentDefinitionDigest() ignores fallback_chain, want the chain in the CAS digest")
		}
	})
}

func TestParseAgentDefRejectsInvalidToolGrammar(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name: "ShouldRejectLegacySingleToolName",
			content: `---
name: coder
tools: ["bash"]
---

Prompt.
`,
			wantErr: "agent.tools[0]",
		},
		{
			name: "ShouldRejectGlobalWildcard",
			content: `---
name: coder
tools: ["*"]
---

Prompt.
`,
			wantErr: "agent.tools[0]",
		},
		{
			name: "ShouldRejectMidSegmentWildcard",
			content: `---
name: coder
tools: ["compozy__*__view"]
---

Prompt.
`,
			wantErr: "agent.tools[0]",
		},
		{
			name: "ShouldRejectDottedToolID",
			content: `---
name: coder
tools: ["compozy.skill_view"]
---

Prompt.
`,
			wantErr: "agent.tools[0]",
		},
		{
			name: "ShouldRejectLegacySingleToolsetName",
			content: `---
name: coder
toolsets: ["core"]
---

Prompt.
`,
			wantErr: "agent.toolsets[0]",
		},
		{
			name: "ShouldRejectDottedToolsetID",
			content: `---
name: coder
toolsets: ["compozy.core"]
---

Prompt.
`,
			wantErr: "agent.toolsets[0]",
		},
		{
			name: "ShouldRejectDenyToolSuffixWildcard",
			content: `---
name: coder
deny_tools: ["*__search"]
---

Prompt.
`,
			wantErr: "agent.deny_tools[0]",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := ParseAgentDef([]byte(tt.content))
			if err == nil {
				t.Fatal("ParseAgentDef() error = nil, want invalid tool grammar")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ParseAgentDef() error = %q, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestParseAgentDefAllowsDenyToolsToNarrowAllowedTools(t *testing.T) {
	t.Parallel()

	t.Run("Should allow deny tools to overlap allowed tools", func(t *testing.T) {
		t.Parallel()

		agent, err := ParseAgentDef([]byte(`---
name: coder
tools: ["compozy__skill_view"]
deny_tools: ["compozy__skill_view"]
---

Prompt.
`))
		if err != nil {
			t.Fatalf("ParseAgentDef() error = %v", err)
		}
		if got, want := strings.Join(agent.Tools, ","), "compozy__skill_view"; got != want {
			t.Fatalf("ParseAgentDef() Tools = %#v, want %q", agent.Tools, want)
		}
		if got, want := strings.Join(agent.DenyTools, ","), "compozy__skill_view"; got != want {
			t.Fatalf("ParseAgentDef() DenyTools = %#v, want %q", agent.DenyTools, want)
		}
	})
}

func TestParseAgentDefNormalizesCRLFAndPreservesConfigFrontmatterErrors(t *testing.T) {
	t.Parallel()

	agent, err := ParseAgentDef([]byte("---\r\nname: windows\r\nprovider: claude\r\n---\r\nPrompt on CRLF.\r\n"))
	if err != nil {
		t.Fatalf("ParseAgentDef() error = %v", err)
	}
	if got, want := agent.Prompt, "Prompt on CRLF."; got != want {
		t.Fatalf("ParseAgentDef() Prompt = %q, want %q", got, want)
	}

	if _, err := ParseAgentDef([]byte("plain markdown")); err == nil {
		t.Fatal("ParseAgentDef() missing frontmatter error = nil, want non-nil")
	} else if !errors.Is(err, ErrMissingAgentFrontmatter) || !errors.Is(err, frontmatter.ErrMissing) {
		t.Fatalf("ParseAgentDef() missing frontmatter error = %v, want mapped config + frontmatter sentinel", err)
	}

	if _, err := ParseAgentDef([]byte("---\nname: broken")); err == nil {
		t.Fatal("ParseAgentDef() unterminated frontmatter error = nil, want non-nil")
	} else if !errors.Is(err, ErrUnterminatedAgentFrontmatter) || !errors.Is(err, frontmatter.ErrUnterminated) {
		t.Fatalf("ParseAgentDef() unterminated frontmatter error = %v, want mapped config + frontmatter sentinel", err)
	}

	if _, err := ParseAgentDef([]byte("\ufeff---\nname: broken\n---\nPrompt.")); err == nil {
		t.Fatal("ParseAgentDef() BOM frontmatter error = nil, want non-nil")
	} else if !errors.Is(err, ErrBOMAgentFrontmatter) || !errors.Is(err, frontmatter.ErrBOM) {
		t.Fatalf("ParseAgentDef() BOM frontmatter error = %v, want mapped config + frontmatter sentinel", err)
	}

	if _, err := ParseAgentDef([]byte("---\nna\tme: broken\n---\nPrompt.")); err == nil {
		t.Fatal("ParseAgentDef() invalid key error = nil, want non-nil")
	} else if !errors.Is(err, ErrInvalidAgentFrontmatterKey) {
		t.Fatalf("ParseAgentDef() invalid key error = %v, want invalid key sentinel", err)
	}
}

func TestLoadAgentDefFromHomePath(t *testing.T) {
	homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}

	writeFile(t, filepath.Join(homePaths.AgentsDir, "coder", agentDefName), `---
name: coder
provider: claude
---

You write reliable code.
`)

	agent, err := LoadAgentDef("coder", homePaths)
	if err != nil {
		t.Fatalf("LoadAgentDef() error = %v", err)
	}
	if agent.Name != "coder" || agent.Provider != "claude" {
		t.Fatalf("LoadAgentDef() = %#v", agent)
	}
}

func TestParseAgentDefValidationFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
	}{
		{
			name: "ShouldRejectMissingName",
			content: `---
provider: claude
---

prompt`,
		},
		{
			name: "ShouldRejectMissingPrompt",
			content: `---
name: coder
provider: claude
---`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := ParseAgentDef([]byte(tt.content)); err == nil {
				t.Fatal("ParseAgentDef() error = nil, want non-nil")
			}
		})
	}

	t.Run("Should reject fallback routes with an unknown key or a missing model", func(t *testing.T) { // UT-006
		t.Parallel()

		_, err := ParseAgentDef([]byte(`---
name: reviewer
fallback_chain:
  - provider: claude
    model: opus-4-8
    comand: claude --acp
---

prompt`))
		assertErrorContains(t, err, "comand")
		_, err = ParseAgentDef([]byte(`---
name: reviewer
fallback_chain:
  - provider: claude
---

prompt`))
		assertErrorContains(t, err, `agent "reviewer" fallback_chain[0].model is required`)
		_, err = ParseAgentDef([]byte(`---
name: reviewer
fallback_chain:
  - provider: claude
    model: opus-4-8
    command: FOO=bar
---

prompt`))
		assertErrorContains(t, err, `agent "reviewer" fallback_chain[0].command: command is missing an executable`)
	})

	t.Run("Should reject a fallback route on an unknown provider", func(t *testing.T) { // UT-007
		t.Parallel()

		agent, err := ParseAgentDef([]byte(`---
name: reviewer
fallback_chain:
  - provider: claude
    model: opus-4-8
  - provider: grokk
    model: grok-4.6
---

prompt`))
		if err != nil {
			t.Fatalf("ParseAgentDef() error = %v, want static validation to defer provider availability", err)
		}
		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		cfg := DefaultWithHome(homePaths)
		err = cfg.ValidateAgentFallbackChain(agent)
		assertErrorContains(t, err, `agent "reviewer" fallback_chain[1].provider: `)
		assertErrorContains(t, err, `unknown provider "grokk"`)
	})

	t.Run("Should reject a non-canonical reasoning effort", func(t *testing.T) {
		t.Parallel()

		_, err := ParseAgentDef([]byte(`---
name: coder
provider: claude
reasoning_effort: invalid effort
---

prompt`))

		invalid, invalidMatched := errors.AsType[*reasoning.InvalidEffortError](err)
		if !invalidMatched {
			t.Fatalf("ParseAgentDef() error = %T %v, want *reasoning.InvalidEffortError", err, err)
		}
		if invalid.Path != "agent.reasoning_effort" || invalid.Value != "invalid effort" {
			t.Fatalf("InvalidEffortError = %#v, want agent reasoning path and invalid effort value", invalid)
		}
	})

	t.Run("Should reject invalid authored runtime defaults", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name    string
			content string
			wantErr string
		}{
			{
				name: "Should reject invalid speed",
				content: `---
name: coder
speed: turbo
---

Prompt.
`,
				wantErr: "speed",
			},
			{
				name: "Should reject an ACP option without a value",
				content: `---
name: coder
acp_options:
  - id: thinking
---

Prompt.
`,
				wantErr: "exactly one value_id or bool_value",
			},
			{
				name: "Should reject an ACP option with both value forms",
				content: `---
name: coder
acp_options:
  - id: thinking
    value_id: high
    bool_value: true
---

Prompt.
`,
				wantErr: "exactly one value_id or bool_value",
			},
			{
				name: "Should reject duplicate ACP option IDs",
				content: `---
name: coder
acp_options:
  - id: thinking
    bool_value: true
  - id: thinking
    bool_value: false
---

Prompt.
`,
				wantErr: "selected more than once",
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				_, err := ParseAgentDef([]byte(tt.content))
				assertErrorContains(t, err, tt.wantErr)
			})
		}
	})
}

func assertErrorContains(t *testing.T, err error, want string) {
	t.Helper()

	if err == nil {
		t.Fatalf("error = nil, want error containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want error containing %q", err, want)
	}
}

func TestAlwaysOnCreationPermissions(t *testing.T) {
	t.Parallel()
	agent, err := ParseAgentDef([]byte("---\nname: triage\nkind: always_on\n---\nWatch.\n"))
	if err != nil || agent.Permissions != "" || AlwaysOnDefaultPermissionMode != PermissionModeApproveEdits {
		t.Fatalf("existing definition = %#v, fallback = %q, error = %v", agent, AlwaysOnDefaultPermissionMode, err)
	}
	for _, tc := range []struct {
		request       string
		ceiling, want PermissionMode
	}{
		{"", "", PermissionModeAuto},
		{"", PermissionModeApproveEdits, PermissionModeApproveEdits},
		{"approve-all", PermissionModeApproveEdits, PermissionModeApproveEdits},
		{"approve-reads", PermissionModeAuto, PermissionModeApproveReads},
	} {
		if got := NewAgentPermissions(AgentKindAlwaysOn, tc.request, tc.ceiling); got != tc.want {
			t.Errorf("new agent with %q under %q: got %q, want %q", tc.request, tc.ceiling, got, tc.want)
		}
	}
}

func TestParseAgentDefAllowsMissingProvider(t *testing.T) {
	agent, err := ParseAgentDef([]byte(`---
name: general
---

You are the default agent.
`))
	if err != nil {
		t.Fatalf("ParseAgentDef() error = %v", err)
	}
	if agent.Provider != "" {
		t.Fatalf("ParseAgentDef() Provider = %q, want empty", agent.Provider)
	}
}

func TestParseAgentDefPreservesParserErrorsInDecodeChain(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve YAML and TOML parser errors in the decode chain", func(t *testing.T) {
		t.Parallel()

		_, err := ParseAgentDef([]byte(`---
name: [
---

Prompt.
`))
		if err == nil {
			t.Fatal("ParseAgentDef() error = nil, want decode failure")
		}
		yamlErr, yamlErrMatched := errors.AsType[*yaml.SyntaxError](err)
		if !yamlErrMatched {
			t.Fatalf("ParseAgentDef() error = %v, want yaml syntax error in unwrap chain", err)
		}
		if yamlErr.Message == "" || yamlErr.Token == nil {
			t.Fatalf("YAML syntax error = %#v, want message and source token", yamlErr)
		}

		tomlErr, tomlErrMatched := errors.AsType[toml.ParseError](err)
		if !tomlErrMatched {
			t.Fatalf("ParseAgentDef() error = %v, want TOML parse error in unwrap chain", err)
		}
		if tomlErr.Message == "" || tomlErr.Position.Line == 0 {
			t.Fatalf("TOML parse error = %#v, want message and source line", tomlErr)
		}
	})
}

func TestLoadAgentDefFileMissingReturnsError(t *testing.T) {
	if _, err := LoadAgentDefFile(filepath.Join(t.TempDir(), "missing", agentDefName)); err == nil {
		t.Fatal("LoadAgentDefFile() error = nil, want non-nil")
	}
}

func TestLoadAgentDefFileMergesMCPSidecar(t *testing.T) {
	t.Parallel()

	agentDir := filepath.Join(t.TempDir(), "coder")
	agentPath := filepath.Join(agentDir, agentDefName)
	writeFile(t, agentPath, `---
name: coder
provider: claude
mcp_servers:
  - name: inline-only
    command: inline-only-command
  - name: shared
    command: inline-shared
    args: ["--inline"]
---

Prompt.
`)
	writeFile(t, filepath.Join(agentDir, MCPJSONName), `{
  "mcpServers": {
    "shared": {
      "command": "sidecar-shared"
    },
    "sidecar-only": {
      "command": "sidecar-only-command"
    }
  }
}`)

	agent, err := LoadAgentDefFile(agentPath)
	if err != nil {
		t.Fatalf("LoadAgentDefFile() error = %v", err)
	}

	if got, want := len(agent.MCPServers), 3; got != want {
		t.Fatalf("LoadAgentDefFile() MCPServers len = %d, want %d (%#v)", got, want, agent.MCPServers)
	}
	if got, want := agent.MCPServers[1].Command, "sidecar-shared"; got != want {
		t.Fatalf("LoadAgentDefFile() shared.Command = %q, want %q", got, want)
	}
	if got := len(agent.MCPServers[1].Args); got != 0 {
		t.Fatalf(
			"LoadAgentDefFile() shared.Args = %#v, want sidecar whole-object replacement",
			agent.MCPServers[1].Args,
		)
	}
	if got, want := agent.MCPServers[2].Name, "sidecar-only"; got != want {
		t.Fatalf("LoadAgentDefFile() MCPServers[2].Name = %q, want %q", got, want)
	}
}

func TestLoadAgentDefRejectsBlankAndMismatchedNames(t *testing.T) {
	t.Parallel()

	homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}

	if _, err := LoadAgentDef("   ", homePaths); err == nil {
		t.Fatal("LoadAgentDef(blank) error = nil, want non-nil")
	}

	writeFile(t, filepath.Join(homePaths.AgentsDir, "coder", agentDefName), `---
name: reviewer
provider: claude
---

Mismatch
`)

	if _, err := LoadAgentDef("coder", homePaths); err == nil {
		t.Fatal("LoadAgentDef(mismatched name) error = nil, want non-nil")
	}
}

func TestWorkspaceDiscoveryRootsReturnsWorkspaceAdditionalGlobalOrder(t *testing.T) {
	t.Parallel()

	homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}

	root := t.TempDir()
	additionalOne := t.TempDir()
	additionalTwo := t.TempDir()

	roots := WorkspaceDiscoveryRoots(root, []string{additionalOne, additionalTwo}, homePaths, "")
	if got, want := len(roots), 4; got != want {
		t.Fatalf("len(WorkspaceDiscoveryRoots()) = %d, want %d", got, want)
	}

	if got, want := roots[0].Dir, root; got != want {
		t.Fatalf("roots[0].Dir = %q, want %q", got, want)
	}
	if got, want := roots[0].Source, WorkspaceDiscoverySourceWorkspace; got != want {
		t.Fatalf("roots[0].Source = %q, want %q", got, want)
	}
	if got, want := roots[1].Dir, additionalOne; got != want {
		t.Fatalf("roots[1].Dir = %q, want %q", got, want)
	}
	if got, want := roots[1].Source, WorkspaceDiscoverySourceAdditional; got != want {
		t.Fatalf("roots[1].Source = %q, want %q", got, want)
	}
	if got, want := roots[2].Dir, additionalTwo; got != want {
		t.Fatalf("roots[2].Dir = %q, want %q", got, want)
	}
	if got, want := roots[2].Source, WorkspaceDiscoverySourceAdditional; got != want {
		t.Fatalf("roots[2].Source = %q, want %q", got, want)
	}
	if got, want := roots[3].Dir, homePaths.HomeDir; got != want {
		t.Fatalf("roots[3].Dir = %q, want %q", got, want)
	}
	if got, want := roots[3].Source, WorkspaceDiscoverySourceGlobal; got != want {
		t.Fatalf("roots[3].Source = %q, want %q", got, want)
	}

	defaultSkills := DefaultWithHome(homePaths).Skills
	workspaceSkillRoots := roots[0].SkillsDirs(&defaultSkills)
	if got, want := workspaceSkillRoots[len(workspaceSkillRoots)-1].Dir, filepath.Join(
		root,
		DirName,
		SkillsDirName,
	); got != want {
		t.Fatalf("workspace compozy skill root = %q, want %q", got, want)
	}
	globalSkillRoots := roots[3].SkillsDirs(&defaultSkills)
	if got, want := globalSkillRoots[len(globalSkillRoots)-1].Dir, filepath.Join(
		homePaths.HomeDir,
		SkillsDirName,
	); got != want {
		t.Fatalf("user compozy skill root = %q, want %q", got, want)
	}
	if got, want := roots[0].LoopsDir(), filepath.Join(root, DirName, LoopsDirName); got != want {
		t.Fatalf("roots[0].LoopsDir() = %q, want %q", got, want)
	}
	if got, want := roots[3].LoopsDir(), filepath.Join(homePaths.HomeDir, LoopsDirName); got != want {
		t.Fatalf("roots[3].LoopsDir() = %q, want %q", got, want)
	}

	profileRoots := WorkspaceDiscoveryRoots(
		root,
		[]string{additionalOne, additionalTwo},
		homePaths,
		"marketing",
	)
	if got, want := len(profileRoots), 6; got != want {
		t.Fatalf("len(profile roots) = %d, want %d", got, want)
	}
	wantSources := []WorkspaceDiscoverySource{
		WorkspaceDiscoverySourceWorkspaceProfile,
		WorkspaceDiscoverySourceWorkspace,
		WorkspaceDiscoverySourceAdditional,
		WorkspaceDiscoverySourceAdditional,
		WorkspaceDiscoverySourceProfile,
		WorkspaceDiscoverySourceGlobal,
	}
	for index, want := range wantSources {
		if got := profileRoots[index].Source; got != want {
			t.Fatalf("profileRoots[%d].Source = %q, want %q", index, got, want)
		}
	}
	if got, want := profileRoots[0].AgentsDir(), filepath.Join(
		root,
		DirName,
		ProfilesDirName,
		"marketing",
		AgentsDirName,
	); got != want {
		t.Fatalf("project profile agents dir = %q, want %q", got, want)
	}
	personalSkillRoots := profileRoots[4].SkillsDirs(&defaultSkills)
	if got, want := personalSkillRoots[len(personalSkillRoots)-1].Dir, filepath.Join(
		homePaths.ProfilesDir,
		"marketing",
		SkillsDirName,
	); got != want {
		t.Fatalf("personal profile skills dir = %q, want %q", got, want)
	}
}

func TestLoadWorkspaceAgentDefsAppliesDocumentedPrecedence(t *testing.T) {
	t.Parallel()

	homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}

	root := t.TempDir()
	additionalOne := t.TempDir()
	additionalTwo := t.TempDir()

	writeAgentDefinition(t, filepath.Join(homePaths.AgentsDir, "coder", agentDefName), "coder", "claude", "global")
	writeAgentDefinition(
		t,
		filepath.Join(homePaths.AgentsDir, "reviewer", agentDefName),
		"reviewer",
		"claude",
		"global-review",
	)
	writeAgentDefinition(
		t,
		filepath.Join(additionalOne, DirName, AgentsDirName, "coder", agentDefName),
		"coder",
		"claude",
		"additional",
	)
	writeAgentDefinition(
		t,
		filepath.Join(additionalOne, DirName, AgentsDirName, "pairer", agentDefName),
		"pairer",
		"claude",
		"additional-pair",
	)
	writeAgentDefinition(
		t,
		filepath.Join(additionalTwo, DirName, AgentsDirName, "reviewer", agentDefName),
		"reviewer",
		"claude",
		"additional-review",
	)
	writeAgentDefinition(
		t,
		filepath.Join(root, DirName, AgentsDirName, "coder", agentDefName),
		"coder",
		"claude",
		"workspace",
	)
	writeAgentDefinition(
		t,
		filepath.Join(homePaths.ProfilesDir, "marketing", AgentsDirName, "coder", agentDefName),
		"coder",
		"claude",
		"profile",
	)
	writeAgentDefinition(
		t,
		filepath.Join(homePaths.ProfilesDir, "marketing", AgentsDirName, "personal", agentDefName),
		"personal",
		"claude",
		"profile-only",
	)
	writeAgentDefinition(
		t,
		filepath.Join(
			root,
			DirName,
			ProfilesDirName,
			"marketing",
			AgentsDirName,
			"coder",
			agentDefName,
		),
		"coder",
		"claude",
		"workspace-profile",
	)

	agents, err := LoadWorkspaceAgentDefs(root, []string{additionalOne, additionalTwo}, homePaths, "")
	if err != nil {
		t.Fatalf("LoadWorkspaceAgentDefs() error = %v", err)
	}

	if got, want := agentModel(agents, "coder"), "workspace"; got != want {
		t.Fatalf("coder model = %q, want %q", got, want)
	}
	if got, want := agentModel(agents, "pairer"), "additional-pair"; got != want {
		t.Fatalf("pairer model = %q, want %q", got, want)
	}
	if got, want := agentModel(agents, "reviewer"), "additional-review"; got != want {
		t.Fatalf("reviewer model = %q, want %q", got, want)
	}

	profileAgents, err := LoadWorkspaceAgentDefs(
		root,
		[]string{additionalOne, additionalTwo},
		homePaths,
		"marketing",
	)
	if err != nil {
		t.Fatalf("LoadWorkspaceAgentDefs(profile) error = %v", err)
	}
	if got, want := agentModel(profileAgents, "coder"), "workspace-profile"; got != want {
		t.Fatalf("profile coder model = %q, want %q", got, want)
	}
	var coder AgentDef
	for _, agent := range profileAgents {
		if agent.Name == "coder" {
			coder = agent
			break
		}
	}
	if got, want := coder.SourceLayer, "project_profile"; got != want {
		t.Fatalf("coder source layer = %q, want %q", got, want)
	}
	wantShadowLayers := []string{"project", "additional", "profile", "user"}
	shadowLayers := make([]string, 0, len(coder.ShadowedDefinitions))
	for _, shadow := range coder.ShadowedDefinitions {
		shadowLayers = append(shadowLayers, shadow.Layer)
	}
	if !slices.Equal(shadowLayers, wantShadowLayers) {
		t.Fatalf("coder shadow layers = %#v, want %#v", shadowLayers, wantShadowLayers)
	}
	if got, want := agentModel(profileAgents, "personal"), "profile-only"; got != want {
		t.Fatalf("personal model = %q, want %q", got, want)
	}
	if _, err := LoadWorkspaceAgentDefs(root, nil, homePaths, "../escape"); err == nil {
		t.Fatal("LoadWorkspaceAgentDefs(unsafe profile) error = nil, want validation error")
	} else if !strings.Contains(err.Error(), "resource profile name") {
		t.Fatalf("LoadWorkspaceAgentDefs(unsafe profile) error = %v, want resource profile validation", err)
	}
}

func writeAgentDefinition(t *testing.T, path string, name string, provider string, model string) {
	t.Helper()

	writeFile(t, path, `---
name: `+name+`
provider: `+provider+`
model: `+model+`
---

Prompt for `+name+`.
`)
}

func agentModel(agents []AgentDef, name string) string {
	for _, agent := range agents {
		if agent.Name == name {
			return agent.Model
		}
	}

	return ""
}

func TestAgentWorkspaceAccess(t *testing.T) {
	t.Parallel()
	t.Run("Should round trip only the explicit unrestricted grant", func(t *testing.T) {
		t.Parallel()
		contents, agent, err := RenderAgentDefinition(
			AgentDefinitionDraft{Name: "grant-test", Prompt: "Assist.", WorkspaceAccess: "unrestricted"},
		)
		if err != nil || agent.WorkspaceAccess != "unrestricted" {
			t.Fatalf("render = %#v, %v", agent, err)
		}
		decoded, err := ParseAgentDef(contents)
		if err != nil || CloneAgentDef(decoded).WorkspaceAccess != "unrestricted" {
			t.Fatalf("parse = %#v, %v", decoded, err)
		}
		_, _, err = RenderAgentDefinition(
			AgentDefinitionDraft{Name: "grant-test", Prompt: "Assist.", WorkspaceAccess: "all"},
		)
		if err == nil {
			t.Fatal("invalid workspace_access accepted")
		}
	})
}

func TestAgentIdentityContract(t *testing.T) {
	t.Parallel()
	t.Run("Should resolve only the invalid part of an always-on appearance", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, head, body, wantAvatar, wantBody string
		}{
			{"Should keep the body for an unknown character", "robots/future", "rides/saucer", "generated", "rides/saucer"},
			{"Should keep the character for an unknown body", "robots/bolt", "rides/future", "character", "rides/rocket"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				agent := AgentDef{Name: "maestro", Kind: AgentKindAlwaysOn, Appearance: map[string]any{
					"version": 1, "avatar": "character", "character": tc.head,
					"body": map[string]any{"id": tc.body, "color": "#abcdef"},
				}}
				saved := CloneAgentAppearance(agent.Appearance)
				look, err := agent.ResolveAppearance()
				if !errors.Is(err, ErrAgentAppearanceInvalid) ||
					!errors.Is(ValidateAgentAppearance(saved), ErrAgentAppearanceInvalid) {
					t.Fatalf("expected an appearance diagnostic and write rejection for %#v, got %v", saved, err)
				}
				body, ok := look["body"].(map[string]any)
				if !ok || body["id"] != tc.wantBody || look["avatar"] != tc.wantAvatar ||
					!EqualAgentAppearance(look, agent.AppearanceOrDefault()) {
					t.Fatalf("resolved appearance = %#v", look)
				}
				if tc.wantAvatar == "character" && (look["character"] != tc.head || body["color"] != nil) {
					t.Fatalf("unexpected character or fallback color: %#v", look)
				}
				if tc.wantAvatar == "generated" && (look["seed"] != agent.Name || body["color"] != "#abcdef") {
					t.Fatalf("unexpected default face or body color: %#v", look)
				}
				copied := DuplicateAgentAppearance("copy", AgentKindAlwaysOn, saved)
				if tc.wantAvatar == "generated" &&
					(copied["seed"] != "copy" || !reflect.DeepEqual(copied["body"], body)) {
					t.Fatalf("copy lost the saved body: %#v", copied)
				}
				if tc.wantAvatar == "character" && (copied["character"] != tc.head || copied["body"] != nil) {
					t.Fatalf("copy must retain only the character: %#v", copied)
				}
				body["id"] = "changed"
				if !EqualAgentAppearance(saved, agent.Appearance) {
					t.Fatalf("resolution changed saved appearance: %#v", agent.Appearance)
				}
			})
		}
	})
	t.Run("Should match the web body for every name in the shared catalog fixture", func(t *testing.T) {
		t.Parallel()
		raw, err := os.ReadFile("../../packages/ui/src/components/custom/__tests__/fixtures/agent-body-names.json")
		if err != nil {
			t.Fatal(err)
		}
		var names []struct{ Name, Body string }
		if err := json.Unmarshal(raw, &names); err != nil || len(names) == 0 {
			t.Fatalf("body fixture: %v", err)
		}
		for _, row := range names {
			agent := AgentDef{Name: row.Name, Kind: AgentKindAlwaysOn}
			got, err := agent.ResolveAppearance()
			want := agent.defaultAppearance()
			want["body"] = map[string]any{"id": row.Body}
			if err != nil || !EqualAgentAppearance(got, want) || agent.Appearance != nil {
				t.Errorf("%q: got %#v, %v, want %#v", row.Name, got, err, want)
			}
		}
	})
	t.Run("Should reject reserved heads and invalid character or body fields", func(t *testing.T) {
		t.Parallel()
		for _, id := range []string{"robots/orbit", "monsters/cyclops", "people/straw-hat", ""} {
			look := map[string]any{"version": 1, "avatar": "character", "character": id}
			if !errors.Is(ValidateAgentAppearance(look), ErrAgentAppearanceInvalid) {
				t.Errorf("accepted character %q", id)
			}
		}
		for _, fields := range []map[string]any{
			{"color": "blue"}, {"color": nil}, {"icon": "compass"}, {"background": "plate"},
			{"body": "odd/box"}, {"body": map[string]any{"id": "odd/box", "color": "#abc"}},
		} {
			look := map[string]any{"version": 1, "avatar": "character", "character": "robots/bolt"}
			maps.Copy(look, fields)
			if !errors.Is(ValidateAgentAppearance(look), ErrAgentAppearanceInvalid) {
				t.Errorf("accepted invalid appearance %#v", look)
			}
		}
	})
	t.Run(
		"Should choose a free head then the least used head and save a body only for always-on agents",
		func(t *testing.T) {
			t.Parallel()
			const free = "robots/bolt"
			var agents []AgentDef
			for id := range agentLooks().colors {
				if id != free {
					agent := AgentDef{Appearance: map[string]any{"version": 1, "avatar": "character", "character": id}}
					agents = append(agents, agent, agent)
				}
			}
			first := NewAgentAppearance(AgentKindOnDemand, agents)
			if first["character"] != free || first["body"] != nil || ValidateAgentAppearance(first) != nil {
				t.Fatalf("free head = %#v", first)
			}
			agents = append(agents, AgentDef{Appearance: first})
			next := NewAgentAppearance(AgentKindAlwaysOn, agents)
			if next["character"] != free || next["body"] == nil || ValidateAgentAppearance(next) != nil {
				t.Fatalf("least used head and body = %#v", next)
			}
			if !errors.Is(ValidateAgentAppearanceForKind(next, AgentKindOnDemand), ErrAgentAppearanceInvalid) {
				t.Fatal("accepted a body for an on-demand agent")
			}
		},
	)
	t.Run("Should recognize the entire catalog with either LF or CRLF line endings", func(t *testing.T) {
		t.Parallel()
		lf := strings.ReplaceAll(lucideIconData, "\r\n", "\n")
		want := parseLucideIconCatalog(lf)
		crlfIcons := parseLucideIconCatalog(strings.ReplaceAll(lf, "\n", "\r\n"))
		if !maps.Equal(crlfIcons, want) {
			t.Fatal("CRLF catalog differs from LF catalog")
		}
		for _, icon := range []string{"code-xml", "palette", "sparkles"} {
			t.Run("Should accept "+icon, func(t *testing.T) {
				t.Parallel()
				appearance := map[string]any{"version": 1, "avatar": "icon", "icon": icon, "color": "#8a8f98"}
				if err := validateAgentAppearance(appearance, crlfIcons); err != nil {
					t.Fatalf("validate icon %q against CRLF catalog: %v", icon, err)
				}
			})
		}
	})
	t.Run("Should preserve identity and future appearance through authored round trips", func(t *testing.T) {
		t.Parallel()
		a, err := ParseAgentDef(
			[]byte(
				"---\nname: triage-lead\ndisplay_name: '  Triage Lead  '\ndescription: Watches issues\nkind: always_on\nappearance:\n  version: 99\n  unknown: [one, two]\n---\nYou triage.\n",
			),
		)
		if err != nil {
			t.Fatal(err)
		}
		if a.Label() != "Triage Lead" || a.EffectiveKind() != AgentKindAlwaysOn {
			t.Fatalf("identity: %#v", a)
		}
		resolved, err := a.ResolveAppearance()
		if err == nil || resolved["seed"] != "triage-lead" {
			t.Fatalf("fallback: %#v, %v", resolved, err)
		}
		_, round, err := RenderAgentDefinition(AgentDefinitionDraftFromDef(a))
		if err != nil {
			t.Fatal(err)
		}
		if !EqualAgentAppearance(a.Appearance, round.Appearance) {
			t.Fatalf("appearance lost: %#v", round.Appearance)
		}
	})
	t.Run("Should default old definitions without rewriting appearance", func(t *testing.T) {
		t.Parallel()
		a, err := ParseAgentDef([]byte("---\nname: code-reviewer\n---\nReview code.\n"))
		if err != nil {
			t.Fatal(err)
		}
		if a.Label() != "Code Reviewer" || a.EffectiveKind() != AgentKindOnDemand || a.Appearance != nil {
			t.Fatalf("defaults: %#v", a)
		}
		first, err := a.ResolveAppearance()
		if err != nil {
			t.Fatal(err)
		}
		second, err := a.ResolveAppearance()
		if err != nil || !EqualAgentAppearance(first, second) {
			t.Fatalf("unstable appearance: %v", err)
		}
	})
	t.Run("Should keep a definition digest stable across a catalog JSON round trip", func(t *testing.T) {
		t.Parallel()
		agent, err := ParseAgentDef([]byte("---\nname: builder\nappearance:\n  version: 1\n  avatar: icon\n" +
			"  icon: code-xml\n  color: \"#8a8f98\"\n  background: none\n---\nBuild.\n"))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(agent)
		if err != nil {
			t.Fatal(err)
		}
		var round AgentDef
		if err := json.Unmarshal(raw, &round); err != nil {
			t.Fatal(err)
		}
		direct, err := AgentDefinitionDigest(agent)
		if err != nil {
			t.Fatal(err)
		}
		catalog, err := AgentDefinitionDigest(round)
		if err != nil || catalog != direct {
			t.Fatalf("digest after JSON round trip = %s, want %s (%v)", catalog, direct, err)
		}
	})
	t.Run("Should draw the bootstrap General agent as a bare icon until it saves a face", func(t *testing.T) {
		t.Parallel()
		general, err := AgentDef{Name: DefaultAgentName}.ResolveAppearance()
		if err != nil || general["avatar"] != "icon" || general["icon"] != "sparkles" ||
			general["background"] != "none" {
			t.Fatalf("general appearance = %#v, %v", general, err)
		}
		if err := ValidateAgentAppearance(general); err != nil {
			t.Fatalf("general default must validate: %v", err)
		}
		saved := map[string]any{"version": 1, "avatar": "emoji", "emoji": "🦊", "color": "#123456"}
		own, err := AgentDef{Name: DefaultAgentName, Appearance: saved}.ResolveAppearance()
		if err != nil || !EqualAgentAppearance(own, saved) {
			t.Fatalf("saved general appearance = %#v, %v", own, err)
		}
		other, err := AgentDef{Name: "code-reviewer"}.ResolveAppearance()
		if err != nil || other["avatar"] != "generated" {
			t.Fatalf("other default = %#v, %v", other, err)
		}
	})
	t.Run("Should reject invalid authored identity and appearance", func(t *testing.T) {
		t.Parallel()
		for _, a := range []AgentDef{{DisplayName: strings.Repeat("é", 81)}, {Description: strings.Repeat("é", 281)}, {Kind: "daemon"}} {
			if a.ValidateIdentity() == nil {
				t.Fatalf("accepted %#v", a)
			}
		}
		for _, a := range []map[string]any{{"version": 1, "avatar": "icon", "icon": "activity\nad", "color": "#123456"}, {"version": 1, "avatar": "icon", "icon": "not-a-lucide-icon", "color": "#123456"}, {"version": 1, "avatar": "emoji", "emoji": "🦊🦊", "color": "#123456"}, {"version": 1, "avatar": "icon", "icon": "compass", "emoji": "🦊", "color": "#123456"}, {"version": 1, "avatar": "icon", "icon": "compass", "color": "red"}} {
			if ValidateAgentAppearance(a) == nil {
				t.Fatalf("accepted %#v", a)
			}
		}
		if err := ValidateAgentAppearance(
			map[string]any{"version": 1, "avatar": "icon", "icon": "compass", "color": "#123456"},
		); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should preserve a saved generated face with an ignored plate", func(t *testing.T) {
		t.Parallel()
		appearance := map[string]any{
			"version": 1, "avatar": "generated", "seed": "saved-seed",
			"generation": 1, "color": "#123456", "background": "plate",
		}
		if !errors.Is(ValidateAgentAppearance(appearance), ErrAgentAppearanceInvalid) {
			t.Fatal("accepted a plate for a generated face")
		}
		path := filepath.Join(t.TempDir(), "AGENT.md")
		contents, _, err := RenderAgentDefinition(AgentDefinitionDraft{
			Name: "saved-face", Prompt: "Assist.", Appearance: appearance,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, contents, 0o600); err != nil {
			t.Fatal(err)
		}
		loaded, err := LoadAgentDefFile(path)
		if err != nil {
			t.Fatal(err)
		}
		resolved, err := loaded.ResolveAppearance()
		if err != nil {
			t.Fatal(err)
		}
		want := CloneAgentAppearance(appearance)
		delete(want, "background")
		if !EqualAgentAppearance(resolved, want) ||
			!EqualAgentAppearance(loaded.AppearanceOrDefault(), want) ||
			!EqualAgentAppearance(loaded.Appearance, appearance) {
			t.Fatalf("lost saved identity: saved=%#v resolved=%#v", loaded.Appearance, resolved)
		}
	})
	t.Run("Should accept every appearance the web editors save [#1204]", func(t *testing.T) {
		t.Parallel()
		for name, a := range map[string]map[string]any{
			"character in its own color": {"version": 1, "avatar": "character", "character": "robots/bolt"},
			"character with a body": {
				"version": 1, "avatar": "character", "character": "robots/bolt", "color": "#5b8def",
				"body": map[string]any{"id": "rides/saucer", "color": "#e0a458"},
			},
			"icon with a body": {
				"version": 1, "avatar": "icon", "icon": "radar", "background": "none", "color": "#7c5cff",
				"body": map[string]any{"id": "odd/box"},
			},
			"generated face with a color": {"version": 1, "avatar": "generated", "seed": "issue-watch.3", "generation": 1, "color": "#2aa8a8"},
			"icon on its plate":           {"version": 1, "avatar": "icon", "icon": "radar", "color": "#7c5cff"},
			"icon on an explicit plate":   {"version": 1, "avatar": "icon", "icon": "radar", "color": "#7c5cff", "background": "plate"},
			"emoji on an explicit plate":  {"version": 1, "avatar": "emoji", "emoji": "🦊", "color": "#e5484d", "background": "plate"},
			"icon with no background":     {"version": 1, "avatar": "icon", "icon": "radar", "color": "#7c5cff", "background": "none"},
			"emoji with no background":    {"version": 1, "avatar": "emoji", "emoji": "🦊", "color": "#e5484d", "background": "none"},
			"version decoded as float":    {"version": 1.0, "avatar": "emoji", "emoji": "🦊", "color": "#e5484d"},
		} {
			t.Run("Should accept "+name, func(t *testing.T) {
				t.Parallel()
				if err := ValidateAgentAppearance(a); err != nil {
					t.Errorf("ValidateAgentAppearance(%#v) = %v", a, err)
				}
			})
		}
		for name, a := range map[string]map[string]any{
			"missing version":           {"avatar": "icon", "icon": "radar", "color": "#7c5cff"},
			"missing color":             {"version": 1, "avatar": "generated", "seed": "issue-watch", "generation": 1},
			"unknown background":        {"version": 1, "avatar": "icon", "icon": "radar", "color": "#7c5cff", "background": "glass"},
			"generated without a plate": {"version": 1, "avatar": "generated", "seed": "s", "generation": 1, "color": "#7c5cff", "background": "none"},
		} {
			t.Run("Should reject "+name, func(t *testing.T) {
				t.Parallel()
				if !errors.Is(ValidateAgentAppearance(a), ErrAgentAppearanceInvalid) {
					t.Errorf("ValidateAgentAppearance(%#v) accepted", a)
				}
			})
		}
	})
	for _, avatar := range []string{"icon", "emoji"} {
		t.Run("Should preserve and repair a saved unsupported background for "+avatar, func(t *testing.T) {
			t.Parallel()
			appearance := map[string]any{"version": 1, "avatar": avatar, "color": "#7c5cff", "background": "glass"}
			if avatar == "icon" {
				appearance["icon"] = "radar"
			} else {
				appearance["emoji"] = "🦊"
			}
			path := filepath.Join(t.TempDir(), "AGENT.md")
			draft := AgentDefinitionDraft{Name: "background-test", Prompt: "Assist.", Appearance: appearance}
			if _, err := CreateAgentDefFile(path, draft, false); !errors.Is(err, ErrAgentAppearanceInvalid) {
				t.Fatalf("create unsupported appearance = %v", err)
			}
			contents, _, err := RenderAgentDefinition(draft)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, contents, 0o600); err != nil {
				t.Fatal(err)
			}
			saved, err := EditAgentDefFile(path, func(a *AgentDef) error { a.Description = "Updated"; return nil })
			if err != nil || !EqualAgentAppearance(saved.Appearance, appearance) {
				t.Fatalf("unrelated edit lost appearance: %#v, %v", saved.Appearance, err)
			}
			loaded, err := LoadAgentDefFile(path)
			if err != nil || !EqualAgentAppearance(loaded.Appearance, appearance) {
				t.Fatalf("load lost appearance: %#v, %v", loaded.Appearance, err)
			}
			resolved, err := loaded.ResolveAppearance()
			if !errors.Is(err, ErrAgentAppearanceInvalid) || resolved["avatar"] != "generated" {
				t.Fatalf("fallback = %#v, %v", resolved, err)
			}
			_, err = EditAgentDefFile(path, func(a *AgentDef) error {
				a.Appearance["background"] = "plate"
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			loaded, err = LoadAgentDefFile(path)
			if err != nil {
				t.Fatal(err)
			}
			resolved, err = loaded.ResolveAppearance()
			if err != nil || resolved["avatar"] != avatar || resolved["background"] != "plate" {
				t.Fatalf("repaired appearance = %#v, %v", resolved, err)
			}
		})
	}
	t.Run("Should refuse kind mutation without changing the file", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "AGENT.md")
		_, err := CreateAgentDefFile(
			path,
			AgentDefinitionDraft{Name: "triage", Kind: AgentKindAlwaysOn, Prompt: "Triage."},
			false,
		)
		if err != nil {
			t.Fatal(err)
		}
		_, err = EditAgentDefFile(path, func(a *AgentDef) error { a.Kind = AgentKindOnDemand; return nil })
		if !errors.Is(err, ErrAgentKindImmutable) {
			t.Fatalf("mutation: %v", err)
		}
		a, err := LoadAgentDefFile(path)
		if err != nil || a.EffectiveKind() != AgentKindAlwaysOn {
			t.Fatalf("persisted: %#v %v", a, err)
		}
	})
}

func TestAgentPermissionPolicyRoundTrip(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve operator policy through rendering parsing and cloning", func(t *testing.T) {
		t.Parallel()
		contents, _, err := RenderAgentDefinition(AgentDefinitionDraft{
			Name: "policy-test", Prompt: "Assist.", SessionApproval: "workspace",
			PermissionRules: []PermissionRule{{Kind: "edit", Path: "docs/**", Decision: "allow"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := ParseAgentDef(contents)
		if err != nil {
			t.Fatal(err)
		}
		cloned := CloneAgentDef(decoded)
		if cloned.SessionApproval != "workspace" || len(cloned.PermissionRules) != 1 ||
			cloned.PermissionRules[0].Path != "docs/**" {
			t.Fatalf("policy not preserved: %#v", cloned)
		}
		cloned.PermissionRules[0].Decision = "deny"
		if decoded.PermissionRules[0].Decision != "allow" {
			t.Fatal("clone aliases permission rules")
		}
	})
	t.Run("Should reject invalid permission rules [UT-093]", func(t *testing.T) {
		t.Parallel()
		limit := make([]PermissionRule, 64)
		for i := range limit {
			limit[i] = PermissionRule{Kind: "edit", Decision: "allow"}
		}
		if _, _, err := RenderAgentDefinition(AgentDefinitionDraft{
			Name: "policy-test", Prompt: "Assist.", PermissionRules: limit,
		}); err != nil {
			t.Fatalf("64 rules rejected: %v", err)
		}
		for _, tc := range []struct {
			name  string
			rules []PermissionRule
			want  string
		}{
			{"unknown kind", []PermissionRule{{Kind: "shell", Decision: "allow"}}, "permission_rules[0].kind is unknown"},
			{"65 rules", append(limit, PermissionRule{Kind: "edit", Decision: "allow"}), "at most 64 rules"},
			{"ask decision", []PermissionRule{{Kind: "edit", Decision: "ask"}}, "decision must be allow or deny"},
			{"neither kind nor path", []PermissionRule{{Decision: "deny"}}, "requires kind or path"},
		} {
			_, _, err := RenderAgentDefinition(AgentDefinitionDraft{
				Name: "policy-test", Prompt: "Assist.", PermissionRules: tc.rules,
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s: error = %v, want %q", tc.name, err, tc.want)
			}
		}
	})
	t.Run("Should refuse unknown approval authority", func(t *testing.T) {
		t.Parallel()
		_, _, err := RenderAgentDefinition(AgentDefinitionDraft{
			Name: "policy-test", Prompt: "Assist.", SessionApproval: "all",
		})
		if err == nil {
			t.Fatal("unknown authority accepted")
		}
	})
}

func TestCanonicalAgentKind(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"always_on", "on_demand", "", "stays_on", "sometimes"} {
		t.Run("Should validate kind "+kind, func(t *testing.T) {
			t.Parallel()
			err := (AgentDef{Name: "triage", Kind: kind}).ValidateIdentity()
			if kind == "stays_on" || kind == "sometimes" {
				if !errors.Is(err, ErrAgentKindInvalid) {
					t.Fatalf("error = %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Invariant: new input rejects kind: stays_on, while persisted AGENT.md files in every discovery
// layer load as always_on and are rewritten in place (#1618; permanent migration).
// Owner: AGENT.md file loader.
func TestAgentKindAliasLoad(t *testing.T) {
	t.Parallel()
	for _, content := range []string{`---
name: triage
kind: stays_on
---
Watch.
`, `---
name = "triage"
kind = "stays_on"
---
Watch.
`} {
		t.Run("Should reject new input but migrate persisted frontmatter "+content, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseAgentDef([]byte(content)); !errors.Is(err, ErrAgentKindInvalid) {
				t.Fatalf("parse error = %v", err)
			}
			for _, parts := range [][]string{{".compozy", "agents"}, {".compozy", "profiles", "default", "agents"}, {"additional", "agents"}, {"extensions", "fixture", "agents"}} {
				path := filepath.Join(append([]string{t.TempDir()}, append(parts, "triage", agentDefName)...)...)
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				writeFile(t, path, content)
				loaded, err := LoadAgentDefFile(path)
				if err != nil || loaded.Kind != AgentKindAlwaysOn {
					t.Fatalf("load = %+v, %v", loaded, err)
				}
				body, err := os.ReadFile(path)
				if err != nil || string(body) != strings.Replace(content, "stays_on", "always_on", 1) {
					t.Fatalf("migration changed unrelated bytes: %q, %v", body, err)
				}
			}
			// A packaged definition decodes the retired kind in memory and is never rewritten,
			// even when its file is writable.
			packaged := filepath.Join(t.TempDir(), "triage", agentDefName)
			if err := os.MkdirAll(filepath.Dir(packaged), 0755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, packaged, content)
			loaded, err := LoadPackagedAgentDefFile(packaged)
			if err != nil || loaded.Kind != AgentKindAlwaysOn {
				t.Fatalf("packaged load = %+v, %v", loaded, err)
			}
			body, err := os.ReadFile(packaged)
			if err != nil || string(body) != content {
				t.Fatalf("packaged load rewrote the file: %q, %v", body, err)
			}
		})
	}
	for _, layer := range []string{"global", "profile", "workspace", "workspace_profile", "additional"} {
		t.Run("Should migrate persisted kind during "+layer+" discovery", func(t *testing.T) {
			t.Parallel()
			home, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			additional := t.TempDir()
			var path string
			switch layer {
			case "global":
				path = filepath.Join(home.AgentsDir, "retired", agentDefName)
			case "profile":
				path = filepath.Join(home.ProfilesDir, "default", AgentsDirName, "retired", agentDefName)
			case "workspace":
				path = filepath.Join(root, DirName, AgentsDirName, "retired", agentDefName)
			case "workspace_profile":
				path = filepath.Join(root, DirName, ProfilesDirName, "default", AgentsDirName, "retired", agentDefName)
			case "additional":
				path = filepath.Join(additional, DirName, AgentsDirName, "retired", agentDefName)
			}
			writeFile(t, path, "---\nname: retired\nkind: stays_on\n---\nWatch.\n")
			agents, err := LoadWorkspaceAgentDefs(root, []string{additional}, home, "default")
			if err != nil || len(agents) == 0 {
				t.Fatalf("discovery = %+v, %v", agents, err)
			}
			if agents[0].Kind != AgentKindAlwaysOn {
				t.Fatalf("discovered kind = %q", agents[0].Kind)
			}
			body, err := os.ReadFile(path)
			if err != nil || string(body) != "---\nname: retired\nkind: always_on\n---\nWatch.\n" {
				t.Fatalf("discovery did not migrate: %q %v", body, err)
			}
		})
	}
}

// Invariant: the file-loader migration preserves sharing permissions and concurrent saves.
func TestPersistedAgentKindPublication(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve shared definition permissions", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), agentDefName)
		body := "---\nname: triage\nkind: stays_on\n---\nWatch.\n"
		if err := os.WriteFile(path, []byte(body), 0640); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadAgentDefFile(path); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0640 {
			t.Fatalf("permissions = %v, %v", info, err)
		}
	})
	for _, replace := range []bool{false, true} {
		name := "Should preserve an edit saved before final comparison"
		if replace {
			name = "Should preserve a replacement saved before final comparison"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			path := filepath.Join(root, agentDefName)
			body := []byte("---\nname: triage\nkind: stays_on\n---\nWatch.\n")
			if err := os.WriteFile(path, body, 0640); err != nil {
				t.Fatal(err)
			}
			directory, err := fileutil.OpenDirectory(root)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := directory.Close(); err != nil {
					t.Error(err)
				}
			})
			original, info, err := directory.ReadRegularFile(agentDefName)
			if err != nil {
				t.Fatal(err)
			}
			updated, _ := rewriteAgentKindValue(original)
			saved := append(bytes.Clone(body), []byte("Saved concurrently.\n")...)
			err = publishMigratedAgentKind(directory, path, info, original, updated, func() {
				if replace {
					next := filepath.Join(root, "saved.md")
					if err := os.WriteFile(next, saved, 0640); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(next, path); err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(path, saved, 0640); err != nil {
					t.Fatal(err)
				}
			})
			if err == nil || !strings.Contains(err.Error(), "agent file changed during persisted kind migration") {
				t.Fatalf("publish error = %v, want concurrent change rejection", err)
			}
			actual, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(actual, saved) {
				t.Fatalf("concurrent save lost: %q, %v", actual, err)
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 1 {
				t.Fatalf("migration temporary file leaked: %v, %v", entries, err)
			}
		})
	}
}

// TestAgentKindInvalid owns UT-003: an unknown kind is rejected with the always_on message.
func TestAgentKindInvalid(t *testing.T) {
	t.Run("Should enforce the current input contract", func(t *testing.T) {
		t.Parallel()

		_, err := ParseAgentDef([]byte("---\nname: triage\nkind: sometimes\n---\nWatch.\n"))
		if !errors.Is(err, ErrAgentKindInvalid) {
			t.Fatalf("ParseAgentDef(kind: sometimes) error = %v, want ErrAgentKindInvalid", err)
		}
		err = (AgentDef{Name: "triage", Kind: "sometimes"}).ValidateIdentity()
		const want = "agent kind must be on_demand or always_on (stays_on was renamed to always_on in v0.5.1)"
		if !errors.Is(err, ErrAgentKindInvalid) || err.Error() != want {
			t.Fatalf("ValidateIdentity() error = %v, want the always_on message", err)
		}
	})
}

// Invariant: a persisted kind: stays_on file that cannot be rewritten (read-only, or a layout the
// span edit does not support) still loads as always_on with its bytes unchanged, so it never blocks
// a start (#1618). Owner: AGENT.md file loader.
func TestPersistedAgentKindDeferredMigration(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"---\nname: triage\nkind: stays_on\n---\nKeep.\n", "---\nname: triage\nkind: &old stays_on\n---\nKeep.\n"} {
		t.Run("Should load read-only persisted input "+body, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), agentDefName)
			if err := os.WriteFile(path, []byte(body), 0400); err != nil {
				t.Fatal(err)
			}
			agent, err := LoadAgentDefFile(path)
			if err != nil || agent.Kind != AgentKindAlwaysOn {
				t.Fatalf("load = %+v, %v", agent, err)
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != body {
				t.Fatalf("read-only input changed: %q %v", after, err)
			}
		})
	}
}

// TestAgentMCPSidecarAdditions owns lossless additions, reference boundaries and partial-write recovery.
func TestAgentMCPSidecarAdditions(t *testing.T) {
	if path := os.Getenv("COMPOZY_TEST_AGENT_INTERRUPTION"); path != "" {
		interruptAgentPublication(
			t,
			path,
			os.Getenv("COMPOZY_TEST_AGENT_TARGET"),
			os.Getenv("COMPOZY_TEST_ROLLBACK") == "true",
		)
		return
	}
	for _, tc := range []struct {
		name, target                   string
		workspace, rollback, competing bool
	}{
		{name: "global definition", target: AgentDefinitionFileName},
		{name: "workspace sidecar", target: MCPJSONName, workspace: true},
		{name: "workspace definition rollback", target: AgentDefinitionFileName, workspace: true, rollback: true},
		{name: "global sidecar rollback", target: MCPJSONName, rollback: true},
		{name: "concurrent sidecar save", target: MCPJSONName, workspace: true, competing: true},
	} {
		t.Run("Should recover from process exit during "+tc.name, func(t *testing.T) {
			t.Parallel()
			home, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
			if err != nil {
				t.Fatal(err)
			}
			workspace := t.TempDir()
			root := home.AgentsDir
			if tc.workspace {
				root = filepath.Join(workspace, DirName, AgentsDirName)
			}
			dir := filepath.Join(root, "agent")
			path := filepath.Join(dir, AgentDefinitionFileName)
			draft := interruptedAgentDraft()
			side := []MCPServer{{Name: "side", Reference: true}}
			if _, err := CreateAgentDefWithMCPServers(t.Context(), path, draft, false, side, nil); err != nil {
				t.Fatal(err)
			}
			active := filepath.Join(dir, tc.target)
			want, err := os.ReadFile(active)
			if err != nil {
				t.Fatal(err)
			}
			runInterruptedAgentProcess(t, path, tc.target, tc.rollback)
			journal := filepath.Join(dir, agentMCPJournalPrefix+tc.target+".txn")
			if _, err := fileutil.ReadPrivateFile(journal); err != nil {
				t.Fatalf("private journal: %v", err)
			}
			// Package inspection must never publish an authored recovery.
			_, packageErr := LoadPackagedAgentDefFile(path)
			if tc.target == AgentDefinitionFileName && !errors.Is(packageErr, os.ErrNotExist) {
				t.Fatalf("package read error = %v", packageErr)
			}
			if _, err := os.Lstat(active); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("interrupted name must remain vacant until authored discovery: %v", err)
			}
			if tc.competing {
				want = append(want, '\n')
				if err := os.WriteFile(active, want, privateFileMode); err != nil {
					t.Fatal(err)
				}
			}
			agents, err := LoadWorkspaceAgentDefs(workspace, nil, home, "")
			if err != nil || len(agents) != 1 || agents[0].Name != "agent" {
				t.Fatalf("discovery after restart = %v, %v", agents, err)
			}
			servers := indexMCPServersByName(agents[0].MCPServers)
			for _, name := range []string{"front", "side"} {
				if _, ok := servers[name]; !ok {
					t.Fatalf("lost %q after restart", name)
				}
			}
			if got, err := os.ReadFile(active); err != nil || !bytes.Equal(got, want) {
				t.Fatalf("authored bytes changed after restart: %v", err)
			}
			if _, err := os.Lstat(journal); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("journal survived recovery: %v", err)
			}
			if err := os.Remove(active); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadAgentDefFile(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if _, err := os.Lstat(active); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("historical backup restored after deliberate deletion: %v", err)
			}
		})
	}

	t.Run("Should reject references outside agent sidecars", func(t *testing.T) {
		t.Parallel()
		paths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatal(err)
		}
		if err := EnsureHomeLayout(paths); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(paths.HomeDir, MCPJSONName),
			[]byte(`{"mcpServers":{"missing":{"reference":true}}}`),
			0600,
		); err != nil {
			t.Fatal(err)
		}
		cfg := DefaultWithHome(paths)
		if err := ApplyConfigMCPSidecarFile(
			filepath.Join(paths.HomeDir, MCPJSONName),
			&cfg,
		); err == nil ||
			!strings.Contains(err.Error(), `unknown field "reference"`) {
			t.Fatalf("config-level reference rejection = %v", err)
		}
	})

	t.Run("Should preserve frontmatter and sidecar entries while attaching by name", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "agent", AgentDefinitionFileName)
		draft := AgentDefinitionDraft{
			Name:       "agent",
			Prompt:     "Work.",
			MCPServers: []MCPServer{{Name: "legacy", Command: "legacy-command"}},
		}
		_, err := CreateAgentDefFile(path, draft, false)
		if err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		additions := []MCPServer{
			{Name: "shared", Reference: true},
			{
				Name:          "private",
				Transport:     MCPServerTransportHTTP,
				URL:           "https://example.com/mcp",
				SecretHeaders: map[string]string{"Authorization": "vault:mcp/shared/agent-attachments/test"},
			},
		}
		agent, err := CreateAgentDefWithMCPServers(t.Context(), path, draft, true, additions, nil)
		if err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Fatalf("frontmatter changed: %s", after)
		}
		if len(agent.MCPServers) != 3 {
			t.Fatalf("servers = %#v", agent.MCPServers)
		}
		sidecarBytes, err := os.ReadFile(filepath.Join(filepath.Dir(path), MCPJSONName))
		if err != nil {
			t.Fatal(err)
		}
		sidecar, err := parseMCPServersJSON(sidecarBytes, path, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(sidecar) != 2 {
			t.Fatalf("sidecar = %#v", sidecar)
		}
		resolved := ResolveAgentMCPReferences(sidecar, []MCPServer{{Name: "shared", Command: "current-command"}})
		if resolved[1].Command != "current-command" {
			t.Fatalf("reference did not resolve current config: %#v", resolved)
		}
		if !AgentMCPReferenceBroken(MCPServer{Name: "shared", Reference: true}, nil) {
			t.Fatal("missing target must be broken")
		}
		_, err = CreateAgentDefWithMCPServers(
			t.Context(),
			path,
			draft,
			true,
			[]MCPServer{{Name: "another", Command: "another-command"}},
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := LoadAgentDefFile(path)
		if err != nil || len(loaded.MCPServers) != 4 {
			t.Fatalf("later addition lost servers: %#v, %v", loaded, err)
		}
	})
	t.Run("Should detach both sources and restore both files if the sidecar write fails", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "agent", AgentDefinitionFileName)
		draft := AgentDefinitionDraft{Name: "agent", Prompt: "Work.", MCPServers: []MCPServer{
			{Name: "legacy", Command: "local"}, {Name: "keep", Command: "keep"},
		}}
		if _, err := CreateAgentDefWithMCPServers(t.Context(), path, draft, false, []MCPServer{
			{Name: "legacy", Command: "override"}, {Name: "gone", Reference: true},
		}, nil); err != nil {
			t.Fatal(err)
		}
		failure := errors.New("sidecar write failed")
		failed := false
		write := func(
			ctx context.Context, dir *fileutil.Directory, name string, data []byte, mode os.FileMode, replace bool,
		) (os.FileInfo, error) {
			if !failed && name == MCPJSONName {
				failed = true
				return nil, failure
			}
			return writeAgentMCPFile(ctx, dir, name, data, mode, replace)
		}
		remove := []string{"legacy", "gone"}
		if _, err := createAgentDefWithMCPServers(
			t.Context(),
			path,
			draft,
			true,
			nil,
			remove,
			write,
			nil,
		); !errors.Is(
			err,
			failure,
		) {
			t.Fatalf("remove with write failure = %v", err)
		}
		before, err := LoadAgentDefFile(path)
		if err != nil || len(before.MCPServers) != 3 || len(draft.MCPServers) != 2 {
			t.Fatalf("failed removal changed the definition = %#v, %v", before, err)
		}
		if _, err := CreateAgentDefWithMCPServers(t.Context(), path, draft, true, nil, remove); err != nil {
			t.Fatal(err)
		}
		after, err := LoadAgentDefFile(path)
		if err != nil || len(after.MCPServers) != 1 || after.MCPServers[0].Name != "keep" {
			t.Fatalf("remaining servers = %#v, %v", after.MCPServers, err)
		}
	})

	t.Run(
		"Should retain published credentials if another writer changes the sidecar before binding",
		func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "agent", AgentDefinitionFileName)
			draft := AgentDefinitionDraft{
				Name:       "agent",
				Prompt:     "Before.",
				MCPServers: []MCPServer{{Name: "old", Command: "old"}},
			}
			if _, err := CreateAgentDefFile(path, draft, false); err != nil {
				t.Fatal(err)
			}
			const ref = "vault:mcp/shared/agent-attachments/new"
			additions := []MCPServer{{
				Name: "remote", Transport: MCPServerTransportHTTP, URL: "https://example.com",
				SecretHeaders: map[string]string{"Authorization": ref},
			}}
			write := func(
				ctx context.Context, dir *fileutil.Directory, name string, data []byte, mode os.FileMode, replace bool,
			) (os.FileInfo, error) {
				if name == MCPJSONName {
					data = append(bytes.Clone(data), '\n')
				}
				return writeAgentMCPFile(ctx, dir, name, data, mode, replace)
			}
			var update AgentMCPUpdate
			agent, err := createAgentDefWithMCPServers(
				t.Context(),
				path, draft, true, additions, []string{"old"}, write, &update,
			)
			if !errors.Is(err, errAgentMCPFilesChanged) || agent.Name == "" {
				t.Fatalf("failed binding must signal a committed reference: %#v, %v", agent, err)
			}
			if err := update.Restore(t.Context()); !errors.Is(err, errAgentMCPFilesChanged) {
				t.Fatalf("restore after failed binding = %v", err)
			}
			loaded, err := LoadAgentDefFile(path)
			if err != nil || len(loaded.MCPServers) != 1 || loaded.MCPServers[0].SecretHeaders["Authorization"] != ref {
				t.Fatalf("lost the live reference: %#v, %v", loaded, err)
			}
		},
	)

	for _, tc := range []struct {
		scenario, remove, peer, remaining string
		existingSidecar                   bool
	}{
		{"an edited definition", "side", AgentDefinitionFileName, "front", true},
		{"an edited sidecar", "front", MCPJSONName, "other", true},
		{"a new sidecar", "front", MCPJSONName, "other", false},
	} {
		t.Run("Should keep a server detached after catalog failure with "+tc.scenario, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			root := filepath.Join(t.TempDir(), "agent")
			path := filepath.Join(root, AgentDefinitionFileName)
			draft := interruptedAgentDraft()
			var additions []MCPServer
			if tc.existingSidecar {
				additions = []MCPServer{{Name: "side", Reference: true}}
			}
			if _, err := CreateAgentDefWithMCPServers(ctx, path, draft, false, additions, nil); err != nil {
				t.Fatal(err)
			}
			var update AgentMCPUpdate
			if _, err := update.Write(ctx, path, draft, nil, []string{tc.remove}); err != nil {
				t.Fatal(err)
			}
			peer := filepath.Join(root, tc.peer)
			edited := []byte(`{"mcpServers":{"other":{"command":"other"}}}`)
			if tc.peer == AgentDefinitionFileName {
				var err error
				edited, err = os.ReadFile(peer)
				if err != nil {
					t.Fatal(err)
				}
				edited = append(edited, '\n')
			}
			if err := os.WriteFile(peer, edited, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := update.Restore(ctx); !errors.Is(err, errAgentMCPFilesChanged) {
				t.Fatalf("restore after edit = %v", err)
			}
			if got, err := os.ReadFile(peer); err != nil || !bytes.Equal(got, edited) {
				t.Fatalf("editor save = %q, %v", got, err)
			}
			agent, err := LoadAgentDefFile(path)
			if err != nil || len(agent.MCPServers) != 1 || agent.MCPServers[0].Name != tc.remaining {
				t.Fatalf("active servers = %#v, %v", agent.MCPServers, err)
			}
		})
	}

	for _, scenario := range []string{"definition durability", "sidecar rejection", "sidecar durability", "cancellation"} {
		t.Run("Should guard recovery after "+scenario, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "agent", AgentDefinitionFileName)
			draft := AgentDefinitionDraft{
				Name:       "agent",
				Prompt:     "Before.",
				MCPServers: []MCPServer{{Name: "old", Command: "old"}},
			}
			if _, err := CreateAgentDefFile(path, draft, false); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			failure := errors.New("publication failed")
			var edited os.FileInfo
			var editorBytes []byte
			write := func(
				ctx context.Context, dir *fileutil.Directory, name string, data []byte, mode os.FileMode, replace bool,
			) (os.FileInfo, error) {
				if name == MCPJSONName && scenario == "sidecar rejection" {
					editorBytes = append(bytes.Clone(before), '\n')
					if err := os.WriteFile(path, editorBytes, 0o600); err != nil {
						t.Fatal(err)
					}
					return nil, failure
				}
				info, err := writeAgentMCPFile(ctx, dir, name, data, mode, replace)
				if err != nil {
					t.Fatal(err)
				}
				switch {
				case name == AgentDefinitionFileName && scenario == "definition durability":
					// Even a byte-identical replacement belongs to the other writer.
					editorBytes = bytes.Clone(data)
					edited, err = dir.AtomicWriteFileWithIdentity(ctx, name, data, mode, true)
				case name == MCPJSONName && scenario == "sidecar durability":
					editorBytes = append(bytes.Clone(data), '\n')
					err = os.WriteFile(filepath.Join(filepath.Dir(path), name), editorBytes, mode)
				case scenario == "cancellation" && name == AgentDefinitionFileName:
					cancel()
					return info, nil
				default:
					return info, nil
				}
				if err != nil {
					t.Fatal(err)
				}
				return info, errors.Join(fileutil.ErrPublishedNotDurable, failure)
			}
			agent, err := createAgentDefWithMCPServers(
				ctx, path, draft, true, []MCPServer{{Name: "new", Reference: true}}, []string{"old"}, write, nil,
			)
			if scenario == "cancellation" {
				if !errors.Is(err, context.Canceled) || agent.Name != "" {
					t.Fatalf("canceled update = %#v, %v", agent, err)
				}
				editorBytes = before
			} else if !errors.Is(err, failure) || !errors.Is(err, errAgentMCPFilesChanged) {
				t.Fatalf("publication or conflict error missing: %v", err)
			}
			if (agent.Name != "") != (scenario == "sidecar durability") {
				t.Fatalf("incorrect signal for live credentials: %#v", agent)
			}
			target := path
			if scenario == "sidecar durability" {
				target = filepath.Join(filepath.Dir(path), MCPJSONName)
			} else if _, err := os.Lstat(filepath.Join(filepath.Dir(path), MCPJSONName)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected sidecar: %v", err)
			}
			data, current, err := fileutil.ReadRegularFile(target)
			if err != nil || !bytes.Equal(data, editorBytes) || edited != nil && !os.SameFile(edited, current) {
				t.Fatalf("recovery replaced authored data at %s: %v", target, err)
			}
		})
	}

	for _, name := range []string{AgentDefinitionFileName, MCPJSONName} {
		for _, scenario := range []string{"competing save", "descriptor during publication", "descriptor after publication"} {
			t.Run("Should preserve "+scenario+" on removal from "+name, func(t *testing.T) {
				t.Parallel()
				ctx := t.Context()
				root := filepath.Join(t.TempDir(), "agent")
				path := filepath.Join(root, AgentDefinitionFileName)
				front, local, peer := "remove", "keep", MCPJSONName
				if name == MCPJSONName {
					front, local, peer = "keep", "remove", AgentDefinitionFileName
				}
				draft := AgentDefinitionDraft{
					Name: "agent", Prompt: "Work.", MCPServers: []MCPServer{{Name: front, Command: "local"}},
				}
				if _, err := CreateAgentDefWithMCPServers(ctx, path, draft, false, []MCPServer{
					{Name: local, Reference: true},
				}, nil); err != nil {
					t.Fatal(err)
				}
				dir, err := fileutil.OpenDirectoryForMutation(root)
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := dir.Close(); err != nil {
						t.Error(err)
					}
				}()
				originals := filepath.Join(root, agentMCPOriginalPrefix+"*")
				if got, err := filepath.Glob(originals); err != nil || len(got) != 0 {
					t.Fatalf("creation retained files: %v, %v", got, err)
				}
				otherBytes, _, err := dir.ReadRegularFile(peer)
				if err != nil {
					t.Fatal(err)
				}
				otherBytes = append(otherBytes, '\n')
				if err := dir.AtomicWriteFile(peer, otherBytes, 0o600, true); err != nil {
					t.Fatal(err)
				}
				_, other, err := dir.ReadRegularFile(peer)
				if err != nil {
					t.Fatal(err)
				}
				before, _, err := dir.ReadRegularFile(name)
				if err != nil {
					t.Fatal(err)
				}
				if err := dir.RemoveRegularFile(name); err != nil {
					t.Fatal(err)
				}
				editor, err := dir.CreateRegularFile(name, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := editor.Close(); err != nil {
						t.Error(err)
					}
				}()
				if _, err := editor.Write(before); err != nil {
					t.Fatal(err)
				}
				if runtime.GOOS != "windows" {
					if err := editor.Chmod(0o644); err != nil {
						t.Fatal(err)
					}
				}
				old, err := editor.Stat()
				if err != nil {
					t.Fatal(err)
				}
				edit := func() {
					t.Helper()
					if _, err := editor.WriteString("\n"); err != nil {
						t.Fatal(err)
					}
					if err := editor.Sync(); err != nil {
						t.Fatal(err)
					}
				}
				edited := append(bytes.Clone(before), '\n')
				write := func(
					ctx context.Context, parent *fileutil.Directory, file string, data []byte, mode os.FileMode, replace bool,
				) (os.FileInfo, error) {
					if file != name || replace {
						t.Fatalf("unexpected removal write to %q with replace=%t", file, replace)
					}
					switch scenario {
					case "competing save":
						if err := parent.AtomicWriteFile(file, edited, mode, false); err != nil {
							t.Fatal(err)
						}
					case "descriptor during publication":
						edit()
					}
					return writeAgentMCPFile(ctx, parent, file, data, mode, replace)
				}
				_, publishErr := createAgentDefWithMCPServers(
					ctx,
					path,
					draft,
					true,
					nil,
					[]string{"remove"},
					write,
					nil,
				)
				live, current, err := dir.ReadRegularFile(name)
				if err != nil {
					t.Fatal(err)
				}
				saved, err := filepath.Glob(originals)
				if err != nil {
					t.Fatal(err)
				}
				switch scenario {
				case "competing save":
					if !errors.Is(publishErr, os.ErrExist) || !errors.Is(publishErr, errAgentMCPFilesChanged) ||
						!bytes.Equal(
							live,
							edited,
						) || len(saved) != 1 || !strings.Contains(publishErr.Error(), filepath.Base(saved[0])) {
						t.Fatalf("competing save = %q, %v, %v", live, saved, publishErr)
					}
				case "descriptor during publication":
					if !errors.Is(publishErr, errAgentMCPFilesChanged) || !bytes.Equal(live, edited) ||
						!os.SameFile(old, current) || len(saved) != 0 {
						t.Fatalf("displaced edit = %q, %v, %v", live, saved, publishErr)
					}
				case "descriptor after publication":
					if publishErr != nil || len(saved) != 1 || os.SameFile(old, current) {
						t.Fatalf("published removal = %v, %v", saved, publishErr)
					}
					edit()
					before = edited
					loaded, err := LoadAgentDefFile(path)
					if err != nil || len(loaded.MCPServers) != 1 || loaded.MCPServers[0].Name != "keep" {
						t.Fatalf("active servers = %#v, %v", loaded.MCPServers, err)
					}
				}
				if len(saved) == 1 {
					retained, err := fileutil.ReadPrivateFile(saved[0])
					if err != nil || !bytes.Equal(retained, before) {
						t.Fatalf("private original = %q, %v", retained, err)
					}
				}
				data, info, err := dir.ReadRegularFile(peer)
				if err != nil || !bytes.Equal(data, otherBytes) || !os.SameFile(info, other) {
					t.Fatalf("unaffected file changed: %v", err)
				}
			})
		}

		t.Run("Should retain writes through an open descriptor after recovery of "+name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			root := t.TempDir()
			dir, err := fileutil.OpenDirectoryForMutation(root)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := dir.Close(); err != nil {
					t.Error(err)
				}
			}()
			const original = "before"
			if err := dir.AtomicWriteFile(AgentDefinitionFileName, []byte(original), 0o600, false); err != nil {
				t.Fatal(err)
			}
			var update AgentMCPUpdate
			if err := update.prepare(
				ctx,
				dir,
				filepath.Join(root, AgentDefinitionFileName),
				AgentDefinitionFileName,
			); err != nil {
				t.Fatal(err)
			}
			target := &update.files[1]
			if name == AgentDefinitionFileName {
				target = &update.files[0]
				if err := dir.RemoveRegularFile(name); err != nil {
					t.Fatal(err)
				}
			}
			// Keep a real writable descriptor while the handler restores the original name.
			editor, err := dir.CreateRegularFile(name, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := editor.Close(); err != nil {
					t.Error(err)
				}
			}()
			target.after = []byte("published")
			if _, err := editor.Write(target.after); err != nil {
				t.Fatal(err)
			}
			published, err := editor.Stat()
			if err != nil {
				t.Fatal(err)
			}
			target.committed = published
			if err := update.Restore(ctx); err != nil {
				t.Fatal(err)
			}
			if err := update.Verify(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := editor.WriteString(" and edited later"); err != nil {
				t.Fatal(err)
			}
			if err := editor.Sync(); err != nil {
				t.Fatal(err)
			}
			failure := errors.New("catalog unavailable")
			reported := update.WithRecoveryFiles(failure)
			if !errors.Is(reported, failure) || target.retained == "" ||
				!strings.Contains(reported.Error(), target.retained) {
				t.Fatalf("missing recovery file or original error: %v", reported)
			}
			data, info, err := dir.ReadRegularFile(target.retained)
			if err != nil || !os.SameFile(info, published) || string(data) != "published and edited later" {
				t.Fatalf("late write = %q, %v", data, err)
			}
			data, _, err = dir.ReadRegularFile(AgentDefinitionFileName)
			if err != nil || string(data) != original {
				t.Fatalf("restored agent = %q, %v", data, err)
			}
			if _, _, err := dir.ReadRegularFile(MCPJSONName); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected live sidecar: %v", err)
			}
		})
		t.Run("Should return the edited file displaced after recovery preflight for "+name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			dir, err := fileutil.OpenDirectoryForMutation(root)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := dir.Close(); err != nil {
					t.Error(err)
				}
			}()
			ctx := t.Context()
			file := agentMCPFile{name: name}
			if name == AgentDefinitionFileName {
				file.before = []byte("original")
				file.prior, err = dir.AtomicWriteFileWithIdentity(ctx, name, file.before, 0o600, false)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := file.publish(ctx, dir, []byte("committed"), true, writeAgentMCPFile); err != nil {
				t.Fatal(err)
			}
			if err := file.verify(ctx, dir, name); err != nil {
				t.Fatal(err)
			}
			editor := []byte("external edit")
			if err := os.WriteFile(filepath.Join(root, name), editor, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := file.revert(ctx, dir, writeAgentMCPFile); !errors.Is(err, errAgentMCPFilesChanged) {
				t.Fatalf("missing conflict for displaced content: %v", err)
			}
			data, info, err := dir.ReadRegularFile(name)
			if err != nil || !os.SameFile(info, file.committed) || !bytes.Equal(data, editor) {
				t.Fatalf("recovery lost displaced bytes: %q, %v", data, err)
			}
		})
	}

	t.Run("Should retain both versions when an editor claims a vacant recovery target", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		dir, err := fileutil.OpenDirectoryForMutation(root)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := dir.Close(); err != nil {
				t.Error(err)
			}
		}()
		ctx := t.Context()
		file := agentMCPFile{name: AgentDefinitionFileName, before: []byte("original")}
		file.prior, err = dir.AtomicWriteFileWithIdentity(ctx, file.name, file.before, 0o600, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := file.publish(ctx, dir, []byte("committed"), true, writeAgentMCPFile); err != nil {
			t.Fatal(err)
		}
		write := func(
			ctx context.Context, dir *fileutil.Directory, name string, data []byte, mode os.FileMode, replace bool,
		) (os.FileInfo, error) {
			if err := dir.AtomicWriteFile(name, []byte("editor"), mode, false); err != nil {
				t.Fatal(err)
			}
			return writeAgentMCPFile(ctx, dir, name, data, mode, replace)
		}
		recoveryErr := file.revert(ctx, dir, write)
		data, _, err := dir.ReadRegularFile(file.name)
		if recoveryErr == nil || err != nil || string(data) != "editor" {
			t.Fatalf("conflicting recovery = %q, %v, %v", data, recoveryErr, err)
		}
		retained, err := filepath.Glob(filepath.Join(root, ".compozy-agent-recovery-*"))
		if err != nil || len(retained) != 1 || !strings.Contains(recoveryErr.Error(), filepath.Base(retained[0])) {
			t.Fatalf("missing recovery location: %v, %v, %v", retained, err, recoveryErr)
		}
		got, err := os.ReadFile(retained[0])
		if err != nil || string(got) != "committed" {
			t.Fatalf("retained bytes = %q, %v", got, err)
		}
	})

	t.Run("Should reject private and daemon-owned credential refs before changing files", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "agent", AgentDefinitionFileName)
		draft := AgentDefinitionDraft{Name: "agent", Prompt: "Before."}
		if _, err := CreateAgentDefFile(path, draft, false); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		servers := []MCPServer{
			{
				Name:          "headers",
				Transport:     MCPServerTransportHTTP,
				URL:           "https://example.com",
				SecretHeaders: map[string]string{"Authorization": "vault:mcp/user/other/TOKEN"},
			},
			{
				Name:      "env",
				Command:   "server",
				SecretEnv: map[string]string{"TOKEN": "vault:mcp/ws/another-project/server/TOKEN"},
			},
			{
				Name:      "oauth",
				Transport: MCPServerTransportHTTP,
				URL:       "https://example.com",
				Auth: MCPAuthConfig{
					Registration:    MCPAuthRegistrationPreRegistered,
					IssuerURL:       "https://example.com",
					ClientID:        "client",
					ClientSecretRef: "vault:mcp/user/oauth/oauth/dcr-client-secret",
				},
			},
		}
		for _, server := range servers {
			draft.Prompt = "After."
			if _, err := CreateAgentDefWithMCPServers(
				t.Context(),
				path,
				draft,
				true,
				[]MCPServer{server},
				nil,
			); err == nil ||
				!strings.Contains(err.Error(), "explicitly shared") {
				t.Fatalf("private credential rejection for %s = %v", server.Name, err)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("rejected credential changed agent")
			}
		}
	})

	t.Run("Should reject catalog metadata on a name reference", func(t *testing.T) {
		t.Parallel()
		for _, server := range []MCPServer{
			{Name: "docs", Reference: true, CatalogEntry: "entry"},
			{Name: "docs", Reference: true, CatalogVersion: "1"},
		} {
			if err := server.Validate(
				"agent.mcp_servers",
			); err == nil ||
				!strings.Contains(err.Error(), "only name and reference") {
				t.Fatalf("catalog reference rejection = %v", err)
			}
		}
	})

	t.Run("Should restore exact prior files after definition or sidecar publication fails", func(t *testing.T) {
		t.Parallel()
		for _, existing := range []bool{false, true} {
			for _, failDefinition := range []bool{false, true} {
				t.Run(fmt.Sprintf("existing_%t_definition_%t", existing, failDefinition), func(t *testing.T) {
					t.Parallel()
					path := filepath.Join(t.TempDir(), "agent", AgentDefinitionFileName)
					sidecarPath := filepath.Join(filepath.Dir(path), MCPJSONName)
					draft := AgentDefinitionDraft{Name: "agent", Prompt: "Before."}
					var previous, previousSidecar []byte
					if existing {
						if _, err := CreateAgentDefFile(path, draft, false); err != nil {
							t.Fatal(err)
						}
						var err error
						previous, err = os.ReadFile(path)
						if err != nil {
							t.Fatal(err)
						}
						previousSidecar = []byte(`{"metadata":{"keep":true},"mcpServers":{"old":{"command":"old"}}}`)
						if err := os.WriteFile(sidecarPath, previousSidecar, 0600); err != nil {
							t.Fatal(err)
						}
					}
					draft.Prompt = "After."
					failure := errors.New("injected post-publication failure")
					failed := false
					writeFile := func(
						ctx context.Context, dir *fileutil.Directory, name string, data []byte, mode os.FileMode, replace bool,
					) (os.FileInfo, error) {
						info, err := writeAgentMCPFile(ctx, dir, name, data, mode, replace)
						if err != nil {
							return info, err
						}
						if !failed && failDefinition == (name == AgentDefinitionFileName) {
							failed = true
							return info, errors.Join(fileutil.ErrPublishedNotDurable, failure)
						}
						return info, nil
					}
					agent, err := createAgentDefWithMCPServers(
						t.Context(),
						path,
						draft,
						existing,
						[]MCPServer{{Name: "new", Command: "new"}},
						nil,
						writeFile,
						nil,
					)
					if !errors.Is(err, failure) || agent.Name != "" {
						t.Fatalf("failed write = %#v, %v", agent, err)
					}
					for file, want := range map[string][]byte{path: previous, sidecarPath: previousSidecar} {
						got, err := os.ReadFile(file)
						if existing {
							if err != nil || !bytes.Equal(got, want) {
								t.Fatalf("restored %s = %q, %v", file, got, err)
							}
						} else if !errors.Is(err, os.ErrNotExist) {
							t.Fatalf("new file %s survived rollback: %v", file, err)
						}
					}
				})
			}
		}
	})

	t.Run(
		"Should allow credential cleanup when only the definition was published and recovery fails",
		func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "agent", AgentDefinitionFileName)
			draft := AgentDefinitionDraft{Name: "agent", Prompt: "Before."}
			if _, err := CreateAgentDefFile(path, draft, false); err != nil {
				t.Fatal(err)
			}
			draft.Prompt = "After."
			failure, recoveryFailure := errors.New("definition published"), errors.New("definition recovery failed")
			writeFile := func(
				ctx context.Context, dir *fileutil.Directory, name string, data []byte, mode os.FileMode, replace bool,
			) (os.FileInfo, error) {
				if !replace {
					return nil, recoveryFailure
				}
				info, err := writeAgentMCPFile(ctx, dir, name, data, mode, replace)
				if err != nil {
					return info, err
				}
				return info, errors.Join(fileutil.ErrPublishedNotDurable, failure)
			}
			agent, err := createAgentDefWithMCPServers(
				t.Context(),
				path,
				draft,
				true,
				[]MCPServer{
					{
						Name:      "remote",
						Transport: MCPServerTransportHTTP,
						URL:       "https://example.com",
						SecretHeaders: map[string]string{
							"Authorization": "vault:mcp/shared/agent-attachments/unwritten",
						},
					},
				},
				nil,
				writeFile,
				nil,
			)
			if !errors.Is(err, failure) || !errors.Is(err, recoveryFailure) || agent.Name != "" {
				t.Fatalf("definition-only failure = %#v, %v", agent, err)
			}
			loaded, err := LoadAgentDefFile(path)
			if err != nil || loaded.Prompt != "After." || len(loaded.MCPServers) != 0 {
				t.Fatalf("definition-only state = %#v, %v", loaded, err)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), MCPJSONName)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unwritten sidecar = %v", err)
			}
		},
	)

	t.Run("Should report retained credential bindings when sidecar recovery also fails", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "agent", AgentDefinitionFileName)
		draft := AgentDefinitionDraft{Name: "agent", Prompt: "Before."}
		if _, err := CreateAgentDefFile(path, draft, false); err != nil {
			t.Fatal(err)
		}
		sidecarPath := filepath.Join(filepath.Dir(path), MCPJSONName)
		if err := os.WriteFile(sidecarPath, []byte(`{"mcpServers":{}}`), 0600); err != nil {
			t.Fatal(err)
		}
		failure := errors.New("sidecar publication failed")
		recoveryFailure := errors.New("sidecar recovery failed")
		failed := false
		writeFile := func(
			ctx context.Context, dir *fileutil.Directory, name string, data []byte, mode os.FileMode, replace bool,
		) (os.FileInfo, error) {
			if name == MCPJSONName && failed {
				return nil, recoveryFailure
			}
			info, err := writeAgentMCPFile(ctx, dir, name, data, mode, replace)
			if err != nil {
				return info, err
			}
			if name == MCPJSONName {
				failed = true
				return info, errors.Join(fileutil.ErrPublishedNotDurable, failure)
			}
			return info, nil
		}
		ref := "vault:mcp/shared/agent-attachments/retained"
		agent, err := createAgentDefWithMCPServers(
			t.Context(),
			path,
			draft,
			true,
			[]MCPServer{
				{
					Name:          "remote",
					Transport:     MCPServerTransportHTTP,
					URL:           "https://example.com",
					SecretHeaders: map[string]string{"Authorization": ref},
				},
			},
			nil,
			writeFile,
			nil,
		)
		if !errors.Is(err, failure) || !errors.Is(err, recoveryFailure) || agent.Name == "" {
			t.Fatalf("partial commit = %#v, %v", agent, err)
		}
		loaded, err := LoadAgentDefFile(path)
		if err != nil || len(loaded.MCPServers) != 1 || loaded.MCPServers[0].SecretHeaders["Authorization"] != ref {
			t.Fatalf("retained binding = %#v, %v", loaded, err)
		}
	})

	t.Run("Should roll back agent edits when a sidecar addition is invalid", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "agent", AgentDefinitionFileName)
		draft := AgentDefinitionDraft{Name: "agent", Prompt: "Before."}
		if _, err := CreateAgentDefFile(path, draft, false); err != nil {
			t.Fatal(err)
		}
		draft.Prompt = "After."
		_, err := CreateAgentDefWithMCPServers(
			t.Context(),
			path,
			draft,
			true,
			[]MCPServer{{Name: "invalid", Reference: true, Command: "copy"}},
			nil,
		)
		if !errors.Is(err, ErrInvalidAgentDefinition) ||
			!strings.Contains(err.Error(), "a reference must contain only name and reference") {
			t.Fatalf("invalid reference rejection = %v", err)
		}
		loaded, err := LoadAgentDefFile(path)
		if err != nil || loaded.Prompt != "Before." {
			t.Fatalf("rollback = %#v, %v", loaded, err)
		}
	})
}

func interruptedAgentDraft() AgentDefinitionDraft {
	return AgentDefinitionDraft{
		Name: "agent", Prompt: "Work.", MCPServers: []MCPServer{{Name: "front", Command: "local"}},
	}
}

func runInterruptedAgentProcess(t *testing.T, path, target string, rollback bool) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestAgentMCPSidecarAdditions$")
	cmd.Env = append(os.Environ(),
		"COMPOZY_TEST_AGENT_INTERRUPTION="+path,
		"COMPOZY_TEST_AGENT_TARGET="+target,
		fmt.Sprintf("COMPOZY_TEST_ROLLBACK=%t", rollback),
	)
	output, err := cmd.CombinedOutput()
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exit.ExitCode() != 86 {
		t.Fatalf("child did not exit at the publication boundary: %v, %s", err, output)
	}
}

func interruptAgentPublication(t *testing.T, path, target string, rollback bool) {
	t.Helper()
	interrupt := func(ctx context.Context, dir *fileutil.Directory, name string, data []byte, mode os.FileMode, replace bool) (os.FileInfo, error) {
		if name == target && !replace {
			if _, err := LoadAgentDefFile(path); !errors.Is(err, errAgentMCPFilesChanged) {
				t.Fatalf("discovery raced an active writer: %v", err)
			}
			// Interrupt the process while the live name is absent. No defers can run.
			os.Exit(86)
		}
		return writeAgentMCPFile(ctx, dir, name, data, mode, replace)
	}
	draft := interruptedAgentDraft()
	if !rollback {
		remove := "front"
		if target == MCPJSONName {
			remove = "side"
		}
		_, err := createAgentDefWithMCPServers(t.Context(), path, draft, true, nil, []string{remove}, interrupt, nil)
		t.Fatalf("removal completed before interruption: %v", err)
	}
	// Use the regular attachment path so rollback must publish the saved bytes.
	draft.Prompt = "Changed."
	var update AgentMCPUpdate
	if _, err := update.Write(
		t.Context(),
		path,
		draft,
		[]MCPServer{{Name: "extra", Reference: true}},
		nil,
	); err != nil {
		t.Fatal(err)
	}
	err := update.withDirectory(t.Context(), func(dir *fileutil.Directory) error {
		return update.restore(t.Context(), dir, interrupt)
	})
	t.Fatalf("rollback completed before interruption: %v", err)
}
