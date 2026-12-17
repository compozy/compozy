package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/skills"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

type projectedSkillAgentCatalog struct {
	globalEntry       AgentCatalogEntry
	defaultEntry      *AgentCatalogEntry
	profiles          map[string]AgentCatalogEntry
	workspaceProfiles map[string]AgentCatalogEntry
	globalErr         error
	workspaceErr      error
}

func (c *projectedSkillAgentCatalog) ListAgents(context.Context) ([]AgentCatalogEntry, error) {
	if c.globalErr != nil {
		return nil, c.globalErr
	}
	if c.defaultEntry != nil {
		return []AgentCatalogEntry{*c.defaultEntry}, nil
	}
	return []AgentCatalogEntry{c.globalEntry}, nil
}

func (c *projectedSkillAgentCatalog) ListAgentsForWorkspace(
	_ context.Context,
	resolved *workspacepkg.ResolvedWorkspace,
) ([]AgentCatalogEntry, error) {
	if c.workspaceErr != nil {
		return nil, c.workspaceErr
	}
	if entry, ok := c.workspaceProfiles[resolved.ID+"@pf:"+resolved.ProfileName]; ok {
		return []AgentCatalogEntry{entry}, nil
	}
	if entry, ok := c.profiles[resolved.ProfileID]; ok {
		return []AgentCatalogEntry{entry}, nil
	}
	if c.defaultEntry != nil {
		return []AgentCatalogEntry{*c.defaultEntry}, nil
	}
	return []AgentCatalogEntry{c.globalEntry}, nil
}

func (c *projectedSkillAgentCatalog) GetAgent(context.Context, string) (AgentCatalogEntry, error) {
	return c.globalEntry, nil
}

func TestResolveScopedSkillsUsesProjectedAgentSourcePath(t *testing.T) {
	t.Parallel()

	globalAgent := projectedSkillAgent(t, "global winner", "global body")
	defaultAgent := projectedSkillAgent(t, "default Profile winner", "default Profile body")
	workAgent := projectedSkillAgent(t, "work Profile winner", "work Profile body")
	workspaceProfileAgent := projectedSkillAgent(t, "Workspace and Profile winner", "Workspace and Profile body")
	tests := []struct {
		name     string
		resolved *workspacepkg.ResolvedWorkspace
		catalog  projectedSkillAgentCatalog
		want     projectedSkillAgentFixture
	}{
		{
			name: "Should use the global Agent when it is the only candidate",
			catalog: projectedSkillAgentCatalog{
				globalEntry: globalAgent.entry,
			},
			want: globalAgent,
		},
		{
			name: "Should let the default Profile Agent override the global Agent",
			catalog: projectedSkillAgentCatalog{
				globalEntry:  globalAgent.entry,
				defaultEntry: &defaultAgent.entry,
			},
			want: defaultAgent,
		},
		{
			name: "Should let a non-default Profile Agent override the default Profile Agent",
			resolved: &workspacepkg.ResolvedWorkspace{
				ProfileID: "profile-work", ProfileName: "work", ProfileRoot: t.TempDir(),
			},
			catalog: projectedSkillAgentCatalog{
				globalEntry:  globalAgent.entry,
				defaultEntry: &defaultAgent.entry,
				profiles: map[string]AgentCatalogEntry{
					"profile-work": workAgent.entry,
				},
			},
			want: workAgent,
		},
		{
			name: "Should let a Workspace and Profile Agent override every lower layer",
			resolved: &workspacepkg.ResolvedWorkspace{
				ProfileID: "profile-work", ProfileName: "work",
				ID: "workspace-test", RootDir: t.TempDir(),
			},
			catalog: projectedSkillAgentCatalog{
				globalEntry:  globalAgent.entry,
				defaultEntry: &defaultAgent.entry,
				profiles: map[string]AgentCatalogEntry{
					"profile-work": workAgent.entry,
				},
				workspaceProfiles: map[string]AgentCatalogEntry{
					"workspace-test@pf:work": workspaceProfileAgent.entry,
				},
			},
			want: workspaceProfileAgent,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			handlers := &BaseHandlers{
				SkillsRegistry: skills.NewRegistry(skills.RegistryConfig{}),
				AgentCatalog:   &tt.catalog,
			}
			request := httptest.NewRequestWithContext(
				t.Context(), "GET", "/api/skills?for_agent=extension-agent", http.NoBody,
			)
			got, err := handlers.resolveScopedSkills(
				&gin.Context{Request: request}, tt.resolved, "extension-agent",
			)
			if err != nil {
				t.Fatalf("resolveScopedSkills() error = %v", err)
			}
			if len(got) != 1 {
				t.Fatalf("len(resolveScopedSkills()) = %d, want 1 (%#v)", len(got), got)
			}
			if got[0].Meta.Name != "sentinel" || got[0].Meta.Description != tt.want.description ||
				got[0].Source != skills.SourceAgentLocal || got[0].FilePath != tt.want.skillPath {
				t.Fatalf(
					"resolveScopedSkills() = %#v, want %q from %q",
					got,
					tt.want.description,
					tt.want.skillPath,
				)
			}
			content, err := handlers.SkillsRegistry.LoadContent(t.Context(), got[0])
			if err != nil {
				t.Fatalf("SkillsRegistry.LoadContent() error = %v", err)
			}
			if got := strings.TrimSpace(content); got != tt.want.body {
				t.Fatalf("SkillsRegistry.LoadContent() = %q, want %q", got, tt.want.body)
			}
		})
	}

	t.Run("Should return catalog errors", func(t *testing.T) {
		t.Parallel()
		catalogErr := errors.New("catalog unavailable")
		cases := []struct {
			name     string
			resolved *workspacepkg.ResolvedWorkspace
			catalog  projectedSkillAgentCatalog
		}{
			{name: "global", catalog: projectedSkillAgentCatalog{globalErr: catalogErr}},
			{
				name: "Workspace",
				resolved: &workspacepkg.ResolvedWorkspace{
					ProfileID: "profile-work",
					ID:        "workspace-test", RootDir: t.TempDir(),
				},
				catalog: projectedSkillAgentCatalog{workspaceErr: catalogErr},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				handlers := &BaseHandlers{
					SkillsRegistry: skills.NewRegistry(skills.RegistryConfig{}),
					AgentCatalog:   &tc.catalog,
				}
				request := httptest.NewRequestWithContext(
					t.Context(), "GET", "/api/skills?for_agent=extension-agent", http.NoBody,
				)
				_, err := handlers.resolveScopedSkills(
					&gin.Context{Request: request}, tc.resolved, "extension-agent",
				)
				if !errors.Is(err, catalogErr) {
					t.Fatalf("resolveScopedSkills() error = %v, want %v", err, catalogErr)
				}
			})
		}
	})
}

