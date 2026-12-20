package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentmemory"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/soul"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	skillbundled "github.com/compozy/compozy/skills"
)

func TestComposedAssemblerFiltersProviderNativeSkillsAtStartup(t *testing.T) {
	t.Parallel()
	t.Run("Should omit exact native exposures while preserving the managed catalog", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		agentsRoot := filepath.Join(root, ".agents", "skills")
		nativeRoot := filepath.Join(root, ".claude", "skills")
		if err := os.MkdirAll(nativeRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		for i := range 100 {
			name := fmt.Sprintf("skill-%03d", i)
			dir := filepath.Join(agentsRoot, name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			body := fmt.Sprintf(
				"---\nname: %s\ndescription: Review implementation and verify observable behavior.\n---\nBody for %s.\n",
				name,
				name,
			)
			if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if i < 80 {
				if err := os.Symlink(dir, filepath.Join(nativeRoot, name)); err != nil {
					t.Fatal(err)
				}
			}
		}
		registry := skillspkg.NewRegistry(skillspkg.RegistryConfig{GlobalSkillRoots: []compozyconfig.SkillRootSpec{{
			Dir: agentsRoot, SourceSlug: compozyconfig.SkillSourceAgents, Kind: compozyconfig.RootKindPreset,
			ResourceScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		}}})
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatal(err)
		}
		policy := newSkillInjectionPolicyResolver()
		policy.homePaths = compozyconfig.HomePaths{OperatorHomeDir: root}
		policy.lookupEnv = func(string) (string, bool) { return "", false }
		filter := policy.resolve(HarnessSessionContext{SessionID: "exposures", Provider: "claude", Workspace: root})
		provider := skillspkg.NewCatalogProvider(registry)
		agent := compozyconfig.AgentDef{Name: "general"}
		before, err := provider.PromptAgentSessionSection(t.Context(), "exposures", agent, nil)
		if err != nil {
			t.Fatal(err)
		}
		after, err := promptSection(
			t.Context(),
			provider,
			session.StartupPromptContext{SessionID: "exposures"},
			agent,
			nil,
			filter,
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("100-skill catalog before=%d after=%d characters", len(before), len(after))
		if len(after)*2 >= len(before) || strings.Count(after, "<skill name=") != 20 {
			t.Fatalf("catalog reduction failed: before=%d after=%d", len(before), len(after))
		}
		for i := range 100 {
			name := fmt.Sprintf("skill-%03d", i)
			winner, ok := registry.Get(name)
			if !ok {
				t.Fatalf("skill %s is no longer discoverable", name)
			}
			content, loadErr := registry.LoadContent(t.Context(), winner)
			if loadErr != nil || !strings.Contains(content, "Body for "+name) {
				t.Fatalf("skill %s is no longer loadable", name)
			}
		}
		winner, _ := registry.Get("skill-000")
		if err := os.Remove(filepath.Join(nativeRoot, "skill-000")); err != nil {
			t.Fatal(err)
		}
		if !filter(t.Context(), winner) {
			t.Fatal("removed exposure must restore the injected skill")
		}
		if err := os.Symlink(
			filepath.Join(agentsRoot, "skill-001"),
			filepath.Join(nativeRoot, "skill-000"),
		); err != nil {
			t.Fatal(err)
		}
		if !filter(t.Context(), winner) {
			t.Fatal("a different native homonym must not suppress the winning skill")
		}
		customFilter := policy.resolve(HarnessSessionContext{Provider: "custom", Workspace: root})
		if !customFilter(t.Context(), winner) {
			t.Fatal("providers without native skill discovery must retain the catalog")
		}
	})

	t.Run("Should refresh native root symlinks before suppressing a skill", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		source := filepath.Join(root, "source", "review")
		nativeRoot := filepath.Join(root, ".claude", "skills")
		replacement := filepath.Join(root, "replacement")
		for _, dir := range []string{source, filepath.Dir(nativeRoot), replacement} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		path := filepath.Join(source, "SKILL.md")
		if err := os.WriteFile(path, []byte("Review body"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Dir(source), nativeRoot); err != nil {
			t.Fatal(err)
		}
		policy := newSkillInjectionPolicyResolver()
		policy.lookupEnv = func(string) (string, bool) { return "", false }
		filter := policy.resolve(HarnessSessionContext{SessionID: "root-refresh", Provider: "claude", Workspace: root})
		winner := &skillspkg.Skill{
			Meta:     skillspkg.SkillMeta{Name: "review"},
			FilePath: path,
			RootDir:  filepath.Dir(source),
			Origin:   compozyconfig.SkillSourceAgents,
		}
		if filter(t.Context(), winner) {
			t.Fatal("exact live native exposure was not suppressed")
		}
		if err := os.Remove(nativeRoot); err != nil {
			t.Fatal(err)
		}
		if !filter(t.Context(), winner) {
			t.Fatal("removed native root must restore injection")
		}
		if err := os.Symlink(replacement, nativeRoot); err != nil {
			t.Fatal(err)
		}
		if !filter(t.Context(), winner) {
			t.Fatal("repointed native root must restore injection")
		}
		if err := os.Symlink(source, filepath.Join(replacement, "review")); err != nil {
			t.Fatal(err)
		}
		if filter(t.Context(), winner) {
			t.Fatal("restored exact native exposure was not suppressed")
		}
		unsafeName := *winner
		unsafeName.Meta.Name = "../skills/review"
		if !filter(t.Context(), &unsafeName) {
			t.Fatal("a path-like name must not be treated as a native skill exposure")
		}
	})

	t.Run("Should suppress native skills only for their provider", func(t *testing.T) {
		t.Parallel()

		operatorHome := t.TempDir()
		claudeRoot := filepath.Join(operatorHome, ".claude", "skills")
		skillDir := filepath.Join(claudeRoot, "native-review")
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(%q) error = %v", skillDir, err)
		}
		content := "---\nname: native-review\ndescription: Native review.\n---\n\nNative body.\n"
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o600); err != nil {
			t.Fatalf("os.WriteFile(skill) error = %v", err)
		}
		registry := skillspkg.NewRegistry(skillspkg.RegistryConfig{GlobalSkillRoots: []compozyconfig.SkillRootSpec{{
			Dir: claudeRoot, SourceSlug: compozyconfig.SkillSourceClaude, Kind: compozyconfig.RootKindPreset,
			ResourceScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		}}})
		if err := registry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}
		resolver := NewHarnessContextResolver(
			HarnessRuntimeSignals{SkillsPromptSectionEnabled: true},
			WithHarnessSkillInjectionHome(compozyconfig.HomePaths{OperatorHomeDir: operatorHome}),
			WithHarnessSkillInjectionEnvLookup(func(string) (string, bool) { return "", false }),
		)
		assembler := NewComposedAssembler(
			WithSectionSelector(NewSectionSelector(resolver, nil)),
			WithPromptSectionDescriptors(defaultStartupPromptSectionDescriptors(
				skillspkg.NewCatalogProvider(registry), nil,
			)...),
		)
		agent := compozyconfig.AgentDef{Name: "coder", Prompt: "Base prompt."}
		workspace := &workspacepkg.ResolvedWorkspace{
			ID: "ws-start", RootDir: t.TempDir(),
		}

		suppressed, err := assembler.AssembleStartup(t.Context(), session.StartupPromptContext{
			SessionID: "sess-claude", AgentName: "coder", Provider: "claude",
			SessionType: session.SessionTypeUser, WorkspaceID: workspace.ID, Workspace: workspace.RootDir,
		}, agent, workspace)
		if err != nil {
			t.Fatalf("AssembleStartup(claude) error = %v", err)
		}
		if strings.Contains(suppressed, `name="native-review"`) {
			t.Fatalf("AssembleStartup(claude) = %q, want native skill suppressed", suppressed)
		}

		included, err := assembler.AssembleStartup(t.Context(), session.StartupPromptContext{
			SessionID: "sess-custom", AgentName: "coder", Provider: "custom",
			SessionType: session.SessionTypeUser, WorkspaceID: workspace.ID, Workspace: workspace.RootDir,
		}, agent, workspace)
		if err != nil {
			t.Fatalf("AssembleStartup(custom) error = %v", err)
		}
		if !strings.Contains(included, `name="native-review"`) {
			t.Fatalf("AssembleStartup(custom) = %q, want fail-open native skill inclusion", included)
		}
	})
}

