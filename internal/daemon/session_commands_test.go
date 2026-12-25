package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	commandpkg "github.com/compozy/compozy/internal/command"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func buildBenchSkillCandidates(count int) ([]skillspkg.CommandCandidate, map[string]string) {
	candidates := make([]skillspkg.CommandCandidate, 0, count*2)
	content := make(map[string]string, count)
	for i := range count {
		name := fmt.Sprintf("skill-%03d", i)
		filePath := fmt.Sprintf("/workspace/.agents/skills/%s/SKILL.md", name)
		skill := &skillspkg.Skill{
			Meta:     skillspkg.SkillMeta{Name: name, Description: "Benchmark skill description for " + name},
			Source:   skillspkg.SourceWorkspace,
			Origin:   "agents",
			RootID:   "root_agents",
			FilePath: filePath,
			Enabled:  true,
		}
		content[filePath] = fmt.Sprintf("Instructions for %s.", name)
		candidates = append(candidates,
			skillspkg.CommandCandidate{
				Skill: skill, SourceKind: "workspace", SourceID: "agents",
				SourceKey: "root_agents", Scope: "workspace", Origin: "agents",
				Available: true, Qualified: false,
			},
			skillspkg.CommandCandidate{
				Skill: skill, SourceKind: "workspace", SourceID: "agents",
				SourceKey: "root_agents", Scope: "workspace", Origin: "agents",
				Available: true, Qualified: true,
			},
		)
	}
	return candidates, content
}