func TestResolveScopedSkillsUsesWorkspaceResolverAgentBeforeCatalog(t *testing.T) {
	t.Parallel()

	globalAgent := projectedSkillAgent(t, "stale catalog winner", "stale catalog body")
	profileAgent := projectedSkillAgent(t, "resolved Profile winner", "resolved Profile body")
	resolved := &workspacepkg.ResolvedWorkspace{
		ProfileID: "profile-work", ProfileName: "work",
		ID: "workspace-test", RootDir: t.TempDir(),
		Agents: []compozyconfig.AgentDef{profileAgent.entry.Def},
	}
	handlers := &BaseHandlers{
		SkillsRegistry: skills.NewRegistry(skills.RegistryConfig{}),
		AgentCatalog: &projectedSkillAgentCatalog{
			globalEntry: globalAgent.entry,
			profiles: map[string]AgentCatalogEntry{
				"profile-work": globalAgent.entry,
			},
		},
	}
	request := httptest.NewRequestWithContext(
		t.Context(), "GET", "/api/skills?for_agent=extension-agent", http.NoBody,
	)
	got, err := handlers.resolveScopedSkills(
		&gin.Context{Request: request}, resolved, "extension-agent",
	)
	if err != nil {
		t.Fatalf("resolveScopedSkills() error = %v", err)
	}
	if len(got) != 1 || got[0].Meta.Description != profileAgent.description ||
		got[0].FilePath != profileAgent.skillPath {
		t.Fatalf(
			"resolveScopedSkills() = %#v, want resolved Profile Agent %q from %q",
			got,
			profileAgent.description,
			profileAgent.skillPath,
		)
	}
	content, err := handlers.SkillsRegistry.LoadContent(t.Context(), got[0])
	if err != nil {
		t.Fatalf("SkillsRegistry.LoadContent() error = %v", err)
	}
	if got := strings.TrimSpace(content); got != profileAgent.body {
		t.Fatalf("SkillsRegistry.LoadContent() = %q, want %q", got, profileAgent.body)
	}
}

func newSkillScopeTestHome(t *testing.T) compozyconfig.HomePaths {
	t.Helper()

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}
	return homePaths
}