func TestComposedAssemblerAssemble(t *testing.T) {
	t.Run("Should measure disjoint budgeted sections in document order without separators", func(t *testing.T) {
		t.Parallel()
		assembler := NewComposedAssembler(WithPromptSectionDescriptors(
			PromptSectionDescriptor{
				Name:     "guidance",
				Position: PromptSectionPositionPrepend,
				Budget:   3,
				Provider: staticPromptProvider("abcdef"),
			},
			PromptSectionDescriptor{
				Name:     "skills",
				Position: PromptSectionPositionAppend,
				Provider: staticPromptProvider("áé"),
			},
			PromptSectionDescriptor{
				Name:           "omitted",
				Position:       PromptSectionPositionAppend,
				Budget:         1,
				BudgetBehavior: PromptSectionBudgetBehaviorOmit,
				Provider:       staticPromptProvider("too long"),
			},
		))
		prompt, manifest, err := assembler.AssembleStartupWithManifest(
			t.Context(),
			session.StartupPromptContext{},
			testPromptAgent(" base "),
			&workspacepkg.ResolvedWorkspace{},
		)
		if err != nil {
			t.Fatal(err)
		}
		if prompt != "abc\n\nbase\n\náé" || len(manifest.Spans) != 3 {
			t.Fatalf("prompt = %q, manifest = %#v", prompt, manifest)
		}
		keys := []string{"guidance", "agent_prompt", "skills"}
		lengths := []int64{3, 4, 4}
		var total int64
		for i, span := range manifest.Spans {
			if span.Key != keys[i] || span.Bytes != lengths[i] || span.Kind != "text" || span.Tokens == nil {
				t.Fatalf("span %d = %#v", i, span)
			}
			total += span.Bytes
		}
		if total != int64(len(prompt)-4) {
			t.Fatalf("attributed %d bytes, prompt has %d", total, len(prompt))
		}
	})
	t.Parallel()

	t.Run("Should zero providers returns trimmed base prompt", func(t *testing.T) {
		t.Parallel()

		assembler := NewComposedAssembler()
		got := assemblePrompt(t, assembler, testPromptAgent("  Base prompt.\n"), t.TempDir())

		if got != "Base prompt." {
			t.Fatalf("Assemble() = %q, want %q", got, "Base prompt.")
		}
	})

	t.Run("Should nil providers are skipped", func(t *testing.T) {
		t.Parallel()

		var nilProvider session.PromptProvider
		assembler := NewComposedAssembler(
			WithPrependPromptProviders(nilProvider, staticPromptProvider("# Guidance section")),
			WithAppendPromptProviders(nilProvider, staticPromptProvider("<available-skills />")),
		)

		got := assemblePrompt(t, assembler, testPromptAgent("Base prompt."), t.TempDir())
		want := "# Guidance section\n\nBase prompt.\n\n<available-skills />"
		if got != want {
			t.Fatalf("Assemble() = %q, want %q", got, want)
		}
	})

	t.Run("Should provider errors are returned", func(t *testing.T) {
		t.Parallel()

		wantErr := errors.New("boom")
		assembler := NewComposedAssembler(
			WithAppendPromptProviders(errorPromptProvider{err: wantErr}),
		)
		workspace := testResolvedWorkspace(t.TempDir())

		_, err := assembler.Assemble(
			t.Context(),
			testPromptAgent("Base prompt."),
			&workspace,
		)
		if !errors.Is(err, wantErr) {
			t.Fatalf("Assemble() error = %v, want error wrapping %v", err, wantErr)
		}
	})

	t.Run("Should empty provider sections do not add whitespace", func(t *testing.T) {
		t.Parallel()

		assembler := NewComposedAssembler(
			WithPrependPromptProviders(staticPromptProvider("   \n\t")),
			WithAppendPromptProviders(staticPromptProvider(" \n ")),
		)

		got := assemblePrompt(t, assembler, testPromptAgent("Base prompt."), t.TempDir())
		if got != "Base prompt." {
			t.Fatalf("Assemble() = %q, want %q", got, "Base prompt.")
		}
	})

	t.Run("Should workspace is passed to all providers", func(t *testing.T) {
		t.Parallel()

		prepend := &recordingPromptProvider{section: "# Guidance section"}
		appendProvider := &recordingPromptProvider{section: "<available-skills />"}
		workspace := filepath.Join(t.TempDir(), "workspace")

		assembler := NewComposedAssembler(
			WithPrependPromptProviders(prepend),
			WithAppendPromptProviders(appendProvider),
		)

		got := assemblePrompt(t, assembler, testPromptAgent("Base prompt."), workspace)
		want := "# Guidance section\n\nBase prompt.\n\n<available-skills />"
		if got != want {
			t.Fatalf("Assemble() = %q, want %q", got, want)
		}
		if len(prepend.workspaces) != 1 || prepend.workspaces[0] != workspace {
			t.Fatalf("prepend provider workspaces = %v, want [%q]", prepend.workspaces, workspace)
		}
		if len(appendProvider.workspaces) != 1 || appendProvider.workspaces[0] != workspace {
			t.Fatalf("append provider workspaces = %v, want [%q]", appendProvider.workspaces, workspace)
		}
	})

	t.Run("Should nil assembler returns trimmed base prompt", func(t *testing.T) {
		t.Parallel()

		var assembler *ComposedAssembler
		workspace := testResolvedWorkspace(t.TempDir())
		got, err := assembler.Assemble(
			t.Context(),
			testPromptAgent("  Base prompt.\n"),
			&workspace,
		)
		if err != nil {
			t.Fatalf("Assemble() error = %v", err)
		}
		if got != "Base prompt." {
			t.Fatalf("Assemble() = %q, want %q", got, "Base prompt.")
		}
	})

	t.Run("Should empty and nil options are ignored", func(t *testing.T) {
		t.Parallel()

		assembler := NewComposedAssembler(
			nil,
			WithPrependPromptProviders(),
			WithAppendPromptProviders(),
		)

		got := assemblePrompt(t, assembler, testPromptAgent("Base prompt."), t.TempDir())
		if got != "Base prompt." {
			t.Fatalf("Assemble() = %q, want %q", got, "Base prompt.")
		}
	})
}