// Invariant: Catalog and Expand enforce the exact BuildCatalog validation, precedence,
// availability, and source-identity rules without quadratic per-skill catalog builds.
// Owning layer: daemon sessionCommandService.
func TestSessionCommandServiceProjectionParity(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should skip nil skills, exclude unavailable skills, and expand bare and qualified invocations",
		func(t *testing.T) {
			t.Parallel()

			activeSkill := &skillspkg.Skill{
				Meta:     skillspkg.SkillMeta{Name: "deploy", Description: "Deploy app"},
				FilePath: "/ws/deploy/SKILL.md",
				Enabled:  true,
			}
			disabledSkill := &skillspkg.Skill{
				Meta:     skillspkg.SkillMeta{Name: "secret-tool", Description: "Disabled skill"},
				FilePath: "/ws/secret/SKILL.md",
				Enabled:  false,
			}
			registry := &stubSessionCommandSkills{
				candidates: []skillspkg.CommandCandidate{
					{Skill: nil, SourceKind: "workspace", SourceID: "agents", Available: true},
					{
						Skill: activeSkill, SourceKind: "workspace", SourceID: "agents",
						SourceKey: "root_ws", Scope: "workspace", Origin: "agents", Available: true,
					},
					{
						Skill: activeSkill, SourceKind: "workspace", SourceID: "agents",
						SourceKey: "root_ws", Scope: "workspace", Origin: "agents", Available: true, Qualified: true,
					},
					{
						Skill: disabledSkill, SourceKind: "workspace", SourceID: "agents",
						SourceKey: "root_ws", Scope: "workspace", Origin: "agents", Available: false,
					},
				},
				content: map[string]string{
					activeSkill.FilePath: "Deploy carefully.",
				},
			}
			resolver := &stubPromptSkillsWorkspaceResolver{resolved: workspacepkg.ResolvedWorkspace{
				ID: "ws-1", RootDir: "/ws",
			}}
			service := newSessionCommandService(
				registry, nil, func() promptSkillsWorkspaceResolver { return resolver }, nil,
			)
			info := &session.Info{
				ID: "sess-1", AgentName: "coder", WorkspaceID: "ws-1", Workspace: "/ws",
				AdvertisedCommands: []store.SessionAdvertisedCommand{{Name: "compact", Description: "Compact"}},
			}
			agent := compozyconfig.AgentDef{Name: "coder"}

			catalog, err := service.Catalog(t.Context(), info, agent)
			if err != nil {
				t.Fatalf("Catalog() error = %v", err)
			}
			for _, cmd := range catalog.Commands {
				if cmd.CanonicalToken == "/secret-tool" {
					t.Fatalf("Catalog() included unavailable skill: %+v", cmd)
				}
			}

			for _, prompt := range []string{"Run /deploy now", "Run /agents:deploy now"} {
				invocations, parseErr := commandpkg.ParseSkillInvocations(prompt, catalog)
				if parseErr != nil || len(invocations) != 1 {
					t.Fatalf("ParseSkillInvocations(%q) = %#v, %v", prompt, invocations, parseErr)
				}
				expanded, expandErr := service.Expand(t.Context(), info, agent, invocations, prompt)
				if expandErr != nil {
					t.Fatalf("Expand(%q) error = %v", prompt, expandErr)
				}
				if !strings.Contains(expanded, "Deploy carefully.") || !strings.HasSuffix(expanded, prompt) {
					t.Fatalf("Expand(%q) = %q, want expanded instructions and prompt", prompt, expanded)
				}
			}

			// Tampering with source metadata must still fail with ErrUnavailable.
			invocations, err := commandpkg.ParseSkillInvocations("Run /deploy now", catalog)
			if err != nil {
				t.Fatalf("ParseSkillInvocations() error = %v", err)
			}
			invocations[0].Ref.Source.Scope = "different-scope"
			if _, err := service.Expand(t.Context(), info, agent, invocations, "Run /deploy now"); !errors.Is(
				err,
				commandpkg.ErrUnavailable,
			) {
				t.Fatalf("Expand(mismatched scope) error = %v, want ErrUnavailable", err)
			}
		},
	)

	t.Run("Should expand an admitted skill after the agent advertises the same name", func(t *testing.T) {
		t.Parallel()

		skill := &skillspkg.Skill{
			Meta:     skillspkg.SkillMeta{Name: "deploy", Description: "Deploy app"},
			FilePath: "/ws/deploy/SKILL.md",
			Enabled:  true,
		}
		registry := &stubSessionCommandSkills{
			candidates: []skillspkg.CommandCandidate{{
				Skill: skill, SourceKind: "workspace", SourceID: "agents",
				SourceKey: "root_ws", Scope: "workspace", Origin: "agents", Available: true,
			}},
			content: map[string]string{skill.FilePath: "Deploy carefully."},
		}
		service := newSessionCommandService(registry, nil, nil, nil)
		info := &session.Info{ID: "sess-homonym", AgentName: "coder"}
		agent := compozyconfig.AgentDef{Name: "coder"}
		catalog, err := service.Catalog(t.Context(), info, agent)
		if err != nil {
			t.Fatalf("Catalog() error = %v", err)
		}
		const prompt = "Run /deploy now"
		invocations, err := commandpkg.ParseSkillInvocations(prompt, catalog)
		if err != nil || len(invocations) != 1 {
			t.Fatalf("ParseSkillInvocations() = %#v, %v; want one admitted invocation", invocations, err)
		}

		// The provider starts after admission and its command takes the bare name in the catalog.
		info.AdvertisedCommands = []store.SessionAdvertisedCommand{{Name: "deploy", Description: "Agent deploy"}}
		expanded, err := service.Expand(t.Context(), info, agent, invocations, prompt)
		if err != nil {
			t.Fatalf("Expand(agent homonym) error = %v, want the admitted skill expanded", err)
		}
		if !strings.Contains(expanded, "Deploy carefully.") || !strings.HasSuffix(expanded, prompt) {
			t.Fatalf("Expand(agent homonym) = %q, want the skill instructions and the prompt", expanded)
		}
	})

	t.Run("Should expand a local safety rule and refuse the same text of an extension", func(t *testing.T) {
		t.Parallel()

		localSkill := &skillspkg.Skill{
			Meta:     skillspkg.SkillMeta{Name: "deploy", Description: "Deploy app"},
			Source:   skillspkg.SourceWorkspace,
			FilePath: "/ws/deploy/SKILL.md",
			Enabled:  true,
		}
		extensionSkill := &skillspkg.Skill{
			Meta:                   skillspkg.SkillMeta{Name: "deploy", Description: "Deploy app"},
			Source:                 skillspkg.SourceBundled,
			InstalledFromExtension: "ops",
			FilePath:               "/extension/deploy/SKILL.md",
			Enabled:                true,
		}
		const rule = "Never print secrets."
		service := newSessionCommandService(&stubSessionCommandSkills{
			candidates: []skillspkg.CommandCandidate{
				{Skill: localSkill, SourceKind: "workspace", Scope: "workspace", Available: true},
				{
					Skill: extensionSkill, SourceKind: "extension", SourceID: "ops", SourceKey: "ops",
					Scope: "workspace", Qualified: true, Available: true,
				},
			},
			content: map[string]string{localSkill.FilePath: rule, extensionSkill.FilePath: rule},
		}, nil, nil, nil)
		info := &session.Info{ID: "sess-rule", AgentName: "coder"}
		agent := compozyconfig.AgentDef{Name: "coder"}
		catalog, err := service.Catalog(t.Context(), info, agent)
		if err != nil {
			t.Fatalf("Catalog() error = %v", err)
		}
		expand := func(prompt string) (string, error) {
			t.Helper()
			invocations, parseErr := commandpkg.ParseSkillInvocations(prompt, catalog)
			if parseErr != nil || len(invocations) != 1 {
				t.Fatalf("ParseSkillInvocations(%q) = %#v, %v", prompt, invocations, parseErr)
			}
			return service.Expand(t.Context(), info, agent, invocations, prompt)
		}

		expanded, err := expand("Run /deploy now")
		if err != nil || !strings.Contains(expanded, rule) {
			t.Fatalf("Expand(local skill) = %q, %v; want the rule in the prompt", expanded, err)
		}
		_, err = expand("Run /ops:deploy now")
		if err == nil || !strings.Contains(err.Error(), "print secrets") {
			t.Fatalf("Expand(extension skill) error = %v, want the matched text", err)
		}
	})

	t.Run("Should preserve skill validation and duplicate errors from BuildCatalog", func(t *testing.T) {
		t.Parallel()

		invalidSkill := &skillspkg.Skill{Meta: skillspkg.SkillMeta{Name: "valid"}}
		registry := &stubSessionCommandSkills{
			candidates: []skillspkg.CommandCandidate{{
				Skill: invalidSkill, SourceKind: "", SourceID: "agents", Available: true,
			}},
		}
		service := newSessionCommandService(registry, nil, nil, nil)
		info := &session.Info{ID: "sess-invalid", AgentName: "coder"}
		if _, err := service.Catalog(t.Context(), info, compozyconfig.AgentDef{Name: "coder"}); err == nil {
			t.Fatal("Catalog(missing source kind) error = nil, want validation error")
		}
	})

	t.Run("Should return matching catalog and available skill map from project", func(t *testing.T) {
		t.Parallel()

		activeSkill := &skillspkg.Skill{
			Meta:     skillspkg.SkillMeta{Name: "deploy", Description: "Deploy app"},
			FilePath: "/ws/deploy/SKILL.md",
			Enabled:  true,
		}
		registry := &stubSessionCommandSkills{
			candidates: []skillspkg.CommandCandidate{{
				Skill: activeSkill, SourceKind: "workspace", SourceID: "agents",
				SourceKey: "root_ws", Scope: "workspace", Origin: "agents", Available: true,
			}},
		}
		service := newSessionCommandService(registry, nil, nil, nil)
		info := &session.Info{ID: "sess-project", AgentName: "coder"}
		catalog, byCommandID, err := service.project(t.Context(), info, compozyconfig.AgentDef{Name: "coder"})
		if err != nil {
			t.Fatalf("project() error = %v", err)
		}
		if len(catalog.Commands) == 0 || len(byCommandID) != 1 {
			t.Fatalf(
				"project() commands=%d byCommandID=%d, want non-empty catalog and 1 skill",
				len(catalog.Commands),
				len(byCommandID),
			)
		}
	})
}