func TestProfileOnlySkillScopePreservesProfileIdentity(t *testing.T) {
	t.Parallel()

	t.Run("Should retain both Profile ID and name", func(t *testing.T) {
		t.Parallel()
		handlers := &BaseHandlers{HomePaths: newSkillScopeTestHome(t)}
		resolved, err := handlers.profileOnlySkillScope(t.Context(), "profile-work", "work")
		if err != nil {
			t.Fatalf("profileOnlySkillScope() error = %v", err)
		}
		if resolved.ProfileID != "profile-work" || resolved.ProfileName != "work" {
			t.Fatalf(
				"profileOnlySkillScope() identity = %q/%q, want profile-work/work",
				resolved.ProfileID,
				resolved.ProfileName,
			)
		}
	})
}

func TestProfileOnlySkillScopeAppliesProfileDisabledSkills(t *testing.T) {
	t.Parallel()

	homePaths := newSkillScopeTestHome(t)
	profileName := "work"
	profileDir := filepath.Join(homePaths.ProfilesDir, profileName)
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(profile dir) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(profileDir, compozyconfig.ConfigName),
		[]byte("[skills]\ndisabled_skills = [\"review\"]\n"),
		0o600,
	); err != nil {
		t.Fatalf("WriteFile(profile config) error = %v", err)
	}
	skillDir := filepath.Join(homePaths.SkillsDir, "review")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(skill dir) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(skillDir, "SKILL.md"),
		[]byte("---\nname: review\ndescription: Review\n---\nbody\n"),
		0o644,
	); err != nil {
		t.Fatalf("WriteFile(skill) error = %v", err)
	}
	base := compozyconfig.DefaultWithHome(homePaths)
	registry := skills.NewRegistry(skills.RegistryConfig{
		GlobalSkillRoots: compozyconfig.ResolveGlobalSkillRoots(&base.Skills, homePaths),
	})
	if err := registry.LoadAll(t.Context()); err != nil {
		t.Fatalf("LoadAll() error = %v", err)
	}
	handlers := &BaseHandlers{HomePaths: homePaths, SkillsRegistry: registry}
	resolved, err := handlers.profileOnlySkillScope(t.Context(), "profile-work", profileName)
	if err != nil {
		t.Fatalf("profileOnlySkillScope() error = %v", err)
	}
	if got, want := resolved.Config.Skills.DisabledSkills, []string{"review"}; !slices.Equal(got, want) {
		t.Fatalf("profileOnlySkillScope() DisabledSkills = %#v, want %#v", got, want)
	}
	request := httptest.NewRequestWithContext(
		t.Context(), "GET", "/api/skills?profile="+profileName, http.NoBody,
	)
	got, err := handlers.resolveScopedSkills(&gin.Context{Request: request}, resolved, "")
	if err != nil {
		t.Fatalf("resolveScopedSkills() error = %v", err)
	}
	for _, skill := range got {
		if skill != nil && skill.Meta.Name == "review" {
			if skill.Enabled {
				t.Fatal("review stayed enabled, want the selected profile to disable it")
			}
			return
		}
	}
	t.Fatal("review skill not found in the profile-only projection")
}

type projectedSkillAgentFixture struct {
	entry       AgentCatalogEntry
	description string
	body        string
	skillPath   string
}

func projectedSkillAgent(t *testing.T, description string, body string) projectedSkillAgentFixture {
	t.Helper()
	agentDir := filepath.Join(t.TempDir(), "agents", "extension-agent")
	if err := os.MkdirAll(filepath.Join(agentDir, "skills", "sentinel"), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	agentPath := filepath.Join(agentDir, "AGENT.md")
	if err := os.WriteFile(agentPath, []byte("---\nname: extension-agent\n---\nagent\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(agent) error = %v", err)
	}
	skillPath := filepath.Join(agentDir, "skills", "sentinel", "SKILL.md")
	skill := "---\nname: sentinel\ndescription: " + description + "\n---\n" + body + "\n"
	if err := os.WriteFile(
		skillPath,
		[]byte(skill),
		0o644,
	); err != nil {
		t.Fatalf("WriteFile(skill) error = %v", err)
	}
	return projectedSkillAgentFixture{
		entry:       AgentCatalogEntry{Def: compozyconfig.AgentDef{Name: "extension-agent", SourcePath: agentPath}},
		description: description,
		body:        body,
		skillPath:   skillPath,
	}
}