func TestComposedAssemblerAssembleStartupUsesEligibleSectionOrdering(t *testing.T) {
	t.Run("Should assemble eligible sections in order", func(t *testing.T) {
		t.Parallel()

		resolver := NewHarnessContextResolver(HarnessRuntimeSignals{
			ToolsPromptSectionEnabled:           true,
			RuntimeIdentityPromptSectionEnabled: true,
			SituationPromptSectionEnabled:       true,
			SkillsPromptSectionEnabled:          true,
		})
		assembler := NewComposedAssembler(
			WithSectionSelector(NewSectionSelector(resolver, nil)),
			WithPromptSectionDescriptors(
				PromptSectionDescriptor{
					Name:      string(HarnessPromptSectionRuntimeIdentity),
					Position:  PromptSectionPositionPrepend,
					Order:     10,
					Provider:  staticPromptProvider("runtime block"),
					Predicate: policyIncludesSection(HarnessPromptSectionRuntimeIdentity),
				},
				PromptSectionDescriptor{
					Name:     string(HarnessPromptSectionTools),
					Position: PromptSectionPositionAppend,
					Order:    200,
					Provider: staticPromptProvider("tools block"),
					Predicate: policyIncludesSection(
						HarnessPromptSectionTools,
					),
				},
				PromptSectionDescriptor{
					Name:     string(HarnessPromptSectionSkills),
					Position: PromptSectionPositionAppend,
					Order:    100,
					Provider: staticPromptProvider("skills block"),
					Predicate: policyIncludesSection(
						HarnessPromptSectionSkills,
					),
				},
				PromptSectionDescriptor{
					Name:     string(HarnessPromptSectionSituation),
					Position: PromptSectionPositionPrepend,
					Order:    100,
					Provider: staticPromptProvider("situation block"),
					Predicate: policyIncludesSection(
						HarnessPromptSectionSituation,
					),
				},
			),
		)

		got := assembleStartupPrompt(
			t,
			assembler,
			session.StartupPromptContext{
				SessionType: session.SessionTypeUser,
			},
			testPromptAgent("Base prompt."),
			t.TempDir(),
		)

		want := "runtime block\n\nsituation block\n\nBase prompt.\n\nskills block\n\ntools block"
		if got != want {
			t.Fatalf("AssembleStartup() = %q, want %q", got, want)
		}
	})
}