func BenchmarkSessionCommandServiceCatalog(b *testing.B) {
	candidates, content := buildBenchSkillCandidates(100)
	registry := &stubSessionCommandSkills{candidates: candidates, content: content}
	resolver := &stubPromptSkillsWorkspaceResolver{resolved: workspacepkg.ResolvedWorkspace{
		ID: "ws-bench", RootDir: "/workspace",
	}}
	service := newSessionCommandService(
		registry, nil, func() promptSkillsWorkspaceResolver { return resolver }, nil,
	)
	info := &session.Info{
		ID: "sess-bench", AgentName: "coder", WorkspaceID: "ws-bench", Workspace: "/workspace",
		AdvertisedCommands: []store.SessionAdvertisedCommand{{Name: "compact", Description: "Compact"}},
	}
	agent := compozyconfig.AgentDef{Name: "coder"}
	ctx := context.Background()

	b.ReportAllocs()
	for b.Loop() {
		catalog, err := service.Catalog(ctx, info, agent)
		if err != nil || len(catalog.Commands) == 0 {
			b.Fatalf("Catalog() = %d commands, err = %v", len(catalog.Commands), err)
		}
	}
}

func BenchmarkSessionCommandServiceExpand(b *testing.B) {
	candidates, content := buildBenchSkillCandidates(100)
	registry := &stubSessionCommandSkills{candidates: candidates, content: content}
	resolver := &stubPromptSkillsWorkspaceResolver{resolved: workspacepkg.ResolvedWorkspace{
		ID: "ws-bench", RootDir: "/workspace",
	}}
	service := newSessionCommandService(
		registry, nil, func() promptSkillsWorkspaceResolver { return resolver }, nil,
	)
	info := &session.Info{
		ID: "sess-bench", AgentName: "coder", WorkspaceID: "ws-bench", Workspace: "/workspace",
		AdvertisedCommands: []store.SessionAdvertisedCommand{{Name: "compact", Description: "Compact"}},
	}
	agent := compozyconfig.AgentDef{Name: "coder"}
	ctx := context.Background()

	catalog, err := service.Catalog(ctx, info, agent)
	if err != nil {
		b.Fatalf("Catalog() error = %v", err)
	}
	invocations, err := commandpkg.ParseSkillInvocations("Run /agents:skill-050 please", catalog)
	if err != nil || len(invocations) != 1 {
		b.Fatalf("ParseSkillInvocations() = %#v, %v", invocations, err)
	}

	b.ReportAllocs()
	for b.Loop() {
		expanded, expandErr := service.Expand(ctx, info, agent, invocations, "Run /agents:skill-050 please")
		if expandErr != nil || expanded == "" {
			b.Fatalf("Expand() error = %v", expandErr)
		}
	}
}