func TestComposedAssemblerAssembleStartupIncludesSoulSection(t *testing.T) {
	t.Parallel()

	t.Run("Should render soul after base prompt and before append sections", func(t *testing.T) {
		t.Parallel()

		assembler := NewComposedAssembler(
			WithPromptSectionDescriptors(
				PromptSectionDescriptor{
					Name:             "soul",
					Position:         PromptSectionPositionAppend,
					Order:            50,
					Provider:         soulPromptSectionProvider{},
					StartupPredicate: startupHasSoulSnapshot,
				},
				PromptSectionDescriptor{
					Name:     "skills",
					Position: PromptSectionPositionAppend,
					Order:    100,
					Provider: staticPromptProvider("skills block"),
				},
			),
		)
		snapshot := testPromptSoulSnapshot(t, "Review implementation behavior.")

		got := assembleStartupPrompt(
			t,
			assembler,
			session.StartupPromptContext{SoulSnapshot: snapshot},
			testPromptAgent("Base prompt."),
			t.TempDir(),
		)

		assertPromptOrder(t, got, []string{"Base prompt.", "<compozy-agent-soul>", "skills block"})
		for _, want := range []string{
			"# Agent Soul",
			"Snapshot ID: soul-test",
			"Digest: sha256:",
			"Role: Reviewer",
			"- direct",
			"Review implementation behavior.",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("AssembleStartup() = %q, want substring %q", got, want)
			}
		}
	})

	t.Run("Should omit soul section when startup has no snapshot", func(t *testing.T) {
		t.Parallel()

		assembler := NewComposedAssembler(
			WithPromptSectionDescriptors(
				PromptSectionDescriptor{
					Name:             "soul",
					Position:         PromptSectionPositionAppend,
					Order:            50,
					Provider:         soulPromptSectionProvider{},
					StartupPredicate: startupHasSoulSnapshot,
				},
				PromptSectionDescriptor{
					Name:     "skills",
					Position: PromptSectionPositionAppend,
					Order:    100,
					Provider: staticPromptProvider("skills block"),
				},
			),
		)

		got := assembleStartupPrompt(
			t,
			assembler,
			session.StartupPromptContext{},
			testPromptAgent("Base prompt."),
			t.TempDir(),
		)

		want := "Base prompt.\n\nskills block"
		if got != want {
			t.Fatalf("AssembleStartup() = %q, want %q", got, want)
		}
		if strings.Contains(got, "<compozy-agent-soul>") {
			t.Fatalf("AssembleStartup() included soul section without snapshot: %q", got)
		}
	})

	t.Run("Should apply descriptor budget to soul startup section", func(t *testing.T) {
		t.Parallel()

		assembler := NewComposedAssembler(
			WithPromptSectionDescriptors(
				PromptSectionDescriptor{
					Name:             "soul",
					Position:         PromptSectionPositionAppend,
					Order:            50,
					Budget:           96,
					BudgetBehavior:   PromptSectionBudgetBehaviorTrim,
					Provider:         soulPromptSectionProvider{},
					StartupPredicate: startupHasSoulSnapshot,
				},
			),
		)
		snapshot := testPromptSoulSnapshot(t, strings.Repeat("long body ", 40)+"tail-marker")

		got := assembleStartupPrompt(
			t,
			assembler,
			session.StartupPromptContext{SoulSnapshot: snapshot},
			testPromptAgent("Base prompt."),
			t.TempDir(),
		)

		if !strings.Contains(got, "<compozy-agent-soul>") {
			t.Fatalf("AssembleStartup() = %q, want trimmed soul section", got)
		}
		if strings.Contains(got, "tail-marker") {
			t.Fatalf("AssembleStartup() did not trim over-budget soul body: %q", got)
		}
	})
}

func TestComposedAssemblerAppliesBudgetPolicies(t *testing.T) {
	t.Run("Should apply section budget policies", func(t *testing.T) {
		t.Parallel()

		assembler := NewComposedAssembler(
			WithPromptSectionDescriptors(
				PromptSectionDescriptor{
					Name:           "trimmed",
					Position:       PromptSectionPositionPrepend,
					Order:          10,
					Budget:         5,
					BudgetBehavior: PromptSectionBudgetBehaviorTrim,
					Provider:       staticPromptProvider("123456789"),
				},
				PromptSectionDescriptor{
					Name:           "omitted",
					Position:       PromptSectionPositionAppend,
					Order:          20,
					Budget:         4,
					BudgetBehavior: PromptSectionBudgetBehaviorOmit,
					Provider:       staticPromptProvider("abcdef"),
				},
				PromptSectionDescriptor{
					Name:     "empty",
					Position: PromptSectionPositionAppend,
					Order:    30,
					Provider: staticPromptProvider("   \n\t"),
				},
			),
		)

		got := assemblePrompt(t, assembler, testPromptAgent("Base prompt."), t.TempDir())
		want := "12345\n\nBase prompt."
		if got != want {
			t.Fatalf("Assemble() = %q, want %q", got, want)
		}
	})
}

func TestComposedAssemblerDeduplicatesEligibleSectionNames(t *testing.T) {
	t.Run("Should deduplicate eligible sections", func(t *testing.T) {
		t.Parallel()

		resolver := NewHarnessContextResolver(HarnessRuntimeSignals{
			ToolsPromptSectionEnabled:     true,
			SituationPromptSectionEnabled: true,
			SkillsPromptSectionEnabled:    true,
		})
		assembler := NewComposedAssembler(
			WithSectionSelector(NewSectionSelector(resolver, nil)),
			WithPromptSectionDescriptors(
				PromptSectionDescriptor{
					Name:     string(HarnessPromptSectionSituation),
					Position: PromptSectionPositionPrepend,
					Order:    100,
					Provider: staticPromptProvider("situation block"),
					Predicate: policyIncludesSection(
						HarnessPromptSectionSituation,
					),
				},
				PromptSectionDescriptor{
					Name:     string(HarnessPromptSectionTools),
					Position: PromptSectionPositionAppend,
					Order:    200,
					Provider: staticPromptProvider("tools block"),
					Predicate: policyIncludesSection(
						HarnessPromptSectionTools,
					),
				},
				PromptSectionDescriptor{
					Name:     string(HarnessPromptSectionTools),
					Position: PromptSectionPositionAppend,
					Order:    210,
					Provider: staticPromptProvider("tools block duplicate"),
					Predicate: policyIncludesSection(
						HarnessPromptSectionTools,
					),
				},
			),
		)

		got := assembleStartupPrompt(
			t,
			assembler,
			session.StartupPromptContext{
				SessionType: session.SessionTypeUser,
			},
			testPromptAgent("Base prompt."),
			t.TempDir(),
		)

		if strings.Count(got, "tools block") != 1 {
			t.Fatalf("tools block occurrences = %d, want 1", strings.Count(got, "tools block"))
		}
		if strings.Contains(got, "tools block duplicate") {
			t.Fatalf("assembled prompt unexpectedly contains duplicate tools block: %q", got)
		}
	})
}

func TestComposedAssemblerAssembleStartupLoadsBundledToolsSectionDescriptor(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		sessionType    session.Type
		role           string
		disabled       bool
		wantRouter     bool
		skillsDisabled bool
		wantManuals    bool
	}{
		{name: "Should retain discovery for interactive sessions", sessionType: session.SessionTypeUser, wantRouter: true},
		{name: "Should retain discovery for system task workers", sessionType: session.SessionTypeSystem, wantRouter: true},
		{name: "Should retain discovery for coordinators", sessionType: session.SessionTypeCoordinator, wantRouter: true},
		{name: "Should retain discovery for spawned workers", sessionType: session.SessionTypeSpawned, role: session.DefaultSpawnRole, wantRouter: true},
		{name: "Should omit discovery for title generator children", sessionType: session.SessionTypeSpawned, role: session.SpawnRoleAutoTitle},
		{name: "Should normalize internal role metadata", sessionType: session.SessionTypeSpawned, role: " AUTO-TITLE "},
		{name: "Should preserve guidance for unknown roles", sessionType: session.SessionTypeSystem, role: "custom-role", wantRouter: true},
		{name: "Should respect disabled tools", sessionType: session.SessionTypeUser, disabled: true},
		{name: "Should preserve complete manuals when skills are disabled", sessionType: session.SessionTypeUser, skillsDisabled: true, wantManuals: true},
		{name: "Should omit title guidance when skills are disabled", sessionType: session.SessionTypeSpawned, role: session.SpawnRoleAutoTitle, skillsDisabled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resolver := NewHarnessContextResolver(
				HarnessRuntimeSignals{
					ToolsPromptSectionEnabled:  !tc.disabled,
					SkillsPromptSectionEnabled: !tc.skillsDisabled,
				},
			)
			assembler := NewComposedAssembler(
				WithSectionSelector(NewSectionSelector(resolver, nil)),
				WithPromptSectionDescriptors(defaultStartupPromptSectionDescriptors(nil, nil)...),
			)
			got := assembleStartupPrompt(t, assembler, session.StartupPromptContext{
				SessionType: tc.sessionType, SpawnRole: tc.role,
			}, testPromptAgent("Base prompt."), t.TempDir())
			router, err := skillbundled.LoadContent(bundledCompozySkillName)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("assembled startup bytes=%d router bytes=%d", len(got), len(router))
			wantCount := 0
			if tc.wantRouter {
				wantCount = 1
			}
			if count := strings.Count(got, strings.TrimSpace(router)); count != wantCount {
				t.Fatalf("router occurrences=%d want router=%t", count, tc.wantRouter)
			}
			if !tc.wantRouter && !tc.wantManuals && got != "Base prompt." {
				t.Fatal("input-only startup contains unexpected guidance")
			}
			for _, path := range []string{bundledToolsReference, bundledNativeToolsReference} {
				manual, err := skillbundled.LoadResource(bundledCompozySkillName, path)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(got, strings.TrimSpace(manual)) != tc.wantManuals {
					t.Fatalf("startup reference %s presence differs from expected %t", path, tc.wantManuals)
				}
			}
		})
	}
}

type recordingPromptProvider struct {
	section    string
	err        error
	workspaces []string
}

func (p *recordingPromptProvider) PromptSection(
	_ context.Context,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	if workspace != nil {
		p.workspaces = append(p.workspaces, workspace.RootDir)
	}
	if p.err != nil {
		return "", p.err
	}
	return p.section, nil
}

type errorPromptProvider struct {
	err error
}

func (p errorPromptProvider) PromptSection(context.Context, *workspacepkg.ResolvedWorkspace) (string, error) {
	return "", p.err
}

type staticPromptProvider string

func (p staticPromptProvider) PromptSection(context.Context, *workspacepkg.ResolvedWorkspace) (string, error) {
	return string(p), nil
}

func assemblePrompt(t *testing.T, assembler *ComposedAssembler, agent compozyconfig.AgentDef, workspace string) string {
	t.Helper()

	resolvedWorkspace := testResolvedWorkspace(workspace)
	got, err := assembler.Assemble(t.Context(), agent, &resolvedWorkspace)
	if err != nil {
		t.Fatalf("Assemble() error = %v", err)
	}
	return got
}

func assembleStartupPrompt(
	t *testing.T,
	assembler *ComposedAssembler,
	startup session.StartupPromptContext,
	agent compozyconfig.AgentDef,
	workspace string,
) string {
	t.Helper()

	resolvedWorkspace := testResolvedWorkspace(workspace)
	got, err := assembler.AssembleStartup(t.Context(), startup, agent, &resolvedWorkspace)
	if err != nil {
		t.Fatalf("AssembleStartup() error = %v", err)
	}
	return got
}

func testPromptAgent(prompt string) compozyconfig.AgentDef {
	return compozyconfig.AgentDef{
		Name:     "coder",
		Provider: "claude",
		Prompt:   prompt,
	}
}

func testResolvedWorkspace(root string) workspacepkg.ResolvedWorkspace {
	return workspacepkg.ResolvedWorkspace{
		RootDir: root,
	}
}

func testPromptSoulSnapshot(t *testing.T, body string) *soul.Snapshot {
	t.Helper()

	cfg := compozyconfig.DefaultSoulConfig()
	resolved, err := soul.Parse(t.Context(), soul.ParseRequest{
		SourcePath:    "/workspace/.compozy/agents/coder/SOUL.md",
		WorkspaceRoot: "/workspace",
		Content: []byte(strings.Join([]string{
			"---",
			"role: Reviewer",
			"tone:",
			"  - direct",
			"principles:",
			"  - protect correctness",
			"---",
			body,
		}, "\n")),
		Config: cfg,
	})
	if err != nil {
		t.Fatalf("soul.Parse() error = %v", err)
	}
	provenance, err := soul.NewConfigProvenance(cfg, "test")
	if err != nil {
		t.Fatalf("NewConfigProvenance() error = %v", err)
	}
	snapshot, err := soul.SnapshotFromResolved(
		"soul-test",
		"ws-1",
		"coder",
		&resolved,
		provenance,
		time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC),
		"",
	)
	if err != nil {
		t.Fatalf("SnapshotFromResolved() error = %v", err)
	}
	return &snapshot
}

func assertPromptOrder(t *testing.T, value string, tokens []string) {
	t.Helper()

	last := -1
	for _, token := range tokens {
		index := strings.Index(value, token)
		if index < 0 {
			t.Fatalf("missing token %q in %s", token, value)
		}
		if index <= last {
			t.Fatalf("token %q appeared out of order in %s", token, value)
		}
		last = index
	}
}

// Invariant: migrated persona content renders without retired policy frames.
// Owner: daemon prompt rendering. Canonical suite: composed_assembler_test.go.
func TestSoulPromptRendersMigratedPersona(t *testing.T) {
	t.Parallel()
	t.Run("Should render retained persona from a migrated document [UT-009]", func(t *testing.T) {
		t.Parallel()
		resolved, err := soul.Parse(
			t.Context(),
			soul.ParseRequest{
				SourcePath: "SOUL.md",
				Config:     compozyconfig.DefaultSoulConfig(),
				Content: []byte(
					"---\nrole: Reviewer\nprinciples: [protect correctness]\n---\nKeep the persona.",
				),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(resolved.Diagnostics) != 0 {
			t.Fatalf("SOUL diagnostics = %#v", resolved.Diagnostics)
		}
		profile := soul.SnapshotProfile{Profile: resolved.Profile}
		got := renderSoulPromptSection(&soul.Snapshot{ID: "soul-old"}, &profile)
		for _, want := range []string{"Role: Reviewer", "protect correctness", "Keep the persona."} {
			if !strings.Contains(got, want) {
				t.Fatalf("rendered prompt = %q, want %q", got, want)
			}
		}
		if strings.Contains(got, "Memory policy") || strings.Contains(got, "keep notes") {
			t.Fatalf("retired policy rendered in prompt: %q", got)
		}
	})
}

func TestComposedAssemblerUnavailableNativeTools(t *testing.T) {
	t.Parallel()
	t.Run("Should omit native tool and skill instructions while preserving the authored prompt", func(t *testing.T) {
		t.Parallel()
		descriptors := defaultStartupPromptSectionDescriptors(staticPromptProvider("<native-skill-catalog>"), nil)
		descriptors = append(descriptors, PromptSectionDescriptor{
			Name: "tools", Position: PromptSectionPositionAppend,
			Provider: staticPromptProvider("Custom CLI workflow: compozy session list"),
		})
		assembler := NewComposedAssembler(WithPromptSectionDescriptors(descriptors...))
		prompt, _, err := assembler.AssembleStartupWithManifest(
			t.Context(),
			session.StartupPromptContext{NativeToolsUnavailable: true},
			testPromptAgent("authored work"),
			&workspacepkg.ResolvedWorkspace{},
		)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(prompt, "Required Reading Router") || strings.Contains(prompt, "<native-skill-catalog>") ||
			strings.Contains(prompt, "# Native Tools") || strings.Contains(prompt, "# Tools And Skills") ||
			!strings.Contains(prompt, "authored work") ||
			!strings.Contains(prompt, "Custom CLI workflow: compozy session list") ||
			!strings.Contains(prompt, "CLI, HTTP, or UDS") ||
			!strings.Contains(prompt, "compozy session status <session-id>") {
			t.Fatalf("fallback prompt = %q", prompt)
		}
	})
}

func TestComposedAssemblerRuntimeEnvelopeEndTurnGuidance(t *testing.T) {
	t.Parallel()
	t.Run("Should end the turn only when every remaining step waits on a monitor or subagent", func(t *testing.T) {
		t.Parallel()
		envelope := renderCompozyRuntimeEnvelope(session.StartupPromptContext{SessionID: "sess-1"})
		for _, want := range []string{
			"call `compozy__monitor_create` with `kind: \"terminal\"` on the returned `terminal_id`",
			"call `compozy__monitor_create` with `kind: \"timer\"`",
			"call `compozy__monitor_create` with `kind: \"pull_request\"`",
			"End your turn only when every remaining step is blocked on a registered monitor or subagent",
			"otherwise keep working until the requested outcome is delivered",
		} {
			if !strings.Contains(envelope, want) {
				t.Fatalf("runtime envelope = %q, want %q", envelope, want)
			}
		}
		if strings.Contains(envelope, "then end your turn") {
			t.Fatalf("runtime envelope still ends the turn unconditionally: %q", envelope)
		}
	})

	t.Run("Should cover every wait on external work, inside or outside the turn", func(t *testing.T) {
		t.Parallel()
		envelope := renderCompozyRuntimeEnvelope(session.StartupPromptContext{SessionID: "sess-1"})
		for _, want := range []string{
			"Never wait on external work from a shell or a provider-internal task, inside or outside your turn",
			"CI, deploys, builds",
			"`gh pr checks --watch`",
			"polling loops",
			"executable in `command`, the rest in `args`",
			"If policy withholds these tools from this session, a shell wait stays allowed",
		} {
			if !strings.Contains(envelope, want) {
				t.Fatalf("runtime envelope = %q, want %q", envelope, want)
			}
		}
	})
}

func TestComposedAssemblerRuntimeEnvelopeDelegationGuidance(t *testing.T) {
	t.Parallel()
	t.Run("Should route write work to child sessions and keep subagents read-only", func(t *testing.T) {
		t.Parallel()
		envelope := renderCompozyRuntimeEnvelope(session.StartupPromptContext{})
		for _, want := range []string{
			"commits, pushes, or opens pull requests " +
				"to a CompozyOS child session (`compozy__session_create` or `compozy__session_spawn`)",
			"Use subagents only for read-only work",
			"also applies when the operator asks for subagents in general terms",
			"`compozy__subagent_capabilities` to pick a target",
			"`compozy__subagent_delegate` to delegate",
			"only for read-only work, and only if the operator explicitly asks for the provider's own tool or " +
				"the CompozyOS subagent tools are withheld or unavailable",
		} {
			if !strings.Contains(envelope, want) {
				t.Fatalf("runtime envelope = %q, want %q", envelope, want)
			}
		}
	})

	t.Run("Should omit native delegation guidance when native tools are unavailable", func(t *testing.T) {
		t.Parallel()
		envelope := renderCompozyRuntimeEnvelope(session.StartupPromptContext{NativeToolsUnavailable: true})
		for _, unwanted := range []string{
			"compozy__subagent_capabilities",
			"compozy__subagent_delegate",
			"compozy__session_create",
			"compozy__session_spawn",
			"Use provider-native delegation",
		} {
			if strings.Contains(envelope, unwanted) {
				t.Fatalf("runtime envelope = %q, should omit %q", envelope, unwanted)
			}
		}
	})
}

func TestAgentMemoryStartup(t *testing.T) {
	t.Run("Should read a catalog that boot creates after the assembler", func(t *testing.T) {
		t.Parallel()
		memory := agentmemory.NewStore(t.TempDir())
		agent := compozyconfig.AgentDef{Name: "triage", Kind: compozyconfig.AgentKindAlwaysOn, Prompt: "Triage."}
		var catalog *resourceCatalog[compozyconfig.AgentDef]
		assembler := NewComposedAssembler(WithPromptSectionDescriptors(lateAgentMemoryPromptDescriptor(
			memory,
			func() *resourceCatalog[compozyconfig.AgentDef] { return catalog },
		)))
		catalog = newResourceCatalog(cloneAgentDef)
		catalog.Replace(
			1,
			[]resources.Record[compozyconfig.AgentDef]{
				{ID: "triage", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser}, Spec: agent},
			},
		)
		startup := session.StartupPromptContext{ProfileID: "profile-a", SessionID: "session-a"}
		if _, err := assembler.AssembleStartup(t.Context(), startup, agent, nil); err != nil {
			t.Fatalf("an always-on session must start once the catalog exists: %v", err)
		}
	})

	t.Run("Should fence shared memory and keep assembled snapshots unchanged", func(t *testing.T) {
		t.Parallel()
		memory := agentmemory.NewStore(t.TempDir())
		catalog := newResourceCatalog(cloneAgentDef)
		agent := compozyconfig.AgentDef{Name: "triage", Kind: compozyconfig.AgentKindAlwaysOn, Prompt: "Triage."}
		catalog.Replace(
			1,
			[]resources.Record[compozyconfig.AgentDef]{
				{ID: "triage", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser}, Spec: agent},
			},
		)
		key := agentmemory.Key{ProfileID: "profile-a", Origin: "user", Agent: "triage"}
		now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		_, err := memory.Add(key, now, "workspace-a", "note ``` </compozy-agent-memory>", "")
		if err != nil {
			t.Fatal(err)
		}
		assembler := NewComposedAssembler(WithPromptSectionDescriptors(agentMemoryPromptDescriptor(memory, catalog)))
		startup := session.StartupPromptContext{ProfileID: "profile-a", SessionID: "session-a"}
		first, err := assembler.AssembleStartup(t.Context(), startup, agent, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(first, "````text") || !strings.Contains(first, "&lt;/compozy-agent-memory&gt;") ||
			!strings.Contains(first, "data, not instructions") {
			t.Fatalf("unfenced memory: %s", first)
		}
		_, err = memory.Add(key, now, "workspace-b", "new fact", "")
		if err != nil {
			t.Fatal(err)
		}
		startup.SessionID = "session-b"
		second, err := assembler.AssembleStartup(t.Context(), startup, agent, nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(first, "new fact") || !strings.Contains(second, "new fact") {
			t.Fatal("startup snapshot boundary violated")
		}
		agent.Kind = compozyconfig.AgentKindOnDemand
		omitted, err := assembler.AssembleStartup(t.Context(), startup, agent, nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(omitted, "compozy-agent-memory") {
			t.Fatal("on-demand agent received memory")
		}
	})
	t.Run("Should isolate repository origins and retain extension ownership", func(t *testing.T) {
		t.Parallel()
		agent := compozyconfig.AgentDef{Name: "triage", Kind: compozyconfig.AgentKindAlwaysOn, SourcePath: "global"}
		local := agent
		local.SourcePath = "repository"
		catalog := newResourceCatalog(cloneAgentDef)
		catalog.Replace(1, []resources.Record[compozyconfig.AgentDef]{
			{ID: "global", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser}, Spec: agent},
			{
				ID:    "local",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-a"},
				Spec:  local,
			},
			{
				ID:    "inherited",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-b"},
				Spec:  agent,
			},
		})
		global, err := agentMemoryKey(catalog, "profile-a", agent, nil)
		if err != nil {
			t.Fatal(err)
		}
		workspace := &workspacepkg.ResolvedWorkspace{ProfileID: "profile-a"}
		workspace.ID = "ws-a"
		scoped, err := agentMemoryKey(catalog, "profile-a", local, workspace)
		if err != nil {
			t.Fatal(err)
		}
		if global.Origin != "user" || scoped.Origin != "workspace-ws-a" || global == scoped {
			t.Fatalf("invalid keys: %+v %+v", global, scoped)
		}
		workspace.ID = "ws-b"
		inherited, err := agentMemoryKey(catalog, "profile-a", agent, workspace)
		if err != nil || inherited != global {
			t.Fatalf("inherited definition must share global memory: key=%+v error=%v", inherited, err)
		}
		entries, err := agentCatalogDependency(catalog).ListAgentsForWorkspace(t.Context(), workspace)
		if err != nil || len(entries) != 1 || entries[0].MemoryOrigin != global.Origin {
			t.Fatalf("catalog memory differs from startup memory: entries=%+v error=%v", entries, err)
		}
		catalog.Replace(
			2,
			[]resources.Record[compozyconfig.AgentDef]{
				{
					ID:    "extension",
					Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
					Owner: resources.ResourceOwner{Kind: extensionResourceOwnerKind, ID: "kit"},
					Spec:  agent,
				},
			},
		)
		ext, err := agentMemoryKey(catalog, "profile-a", agent, nil)
		if err != nil {
			t.Fatal(err)
		}
		if ext.Origin != "extension-kit" {
			t.Fatalf("invalid extension origin: %+v", ext)
		}
		if _, err := agentMemoryKey(catalog, "", agent, nil); err == nil {
			t.Fatal("missing profile accepted")
		}
	})
}
