package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/automation/model"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func TestAgentListAndInfoCommands(t *testing.T) {
	t.Parallel()

	t.Run("Should diagnose unknown native toolsets without rejecting a retired reference", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{getAgentFn: func(context.Context, string, AgentQuery) (AgentRecord, error) {
				return AgentRecord{
					Name:     "reviewer",
					Toolsets: []string{"compozy__missing", "compozy__gateway", "compozy__sessions"},
				}, nil
			}},
		)
		stdout, _, err := executeRootCommand(t, deps, "agent", "info", "reviewer", "-o", "json")
		if err != nil {
			t.Fatalf("agent info: %v", err)
		}
		var agent AgentRecord
		if err := json.Unmarshal([]byte(stdout), &agent); err != nil {
			t.Fatalf("read agent: %v", err)
		}
		if len(agent.Diagnostics) != 1 || !strings.Contains(agent.Diagnostics[0].Message, "compozy__missing") {
			t.Fatalf("agent diagnostics = %#v, want only the unknown toolset", agent.Diagnostics)
		}
	})

	t.Run("Should list and inspect agents from the inferred workspace", func(t *testing.T) {
		t.Parallel()

		agent := AgentRecord{
			Name: "coder",
			EffectiveRuntime: &contract.AgentEffectiveRuntimePayload{
				Provider: "fake",
				SessionEnvStatus: []contract.SettingsProviderCredentialStatusPayload{
					{
						Name:      "GH_TOKEN",
						TargetEnv: "GH_TOKEN",
						SecretRef: "env:GH_TOKEN",
						Source:    "env",
						Present:   true,
						Required:  true,
					},
				},
			},
			Provider:        "fake",
			Command:         "codex",
			Model:           "gpt-5.4",
			ReasoningEffort: "max",
			Speed:           contract.SpeedFast,
			ACPOptions: []contract.AgentACPOptionSelection{
				{ID: "context", ValueID: "1m"}, {ID: "thinking", BoolValue: new(true)},
			},
			Tools:        []string{"shell", "git"},
			Permissions:  "standard",
			CategoryPath: []string{"Marketing", "Sales"},
			Origin:       contract.AgentOriginWorkspace,
			WorkspaceID:  "ws-1",
			Layer:        "project_profile",
			Shadows: []contract.AgentDefinitionShadowPayload{
				{Layer: "profile", Path: "/profiles/marketing/agents/coder/AGENT.md"},
				{Layer: "user", Path: "/agents/coder/AGENT.md"},
			},
			Skills:           &contract.CreateAgentSkillsConfig{Disabled: []string{"legacy-review"}},
			DefinitionDigest: "digest-coder",
			Prompt:           "You are coder.",
			MCPServers: []AgentMCPServer{{
				Name:    "github",
				Command: "compozy-github",
				Args:    []string{"serve"},
			}},
		}

		deps := newWorkspaceTestDeps(t, &stubClient{
			listAgentsFn: func(_ context.Context, query AgentQuery) ([]AgentRecord, error) {
				if query.Workspace != "/workspace/project" {
					t.Fatalf("ListAgents() workspace = %q, want inferred workspace", query.Workspace)
				}
				return []AgentRecord{agent}, nil
			},
			getAgentFn: func(_ context.Context, name string, query AgentQuery) (AgentRecord, error) {
				if name != agent.Name {
					t.Fatalf("GetAgent() name = %q, want %q", name, agent.Name)
				}
				if query.Workspace != "/workspace/project" {
					t.Fatalf("GetAgent() workspace = %q, want inferred workspace", query.Workspace)
				}
				return agent, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps, "agent", "list", "-o", "json")
		if err != nil {
			t.Fatalf("agent list error = %v", err)
		}

		var listed []AgentRecord
		if err := json.Unmarshal([]byte(stdout), &listed); err != nil {
			t.Fatalf("json.Unmarshal(agent list) error = %v", err)
		}
		if len(listed) != 1 || listed[0].Name != agent.Name {
			t.Fatalf("listed agents = %#v, want one %q record", listed, agent.Name)
		}
		if listed[0].Layer != agent.Layer || !slices.Equal(listed[0].Shadows, agent.Shadows) {
			t.Fatalf(
				"listed agent provenance = %#v/%#v, want %q/%#v",
				listed[0].Layer,
				listed[0].Shadows,
				agent.Layer,
				agent.Shadows,
			)
		}
		if got, want := strings.Join(listed[0].CategoryPath, ","), "Marketing,Sales"; got != want {
			t.Fatalf("listed agent category_path = %#v, want %q", listed[0].CategoryPath, want)
		}

		listHuman, _, err := executeRootCommand(t, deps, "agent", "list", "-o", "human")
		if err != nil {
			t.Fatalf("agent list human error = %v", err)
		}
		if !strings.Contains(listHuman, "Category") || !strings.Contains(listHuman, "Marketing / Sales") ||
			!strings.Contains(listHuman, "Origin") || !strings.Contains(listHuman, "workspace") ||
			!strings.Contains(listHuman, "Layer") || !strings.Contains(listHuman, "project_profile") ||
			!strings.Contains(listHuman, "Shadows") || !strings.Contains(listHuman, "profile, user") {
			t.Fatalf("agent list human output = %q, want category column", listHuman)
		}

		listToon, _, err := executeRootCommand(t, deps, "agent", "list", "-o", "toon")
		if err != nil {
			t.Fatalf("agent list toon error = %v", err)
		}
		const wantHeader = "agents[1]{name,provider,model,category,origin,workspace_id," +
			"disabled_skills,layer,shadows,definition_digest,tool_count,permissions}:"
		if !strings.Contains(listToon, wantHeader) ||
			!strings.Contains(listToon, "Marketing / Sales") {
			t.Fatalf("agent list toon output = %q, want category key", listToon)
		}

		human, _, err := executeRootCommand(t, deps, "agent", "info", agent.Name, "-o", "human")
		if err != nil {
			t.Fatalf("agent info human error = %v", err)
		}
		if !strings.Contains(human, "env:GH_TOKEN") || !strings.Contains(human, "Session Environment") {
			t.Fatalf("agent environment metadata missing: %s", human)
		}
		if !strings.Contains(human, "Agent") || !strings.Contains(human, agent.Name) ||
			!strings.Contains(human, "MCP Servers") ||
			!strings.Contains(human, "Marketing / Sales") ||
			!strings.Contains(human, "digest-coder") ||
			!strings.Contains(human, "legacy-review") ||
			!strings.Contains(human, "Reasoning Effort") ||
			!strings.Contains(human, "max") || !strings.Contains(human, "Speed") ||
			!strings.Contains(human, "fast") || !strings.Contains(human, "ACP Options") ||
			!strings.Contains(human, "context=1m, thinking=true") {
			t.Fatalf("agent info human output = %q, want agent details", human)
		}

		toon, _, err := executeRootCommand(t, deps, "agent", "info", agent.Name, "-o", "toon")
		if err != nil {
			t.Fatalf("agent info toon error = %v", err)
		}
		if !strings.Contains(toon, "session_env[1]{name,ref,source,present,required}") ||
			!strings.Contains(toon, "env:GH_TOKEN") {
			t.Fatalf("agent environment metadata missing: %s", toon)
		}
		if !strings.Contains(
			toon,
			"agent{name,provider,command,model,reasoning_effort,speed,acp_options,category,origin,workspace_id,disabled_skills,layer,shadows,definition_digest,tools,permissions,effective_permissions,effective_permissions_source,prompt}:",
		) ||
			!strings.Contains(toon, agent.Name) ||
			!strings.Contains(toon, "max") || !strings.Contains(toon, "fast") ||
			!strings.Contains(toon, "context=1m, thinking=true") || !strings.Contains(toon, "project_profile") ||
			!strings.Contains(toon, "profile, user") {
			t.Fatalf("agent info toon output = %q, want TOON agent object", toon)
		}
	})
}

func TestAgentDefinitionLanguage(t *testing.T) {
	t.Run("Should translate agent metadata and keep authored values and TOON unchanged", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		record := AgentRecord{
			Name:            "waiting",
			Label:           "pending",
			Kind:            "on_demand",
			Layer:           "project_profile",
			Permissions:     "approve-reads",
			Prompt:          "always_on",
			WorkspaceAccess: "unrestricted",
			ReasoningEffort: "max",
			Speed:           contract.SpeedFast,
			Shadows:         []contract.AgentDefinitionShadowPayload{{Layer: "profile"}, {Layer: "user"}},
			EffectiveRuntime: &contract.AgentEffectiveRuntimePayload{
				Permissions: "approve-edits",
				Sources: contract.AgentEffectiveRuntimeSources{
					Permissions: contract.AgentRuntimeValueSourceConfigOverride,
				},
				SessionEnvStatus: []contract.SettingsProviderCredentialStatusPayload{
					{Name: "TOKEN", SecretRef: "env:TOKEN", Source: "env", Present: true, Required: false},
				},
			},
		}
		detail := agentBundle(&record)
		got, err := detail.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"sob demanda", "máximo", "rápida", "perfil do projeto", "perfil, usuário", "aprovar leituras",
			"aprovar edições (configuração específica)", "Acesso ao workspace", "sem restrições", "variável de ambiente",
			"env:TOKEN", "pending", "waiting", "always_on",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
		list, err := agentListBundle([]AgentRecord{record}).human()
		if err != nil || !strings.Contains(list, "perfil do projeto") || !strings.Contains(list, "aprovar leituras") {
			t.Fatalf("agent list = %q, error = %v", list, err)
		}
		toon, err := detail.toon()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"project_profile", "profile, user", "approve-reads", "approve-edits",
			"config_override", "env:TOKEN,env,true,false",
		} {
			if !strings.Contains(toon, want) {
				t.Fatalf("missing %q in TOON %q", want, toon)
			}
		}
	})
}

func TestAgentInfoToonFallbackChain(t *testing.T) {
	t.Parallel()

	t.Run("Should emit every configured fallback route in order with all route fields", func(t *testing.T) {
		t.Parallel()

		agent := AgentRecord{
			Name:     "reviewer",
			Provider: "codex",
			FallbackChain: []contract.RoleFallbackStatus{
				{
					Provider: "claude", Model: "opus-4-8", ReasoningEffort: "high", Speed: contract.SpeedFast,
					ACPOptions:         []contract.AgentACPOptionSelection{{ID: "context", ValueID: "1m"}},
					Command:            "SEAT=2 claude --acp",
					CommandFingerprint: "sha256:seat-two",
				},
				{Provider: "codex", Model: "gpt-5.4"},
			},
		}
		deps := newWorkspaceTestDeps(t, &stubClient{
			getAgentFn: func(context.Context, string, AgentQuery) (AgentRecord, error) {
				return agent, nil
			},
		})

		toon, _, err := executeRootCommand(t, deps, "agent", "info", agent.Name, "-o", "toon")
		if err != nil {
			t.Fatalf("agent info toon error = %v", err)
		}
		header := "fallback_chain[2]{provider,model,reasoning_effort,speed,acp_options,command,command_fingerprint}:"
		first := strings.Index(toon, "claude,opus-4-8,high,fast,context=1m,SEAT=2 claude --acp,sha256:seat-two")
		second := strings.Index(toon, "codex,gpt-5.4,")
		if !strings.Contains(toon, header) || first < 0 || second < first {
			t.Fatalf("agent info toon output = %q, want ordered fallback_chain rows", toon)
		}
	})
}

func TestAgentCommandsPassWorkspaceQuery(t *testing.T) {
	t.Parallel()

	t.Run("Should pass workspace query to list and info calls", func(t *testing.T) {
		t.Parallel()

		const workspace = "ws-test"
		agent := AgentRecord{Name: "founder", Provider: "codex", Prompt: "lead"}
		deps := newWorkspaceTestDeps(t, &stubClient{
			listAgentsFn: func(_ context.Context, query AgentQuery) ([]AgentRecord, error) {
				if query.Workspace != workspace {
					t.Fatalf("ListAgents() workspace = %q, want %q", query.Workspace, workspace)
				}
				return []AgentRecord{agent}, nil
			},
			getAgentFn: func(_ context.Context, name string, query AgentQuery) (AgentRecord, error) {
				if name != agent.Name {
					t.Fatalf("GetAgent() name = %q, want %q", name, agent.Name)
				}
				if query.Workspace != workspace {
					t.Fatalf("GetAgent() workspace = %q, want %q", query.Workspace, workspace)
				}
				return agent, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps, "agent", "list", "--workspace", workspace, "-o", "json")
		if err != nil {
			t.Fatalf("agent list --workspace error = %v", err)
		}
		if !strings.Contains(stdout, agent.Name) {
			t.Fatalf("agent list --workspace output = %q, want %q", stdout, agent.Name)
		}

		stdout, _, err = executeRootCommand(
			t,
			deps,
			"agent",
			"info",
			agent.Name,
			"--workspace",
			workspace,
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("agent info --workspace error = %v", err)
		}
		if !strings.Contains(stdout, agent.Name) {
			t.Fatalf("agent info --workspace output = %q, want %q", stdout, agent.Name)
		}
	})

	t.Run("Should carry the selected profile through agent reads", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			listProfilesFn: func(context.Context) ([]contract.Profile, error) {
				return []contract.Profile{{ID: "profile-marketing", Name: "marketing", State: "active"}}, nil
			},
			listAgentsFn: func(ctx context.Context, _ AgentQuery) ([]AgentRecord, error) {
				if got, want := profileQueryValues(ctx, nil).Get(profileFlagName), "marketing"; got != want {
					t.Fatalf("ListAgents() profile query = %q, want %q", got, want)
				}
				return []AgentRecord{{Name: "marketer"}}, nil
			},
		}
		deps := newWorkspaceTestDeps(t, client)

		if _, _, err := executeRootCommand(
			t,
			deps,
			"agent",
			"list",
			"--profile",
			"marketing",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("agent list --profile error = %v", err)
		}
	})
}

func TestAgentCreateCommand(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "Should require one prompt source",
			args: []string{"agent", "create", "coder", "--provider", "claude"},
			want: "--prompt or --prompt-file is required",
		},
		{
			name: "Should reject conflicting prompt sources",
			args: []string{
				"agent", "create", "coder", "--provider", "claude",
				"--prompt", "Code.", "--prompt-file", "prompt.md",
			},
			want: "use either --prompt or --prompt-file",
		},
		{
			name: "Should reject non-boolean ACP toggle values",
			args: []string{
				"agent", "create", "coder", "--provider", "claude",
				"--prompt", "Code.", "--acp-toggle", "thinking=1",
			},
			want: "expected id=true|false",
		},
		{
			name: "Should reject a fallback route command without an executable",
			args: []string{
				"agent", "create", "reviewer", "--provider", "claude", "--prompt", "Review.",
				"--fallback-route", "provider=claude,model=opus-4-8,command=FOO=bar",
			},
			want: `agent "reviewer" fallback_chain[0].command: command is missing an executable`,
		},
		{
			name: "Should reject a fallback route whose command is not the last key",
			args: []string{
				"agent", "create", "reviewer", "--provider", "claude", "--prompt", "Review.",
				"--fallback-route", "command=claude --acp,provider=claude,model=opus-4-8",
			},
			want: `agent "reviewer" fallback_chain[0].provider is required`,
		},
		{
			name: "Should reject an unknown fallback route key",
			args: []string{
				"agent", "create", "reviewer", "--provider", "claude", "--prompt", "Review.",
				"--fallback-route", "provider=claude,model=opus-4-8,comand=claude",
			},
			want: `unknown key "comand"`,
		},
		{
			name: "Should reject a duplicated fallback route key",
			args: []string{
				"agent", "create", "reviewer", "--provider", "claude", "--prompt", "Review.",
				"--fallback-route", "provider=claude,provider=codex,model=opus-4-8",
			},
			want: `duplicate key "provider"`,
		},
		{
			name: "Should reject combining fallback routes with clearing the chain",
			args: []string{
				"agent", "create", "reviewer", "--provider", "claude", "--prompt", "Review.",
				"--fallback-route", "provider=claude,model=opus-4-8", "--clear-fallback-chain",
			},
			want: "use either --fallback-route or --clear-fallback-chain",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			called := false
			deps := newWorkspaceTestDeps(t, &stubClient{
				createAgentFn: func(context.Context, contract.CreateAgentRequest) (AgentRecord, error) {
					called = true
					return AgentRecord{}, nil
				},
			})
			_, _, err := executeRootCommand(t, deps, tc.args...)
			assertErrorContains(t, err, tc.want)
			if called {
				t.Fatal("CreateAgent() called after invalid input")
			}
		})
	}

	t.Run("Should create a workspace-local agent through the daemon", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		deps := newWorkspaceTestDeps(t, &stubClient{
			createAgentFn: func(_ context.Context, request contract.CreateAgentRequest) (AgentRecord, error) {
				if request.Scope != contract.AgentCreateScopeWorkspace || request.Workspace != workspaceRoot {
					t.Fatalf("CreateAgent() scope/workspace = %q/%q", request.Scope, request.Workspace)
				}
				if request.Agent.Kind != "always_on" || request.Agent.Permissions != "auto" ||
					request.Agent.Name != "pricing_strategist" || request.Agent.Provider != "claude" ||
					request.Agent.ReasoningEffort != "max" || request.Agent.Speed != contract.SpeedFast ||
					len(request.Agent.ACPOptions) != 2 || request.Agent.ACPOptions[0].ID != "context" ||
					request.Agent.ACPOptions[0].ValueID != "1m" || request.Agent.ACPOptions[1].ID != "thinking" ||
					request.Agent.ACPOptions[1].BoolValue == nil || !*request.Agent.ACPOptions[1].BoolValue ||
					len(request.Agent.Tools) != 1 ||
					request.Agent.Skills == nil ||
					!slices.Equal(request.Agent.Skills.Disabled, []string{"legacy-review"}) {
					t.Fatalf("CreateAgent() request = %#v", request)
				}
				return AgentRecord{
					Name:             request.Agent.Name,
					Provider:         request.Agent.Provider,
					Model:            request.Agent.Model,
					ReasoningEffort:  request.Agent.ReasoningEffort,
					Prompt:           request.Agent.Prompt,
					Origin:           contract.AgentOriginWorkspace,
					WorkspaceID:      "ws-alpha",
					DefinitionDigest: "digest-create",
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"agent",
			"create",
			"pricing_strategist",
			"--kind", "always_on",
			"--workspace",
			workspaceRoot,
			"--provider",
			"claude",
			"--model",
			"claude-sonnet-5",
			"--reasoning-effort",
			"max",
			"--speed",
			"fast",
			"--acp-option",
			"context=1m",
			"--acp-toggle",
			"thinking=true",
			"--prompt",
			"You own Ad8 pricing strategy.",
			"--tool",
			"builtin__shell",
			"--disable-skill",
			"legacy-review",
			"--category",
			"Strategy",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("agent create error = %v", err)
		}
		var created AgentRecord
		if err := json.Unmarshal([]byte(stdout), &created); err != nil {
			t.Fatalf("json.Unmarshal(agent create) error = %v", err)
		}
		if created.Name != "pricing_strategist" || created.Provider != "claude" ||
			created.Model != "claude-sonnet-5" || created.ReasoningEffort != "max" ||
			created.Prompt != "You own Ad8 pricing strategy." {
			t.Fatalf("created agent = %#v, want pricing strategist metadata", created)
		}

		if _, err := os.Stat(filepath.Join(workspaceRoot, compozyconfig.DirName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("CLI filesystem authoring path exists or stat failed: %v", err)
		}
	})

	t.Run("Should allow onboarding as an ordinary agent name", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{createAgentFn: func(
			_ context.Context,
			request contract.CreateAgentRequest,
		) (AgentRecord, error) {
			return AgentRecord{Name: request.Agent.Name, Provider: request.Agent.Provider}, nil
		}})
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"agent",
			"create",
			"onboarding",
			"--provider",
			"claude",
			"--prompt",
			"Reserved.",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("agent create onboarding error = %v", err)
		}
		var created AgentRecord
		if err := json.Unmarshal([]byte(stdout), &created); err != nil {
			t.Fatalf("json.Unmarshal(agent create onboarding) error = %v", err)
		}
		if created.Name != "onboarding" {
			t.Fatalf("created.Name = %q, want onboarding", created.Name)
		}
	})
}

func TestAgentUpdateCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should require an expected digest before reading the agent", func(t *testing.T) {
		t.Parallel()

		called := false
		deps := newWorkspaceTestDeps(t, &stubClient{
			getAgentFn: func(context.Context, string, AgentQuery) (AgentRecord, error) {
				called = true
				return AgentRecord{}, nil
			},
		})
		_, _, err := executeRootCommand(t, deps, "agent", "update", "coder", "--model", "new")
		if err == nil || !strings.Contains(err.Error(), "--expected-digest is required") || called {
			t.Fatalf("agent update digest error/called = %v/%t", err, called)
		}
	})

	t.Run("Should merge field flags and prompt file into a digest-guarded update", func(t *testing.T) {
		t.Parallel()

		promptPath := filepath.Join(t.TempDir(), "prompt.md")
		if err := os.WriteFile(promptPath, []byte("Review every edge.\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(prompt) error = %v", err)
		}
		current := AgentRecord{
			Name: "coder", Provider: "fake", Model: "old", Prompt: "Code.", Speed: contract.SpeedNormal,
			ACPOptions: []contract.AgentACPOptionSelection{
				{ID: "context", ValueID: "512k"}, {ID: "thinking", BoolValue: new(true)},
			},
			Origin: contract.AgentOriginWorkspace, WorkspaceID: "ws-1", DefinitionDigest: "digest-1",
			Skills: &contract.CreateAgentSkillsConfig{Disabled: []string{"legacy"}},
		}
		deps := newWorkspaceTestDeps(t, &stubClient{
			getAgentFn: func(_ context.Context, name string, query AgentQuery) (AgentRecord, error) {
				if name != "coder" || query.Workspace != "ws-1" {
					t.Fatalf("GetAgent() = %q/%#v", name, query)
				}
				return current, nil
			},
			updateAgentFn: func(_ context.Context, name string, request contract.UpdateAgentRequest) (AgentRecord, error) {
				if name != "coder" || request.Workspace != "ws-1" || request.ExpectedDigest != "digest-1" {
					t.Fatalf("UpdateAgent() route/request = %q/%#v", name, request)
				}
				if !slices.Equal(request.Agent.RemoveMCPServers, []string{"old", "broken"}) {
					t.Fatalf("MCP removals = %#v", request.Agent.RemoveMCPServers)
				}
				if len(request.Agent.MCPServers) != 1 || request.Agent.MCPServers[0].Name != "team-docs" ||
					!request.Agent.MCPServers[0].Reference {
					t.Fatalf("MCP reference = %#v", request.Agent.MCPServers)
				}
				if request.Agent.Model != "new" || request.Agent.Prompt != "Review every edge." ||
					request.Agent.Speed != contract.SpeedFast || len(request.Agent.ACPOptions) != 2 ||
					request.Agent.ACPOptions[0].ID != "context" || request.Agent.ACPOptions[0].ValueID != "1m" ||
					request.Agent.ACPOptions[1].ID != "thinking" || request.Agent.ACPOptions[1].BoolValue == nil ||
					!*request.Agent.ACPOptions[1].BoolValue ||
					request.Agent.Skills == nil ||
					!slices.Equal(request.Agent.Skills.Disabled, []string{"security-audit"}) {
					t.Fatalf("UpdateAgent() agent = %#v", request.Agent)
				}
				updated := current
				updated.Model = request.Agent.Model
				updated.Prompt = request.Agent.Prompt
				updated.DefinitionDigest = "digest-2"
				return updated, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t, deps, "agent", "update", "coder", "--workspace", "ws-1",
			"--expected-digest", "digest-1", "--model", "new", "--prompt-file", promptPath, "-o", "json",
			"--disable-skill", "security-audit", "--speed", "fast", "--acp-option", "context=1m",
			"--acp-toggle", "thinking=true", "--mcp-server", " team-docs ",
			"--remove-mcp-server", " old ", "--remove-mcp-server", "broken",
		)
		if err != nil || !strings.Contains(stdout, `"definition_digest": "digest-2"`) {
			t.Fatalf("agent update = %q, %v", stdout, err)
		}
	})

	t.Run("Should clear disabled skills when the flag is explicitly empty", func(t *testing.T) {
		t.Parallel()

		current := AgentRecord{
			Name:             "coder",
			Provider:         "fake",
			Prompt:           "Code.",
			DefinitionDigest: "digest-1",
			Skills:           &contract.CreateAgentSkillsConfig{Disabled: []string{"legacy"}},
		}
		deps := newWorkspaceTestDeps(t, &stubClient{
			getAgentFn: func(context.Context, string, AgentQuery) (AgentRecord, error) {
				return current, nil
			},
			updateAgentFn: func(
				_ context.Context,
				_ string,
				request contract.UpdateAgentRequest,
			) (AgentRecord, error) {
				if request.Agent.Skills == nil || len(request.Agent.Skills.Disabled) != 0 {
					t.Fatalf("UpdateAgent() skills = %#v, want explicit empty disabled list", request.Agent.Skills)
				}
				return current, nil
			},
		})

		if _, _, err := executeRootCommand(
			t, deps, "agent", "update", "coder", "--expected-digest", "digest-1",
			"--disable-skill", "",
		); err != nil {
			t.Fatalf("agent update clear disabled skills error = %v", err)
		}
	})

	t.Run("Should replace, keep, and clear the fallback chain in declaration order", func(t *testing.T) {
		t.Parallel()

		seatTwo := "CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp"
		current := AgentRecord{
			Name: "reviewer", Provider: "claude", Model: "opus-4-8", Prompt: "Review.",
			DefinitionDigest: "digest-1",
			FallbackChain: []contract.RoleFallbackStatus{{
				Provider: "claude", Model: "opus-4-8", Command: "claude --acp", CommandFingerprint: "sha256:old",
			}},
		}
		for _, tc := range []struct {
			name string
			args []string
			want []contract.AgentFallbackRoutePayload
		}{
			{
				name: "replace",
				args: []string{
					"--fallback-route", "provider=claude,model=opus-4-8,command=" + seatTwo + ",x='a, b'",
					"--fallback-route", "provider=cursor,model=grok-4.6,reasoning_effort=high",
				},
				want: []contract.AgentFallbackRoutePayload{
					{Provider: "claude", Model: "opus-4-8", Command: seatTwo + ",x='a, b'"},
					{Provider: "cursor", Model: "grok-4.6", ReasoningEffort: "high"},
				},
			},
			{
				name: "keep",
				args: []string{"--model", "opus-4-8"},
				want: []contract.AgentFallbackRoutePayload{
					{Provider: "claude", Model: "opus-4-8", Command: "claude --acp"},
				},
			},
			{name: "clear", args: []string{"--clear-fallback-chain"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				var got []contract.AgentFallbackRoutePayload
				deps := newWorkspaceTestDeps(t, &stubClient{
					getAgentFn: func(context.Context, string, AgentQuery) (AgentRecord, error) {
						return current, nil
					},
					updateAgentFn: func(
						_ context.Context,
						_ string,
						request contract.UpdateAgentRequest,
					) (AgentRecord, error) {
						got = request.Agent.FallbackChain
						return current, nil
					},
				})
				args := append([]string{"agent", "update", "reviewer", "--expected-digest", "digest-1"}, tc.args...)
				if _, _, err := executeRootCommand(t, deps, args...); err != nil {
					t.Fatalf("agent update fallback chain error = %v", err)
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("UpdateAgent() fallback_chain = %#v, want %#v", got, tc.want)
				}
			})
		}
	})

	t.Run("Should print the fallback chain in agent human output", func(t *testing.T) {
		t.Parallel()

		seatTwo := "CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp"
		record := AgentRecord{
			Name: "reviewer", Provider: "claude", Prompt: "Review.", DefinitionDigest: "digest-1",
			FallbackChain: []contract.RoleFallbackStatus{{Provider: "claude", Model: "opus-4-8", Command: seatTwo}},
		}
		deps := newWorkspaceTestDeps(t, &stubClient{
			getAgentFn: func(context.Context, string, AgentQuery) (AgentRecord, error) {
				return record, nil
			},
			updateAgentFn: func(context.Context, string, contract.UpdateAgentRequest) (AgentRecord, error) {
				return record, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t, deps, "agent", "update", "reviewer", "--expected-digest", "digest-1",
			"--fallback-route", "provider=claude,model=opus-4-8,command="+seatTwo,
		)
		if err != nil {
			t.Fatalf("agent update human output error = %v", err)
		}
		for _, want := range []string{"Fallback Chain", "opus-4-8", seatTwo} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("agent human output missing %q:\n%s", want, stdout)
			}
		}
	})

	t.Run(
		"Should clear provider-specific settings when provider changes without explicit override flags",
		func(t *testing.T) {
			t.Parallel()

			current := AgentRecord{
				Name:             "coder",
				Provider:         "claude",
				Command:          "claude-runtime",
				Model:            "claude-sonnet-5",
				ReasoningEffort:  "high",
				Prompt:           "Code.",
				DefinitionDigest: "digest-1",
				ACPOptions: []contract.AgentACPOptionSelection{
					{ID: "context", ValueID: "1m"},
				},
			}
			deps := newWorkspaceTestDeps(t, &stubClient{
				getAgentFn: func(context.Context, string, AgentQuery) (AgentRecord, error) {
					return current, nil
				},
				updateAgentFn: func(
					_ context.Context,
					_ string,
					request contract.UpdateAgentRequest,
				) (AgentRecord, error) {
					if request.Agent.Provider != "mock" {
						t.Fatalf("UpdateAgent() provider = %q, want mock", request.Agent.Provider)
					}
					if request.Agent.Command != "" {
						t.Fatalf("UpdateAgent() command = %q, want empty", request.Agent.Command)
					}
					if request.Agent.Model != "" {
						t.Fatalf("UpdateAgent() model = %q, want empty", request.Agent.Model)
					}
					if request.Agent.ReasoningEffort != "" {
						t.Fatalf("UpdateAgent() reasoning_effort = %q, want empty", request.Agent.ReasoningEffort)
					}
					if len(request.Agent.ACPOptions) != 0 {
						t.Fatalf("UpdateAgent() acp_options = %#v, want empty", request.Agent.ACPOptions)
					}
					return current, nil
				},
			})
			if _, _, err := executeRootCommand(
				t, deps, "agent", "update", "coder", "--expected-digest", "digest-1",
				"--provider", "mock",
			); err != nil {
				t.Fatalf("agent update error = %v", err)
			}
		},
	)

	t.Run("Should preserve provider-specific settings for equivalent provider names", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name              string
			currentProvider   string
			requestedProvider string
		}{
			{
				name:              "Should preserve settings across a provider alias",
				currentProvider:   "kimi",
				requestedProvider: "moonshot",
			},
			{
				name:              "Should preserve settings across provider casing",
				currentProvider:   "CLAUDE",
				requestedProvider: "claude",
			},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				current := AgentRecord{
					Name:             "coder",
					Provider:         test.currentProvider,
					Command:          "provider-runtime",
					Model:            "provider-model",
					ReasoningEffort:  "high",
					Prompt:           "Code.",
					DefinitionDigest: "digest-1",
					ACPOptions: []contract.AgentACPOptionSelection{
						{ID: "context", ValueID: "1m"},
					},
				}
				deps := newWorkspaceTestDeps(t, &stubClient{
					getAgentFn: func(context.Context, string, AgentQuery) (AgentRecord, error) {
						return current, nil
					},
					updateAgentFn: func(
						_ context.Context,
						_ string,
						request contract.UpdateAgentRequest,
					) (AgentRecord, error) {
						if request.Agent.Provider != test.requestedProvider {
							t.Fatalf(
								"UpdateAgent() provider = %q, want %q",
								request.Agent.Provider,
								test.requestedProvider,
							)
						}
						if request.Agent.Command != current.Command || request.Agent.Model != current.Model ||
							request.Agent.ReasoningEffort != current.ReasoningEffort ||
							!slices.Equal(request.Agent.ACPOptions, current.ACPOptions) {
							t.Fatalf("UpdateAgent() runtime settings = %#v, want %#v", request.Agent, current)
						}
						return current, nil
					},
				})
				if _, _, err := executeRootCommand(
					t, deps, "agent", "update", "coder", "--expected-digest", "digest-1",
					"--provider", test.requestedProvider,
				); err != nil {
					t.Fatalf("agent update error = %v", err)
				}
			})
		}
	})

	t.Run("Should name a missing prompt file", func(t *testing.T) {
		t.Parallel()

		missing := filepath.Join(t.TempDir(), "missing.md")
		deps := newWorkspaceTestDeps(t, &stubClient{
			getAgentFn: func(context.Context, string, AgentQuery) (AgentRecord, error) {
				return AgentRecord{Name: "coder", Provider: "fake", Prompt: "Code."}, nil
			},
		})
		_, _, err := executeRootCommand(
			t, deps, "agent", "update", "coder", "--expected-digest", "digest-1", "--prompt-file", missing,
		)
		if err == nil || !strings.Contains(err.Error(), missing) {
			t.Fatalf("agent update missing prompt error = %v, want path %q", err, missing)
		}
	})

	t.Run("Should render a digest conflict as structured invalid input", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getAgentFn: func(context.Context, string, AgentQuery) (AgentRecord, error) {
				return AgentRecord{Name: "coder", Provider: "fake", Prompt: "Code."}, nil
			},
			updateAgentFn: func(context.Context, string, contract.UpdateAgentRequest) (AgentRecord, error) {
				return AgentRecord{}, &daemonAPIError{
					statusCode: http.StatusConflict,
					payload:    contract.ErrorPayload{Error: "api: agent definition conflict"},
				}
			},
		})
		exitCode, _, stderr := executeRootCommandWithExit(
			t, deps, "agent", "update", "coder", "--expected-digest", "stale", "-o", "json",
		)
		const wantStderr = "{\"error\":\"api: agent definition conflict\"}\n"
		if exitCode != agentidentity.ExitIdentityInvalid || stderr != wantStderr {
			t.Fatalf("agent update conflict exit/stderr = %d/%q", exitCode, stderr)
		}
	})
}

func TestAgentDefinitionValidationLanguage(t *testing.T) {
	t.Run("Should keep the original agent name and route keys in translated errors", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, badName := normalizePublicAgentName("  Code Review ")
		_, badKey := parseAgentFallbackRoute("fallback_chain[0]", "provider=claude,waiting=value")
		_, badCommand := parseAgentFallbackRoutes("coder", []string{"provider=claude,model=opus,command=REGION=us"})
		for _, tc := range []struct {
			err                 error
			english, portuguese string
		}{
			{badName, "must start with a lowercase letter", "o nome \"Code Review\" deve começar com uma letra minúscula"},
			{badKey, "unknown key", "fallback_chain[0]: chave desconhecida \"waiting\""},
			{
				badCommand,
				"command is missing an executable",
				"fallback_chain[0].command: falta um executável no comando", //nolint:misspell // pt-BR catalog text
			},
			{errAppearanceBackgroundNeedsSymbol, "applies to an icon", "Use também --appearance-icon ou --appearance-emoji"},
		} {
			if tc.err == nil || !strings.Contains(tc.err.Error(), tc.english) {
				t.Fatalf("raw error = %v", tc.err)
			}
			got, ok := renderHumanExecutionError(tc.err)
			if !ok || !strings.Contains(got, tc.portuguese) {
				t.Fatalf("human error = %q, want %q", got, tc.portuguese)
			}
		}
	})
}

func TestAgentMutationLanguage(t *testing.T) {
	t.Run("Should accept a Portuguese confirmation only with a Portuguese deletion prompt", func(t *testing.T) {
		for _, tc := range []struct {
			locale, answer, prompt string
			confirmed              bool
		}{
			{cliPortuguese, "SIM", "Excluir o agente \"waiting\"? [s/N] ", true},
			{cliPortuguese, "y", "Excluir o agente \"waiting\"? [s/N] ", true},
			{cliPortuguese, "", "Excluir o agente \"waiting\"? [s/N] ", false},
			{"en", "s", "Delete agent \"waiting\"? [y/N] ", false},
		} {
			t.Setenv("COMPOZY_LANG", tc.locale)
			cmd := newRootCommand(newWorkspaceTestDeps(t, &stubClient{}))
			var stderr bytes.Buffer
			cmd.SetErr(&stderr)
			cmd.SetIn(strings.NewReader(tc.answer + "\n"))
			err := confirmAgentDelete(cmd, "waiting", false, func(io.Reader) bool { return true })
			if (err == nil) != tc.confirmed || stderr.String() != tc.prompt {
				t.Fatalf("language %q answer %q: prompt %q, error %v", tc.locale, tc.answer, stderr.String(), err)
			}
		}
	})
	t.Run("Should localize a nested prompt error and keep its English cause for structured output", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, &stubClient{}),
			"agent",
			"create",
			"coder",
			"--provider",
			"claude",
		)
		if err == nil || !strings.Contains(err.Error(), "cli: --prompt or --prompt-file is required") {
			t.Fatalf("create error = %v", err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "solicitação de criação do agente: cli: informe --prompt ou --prompt-file") {
			t.Fatalf("human error = %q", got)
		}
	})
}

func TestAgentDeleteCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should decline a TTY prompt without calling the daemon", func(t *testing.T) {
		t.Parallel()

		called := false
		deps := newWorkspaceTestDeps(t, &stubClient{
			deleteAgentFn: func(context.Context, string, string) (contract.DeleteAgentResponse, error) {
				called = true
				return contract.DeleteAgentResponse{}, nil
			},
		})
		deps.inputIsTerminal = func(io.Reader) bool { return true }
		cmd := newRootCommand(deps)
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		cmd.SetOut(&stdout)
		cmd.SetErr(&stderr)
		cmd.SetIn(strings.NewReader("n\n"))
		cmd.SetArgs([]string{"agent", "delete", "coder"})
		err := cmd.ExecuteContext(t.Context())
		if err == nil || !strings.Contains(err.Error(), "declined") || called {
			t.Fatalf("agent delete decline error/called = %v/%t", err, called)
		}
		if !strings.Contains(stderr.String(), `Delete agent "coder"? [y/N]`) {
			t.Fatalf("agent delete prompt = %q", stderr.String())
		}
	})

	t.Run("Should require yes for structured output before calling the daemon", func(t *testing.T) {
		t.Parallel()

		called := false
		deps := newWorkspaceTestDeps(t, &stubClient{
			deleteAgentFn: func(context.Context, string, string) (contract.DeleteAgentResponse, error) {
				called = true
				return contract.DeleteAgentResponse{}, nil
			},
		})
		_, _, err := executeRootCommand(t, deps, "agent", "delete", "coder", "-o", "toon")
		if err == nil || !strings.Contains(err.Error(), "requires --yes") || called {
			t.Fatalf("agent delete structured consent error/called = %v/%t", err, called)
		}
	})

	t.Run("Should emit the unshadowed origin in structured output", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			deleteAgentFn: func(_ context.Context, name string, workspace string) (contract.DeleteAgentResponse, error) {
				if name != "coder" || workspace != "ws-1" {
					t.Fatalf("DeleteAgent() = %q/%q", name, workspace)
				}
				return contract.DeleteAgentResponse{
					Name: name, Origin: contract.AgentOriginWorkspace, UnshadowedOrigin: contract.AgentOriginGlobal,
				}, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t, deps, "agent", "delete", "coder", "--workspace", "ws-1", "--yes", "-o", "json",
		)
		if err != nil || !strings.Contains(stdout, `"unshadowed_origin": "global"`) {
			t.Fatalf("agent delete output/error = %q/%v", stdout, err)
		}
	})
}

func TestAgentDuplicateCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should infer a workspace for workspace scope", func(t *testing.T) {
		t.Parallel()

		var captured contract.DuplicateAgentRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				if ref != "/workspace/project" {
					t.Fatalf("GetWorkspace() ref = %q, want cwd", ref)
				}
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-cwd"}}, nil
			},
			duplicateAgentFn: func(
				_ context.Context,
				_ string,
				request contract.DuplicateAgentRequest,
			) (AgentRecord, error) {
				captured = request
				return AgentRecord{Name: "reviewer"}, nil
			},
		})
		_, _, err := executeRootCommand(
			t, deps, "agent", "duplicate", "coder", "reviewer", "--scope", "workspace",
		)
		if err != nil {
			t.Fatalf("agent duplicate error = %v", err)
		}
		if captured.Workspace != "ws-cwd" {
			t.Fatalf("request.Workspace = %q, want ws-cwd", captured.Workspace)
		}
	})

	t.Run("Should map override flags to one server-side duplicate request", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			duplicateAgentFn: func(_ context.Context, source string, request contract.DuplicateAgentRequest) (AgentRecord, error) {
				if source != "coder" {
					t.Fatalf("DuplicateAgent() source = %q", source)
				}
				if request.Name != "reviewer" ||
					request.Scope != contract.AgentCreateScopeWorkspace ||
					request.Workspace != "ws-1" ||
					request.Overrides == nil ||
					request.Overrides.Model != "new" || request.Overrides.Speed != contract.SpeedFast ||
					len(request.Overrides.ACPOptions) != 2 || request.Overrides.ACPOptions[0].ID != "context" ||
					request.Overrides.ACPOptions[0].ValueID != "1m" || request.Overrides.ACPOptions[1].ID != "thinking" ||
					request.Overrides.ACPOptions[1].BoolValue == nil || !*request.Overrides.ACPOptions[1].BoolValue ||
					request.Overrides.Prompt != "Review." ||
					request.Overrides.Skills == nil ||
					!slices.Equal(request.Overrides.Skills.Disabled, []string{"legacy-review"}) {
					t.Fatalf("DuplicateAgent() = %q/%#v", source, request)
				}
				return AgentRecord{
					Name: "reviewer", Provider: "fake", Model: "new", Prompt: "Review.",
					Origin: contract.AgentOriginWorkspace, WorkspaceID: "ws-1", DefinitionDigest: "copy-digest",
				}, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t, deps, "agent", "duplicate", "coder", "reviewer", "--scope", "workspace",
			"--workspace", "ws-1", "--model", "new", "--prompt", "Review.",
			"--disable-skill", "legacy-review", "--speed", "fast", "--acp-option", "context=1m",
			"--acp-toggle", "thinking=true", "-o", "json",
		)
		if err != nil || !strings.Contains(stdout, `"name": "reviewer"`) {
			t.Fatalf("agent duplicate output/error = %q/%v", stdout, err)
		}
	})

	t.Run("Should render an existing target conflict deterministically", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			duplicateAgentFn: func(context.Context, string, contract.DuplicateAgentRequest) (AgentRecord, error) {
				return AgentRecord{}, &daemonAPIError{
					statusCode: http.StatusConflict,
					payload:    contract.ErrorPayload{Error: "api: agent definition already exists"},
				}
			},
		})
		exitCode, _, stderr := executeRootCommandWithExit(
			t, deps, "agent", "duplicate", "coder", "reviewer", "-o", "json",
		)
		if exitCode != agentidentity.ExitIdentityInvalid || !strings.Contains(stderr, "already exists") {
			t.Fatalf("agent duplicate conflict exit/stderr = %d/%q", exitCode, stderr)
		}
	})
}

func TestAgentWorkspaceFlagRejectsEmptyExplicitValue(t *testing.T) {
	t.Parallel()

	t.Run("Should reject an explicitly blank workspace flag", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{})
		_, _, err := executeRootCommand(t, deps, "agent", "list", "--workspace", " ")
		if err == nil {
			t.Fatal("agent list --workspace blank error = nil, want error")
		}
		if !strings.Contains(err.Error(), "workspace flag cannot be empty") {
			t.Fatalf("agent list --workspace blank error = %v, want workspace flag message", err)
		}
	})
}

func TestAgentDefinitionDaemonErrors(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve a not-found API error and unavailable exit code", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getAgentFn: func(context.Context, string, AgentQuery) (AgentRecord, error) {
				return AgentRecord{}, &daemonAPIError{
					statusCode: http.StatusNotFound,
					payload:    contract.ErrorPayload{Error: `uds: agent "missing" is not available`},
				}
			},
		})
		exitCode, _, stderr := executeRootCommandWithExit(
			t,
			deps,
			"agent",
			"info",
			"missing",
			"-o",
			"json",
		)
		if exitCode != agentidentity.ExitUnavailable {
			t.Fatalf("agent info missing exit code = %d, want %d", exitCode, agentidentity.ExitUnavailable)
		}
		var payload contract.ErrorPayload
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(agent info error) = %v; stderr=%s", err, stderr)
		}
		if !strings.Contains(payload.Error, "missing") {
			t.Fatalf("agent info error payload = %#v, want missing agent", payload)
		}
	})
}

func TestAgentIdentityFlags(t *testing.T) {
	// Invariant: changing avatar modes clears incompatible fields; owner: CLI request construction.
	t.Run("Should switch an existing icon to a valid generated avatar", func(t *testing.T) {
		t.Parallel()
		cmd := newAgentCreateCommand(commandDeps{})
		if err := cmd.ParseFlags([]string{"--appearance-avatar", "generated"}); err != nil {
			t.Fatal(err)
		}
		p := contract.CreateAgentPayload{
			Name:       "triage",
			Appearance: map[string]any{"version": 1, "avatar": "icon", "icon": "compass", "color": "#123456"},
		}
		if err := applyAgentIdentityFlags(cmd, &p, &agentDefinitionFlags{avatar: "generated"}); err != nil {
			t.Fatal(err)
		}
		if p.Appearance["icon"] != nil || p.Appearance["emoji"] != nil || p.Appearance["seed"] != "triage" ||
			p.Appearance["generation"] != 1 {
			t.Fatalf("appearance=%v", p.Appearance)
		}
		overrides, err := duplicateAgentOverridesFromFlags(cmd, "copy", &agentDefinitionFlags{avatar: "generated"})
		if err != nil || overrides.Appearance["seed"] != "copy" {
			t.Fatalf("duplicate=%+v %v", overrides, err)
		}
	})
	t.Run("Should send an icon without its plate and drop the plate choice on a generated face", func(t *testing.T) {
		t.Parallel()
		cmd := newAgentCreateCommand(commandDeps{})
		if err := cmd.ParseFlags(
			[]string{"--appearance-icon", "code-xml", "--appearance-background", "none"},
		); err != nil {
			t.Fatal(err)
		}
		p := contract.CreateAgentPayload{Name: "builder"}
		if err := applyAgentIdentityFlags(
			cmd, &p, &agentDefinitionFlags{icon: "code-xml", background: "none", color: "#7c5cff"},
		); err != nil {
			t.Fatal(err)
		}
		if p.Appearance["avatar"] != "icon" || p.Appearance["background"] != "none" ||
			compozyconfig.ValidateAgentAppearance(p.Appearance) != nil {
			t.Fatalf("appearance=%v", p.Appearance)
		}
		generated := newAgentCreateCommand(commandDeps{})
		if err := generated.ParseFlags([]string{"--appearance-avatar", "generated"}); err != nil {
			t.Fatal(err)
		}
		if err := applyAgentIdentityFlags(generated, &p, &agentDefinitionFlags{avatar: "generated"}); err != nil {
			t.Fatal(err)
		}
		if _, kept := p.Appearance["background"]; kept || compozyconfig.ValidateAgentAppearance(p.Appearance) != nil {
			t.Fatalf("generated appearance=%v", p.Appearance)
		}
	})
	t.Run("Should refuse a lone plate choice that would replace a duplicate's face", func(t *testing.T) {
		t.Parallel()
		cmd := newAgentCreateCommand(commandDeps{})
		if err := cmd.ParseFlags([]string{"--appearance-background", "none"}); err != nil {
			t.Fatal(err)
		}
		overrides, err := duplicateAgentOverridesFromFlags(cmd, "copy", &agentDefinitionFlags{background: "none"})
		if !errors.Is(err, errAppearanceBackgroundNeedsSymbol) || overrides != nil {
			t.Fatalf("duplicate=%+v err=%v", overrides, err)
		}
	})
	t.Parallel()
	t.Run("Should send explicit identity and emoji appearance flags", func(t *testing.T) {
		t.Parallel()
		cmd := newAgentCreateCommand(commandDeps{})
		if err := cmd.ParseFlags(
			[]string{"--display-name", "Triage Lead", "--kind", "always_on", "--appearance-emoji", "🦊"},
		); err != nil {
			t.Fatal(err)
		}
		f := agentDefinitionFlags{displayName: "Triage Lead", kind: "always_on", emoji: "🦊"}
		p := contract.CreateAgentPayload{Name: "triage"}
		if err := applyAgentIdentityFlags(cmd, &p, &f); err != nil {
			t.Fatal(err)
		}
		if p.DisplayName == nil || *p.DisplayName != "Triage Lead" || p.Kind != "always_on" ||
			p.Appearance["avatar"] != "emoji" {
			t.Fatalf("identity flags: %#v", p)
		}
	})
}

func TestAgentInstanceLanguage(t *testing.T) {
	t.Run("Should translate the held item headings and quote external controls", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		text := suspiciousContentText(
			[]contract.SuspiciousContentItem{
				{ID: "held", Source: "mail", Rule: "override", ContentRedacted: "\x1b[2J\ntext"},
			},
		)
		if !strings.Contains(text, "Fonte\tRegra") || !strings.Contains(text, `"\x1b[2J\ntext"`) {
			t.Fatalf("held item = %q", text)
		}
	})

	t.Run("Should localize proposal counts and dates and preserve the source name", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		until := time.Date(2027, 1, 9, 8, 0, 0, 0, time.UTC)
		result := contract.AgentInstanceProposalKindsResponse{Kinds: []agentinstance.ProposalKind{
			{Kind: "source/calendar", Seen: 2000, Picked: 500, PickRate: 0.25, HeldUntil: &until},
		}}
		text := proposalKindsText(result)
		if !strings.Contains(text, "Taxa de seleção") ||
			!strings.Contains(text, "source/calendar\t2.000\t500\t25,0%\t09/01/2027 08:00:00 +00:00") {
			t.Fatalf("proposal kinds = %q", text)
		}
		t.Setenv("COMPOZY_LANG", "en")
		if text = proposalKindsText(
			result,
		); !strings.Contains(
			text,
			"source/calendar\t2000\t500\t25.0%\t2027-01-09T08:00:00Z",
		) {
			t.Fatalf("proposal kinds = %q", text)
		}
	})

	t.Run(
		"Should localize instance state and daily limits without rounding costs or changing data",
		func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			instance := contract.AgentInstancePayload{
				ID: "running", AgentName: "active", State: "paused", Scope: "queued",
				PauseReason: "daily_budget", ChecksEnabled: true,
				DailyBudget: &contract.AgentInstanceDailyBudgetLimits{Tokens: new(int64(2500)), USD: new(1.25)},
				DailyBudgetUsage: &contract.AgentInstanceDailyBudgetUsage{
					Day: "2026-04-03", Tokens: 1, KnownUSD: "0.0000130", HasUnpricedUsage: true,
				},
			}
			text := instanceText(&instance)
			for _, want := range []string{
				"running\tactive\tpausada", "Motivo da pausa: limite diário atingido", "Verificações: ativadas",
				"Orçamento diário: 2.500 tokens / US$ 1,25 estimados", "Hoje (03/04/2026): 1 token / US$ 0,0000130 estimados",
				"parte do uso não tem preço definido",
			} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %q in %q", want, text)
				}
			}
			if got := instanceActionText(&instance, "pause"); got != "Instância active pausada em queued\n" {
				t.Fatalf("pause result = %q", got)
			}
			t.Setenv("COMPOZY_LANG", "en")
			if got := instanceText(
				&instance,
			); !strings.Contains(
				got,
				"Today (2026-04-03): 1 tokens / $0.0000130 estimated USD",
			) {
				t.Fatalf("original budget = %q", got)
			}
		},
	)
}

// sourceScriptProfileReads holds the profile reads that precede a command without a complete agent identity.
var sourceScriptProfileReads = map[string]string{
	"/api/profiles":           `[{"name":"default","state":"active"}]`,
	"/api/profiles/selection": `[]`,
}

func TestAgentInstanceCommands(t *testing.T) {
	t.Parallel()
	const instancePath = "/api/agent-instances/ainst-test"
	for _, tc := range []struct {
		args   string
		method string
		path   string
	}{
		{"agent instance mark-seen triage --global", "POST", instancePath + "/away"},
		{"agent instance budget triage --global --clear", "PATCH", instancePath},
		{"agent instance resume triage --global", "POST", instancePath + "/resume"},
		{"approvals list --agent triage --global", "GET", "/api/tools/approvals"},
	} {
		t.Run("Should preserve the shell caller during lookup and "+tc.args, func(t *testing.T) {
			t.Parallel()
			var listed, requested bool
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					res := httptest.NewRecorder()
					res.Header().Set("Content-Type", "application/json")
					switch req.URL.Path {
					case "/api/sessions/sess-caller":
						if err := json.NewEncoder(res).Encode(contract.SessionResponse{Session: contract.SessionPayload{
							ID:        "sess-caller",
							AgentName: "triage",
							ProfileID: store.DefaultProfileID,
							State:     session.StateActive,
						}}); err != nil {
							t.Error(err)
						}
						return res.Result(), nil
					case "/api/agent-instances":
						listed = true
						res.Body.WriteString(`{"instances":[{"id":"ainst-test","agent_name":"triage"}]}`)
					case tc.path:
						requested = listed && req.Method == tc.method
						res.WriteHeader(http.StatusForbidden)
						res.Body.WriteString(`{"code":"agent_instance_forbidden","error":"forbidden"}`)
					default:
						t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
					}
					if req.Header.Get(agentidentity.HeaderShellSession) != "sess-caller" ||
						req.Header.Get(agentidentity.HeaderSessionID) != "sess-caller" ||
						req.Header.Get(agentidentity.HeaderAgent) != "triage" {
						t.Errorf("missing caller identity on %s", req.URL.Path)
					}
					return res.Result(), nil
				})},
			}
			deps := newWorkspaceTestDeps(t, client)
			env := map[string]string{agentidentity.EnvAgent: "triage", agentidentity.EnvSessionID: "sess-caller"}
			deps.getenv = func(key string) string { return env[key] }
			_, _, err := executeRootCommand(t, deps, strings.Fields(tc.args)...)
			apiErr, ok := errors.AsType[*daemonAPIError](err)
			if !requested || !ok || apiErr.errorPayload().Code != "agent_instance_forbidden" {
				t.Fatalf("lookup=%t request=%t error=%v", listed, requested, err)
			}
		})
	}

	// A check-in source script has only the variables that scriptEnv sets. It must send the shell marker and no
	// partial identity, so the daemon lets it read and refuses its changes.
	for _, tc := range []struct {
		args   string
		method string
		path   string
	}{
		{"agent instance list --agent triage --all-workspaces -o json", "GET", "/api/agent-instances"},
		{"agent instance resume triage --global", "POST", instancePath + "/resume"},
	} {
		t.Run("Should send only the shell marker from a source script for "+tc.args, func(t *testing.T) {
			t.Parallel()
			var requested bool
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					res := httptest.NewRecorder()
					res.Header().Set("Content-Type", "application/json")
					if profiles, ok := sourceScriptProfileReads[req.URL.Path]; ok {
						// bytes.Buffer.WriteString always returns a nil error.
						res.Body.WriteString(profiles)
						return res.Result(), nil
					}
					if req.Header.Get(agentidentity.HeaderShellSession) != "triage" ||
						req.Header.Get(agentidentity.HeaderSessionID) != "" ||
						req.Header.Get(agentidentity.HeaderAgent) != "" {
						t.Errorf("source script headers on %s: %v", req.URL.Path, req.Header)
					}
					switch {
					case req.Method == http.MethodGet && req.URL.Path == "/api/agent-instances":
						requested = requested || tc.method == http.MethodGet
						// bytes.Buffer.WriteString always returns a nil error.
						res.Body.WriteString(`{"instances":[{"id":"ainst-test","agent_name":"triage"}]}`)
					case req.Method == tc.method && req.URL.Path == tc.path:
						requested = true
						res.WriteHeader(http.StatusForbidden)
						// bytes.Buffer.WriteString always returns a nil error.
						res.Body.WriteString(
							`{"code":"person_only","error":"Use an active agent session or an operator terminal."}`,
						)
					default:
						t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
					}
					return res.Result(), nil
				})},
			}
			deps := newWorkspaceTestDeps(t, client)
			env := map[string]string{agentidentity.EnvAgent: "triage", "COMPOZY_SOURCE_ID": "src-mail"}
			deps.getenv = func(key string) string { return env[key] }
			out, _, err := executeRootCommand(t, deps, strings.Fields(tc.args)...)
			if !requested {
				t.Fatalf("request not sent: %v", err)
			}
			if tc.method == http.MethodGet {
				if err != nil || !strings.Contains(out, `"ainst-test"`) {
					t.Fatalf("read = %q, %v", out, err)
				}
				return
			}
			apiErr, ok := errors.AsType[*daemonAPIError](err)
			if !ok || apiErr.errorPayload().Code != "person_only" {
				t.Fatalf("change error = %v", err)
			}
		})
	}

	t.Run("Should send a session ID without an agent name as an identity", func(t *testing.T) {
		t.Parallel()
		var sent atomic.Bool
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				res := httptest.NewRecorder()
				res.Header().Set("Content-Type", "application/json")
				if profiles, ok := sourceScriptProfileReads[req.URL.Path]; ok {
					// bytes.Buffer.WriteString always returns a nil error.
					res.Body.WriteString(profiles)
					return res.Result(), nil
				}
				sent.Store(req.URL.Path == "/api/agent-instances" &&
					req.Header.Get(agentidentity.HeaderSessionID) == "sess-ended" &&
					req.Header.Get(agentidentity.HeaderShellSession) == "sess-ended")
				res.WriteHeader(http.StatusUnauthorized)
				// bytes.Buffer.WriteString always returns a nil error.
				res.Body.WriteString(`{"code":"identity_required","error":"COMPOZY_AGENT is required"}`)
				return res.Result(), nil
			})},
		}
		deps := newWorkspaceTestDeps(t, client)
		env := map[string]string{agentidentity.EnvSessionID: "sess-ended"}
		deps.getenv = func(key string) string { return env[key] }
		_, _, err := executeRootCommand(t, deps, strings.Fields("agent instance list --all-workspaces -o json")...)
		apiErr, ok := errors.AsType[*daemonAPIError](err)
		if !sent.Load() || !ok || apiErr.errorPayload().Code != "identity_required" {
			t.Fatalf("sent=%t error=%v", sent.Load(), err)
		}
	})

	// N1. An older daemon silently discards request_id on POST.
	t.Run("Should refuse a keyed addition before an older daemon can create it", func(t *testing.T) {
		t.Parallel()
		var reads, posts atomic.Int32
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				res := httptest.NewRecorder()
				res.Header().Set("Content-Type", "application/json")
				switch req.Method + " " + req.URL.Path {
				case "GET /api/profiles":
					res.Body.WriteString(`[{"name":"default","state":"active"}]`)
				case "GET /api/agent-instances/ainst-test":
					res.Body.WriteString(`{"instance":{"id":"ainst-test","scope":"Global"}}`)
				case "GET /api/status/identity":
					reads.Add(1)
					res.Body.WriteString(`{"capabilities":["credentials.v1","session_rows.v1","tool_details.v1"]}`)
				case "POST /api/agent-instances/ainst-test/follow-ups":
					posts.Add(1)
					res.Body.WriteString(`{"follow_up":{"id":"fup_12","state":"open"}}`)
				default:
					t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
				}
				return res.Result(), nil
			})},
		}
		args := []string{"agent", "instance", "follow-ups", "add", "ainst-test", "--global", "--title", "Budget"}
		deps := newWorkspaceTestDeps(t, client)
		_, _, err := executeRootCommand(t, deps, append(args, "--request-id", "retry-1")...)
		assertErrorContains(t, err, "--request-id")
		if reads.Load() != 1 || posts.Load() != 0 {
			t.Fatalf("keyed add: reads=%d posts=%d", reads.Load(), posts.Load())
		}
		_, _, err = executeRootCommand(t, deps, args...)
		if err != nil || reads.Load() != 1 || posts.Load() != 1 {
			t.Fatalf("unkeyed add: reads=%d posts=%d error=%v", reads.Load(), posts.Load(), err)
		}
	})

	// N2. A successful PATCH can contain an unchanged expectation.
	t.Run("Should send only the requested follow-up changes", func(t *testing.T) {
		t.Parallel()
		due := time.Date(2027, time.January, 6, 0, 0, 0, 0, time.Local).Format(time.RFC3339)
		zone := time.Local.String()
		changeBoth := []string{"--due", "2027-01-06", "--expects", "approval"}
		both := map[string]any{"due_at": due, "due_date_only": true, "timezone": zone, "expects": "approval"}
		const saved = `"due_at":"2027-01-06T15:00:00Z","due_date_only":true,"timezone":"Asia/Tokyo"`
		for _, tc := range []struct {
			name      string
			flags     []string
			want      map[string]any
			response  string
			wantError string
		}{
			{"expectation only", []string{"--expects", "approval"}, map[string]any{"expects": "approval"},
				`{"expects":"approval"}`, ""},
			{"date only", []string{"--due", "2027-01-06"}, map[string]any{
				"due_at": due, "due_date_only": true, "timezone": zone,
			}, `{}`, ""},
			{"both", changeBoth, both, `{"expects":"approval"}`, ""},
			{"missing expectation", changeBoth, both, `{` + saved + `}`, "2027-01-07"},
			{"different expectation", changeBoth, both, `{"expects":"reply",` + saved + `}`, "2027-01-07"},
			{"no deadline", []string{"--expects", "approval"}, map[string]any{"expects": "approval"}, `{}`, "approval"},
			{"empty expectation", []string{"--due", "2027-01-06", "--expects", " "}, nil, "", ""},
			{"no change", nil, nil, "", ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				var patches atomic.Int32
				client := &daemonClient{
					target: LocalClientTarget("/tmp/compozy.sock"),
					httpClient: &http.Client{
						Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
							res := httptest.NewRecorder()
							res.Header().Set("Content-Type", "application/json")
							switch req.URL.Path {
							case "/api/profiles":
								res.Body.WriteString(`[{"name":"default","state":"active"}]`)
							case "/api/agent-instances/@owner/follow-ups/fup_12":
								patches.Add(1)
								var got map[string]any
								err := json.NewDecoder(req.Body).Decode(&got)
								if req.Method != http.MethodPatch || err != nil || !reflect.DeepEqual(got, tc.want) {
									t.Errorf("%s %v, want PATCH %v, decode error %v", req.Method, got, tc.want, err)
								}
								res.Body.WriteString(`{"follow_up":` + tc.response + `}`)
							default:
								t.Errorf("unexpected request: %s", req.URL.Path)
							}
							return res.Result(), nil
						}),
					},
				}
				args := []string{"agent", "instance", "follow-ups", "reschedule", "fup_12", "--json"}
				out, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), append(args, tc.flags...)...)
				switch {
				case tc.want == nil:
					if err == nil || patches.Load() != 0 {
						t.Fatalf("empty change: patches=%d error=%v", patches.Load(), err)
					}
				case tc.wantError != "":
					assertErrorContains(t, err, tc.wantError)
					assertErrorContains(t, err, "approval")
					if patches.Load() != 1 || out != "" {
						t.Fatalf("unconfirmed change: patches=%d output=%q", patches.Load(), out)
					}
				case err != nil || patches.Load() != 1:
					t.Fatalf("reschedule: patches=%d error=%v", patches.Load(), err)
				}
			})
		}
	})

	t.Run("Should send the item ID and a local snooze date without looking through instances", func(t *testing.T) {
		t.Parallel()
		var changed atomic.Bool
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				res := httptest.NewRecorder()
				res.Header().Set("Content-Type", "application/json")
				switch req.URL.Path {
				case "/api/profiles":
					res.Body.WriteString(`[{"name":"default","state":"active"}]`)
				case "/api/agent-instances/@owner/follow-ups/fup_12":
					var input contract.UpdateFollowUpRequest
					if err := json.NewDecoder(req.Body).
						Decode(&input); err != nil || req.Method != http.MethodPatch || input.State != "snoozed" || input.SnoozedUntil == nil ||
						input.SnoozedUntil.Local().Format(time.DateOnly) != "2027-01-06" {
						t.Errorf("snooze: %+v %v", input, err)
					}
					changed.Store(true)
					res.Body.WriteString(`{"follow_up":{"id":"fup_12","state":"snoozed"}}`)
				default:
					t.Errorf("unexpected request: %s", req.URL.Path)
				}
				return res.Result(), nil
			})},
		}
		out, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"agent",
			"instance",
			"follow-ups",
			"snooze",
			"fup_12",
			"--until",
			"2027-01-06",
			"--json",
		)
		if err != nil || !changed.Load() || !strings.Contains(out, "snoozed") {
			t.Fatalf("snooze: %s %v", out, err)
		}
	})
	for _, tc := range []struct {
		flag string
		sent bool
	}{
		{"--sent", true},
		{"--not-sent", false},
	} {
		t.Run("Should resolve by operation ID without an instance lookup for "+tc.flag, func(t *testing.T) {
			t.Parallel()
			var resolutions atomic.Int32
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					res := httptest.NewRecorder()
					res.Header().Set("Content-Type", "application/json")
					switch r.URL.Path {
					case "/api/profiles":
						res.Body.WriteString(`[{"name":"default","state":"active"}]`)
					case "/api/agent-instances/@operation/operations/op_9/resolve":
						resolutions.Add(1)
						var decision contract.ResolveOperationRequest
						err := json.NewDecoder(r.Body).Decode(&decision)
						if err != nil || decision.Sent == nil || *decision.Sent != tc.sent ||
							r.Method != http.MethodPost {
							t.Errorf("operation decision %+v method=%s err=%v", decision, r.Method, err)
						}
						res.Body.WriteString(`{"id":"op_9","state":"resolved"}`)
					default:
						t.Errorf("unexpected request: %s", r.URL)
					}
					return res.Result(), nil
				})},
			}
			out, _, err := executeRootCommand(
				t, newWorkspaceTestDeps(t, client), "agent", "instance", "operations", "resolve", "op_9", tc.flag,
			)
			if err != nil || out != "op_9\tresolved\n" || resolutions.Load() != 1 {
				t.Fatalf("output=%q resolutions=%d err=%v", out, resolutions.Load(), err)
			}
		})
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"create", []string{"create", "triage"}, "Triage Lead is always-on in Global\nMain session: sess-main\n"},
		{"adopt", []string{"adopt", "triage", "--session", "sess-main"}, "Triage Lead is always-on in Global\nMain session: sess-main\n"},
		{"Should page linked Goals", []string{"goals", "ainst-test", "--limit", "10", "--offset", "20", "--json"},
			"{\"goals\":[],\"next_offset\":null}\n"},
		{"operations", []string{"operations", "ainst-test", "--state", "uncertain"}, "No external actions.\n"},
		{"decisions", []string{"decisions", "ainst-test", "--since", "24h"}, "No action decisions.\n"},
		{"add rule", []string{"always-ask", "add", "ainst-test", "command:git push"}, "command:git push\n"},
		{"remove rule", []string{"always-ask", "remove", "ainst-test", "command:git push", "--json"}, "{\"subjects\":[]}\n"},
		{"follow-ups", []string{"follow-ups", "list", "triage", "--global"}, "ID\tDue\tType\tTitle\tState\nfup_1\t\treply\tContract\topen, last check failed: login\n"},
		{"add approval", []string{"follow-ups", "add", "ainst-test", "--title", "Budget", "--expects", "approval",
			"--kind", "reply", "--owner", "third_party", "--person", "Ana", "--subject", "Budget",
			"--source-account", "work", "--source-tool", "read", "--source-ref", "t", "--request-id", "retry-1"},
			"ID\tDue\tType\tTitle\tState\nfup_3\t\tapproval\tBudget\topen, Ana wrote \"Recebi\" (unclear)\n"},
		{"add follow-up", []string{"follow-ups", "add", "ainst-test", "--title", "Call the bank", "--due", "2027-01-05T10:00"}, "ID\tDue\tType\tTitle\tState\nfup_2\t\tcommitment\tCall the bank\topen\n"},
		{"automatic memory", []string{"auto-memory", "off", "ainst-test"}, "Automatic memory is off for triage.\n"},
		{"held content", []string{"suspicious-content", "ainst-test"}, "ID\tSource\tRule\tRedacted text\nheld-1\t\"mail\"\t\"override\"\t\"note\\nline\"\n"},
		{"release content", []string{"suspicious-content", "release", "ainst-test", "held-1"}, "Item released for the next check-in.\n"},
		{"dismiss content", []string{"suspicious-content", "dismiss", "ainst-test", "held-1"}, "Item discarded.\n"},
		{"proposal kinds", []string{"proposal-kinds", "triage", "--global"}, "Kind\tSeen\tPicked\tPick rate\tHeld until\tReleased at\tIgnored\tReason\nsource/calendar\t4\t1\t25.0%\t2027-01-09T08:00:00Z\t\t2\tignored\nNotices today: 4 of 6\n"},
		{"release proposal kind", []string{"proposal-kinds", "release", "ainst-test", "source/calendar", "--json"}, "{\"notices_today\":4,\"notices_per_day\":6,\"kinds\":[]}\n"},
		{"pick", []string{"pick", "ainst-test", "report-test", "1", "--global"}, "Picked proposal 1 (queued)\n"},
		{"dismiss", []string{"dismiss", "triage", "report-test", "2"}, "Proposal 2 dismissed\n"},
		{"snooze", []string{"snooze", "ainst-test", "report-test", "2", "--workspace", "work", "--until", "2027-01-09T08:00:00Z"}, "Proposal 2 snoozed until 2027-01-09T08:00:00Z\n"},
		{"unsnooze", []string{"unsnooze", "ainst-test", "report-test", "2", "--json"}, "{\"cleared\":true}\n"},
		{"pause", []string{"pause", "ainst-test"}, "Triage Lead paused in Global\n"},
		{"resume", []string{"resume", "ainst-test"}, "Triage Lead resumed in Global\n"},
		{"archive", []string{"archive", "ainst-test"}, "Triage Lead archived in Global. Its sessions stay in history.\n"},
		{"unarchive by ID", []string{"unarchive", "ainst-test", "--global"}, "Triage Lead restored in Global\n"},
		{"unarchive by name", []string{"unarchive", "triage", "--global"}, "Triage Lead restored in Global\n"},
		{"checks off", []string{"checks", "off", "ainst-test"}, "Checks off for Triage Lead in Global\n"},
		{"ensure-main", []string{"ensure-main", "ainst-test"}, "Main session: sess-main\n"},
		{"clear-main", []string{"clear-main", "ainst-test"}, "Triage Lead main session cleared in Global. " +
			"Queued inputs and memory are kept.\nMain session: sess-main\n"},
		{"show", []string{"show", "ainst-test", "--all-profiles"}, "ainst-test\ttriage\tactive\nProfile: work\nMain session: sess-main\n" +
			"Pause reason: \nUnattended turns: 0/0\nHeld wakes: 0\nChecks: off\nSkill auto-approve: off\n"},
		{
			"authorization-filtered peer list",
			[]string{"list", "--peers", "--all-workspaces", "--profile", "default"},
			"Access restrictions hid every peer candidate.\n",
		},
		{"reported check", []string{"check", "ainst-test"}, "Check finished: 1 proposal delivered\n"},
	} {
		t.Run("Should render the approved "+tc.name+" result", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				body := `{"instance":{"id":"ainst-test","agent_name":"triage","label":"Triage Lead","scope":"Global","state":"active","main_session_id":"sess-main","profile_id":"profile-work","profile_name":"work"}}`
				switch r.URL.Path {
				case "/api/profiles":
					body = `[{"name":"default","state":"active"}]`
				case "/api/status/identity":
					if tc.name != "add approval" || r.Method != http.MethodGet {
						t.Errorf("unexpected identity request for %s: %s", tc.name, r.Method)
					}
					body = `{"capabilities":["follow_up_request_id.v1"]}`
				case "/api/workspaces/work":
					body = `{"workspace":{"id":"ws-work","name":"work"}}`
				case "/api/agent-instances",
					"/api/agent-instances/adopt",
					"/api/agent-instances/ainst-test/pause",
					"/api/agent-instances/ainst-test/resume",
					"/api/agent-instances/ainst-test/unarchive",
					"/api/agent-instances/ainst-test/ensure-main":
					switch {
					case (tc.name == "dismiss" || tc.name == "proposal kinds" || tc.name == "follow-ups") && r.URL.Path == "/api/agent-instances" && r.Method == http.MethodGet:
						if r.URL.Query().Get("workspace") != "@user" || r.URL.Query().Get("agent") != "triage" {
							t.Errorf("dismiss scope=%s", r.URL.RawQuery)
						}
						body = `{"instances":[{"id":"ainst-test","agent_name":"triage"}]}`
					case r.URL.Path == "/api/agent-instances" && r.Method == http.MethodGet &&
						r.URL.Query().Get("state") == "archived":
						if r.URL.Query().Get("workspace") != "@user" || r.URL.Query().Get("agent") != "triage" {
							t.Errorf("unexpected archive scope: %s", r.URL.RawQuery)
						}
						body = `{"instances":[{"id":"ainst-test","agent_name":"triage"}]}`
					case r.URL.Path == "/api/agent-instances" &&
						r.Method == http.MethodGet &&
						r.URL.Query().Get("peers") == "true":
						if query := r.URL.Query(); query.Get("all_workspaces") != "true" ||
							query.Get("profile") != "default" || query.Get("all_profiles") == "true" ||
							query.Get("workspace") != "" {
							t.Errorf("unexpected peer list scope: %s", r.URL.RawQuery)
						}
						body = `{"instances":[],"peers_note":"Access restrictions hid every peer candidate."}`
					case r.Method != http.MethodPost:
						t.Errorf("unexpected method %s", r.Method)
					}
				case "/api/agent-instances/ainst-test":
					if tc.name == "snooze" {
						body = `{"instance":{"id":"ainst-test","agent_name":"triage","workspace_id":"ws-work"}}`
					}
					if r.Method == http.MethodDelete {
						w.WriteHeader(204)
						return
					}
					if wantAll := slices.Contains(tc.args, "--all-profiles"); r.Method == http.MethodGet &&
						(r.URL.Query().Get("all_profiles") == "true") != wantAll {
						t.Errorf("all_profiles query = %q, want selector %v", r.URL.RawQuery, wantAll)
					}
					if r.Method != http.MethodGet && r.Method != http.MethodPatch {
						t.Errorf("unexpected method %s", r.Method)
					}
				case "/api/workspaces/@user/sessions/sess-main/clear":
					if r.Method != http.MethodPost || tc.name != "clear-main" {
						t.Errorf("unexpected session clear: %s for %s", r.Method, tc.name)
					}
					body = `{"session":{"id":"sess-main"}}`
				case "/api/agent-instances/ainst-test/check":
					body = `{"occurrence_id":"occ-test"}`
				case "/api/agent-instances/ainst-test/occurrences/occ-test":
					body = `{"state":"finished","result":"reported","reason":"reported","report_id":"report-test"}`
				case "/api/agent-instances/ainst-test/goals":
					if r.Method != http.MethodGet || r.URL.Query().Get("limit") != "10" ||
						r.URL.Query().Get("offset") != "20" {
						t.Errorf("wrong Goals query: %s", r.URL)
					}
					body = `{"goals":[],"next_offset":null}`
				case "/api/agent-instances/ainst-test/operations":
					if r.Method != http.MethodGet || r.URL.Query().Get("state") != "uncertain" {
						t.Errorf("wrong operations query: %s", r.URL)
					}
					body = `{"operations":[]}`
				case "/api/agent-instances/ainst-test/decisions":
					if r.Method != http.MethodGet || r.URL.Query().Get("since") == "" {
						t.Errorf("missing since on %s", r.URL)
					}
					body = `{"decisions":[],"next_cursor":""}`
				case "/api/agent-instances/ainst-test/always-ask":
					var rule contract.AgentInstanceAlwaysAskRequest
					if err := json.NewDecoder(r.Body).Decode(&rule); err != nil || rule.Subject != "command:git push" {
						t.Errorf("rule: %+v, %v", rule, err)
					}
					switch {
					case tc.name == "add rule" && r.Method == http.MethodPut:
						body = `{"subjects":["command:git push"]}`
					case tc.name == "remove rule" && r.Method == http.MethodDelete:
						body = `{"subjects":[]}`
					default:
						t.Errorf("unexpected rule change: %s", r.Method)
					}
				case "/api/agent-instances/ainst-test/follow-ups":
					switch r.Method {
					case http.MethodGet:
						body = `{"follow_ups":[{"id":"fup_1","kind":"reply","title":"Contract","state":"open","last_check_error":"login"}]}`
					case http.MethodPost:
						var input contract.AddFollowUpRequest
						if tc.name == "add approval" {
							if err := json.NewDecoder(r.Body).
								Decode(&input); err != nil || input.Expects != "approval" ||
								input.Person != "Ana" || input.Subject != "Budget" || input.Kind != "reply" ||
								input.Owner != "third_party" || input.SourceAccount != "work" ||
								input.SourceTool != "read" ||
								input.SourceRef != "t" || input.RequestID != "retry-1" {
								t.Errorf("approval: %+v %v", input, err)
							}
							body = `{"follow_up":{"id":"fup_3","kind":"reply","expects":"approval","person":"Ana",` +
								`"title":"Budget","state":"open","answer_message_id":"m","answer_text":"Recebi","answer_verdict":"unclear"}}`
							break
						}
						if err := json.NewDecoder(r.Body).
							Decode(&input); err != nil || input.Title != "Call the bank" || input.DueAt == nil ||
							input.DueAt.Local().Hour() != 10 {
							t.Errorf("follow-up request: %+v %v", input, err)
						}
						body = `{"follow_up":{"id":"fup_2","kind":"commitment","title":"Call the bank","state":"open"}}`
					default:
						t.Errorf("unexpected follow-up method %s", r.Method)
					}
				case "/api/agent-instances/ainst-test/suspicious-content":
					if r.Method != http.MethodGet {
						t.Errorf("list held items: %s", r.Method)
					}
					body = `{"items":[{"id":"held-1","source":"mail","rule":"override","content_redacted":"note\nline"}]}`
				case "/api/agent-instances/ainst-test/suspicious-content/held-1/release":
					var request contract.SuspiciousContentReleaseRequest
					if err := json.NewDecoder(r.Body).
						Decode(&request); err != nil || r.Method != http.MethodPost ||
						request.Decision != tc.args[1] {
						t.Errorf("held content decision = %+v, error = %v", request, err)
					}
					body = `{"item":{"state":"released"}}`
					if request.Decision == "dismiss" {
						body = `{"item":{"state":"dismissed"}}`
					}
				case "/api/agent-instances/ainst-test/proposal-kinds":
					if r.Method != http.MethodGet {
						t.Errorf("proposal kinds method = %s", r.Method)
					}
					body = `{"notices_today":4,"notices_per_day":6,"kinds":[{"kind":"source/calendar","ignored":2,"hold_reason":"ignored","seen":4,"picked":1,"pick_rate":0.25,"held_until":"2027-01-09T08:00:00Z"}]}`
				case "/api/agent-instances/ainst-test/proposal-kinds/source/calendar/release":
					if r.Method != http.MethodPost ||
						r.URL.EscapedPath() != "/api/agent-instances/ainst-test/proposal-kinds/source%2Fcalendar/release" {
						t.Errorf("release = %s %s", r.Method, r.URL.EscapedPath())
					}
					body = `{"notices_today":4,"notices_per_day":6,"kinds":[]}`
				case "/api/agent-instances/ainst-test/reports/report-test/dismiss",
					"/api/agent-instances/ainst-test/reports/report-test/snooze",
					"/api/agent-instances/ainst-test/reports/report-test/unsnooze":
					var request contract.AgentInstanceSnoozeRequest
					if err := json.NewDecoder(r.Body).
						Decode(&request); err != nil || request.Proposal == nil || *request.Proposal != 1 || r.Method != "POST" ||
						!strings.HasSuffix(r.URL.Path, "/"+tc.name) {
						t.Errorf("%s request=%+v err=%v", r.URL.Path, request, err)
					}
					switch tc.name {
					case "snooze":
						if request.Until != "2027-01-09T08:00:00Z" {
							t.Errorf("until=%s", request.Until)
						}
						body = `{"disposition":{"state":"snoozed","snoozed_until":"2027-01-09T08:00:00Z"}}`
					case "dismiss":
						body = `{"disposition":{"state":"dismissed"}}`
					case "unsnooze":
						body = `{"cleared":true}`
					}
				case "/api/agent-instances/ainst-test/reports/report-test/pick":
					var request contract.AgentInstancePickRequest
					if err := json.NewDecoder(r.Body).
						Decode(&request); err != nil || request.Proposal == nil || *request.Proposal != 0 ||
						r.Method != "POST" {
						t.Errorf("pick request=%+v method=%s err=%v", request, r.Method, err)
					}
					body = `{"pick":{"report_id":"report-test","proposal_index":0,"actor":"operator","state":"queued"}}`
				case "/api/agent-instances/ainst-test/reports":
					body = `{"reports":[{"id":"report-test","kind":"proposal","state":"delivered","proposals":[{"title":"Review","body":"Review work"}]}]}`
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(404)
					return
				}
				if _, err := io.WriteString(w, body); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			target, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
					return server.Client().Transport.RoundTrip(r)
				})},
			}
			args := append([]string{"agent", "instance"}, tc.args...)
			if !slices.Contains(tc.args, "--all-workspaces") && !slices.Contains(tc.args, "--workspace") &&
				!slices.Contains(tc.args, "--global") {
				args = append(args, "--global")
			}
			stdout, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
			if err != nil || stdout != tc.want {
				t.Fatalf("output=%q err=%v, want %q", stdout, err, tc.want)
			}
		})
	}

	for _, tc := range []struct {
		verb, code string
		status     int
	}{
		{"dismiss", "proposal_disposition_operator_only", 403},
		{"unsnooze", "report_not_found", 404},
		{"dismiss", "proposal_already_picked", 409},
		{"snooze", "invalid_snooze_time", 422},
	} {
		t.Run("Should return exit one and the daemon code for "+tc.code, func(t *testing.T) {
			t.Parallel()
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					res := httptest.NewRecorder()
					res.Header().Set("Content-Type", "application/json")
					body := `{"instance":{"id":"ainst-test"}}`
					if req.URL.Path == "/api/profiles" {
						body = `[{"name":"default","state":"active"}]`
					} else if req.Method == http.MethodPost {
						res.WriteHeader(tc.status)
						body = `{"code":"` + tc.code + `","error":"invalid proposal"}`
					}
					if _, err := res.WriteString(body); err != nil {
						return nil, err
					}
					return res.Result(), nil
				})},
			}
			args := []string{"agent", "instance", tc.verb, "ainst-test", "report", "1", "--global", "--json"}
			if tc.verb == "snooze" {
				args = append(args, "--until", "2020-01-01T00:00:00Z")
			}
			exit, stdout, stderr := executeRootCommandWithExit(t, newWorkspaceTestDeps(t, client), args...)
			var failure contract.ErrorPayload
			if err := json.Unmarshal(
				[]byte(stderr),
				&failure,
			); err != nil || exit != 1 || stdout != "" ||
				failure.Code != tc.code {
				t.Fatalf("exit=%d stdout=%q stderr=%q err=%v", exit, stdout, stderr, err)
			}
		})
	}

	for _, verb := range []string{"dismiss", "snooze", "unsnooze"} {
		t.Run("Should refuse "+verb+" from an agent before client creation", func(t *testing.T) {
			t.Parallel()
			deps := newWorkspaceTestDeps(t, nil)
			deps.getenv = func(key string) string {
				if key == agentidentity.EnvSessionID {
					return "session"
				}
				return ""
			}
			deps.newClient = func(ClientTarget) (DaemonClient, error) {
				t.Error("unexpected client")
				return nil, errors.New("unexpected client")
			}
			_, _, err := executeRootCommand(t, deps, "agent", "instance", verb, "ainst-test", "report", "1", "--global")
			if err == nil || !strings.Contains(err.Error(), "proposal_disposition_operator_only") {
				t.Fatalf("operator guard: %v", err)
			}
		})
	}
	for _, tc := range []struct {
		name string
		args []string
		code string
	}{
		{"zero", []string{"dismiss", "ainst-test", "report", "0"}, "proposal_out_of_range"},
		{"missing time", []string{"snooze", "ainst-test", "report", "1"}, "invalid_snooze_time"},
		{"invalid time", []string{"snooze", "ainst-test", "report", "1", "--until", "tomorrow"}, "invalid_snooze_time"},
	} {
		t.Run("Should reject invalid proposal input "+tc.name, func(t *testing.T) {
			t.Parallel()
			args := append([]string{"agent", "instance"}, tc.args...)
			_, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, nil), args...)
			if err == nil || !strings.Contains(err.Error(), tc.code) {
				t.Fatalf("expected %s, got %v", tc.code, err)
			}
		})
	}
	t.Run("Should refuse a proposal release from an agent before client creation", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, nil)
		deps.getenv = func(key string) string {
			if key == agentidentity.EnvAgent {
				return "coder"
			}
			return ""
		}
		deps.newClient = func(ClientTarget) (DaemonClient, error) {
			t.Error("release reached the client")
			return nil, errors.New("unexpected client")
		}
		_, _, err := executeRootCommand(
			t,
			deps,
			"agent",
			"instance",
			"proposal-kinds",
			"release",
			"ainst-test",
			"source/calendar",
			"--global",
		)
		if err == nil || !strings.Contains(err.Error(), "proposal_disposition_operator_only") {
			t.Fatalf("release error = %v", err)
		}
	})
	t.Run("Should refuse held content changes from agent sessions before contacting the daemon", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, nil)
		deps.getenv = func(key string) string {
			if key == agentidentity.EnvSessionID {
				return "caller"
			}
			return ""
		}
		deps.newClient = func(ClientTarget) (DaemonClient, error) { t.Fatal("unexpected client"); return nil, nil }
		for _, decision := range []string{"release", "dismiss"} {
			_, _, err := executeRootCommand(
				t,
				deps,
				"agent",
				"instance",
				"suspicious-content",
				decision,
				"ainst-test",
				"held-1",
			)
			if err == nil || !strings.Contains(err.Error(), "person_only") {
				t.Fatalf("%s: %v", decision, err)
			}
		}
	})
	t.Run("Should refuse a pick from an agent session before calling the daemon", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, nil)
		deps.newClient = func(ClientTarget) (DaemonClient, error) {
			t.Error("agent pick reached the daemon client")
			return nil, errors.New("unexpected client")
		}
		deps.getenv = func(key string) string {
			if key == agentidentity.EnvSessionID {
				return "sess-agent"
			}
			return ""
		}
		_, _, err := executeRootCommand(
			t,
			deps,
			"agent", "instance", "pick", "ainst-test", "report-test", "1", "--global",
		)
		if err == nil || !strings.Contains(err.Error(), "proposal_pick_operator_only") {
			t.Fatalf("agent pick err=%v", err)
		}
	})

	t.Run("Should refuse clear-main from an agent session before calling the daemon", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, nil)
		deps.newClient = func(ClientTarget) (DaemonClient, error) {
			t.Error("agent clear-main reached the daemon client")
			return nil, errors.New("unexpected client")
		}
		deps.getenv = func(key string) string {
			if key == agentidentity.EnvSessionID {
				return "sess-agent"
			}
			return ""
		}
		_, _, err := executeRootCommand(t, deps, "agent", "instance", "clear-main", "ainst-test", "--global")
		if err == nil || !strings.Contains(err.Error(), "clear_main_operator_only") {
			t.Fatalf("agent clear-main err=%v", err)
		}
	})

	for _, tc := range []struct {
		status string
		exit   int
	}{
		{"ok", 0}, {"skipped", 0}, {"failed", 1}, {"incomplete_read", 1}, {"no-wait", 0}, {"conflict", 2},
	} {
		t.Run("Should poll a read preview and exit for "+tc.status+" [IT-003]", func(t *testing.T) {
			t.Parallel()
			var polls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				var body string
				switch r.URL.Path {
				case "/api/agent-instances":
					body = `{"instances":[{"id":"ainst-test"}]}`
				case "/api/agent-instances/ainst-test/check":
					var req contract.AgentInstanceCheckRequest
					if err := json.NewDecoder(r.Body).
						Decode(&req); err != nil || req.Mode != "read_preview" || req.Instruction == nil ||
						*req.Instruction != "Verify A" || len(req.RequiredReads) != 1 ||
						req.RequiredReads[0].ExpectedArgs["threadId"] != "A" {
						t.Errorf("preview request %+v: %v", req, err)
					}
					w.WriteHeader(http.StatusAccepted)
					body = `{"preview":true,"state":"running","occurrence_id":"occ-test"}`
				case "/api/agent-instances/ainst-test/occurrences/occ-test":
					polls.Add(1)
					body = `{"preview":true,"state":"finished","read_status":"` + tc.status + `"}`
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(404)
				}
				if _, err := io.WriteString(w, body); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			target, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
					return server.Client().Transport.RoundTrip(r)
				})},
			}
			args := []string{
				"agent",
				"instance",
				"check",
				"ainst-test",
				"--global",
				"--json",
				"--read-preview",
				"--instruction",
				"Verify A",
				"--require-read",
				"id=thread,tool=mcp__fixture__read,arg:threadId=A,complete=true",
			}
			switch tc.status {
			case "no-wait":
				args = append(args, "--no-wait")
			case "conflict":
				args = append(args, "--dry-run")
			}
			stdout, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
			if tc.exit == 0 && err != nil {
				t.Fatal(err)
			}
			if tc.exit > 0 {
				exit, ok := errors.AsType[*commandExitError](err)
				if !ok || exit.cliExitCode() != tc.exit {
					t.Fatalf("exit error %v", err)
				}
				if tc.exit == 2 {
					return
				}
			}
			if tc.status == "no-wait" {
				var start contract.AgentInstanceCheckResponse
				decodeJSONOutput(t, stdout, &start)
				if polls.Load() != 0 || !start.Preview || start.State != "running" || start.OccurrenceID != "occ-test" {
					t.Fatalf("start %+v", start)
				}
				return
			}
			var row contract.AgentInstanceOccurrenceResponse
			decodeJSONOutput(t, stdout, &row)
			if polls.Load() != 1 || !row.Preview || row.State != "finished" || row.ReadStatus != tc.status {
				t.Fatalf("occurrence %+v", row)
			}
		})
	}
	for _, command := range []string{"check", "occurrence"} {
		t.Run("Should read the completed occurrence through "+command, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				body := `{"state":"finished","result":"quiet","reason":"quiet"}`
				switch r.URL.Path {
				case "/api/agent-instances":
					body = `{"instances":[{"id":"ainst-test"}]}`
				case "/api/agent-instances/ainst-test/check":
					w.WriteHeader(202)
					body = `{"occurrence_id":"occ-test"}`
				case "/api/agent-instances/ainst-test/occurrences/occ-test":
				default:
					t.Errorf("unexpected path: %s", r.URL.Path)
					w.WriteHeader(404)
				}
				if _, err := io.WriteString(w, body); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			target, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
					return server.Client().Transport.RoundTrip(r)
				})},
			}
			args := []string{"agent", "instance", "occurrence", "occ-test", "-o", "json"}
			if command == "check" {
				args = []string{"agent", "instance", "check", "ainst-test", "--global", "-o", "json"}
			}
			stdout, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
			if err != nil {
				t.Fatal(err)
			}
			var result contract.AgentInstanceOccurrenceResponse
			if err := json.Unmarshal([]byte(stdout), &result); err != nil {
				t.Fatal(err)
			}
			if result.State != "finished" || result.Result != "quiet" {
				t.Fatalf("result=%+v", result)
			}
		})
	}
	t.Run("Should create a global instance through the HTTP client", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/api/agent-instances" {
				t.Errorf("request: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(404)
				return
			}
			var request contract.AgentInstanceCreateRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			if request.Agent != "triage" || request.Workspace != "@user" {
				t.Errorf("request: %#v", request)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(201)
			if _, err := io.WriteString(
				w,
				`{"instance":{"id":"ainst-test","agent_name":"triage","state":"active","main_session_id":"sess-test"}}`,
			); err != nil {
				t.Error(err)
			}
		}))
		t.Cleanup(server.Close)
		target, err := url.Parse(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
				return server.Client().Transport.RoundTrip(r)
			})},
		}
		deps := newWorkspaceTestDeps(t, client)
		stdout, _, err := executeRootCommand(t, deps, "agent", "instance", "create", "triage", "--global", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var response contract.AgentInstanceResponse
		if err := json.Unmarshal([]byte(stdout), &response); err != nil {
			t.Fatal(err)
		}
		if response.Instance.ID != "ainst-test" || response.Instance.MainSessionID != "sess-test" {
			t.Fatalf("response: %#v", response)
		}
	})
}

func TestAgentInstanceOccurrenceLanguage(t *testing.T) {
	for _, tc := range []struct{ lang, reason, call, next string }{
		{"en", "A read failed and was not repeated.", "timeout\tcall 4", "In 30 minutes"},
		{cliPortuguese, "Uma leitura falhou e não foi repetida.", "tempo esgotado\tchamada 4", "Em 30 minutos"},
	} {
		t.Run("Should explain an observed timeout in "+tc.lang, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tc.lang)
			now := time.Date(2030, 5, 1, 9, 0, 0, 0, time.UTC)
			result := contract.AgentInstanceOccurrenceResponse{
				Result: "failed", ReadStatus: "incomplete_read", UnsatisfiedReads: []model.UnsatisfiedRead{
					{ReadID: "inbox", Observed: true, CallSeq: 4, Reason: "call_incomplete"},
				},
				ToolCalls: []agentinstance.CheckInToolCall{
					{Seq: 1, ToolID: "calendar", Decision: "allowed", Access: "read", Outcome: "ok"},
					{
						Seq:       4,
						ToolID:    "inbox",
						Decision:  "allowed",
						Access:    "read",
						Outcome:   "cancelled", //nolint:misspell // Persisted enum.
						ErrorCode: "tool_timed_out",
					},
				},
			}
			got := observedOccurrenceText(result, now.Add(30*time.Minute).Format(time.RFC3339), now)
			for _, want := range []string{tc.reason, tc.call, tc.next, "calendar", "inbox"} {
				if !strings.Contains(got, want) {
					t.Fatalf("missing %q in %q", want, got)
				}
			}
		})
	}

	t.Run("Should localize preview results and keep read evidence and tool identifiers", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		result := contract.AgentInstanceOccurrenceResponse{
			Preview: true, Result: "failed", Reason: "incomplete_read",
			PreviewProposals: []agentinstance.PreviewProposal{
				{Title: "queued", Body: "cancelled"}, //nolint:misspell // persisted enum fixture
			},
			ReadStatus:       "incomplete_read",
			UnsatisfiedReads: []model.UnsatisfiedRead{{ReadID: "waiting", Reason: "tool_error"}},
			ReadEvidence: []agentinstance.ReadEvidence{
				{
					ReadID:      "read",
					ToolID:      "write",
					CallSeq:     3,
					ResourceRef: "queued",
					BaselineRef: "ok",
					Summary:     "failure",
				},
			},
			ToolCalls: []agentinstance.CheckInToolCall{
				{
					Seq:            3,
					ToolID:         "write",
					Access:         "read",
					Outcome:        "error",
					Decision:       "allowed",
					ErrorCode:      "error",
					MatchedReadIDs: []string{"read"},
				},
			},
		}
		got, err := instanceOccurrenceText(t.Context(), nil, "unused", result)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"Prévia: falhou (leitura incompleta)\n", "Estado da leitura: leitura incompleta\n",
			"waiting erro da ferramenta\n",
			"read write #3 queued ok completa=não failure\n", "3 write leitura erro permitida  error correspondências=read\n",
			"queued\ncancelled\n", //nolint:misspell // persisted enum fixture
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
	})
}

func TestAgentProposalReportLanguage(t *testing.T) {
	t.Run("Should translate delivery labels and preserve the finding and tool status", func(t *testing.T) {
		page := contract.AgentInstanceReportsResponse{Reports: []contract.AgentInstanceReportPayload{{
			Kind: "activity", State: "delivered", Gap: "No test", NextAction: "Run TestBilling",
			Evidence: []agentinstance.DeliveryEvidenceStep{{Tool: "edit", Status: "ok"}},
		}}}
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		if got := instanceReportsText(
			page,
		); !strings.Contains(
			got,
			"  Falta: No test\n  Próximo passo: Run TestBilling\n  Evidência: edit (ok)\n",
		) {
			t.Fatalf("Portuguese report = %q", got)
		}
		t.Setenv("COMPOZY_LANG", "en")
		if got := instanceReportsText(
			page,
		); !strings.Contains(
			got,
			"  Missing: No test\n  Next: Run TestBilling\n  Evidence: edit (ok)\n",
		) {
			t.Fatalf("English report = %q", got)
		}
	})
	t.Run("Should localize proposal reports and preserve user titles and IDs", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		report := contract.AgentInstanceReportPayload{
			ID: "waiting", Kind: "proposal", State: "delivered",
			Proposals: []contract.AgentInstanceProposal{
				{Title: "failure", AutoAcceptStatus: contract.AutoAcceptPicked},
				{Title: "pending", AutoAcceptStatus: contract.AutoAcceptNone},
			},
			Picks: []agentinstance.Pick{{ProposalIndex: 0, State: "queued"}},
			Dispositions: []agentinstance.ProposalDisposition{
				{ProposalIndex: 1, State: agentinstance.ProposalDispositionSnoozed, SnoozedUntil: new(fixedTestNow)},
			},
			ToolCalls: agentinstance.CheckInToolSummary{Total: 1200, WritesDone: 1, WritesMaybe: 2, Denied: 1},
		}
		got := instanceReportsText(
			contract.AgentInstanceReportsResponse{Reports: []contract.AgentInstanceReportPayload{report}},
		)
		for _, want := range []string{
			"waiting\tproposta\tentregue\n",
			"1 failure [na fila; aceitação automática: selecionada]",
			"2 pending [adiada até 03/04/2026 12:00:00 +00:00; aceitação automática: nenhuma]",
			"ferramentas: 1.200 (1 gravação concluída, 2 possíveis gravações, 1 chamada negada) 0 erros",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
	})
}

func TestAgentCheckInLanguage(t *testing.T) {
	t.Run("Should localize a new item on a day card", func(t *testing.T) {
		cards := []agentinstance.DayCard{
			{Revision: 1, CheckedAt: fixedTestNow, Sections: []agentinstance.DayCardSection{{
				Items: []agentinstance.DayCardItem{{Title: "Review", State: "pending", NewAt: fixedTestNow}},
			}}},
		}
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		if got := dayCardsText(cards); !strings.Contains(got, "revisão 1") || !strings.Contains(got, "novo  Review") {
			t.Fatal(got)
		}
		t.Setenv("COMPOZY_LANG", "en")
		if got := dayCardsText(cards); !strings.Contains(got, "revision 1") || !strings.Contains(got, "new  Review") {
			t.Fatal(got)
		}
	})
	testQuietFooter(t)
	t.Run("Should localize quiet evidence without hiding source failures", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		result := contract.QuietCheckInsResponse{
			Groups: []agentinstance.QuietCheckGroup{
				{AgentName: "sample-agent", Reason: "nothing_found", Count: 1000, Evidence: "unknown"},
			},
			SourceFailures: []agentinstance.QuietSourceFailure{{SourceID: "alarms"}},
			UnknownTotal:   1000}
		got := instanceQuietText(result)
		for _, want := range []string{"sample-agent", "Nada encontrado", "Resultados das origens não registrados", "1.000", "1 origem falhou neste período."} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
		t.Setenv("COMPOZY_LANG", "en")
		got = instanceQuietText(result)
		if !strings.Contains(got, "Nothing found") || !strings.Contains(got, "1 source failed in this period.") {
			t.Fatalf("English output: %s", got)
		}
	})
	t.Run("Should format check-in dates, counts and proposal states for the operator", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		check := contract.AgentInstanceCheckInPayload{
			CreatedAt: fixedTestNow, Result: "quiet",
			ToolCalls: []agentinstance.CheckInToolCall{
				{Access: "write", Decision: "allowed", Outcome: "error"},
				{Access: "read", Decision: "denied"},
			},
			Proposals: agentinstance.CheckInProposalSummary{
				AutoAccepted: 1,
				Waiting:      1000,
				Dispositions: []agentinstance.ProposalDisposition{
					{ProposalIndex: 1, State: agentinstance.ProposalDispositionDismissed},
				},
			},
		}
		result := contract.AgentInstanceCheckInsResponse{CheckIns: []contract.AgentInstanceCheckInPayload{check}}
		got := instanceCheckInsText(result)
		for _, want := range []string{
			"QUANDO\tRESULTADO\tFERRAMENTAS\tPROPOSTAS\n",
			"03/04/2026 12:00:00 +00:00\tsem novidades\t2 (1 gravação, 1 chamada negada)",
			"1 aceita automaticamente, 1.000 aguardando\n  Proposta 2 dispensada\n  1 erro\n",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
		t.Setenv("COMPOZY_LANG", "en")
		if got := instanceCheckInsText(
			result,
		); !strings.Contains(
			got,
			"2 (1 writes, 1 denied)\t1 auto-accepted, 1000 waiting\n  Proposal 2 dismissed\n  1 errors\n",
		) {
			t.Fatalf("English check-in = %q", got)
		}
	})
}

func TestAgentReadCommands(t *testing.T) {
	testQuietTimeFilters(t)
	testQuietWorkspace(t)
	t.Run("Should render proposal state and tool summaries in CLI text", func(t *testing.T) {
		t.Parallel()
		reports := instanceReportsText(
			contract.AgentInstanceReportsResponse{
				Reports: []contract.AgentInstanceReportPayload{
					{
						ID:    "report",
						Kind:  "proposal",
						State: "published",
						Proposals: []contract.AgentInstanceProposal{
							{Title: "Review", AutoAcceptStatus: contract.AutoAcceptPicked},
						},
						Picks:     []agentinstance.Pick{{ProposalIndex: 0, Actor: "auto_accept", State: "queued"}},
						ToolCalls: agentinstance.CheckInToolSummary{Total: 3, WritesDone: 1, WritesMaybe: 1, Denied: 1},
					},
				},
			},
		)
		for _, want := range []string{"1 Review [queued; auto_accept_status=picked]", "tools: 3 (1 writes done, 1 writes maybe, 1 denied)"} {
			if !strings.Contains(reports, want) {
				t.Fatalf("missing %q in %s", want, reports)
			}
		}
		checks := instanceCheckInsText(
			contract.AgentInstanceCheckInsResponse{
				CheckIns: []contract.AgentInstanceCheckInPayload{
					{Result: "reported", Proposals: agentinstance.CheckInProposalSummary{AutoAccepted: 1, Waiting: 1}},
				},
			},
		)
		for _, want := range []string{"WHEN\tOUTCOME\tTOOLS\tPROPOSALS", "1 auto-accepted, 1 waiting"} {
			if !strings.Contains(checks, want) {
				t.Fatalf("missing %q in %s", want, checks)
			}
		}
	})

	for _, tc := range []struct {
		name, method, path, body string
		args                     []string
	}{
		{"Should read the latest day card", "GET", "/api/agent-instances/ainst-test/day-cards", `{"day_cards":[]}`, []string{"agent", "instance", "day-cards", "ainst-test", "--global", "--limit", "1", "-o", "json"}},
		{"Should read away reports", "GET", "/api/agent-instances/ainst-test/away", `{"last_seen_at":null,"quiet_check_ins":2,"reports":[]}`, []string{"agent", "instance", "away", "ainst-test", "--global", "-o", "json"}},
		{"Should mark an instance seen", "POST", "/api/agent-instances/ainst-test/away", `{"last_seen_at":"2026-11-01T12:00:00Z"}`, []string{"agent", "instance", "mark-seen", "ainst-test", "--global", "-o", "json"}},
		{"Should page check-ins", "GET", "/api/agent-instances/ainst-test/check-ins", `{"check_ins":[],"next_cursor":""}`, []string{"agent", "instance", "check-ins", "ainst-test", "--global", "--limit", "10", "-o", "json"}},
		{"Should read quiet groups as JSON", "GET", "/api/agent-instances/quiet-check-ins", `{"groups":[],"source_failures":[],"agents":[],"history_from":"","recorded_total":0,"called_model_total":0,"unknown_total":0}`, []string{"agent", "instance", "quiet", "--since", "24h", "--until", "1h", "--reason", "nothing_found", "-o", "json"}},
		{"Should forward check-in evidence filters", "GET", "/api/agent-instances/ainst-test/check-ins", `{"check_ins":[],"next_cursor":""}`, []string{"agent", "instance", "check-ins", "ainst-test", "--global", "--limit", "10", "--quiet-reason", "source_failed", "--evidence", "recorded", "--failed-source", "alarms", "--since", "2026-11-01T00:00:00Z", "--until", "2h", "-o", "json"}},
		{
			"Should forward the delivery filters", "GET", "/api/agents/coder/deliveries",
			`{"labels":{"proven":"Confirmed","declared":"Stated by the agent",` +
				`"unavailable":"Could not verify the file."},"items":[],"total":0,` +
				`"confirmed":0,"declared":0,"files_since":"2027-01-01T00:00:00Z","limit":5}`,
			[]string{"agent", "deliveries", "coder", "--kind", "report", "--proof", "declared", "--since", "7d",
				"--until", "2027-01-10T00:00:00Z", "--workspace", "demo", "--cursor", "next", "--limit", "5", "-o", "json"},
		},
		{"Should read agent activity", "GET", "/api/agents/coder/activity", `{"reports_by_day":[],"cost_by_project":[],"busy_by_hour":[]}`, []string{"agent", "activity", "coder", "--days", "7", "-o", "json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
					w.WriteHeader(404)
					return
				}
				if strings.HasSuffix(tc.path, "/day-cards") && r.URL.Query().Get("limit") != "1" {
					t.Error("missing day card limit")
				}
				if strings.HasSuffix(tc.path, "/check-ins") && r.URL.Query().Get("limit") != "10" {
					t.Error("missing page limit")
				}
				if tc.name == "Should read quiet groups as JSON" &&
					(r.URL.Query().Get("since") == "" || r.URL.Query().Get("reason") != "nothing_found") {
					t.Error("missing quiet filters")
				}
				if tc.name == "Should forward check-in evidence filters" &&
					(r.URL.Query().Get("quiet_reason") != "source_failed" || r.URL.Query().Get("evidence") != "recorded" || r.URL.Query().Get("failed_source") != "alarms") {
					t.Error("missing evidence filters")
				}
				if strings.HasSuffix(tc.path, "/deliveries") {
					for name, value := range map[string]string{
						"workspace": "demo", "cursor": "next", "limit": "5", "kind": "report",
						"proof": "declared", "since": "7d", "until": "2027-01-10T00:00:00Z",
					} {
						if r.URL.Query().Get(name) != value {
							t.Errorf("unexpected %s in %s", name, r.URL.RawQuery)
						}
					}
				}
				if strings.HasSuffix(tc.path, "activity") && r.URL.Query().Get("days") != "7" {
					t.Error("missing time window")
				}
				if tc.name == "Should read quiet groups as JSON" ||
					tc.name == "Should forward check-in evidence filters" {
					for _, name := range []string{"since", "until"} {
						if _, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get(name)); err != nil {
							t.Errorf("%s was not normalized: %v", name, err)
						}
					}
				}
				w.Header().Set("Content-Type", "application/json")
				if _, err := io.WriteString(w, tc.body); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			target, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
					return server.Client().Transport.RoundTrip(r)
				})},
			}
			stdout, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), tc.args...)
			if err != nil {
				t.Fatal(err)
			}
			var got, want any
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("output = %s", stdout)
			}
		})
	}
}

func TestAgentDraftLanguage(t *testing.T) {
	t.Run("Should translate only the human draft errors and preserve the original command errors", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newWorkspaceTestDeps(t, &stubClient{})
		for _, tc := range []struct {
			args                 []string
			original, translated string
		}{
			{[]string{"Review work"}, "cli: --provider is required", "cli: informe --provider"},
			{
				[]string{"Review work", "--provider", "claude"},
				"cli: instruction drafting unavailable",
				"cli: a geração de instruções está indisponível",
			},
		} {
			_, _, err := executeRootCommand(t, deps, append([]string{"agent", "draft"}, tc.args...)...)
			if err == nil || err.Error() != tc.original {
				t.Fatalf("draft %q error = %v", tc.args, err)
			}
			if got, ok := renderHumanExecutionError(err); !ok || got != "erro: "+tc.translated {
				t.Fatalf("draft %q human error = %q", tc.args, got)
			}
		}
	})
}

func TestAgentDraftCommand(t *testing.T) {
	t.Run("Should draft instructions through the approved command without saving a definition", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/api/agents/draft-instructions" {
				t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				w.WriteHeader(404)
				return
			}
			var request contract.DraftAgentInstructionsRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			if request.Goal != "Review work" || request.Runtime.Provider != "claude" {
				t.Errorf("request = %+v", request)
			}
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).
				Encode(contract.DraftAgentInstructionsResponse{Instructions: "Review pending tasks."}); err != nil {
				t.Error(err)
			}
		}))
		t.Cleanup(server.Close)
		target, err := url.Parse(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
				return server.Client().Transport.RoundTrip(r)
			})},
		}
		stdout, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"agent",
			"draft",
			"Review work",
			"--provider",
			"claude",
		)
		if err != nil || stdout != "Review pending tasks.\n" {
			t.Fatalf("draft output=%q err=%v", stdout, err)
		}
	})
}

// Invariant: CLI decisions bind the shown digest, and explicit digests remain authoritative.
// Owning layer: CLI transport; canonical suite: TestAgentSkillReviewCommands.
func TestAgentSkillReviewLanguage(t *testing.T) {
	t.Run("Should localize the skill review and leave the lesson, evidence and diff intact", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		review := contract.AgentSkillReviewPayload{
			ID:         "pending",
			Name:       "high",
			Kind:       "edit",
			State:      "approved",
			DecidedVia: "auto_approve",
			DecidedAt:  new(fixedTestNow),
			Lesson: &contract.AgentSkillLesson{
				Cue:        "low",
				Lesson:     "edit",
				Evidence:   "modified",
				Confidence: "high",
			},
			RunsAutomatically: contract.AgentSkillAutomaticContents{Hooks: 1, MCPServers: 1, Scripts: 2300},
			Changes: []contract.AgentSkillFileChange{
				{Path: "SKILL.md", Change: "modified"},
				{Path: "binary", Change: "removed"},
			},
			BaseFiles: []contract.AgentSkillBaseFile{
				{Path: "SKILL.md", Content: "pending\n", Redacted: true},
				{Path: "binary", Binary: true, Size: 1},
			},
			Files: []contract.AgentSkillDraftFile{{Path: "SKILL.md", Content: "approved\n"}},
		}
		got := agentSkillReviewText(review)
		for _, want := range []string{
			"high (edição) · aprovada", "Lição (nível de confiança alto)", "Lição:     edit", "Evidência: modified",
			"1 hook, 1 servidor MCP (base: 0 hooks, 0 servidores MCP)", "Scripts de apoio: 2.300 (base: 0)",
			"Arquivos: 1 alteração, 0 adições, 1 remoção", "SKILL.md: o diff pode ocultar", "-pending\n+approved\n",
			"Arquivo binário binary (1 byte) removido",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
		table := agentSkillReviewTable([]contract.AgentSkillReviewPayload{review})
		if !strings.Contains(table, "aprovação automática") || !strings.Contains(table, "03/04/2026 12:00:00 +00:00") {
			t.Fatalf("review table = %q", table)
		}
	})
}

func TestAgentSkillReviewCommands(t *testing.T) {
	for _, action := range []string{"list", "show", "approve", "reject", "revert"} {
		t.Run("Should forward skill review "+action, func(t *testing.T) {
			t.Parallel()
			var decisions atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if action == "list" {
					if r.Method != "GET" || r.URL.Path != "/api/agent-skill-reviews" ||
						r.URL.Query().Get("state") != "pending" ||
						r.URL.Query().Get("limit") != "2" {
						t.Errorf("list request: %s %s", r.Method, r.URL)
					}
					if _, err := io.WriteString(w, `{"reviews":[],"next_cursor":"next"}`); err != nil {
						t.Error(err)
					}
					return
				}
				if r.Method == "POST" {
					decisions.Add(1)
					if r.URL.Path != "/api/agent-skill-reviews/skr-test/"+action {
						t.Errorf("decision path: %s", r.URL)
					}
					var input contract.AgentSkillReviewDecisionRequest
					if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
						t.Error(err)
					}
					want := "sha256:shown"
					if action == "reject" || action == "revert" {
						want = "sha256:expected"
					}
					if input.Digest != want {
						t.Errorf("digest: %s", input.Digest)
					}
				} else if r.URL.Path != "/api/agent-skill-reviews/skr-test" {
					t.Errorf("read path: %s", r.URL)
				}
				if _, err := io.WriteString(
					w,
					`{"review":{"id":"skr-test","name":"review","state":"pending","digest":"sha256:shown","runs_automatically":{"hooks":0,"mcp_servers":0,"scripts":1},"files":[{"path":"SKILL.md","content":"Review changes."}]}}`,
				); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			target, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
					return server.Client().Transport.RoundTrip(r)
				})},
			}
			args := []string{"agent", "skill", "review", action}
			if action == "list" {
				args = append(args, "--workspace", "@user", "--state", "pending", "--limit", "2")
			} else {
				args = append(args, "skr-test")
			}
			if action == "reject" || action == "revert" {
				args = append(args, "--expected-digest", "sha256:expected")
			}
			output, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
			if err != nil {
				t.Fatal(err)
			}
			if action == "revert" && decisions.Load() != 1 {
				t.Fatalf("revert sent %d decision requests, want one", decisions.Load())
			}
			if action == "show" &&
				(!strings.Contains(output, "Runs automatically") || !strings.Contains(output, "Review changes.")) {
				t.Fatalf("review: %s", output)
			}
			// E2E-004 output contract: a reverted new skill says it was removed.
			if action == "revert" && output != "Reverted review. The skill was removed.\n" {
				t.Fatalf("revert output = %q", output)
			}
		})
	}
	t.Run("Should describe a reverted edit as its previous contents [E2E-004]", func(t *testing.T) {
		t.Parallel()
		got := agentSkillDecisionText(
			"revert",
			contract.AgentSkillReviewPayload{Name: "release-checklist", Kind: "edit"},
		)
		if got != "Reverted release-checklist to its previous contents.\n" {
			t.Fatalf("revert text = %q", got)
		}
	})
	showReview := func(t *testing.T, review string) string {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if _, err := io.WriteString(w, `{"review":`+review+`}`); err != nil {
				t.Error(err)
			}
		}))
		t.Cleanup(server.Close)
		target, err := url.Parse(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
				return server.Client().Transport.RoundTrip(r)
			})},
		}
		output, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"agent",
			"skill",
			"review",
			"show",
			"skr-test",
		)
		if err != nil {
			t.Fatal(err)
		}
		return output
	}
	t.Run("Should print the lesson block before the files [UT-040]", func(t *testing.T) {
		t.Parallel()
		output := showReview(t, `{"id":"skr-test","name":"release-checklist","kind":"new","state":"pending",`+
			`"digest":"sha256:7d1e","lesson":{"cue":"Tagging a release","lesson":"Check CHANGELOG.md first.",`+
			`"evidence":"Session sess-4f1c failed.","confidence":"high"},`+
			`"evidence_session_ids":["sess-4f1c0b2a9d3e4f51","sess-9a2e7c1d0b4f3a62"],`+
			`"runs_automatically":{"hooks":0,"mcp_servers":0,"scripts":0},`+
			`"files":[{"path":"SKILL.md","content":"Check the changelog."}]}`)
		want := "release-checklist (new) · pending\n" +
			"Digest: sha256:7d1e\n" +
			"Lesson (high confidence)\n" +
			"  Cue:      Tagging a release\n" +
			"  Lesson:   Check CHANGELOG.md first.\n" +
			"  Evidence: Session sess-4f1c failed.\n" +
			"  Sessions: sess-4f1c0b2a9d3e4f51, sess-9a2e7c1d0b4f3a62\n" +
			"Runs automatically: 0 hooks, 0 MCP servers\n" +
			"Supporting scripts: 0\n" +
			"--- SKILL.md\n" +
			"Check the changelog.\n"
		if output != want {
			t.Fatalf("show output:\n%s\nwant:\n%s", output, want)
		}
	})
	t.Run("Should print base counts, change counts and the diff of an edit [UT-044 UT-045]", func(t *testing.T) {
		t.Parallel()
		output := showReview(t, `{"id":"skr-test","name":"release-checklist","kind":"edit","state":"pending",`+
			`"digest":"sha256:a90b","base_digest":"sha256:5c2d","evidence_session_ids":[],`+
			`"runs_automatically":{"hooks":0,"mcp_servers":0,"scripts":1},`+
			`"base_runs_automatically":{"hooks":0,"mcp_servers":0,"scripts":2},`+
			`"changes":[{"path":"SKILL.md","change":"modified"},{"path":"assets/flow.png","change":"unchanged"},`+
			`{"path":"scripts/old.sh","change":"removed"},{"path":"scripts/tool","change":"modified"},`+
			`{"path":"added.md","change":"added"},{"path":"removed.md","change":"removed"}],`+
			`"files":[{"path":"SKILL.md","content":"1. Run make gate.\n2. Confirm the freeze calendar.\n"},`+
			`{"path":"scripts/tool","content":"echo replacement\n"},{"path":"added.md","content":""}],`+
			`"base_files":[{"path":"SKILL.md","content":"1. Run make gate.\n","redacted":true},`+
			`{"path":"assets/flow.png","binary":true,"size":18234},{"path":"scripts/old.sh","content":"echo old\n"},`+
			`{"path":"scripts/tool","binary":true,"size":3615},{"path":"removed.md","content":""}]}`)
		for _, want := range []string{
			"release-checklist (edit) · pending\nDigest: sha256:a90b   Base: sha256:5c2d\n",
			"Runs automatically: 0 hooks, 0 MCP servers (base: 0 hooks, 0 MCP servers)\n",
			"Supporting scripts: 1 (base: 2)\n",
			"Files: 2 modified, 1 added, 2 removed\n",
			"File added.md added\n",
			"File removed.md removed\n",
			"SKILL.md: The diff may hide changes to redacted text in the installed file.\n",
			"--- a/SKILL.md\n+++ b/SKILL.md\n",
			"+2. Confirm the freeze calendar.\n",
			"--- a/scripts/old.sh\n+++ /dev/null\n",
			"-echo old\n",
			"Binary file scripts/tool (3615 bytes) modified\n",
			"--- /dev/null\n+++ b/scripts/tool\n",
			"+echo replacement\n",
		} {
			if !strings.Contains(output, want) {
				t.Fatalf("edit show output missing %q:\n%s", want, output)
			}
		}
		if strings.Contains(output, "flow.png") {
			t.Fatalf("unchanged binary file printed:\n%s", output)
		}
	})
	t.Run("Should say no lesson was recorded for a legacy review [UT-042]", func(t *testing.T) {
		t.Parallel()
		output := showReview(t, `{"id":"skr-test","name":"legacy","kind":"new","state":"approved","digest":"sha256:1",`+
			`"evidence_session_ids":[],"runs_automatically":{"hooks":0,"mcp_servers":0,"scripts":0}}`)
		if !strings.Contains(
			output,
			"legacy (new) · approved\nDigest: sha256:1\nNo lesson recorded\nRuns automatically",
		) {
			t.Fatalf("legacy show output: %s", output)
		}
	})
}

type agentInstanceNameClient struct {
	agentInstancesClient
	instances []contract.AgentInstancePayload
}

func (c agentInstanceNameClient) ListAgentInstances(
	context.Context,
	url.Values,
) (contract.AgentInstanceListResponse, error) {
	return contract.AgentInstanceListResponse{Instances: c.instances}, nil
}

// Invariant: an agent name resolves to one instance or refuses; an all-profiles read never picks
// one profile's instance silently.
func TestResolveInstanceIDShouldRefuseAnAgentNameOwnedBySeveralProfiles(t *testing.T) {
	t.Parallel()
	client := agentInstanceNameClient{instances: []contract.AgentInstancePayload{
		{ID: "ainst-a", AgentName: "triage", ProfileID: "profile-a", ProfileName: "work"},
		{ID: "ainst-b", AgentName: "triage", ProfileID: "profile-b", ProfileName: "home"},
	}}
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	_, err := resolveInstanceID(cmd, client, "triage", "")
	if err == nil || !strings.Contains(err.Error(), "ainst-a (work)") ||
		!strings.Contains(err.Error(), "ainst-b (home)") {
		t.Fatalf("ambiguous resolve error = %v, want both owners named", err)
	}
	restore := &cobra.Command{Use: "unarchive <agent-or-instance-id>"}
	restore.SetContext(t.Context())
	if _, err := resolveInstanceID(restore, client, "triage", "@user"); err == nil ||
		!strings.Contains(err.Error(), "multiple archives") {
		t.Fatalf("ambiguous archive selection = %v", err)
	}
	id, err := resolveInstanceID(cmd, agentInstanceNameClient{instances: client.instances[:1]}, "triage", "")
	if err != nil || id != "ainst-a" {
		t.Fatalf("single resolve = %q, %v", id, err)
	}
}

func TestAgentInstanceSourceLanguage(t *testing.T) {
	t.Run("Should keep source IDs, digest text and script errors intact in a localized preview", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		var result contract.AgentInstanceCheckResponse
		data := `{"gate":"would_run","sources":[
			{"id":"active","result":"ok","items":1234,"duration_ms":1500},
			{"id":"off","result":"disabled","error":{"code":"source_scripts_disabled","detail":"scripts are disabled"}},
			{"id":"failed","result":"failing","error":{"code":"source_exit_nonzero","detail":"scripts are disabled"}}
		],"digest":[{"key":"running","summary":"active"}]}`
		if err := json.Unmarshal([]byte(data), &result); err != nil {
			t.Fatal(err)
		}
		text := instanceCheckText(result, "triage", nil)
		for _, want := range []string{
			"Executaria: sim", "Fontes:", "active    ok  1.234 itens  (1.500 ms)",
			"source_scripts_disabled: os scripts estão desativados", "source_exit_nonzero: scripts are disabled",
			"Resumo:\n  running  active",
		} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %q in %q", want, text)
			}
		}
		if result.Sources[1].Error.Detail != "scripts are disabled" {
			t.Fatalf("source error changed to %q", result.Sources[1].Error.Detail)
		}
	})
}

func TestAgentInstanceSourceOutput(t *testing.T) {
	t.Parallel()
	// Invariant: human source results follow the public CLI contract; JSON and legacy checks keep their shape.
	// Owner and canonical suite: agent instance commands at the CLI HTTP boundary.
	sources := `[{"id":"new-issues","kind":"forge-github/issues","status":"ok","last_item_count":1,"last_polled_at":"2026-11-03T15:00:02Z"},{"id":"deploys","script":"failed-deploys","status":"failing","failure_streak":2,"error":{"code":"source_exit_nonzero","detail":"exit 1: gh: authentication required"}},{"id":"pending","kind":"forge-github/issues","status":"pending_first_poll"},{"id":"disabled","script":"off","status":"disabled","error":{"code":"source_scripts_disabled","detail":"scripts are disabled"}},{"id":"linear","kind":"linear/issues","status":"unavailable","error":{"code":"source_kind_unavailable","detail":"extension linear is not enabled in compozy"}},{"id":"unapproved","script":"new","status":"unapproved","error":{"code":"source_script_unapproved","detail":"review first"}}]`
	for _, tc := range []struct {
		name, action, body, want string
		json, dry                bool
		showFails                bool
	}{
		{name: "Should show all source statuses", action: "show", want: "Sources\n  new-issues  forge-github/issues  ok  1 item  polled 15:00\n  deploys  script failed-deploys  failing  source_exit_nonzero: exit 1: gh: authentication required (2 in a row)\n  pending  forge-github/issues  pending_first_poll\n  disabled  script off  disabled  source_scripts_disabled: scripts are disabled\n  linear  linear/issues  unavailable  source_kind_unavailable: extension linear is not enabled in compozy\n  unapproved  script new  unapproved  source_script_unapproved: review first\n"},
		{name: "Should preserve source status JSON", action: "show", json: true, want: `"status":"pending_first_poll"`},
		{name: "Should preview source items and digest", action: "check", dry: true, body: `{"gate":"would_run","sources":[{"id":"new-issues","result":"ok","items":1,"duration_ms":412},{"id":"deploys","result":"ok","items":2,"duration_ms":5}],"digest":[{"key":"source:new-issues:repo#1201","summary":"#1201 Terminal"}]}`, want: "Would run: yes\nSources:\n  new-issues  forge-github/issues  ok  1 item  (412 ms)\n  deploys  script failed-deploys  ok  2 items  (5 ms)\nDigest:\n  source:new-issues:repo#1201  #1201 Terminal\n"},
		{name: "Should show the case of each source item", action: "check", dry: true, body: `{"gate":"digest_unchanged","sources":[{"id":"deploys","result":"ok","items":2,"duration_ms":5}],"digest":[],"cases":[{"source_id":"deploys","item_key":"SHOP-482-retry-2","case_key":"SHOP-482","case_id":"case_7Qm2"},{"source_id":"deploys","item_key":"SHOP-530","new_case":1}]}`, want: "Would run: no\nSources:\n  deploys  script failed-deploys  ok  2 items  (5 ms)\nDigest:\n\nSOURCE   ITEM              CASE KEY  CASE\ndeploys  SHOP-482-retry-2  SHOP-482  case_7Qm2 (existing)\ndeploys  SHOP-530          none      new 1\n"},
		{name: "Should preserve check results when source references cannot be read", action: "check", dry: true, showFails: true, body: `{"gate":"digest_empty","sources":[{"id":"new-issues","result":"ok","items":0,"duration_ms":1}]}`, want: "Would run: no\nSources:\n  new-issues    ok  0 items  (1 ms)\nDigest:\n"},
		{name: "Should explain an empty source gate", action: "check", body: `{"gate":"digest_empty","sources":[{"id":"new-issues","result":"ok","items":0,"duration_ms":1}],"digest":[]}`, want: "Would run: no\nSources:\n  new-issues  forge-github/issues  ok  0 items  (1 ms)\nDigest:\n"},
		{name: "Should show source errors", action: "check", dry: true, body: `{"gate":"digest_empty","sources":[{"id":"deploys","result":"failing","items":0,"error":{"code":"source_timeout","detail":"timed out"}}],"digest":[]}`, want: "Would run: no\nSources:\n  deploys  script failed-deploys  failing  0 items  (0 ms)\n    source_timeout: timed out\nDigest:\n"},
		{name: "Should explain an in flight check", action: "check", body: `{"gate":"source_poll_in_flight"}`, want: "Not started: a source check is already running for triage (source_poll_in_flight)\n"},
		{name: "Should preserve legacy check wording", action: "check", dry: true, body: `{"gate":"digest_empty","digest":[]}`, want: "digest_empty\n"},
		{name: "Should preserve source check JSON", action: "check", dry: true, json: true, body: `{"gate":"would_run","sources":[{"id":"new-issues","result":"ok","items":1,"more":false,"duration_ms":412}],"digest":[]}`, want: `"duration_ms":412`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				body := `{"instance":{"agent_name":"triage","sources":` + sources + `}}`
				switch r.URL.Path {
				case "/api/agent-instances":
					body = `{"instances":[{"id":"ainst-test","agent_name":"triage"}]}`
				case "/api/agent-instances/ainst-test":
					if tc.showFails {
						w.WriteHeader(503)
						if _, err := io.WriteString(w, `{"error":"unavailable"}`); err != nil {
							t.Error(err)
						}
						return
					}
					if tc.json && tc.action == "check" {
						t.Error("JSON check fetched instance status")
					}
				case "/api/agent-instances/ainst-test/check":
					var req contract.AgentInstanceCheckRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Error(err)
					}
					if req.DryRun != tc.dry {
						t.Errorf("dry_run=%v", req.DryRun)
					}
					body = tc.body
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
					w.WriteHeader(404)
					return
				}
				if _, err := io.WriteString(w, body); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			target, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
					return server.Client().Transport.RoundTrip(r)
				})},
			}
			args := []string{"agent", "instance", tc.action, "triage", "--global"}
			if tc.action == "show" {
				args = append(args, "--all-profiles")
			}
			if tc.dry {
				args = append(args, "--dry-run")
			}
			if tc.json {
				args = append(args, "-o", "json")
			}
			stdout, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
			if err != nil {
				t.Fatal(err)
			}
			if tc.json {
				var value any
				if err := json.Unmarshal([]byte(stdout), &value); err != nil {
					t.Fatal(err)
				}
				compact, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				stdout = string(compact)
			}
			if !strings.Contains(stdout, tc.want) {
				t.Fatalf("output=%q, want %q", stdout, tc.want)
			}
		})
	}
}

func TestAgentKindFlagAlias(t *testing.T) {
	t.Parallel()
	for _, verb := range []string{"create", "update", "duplicate"} {
		t.Run("Should reject retired kind on "+verb, func(t *testing.T) {
			t.Parallel()
			client := &stubClient{}
			deps := newTestDeps(t, client)
			cmd := newAgentCreateCommand(deps)
			if err := cmd.ParseFlags([]string{"--kind", "stays_on", "--prompt", "Watch."}); err != nil {
				t.Fatal(err)
			}
			flags := agentDefinitionFlags{kind: "stays_on", prompt: "Watch."}
			var err error
			switch verb {
			case "create":
				_, err = createAgentRequestFromFlags(cmd, deps, client, "triage", &flags)
			case "update":
				_, err = updateAgentRequestFromFlags(cmd, client, "triage", "", "sha256:digest", &flags)
			case "duplicate":
				_, err = duplicateAgentRequestFromFlags(cmd, deps, client, "triage", "global", &flags)
			}
			if err == nil || !strings.Contains(err.Error(), "agent_kind_invalid") ||
				!strings.Contains(err.Error(), compozyconfig.ErrAgentKindInvalid.Error()) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestAgentReadPreviewLanguage(t *testing.T) {
	t.Setenv("COMPOZY_LANG", cliPortuguese)
	for _, item := range []struct {
		name       string
		flags      []string
		code, hint string
	}{
		{"Should separate preview and dry run", []string{"--read-preview", "--dry-run"},
			"conflicting_check_mode", "use --read-preview ou --dry-run"},
		{"Should require preview for instructions", []string{"--instruction", "active"},
			"preview_fields_require_read_preview", "inclua --read-preview"},
		{"Should identify an invalid read rule", []string{"--read-preview", "--require-read", "id=one,id=two"},
			"invalid_required_read_spec", "verifique o ID"},
	} {
		t.Run(item.name, func(t *testing.T) {
			args := append([]string{"agent", "instance", "check", "ainst-test", "--global"}, item.flags...)
			_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), args...)
			if err == nil || err.Error() != item.code || cliExitCodeForError(err) != 2 {
				t.Fatalf("check error = %v", err)
			}
			if text, ok := renderHumanExecutionError(err); !ok || !strings.Contains(text, item.code+": "+item.hint) {
				t.Fatalf("check guidance = %q", text)
			}
		})
	}
}

func TestAgentImportCommand(t *testing.T) {
	t.Parallel()
	for _, flag := range []string{"--dry-run", "--yes"} {
		t.Run("Should submit only reviewed defaults with "+flag, func(t *testing.T) {
			t.Parallel()
			var applied atomic.Int32
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					res := httptest.NewRecorder()
					res.Header().Set("Content-Type", "application/json")
					if profiles, ok := sourceScriptProfileReads[req.URL.Path]; ok {
						res.Body.WriteString(profiles)
						return res.Result(), nil
					}
					switch req.Method + " " + req.URL.Path {
					case "GET /api/agent-imports/sources":
						res.Body.WriteString(`{"unreadable":["openbot"],
							"sources":[{"id":"a","name":"Review","product":"hermes"}]}`)
					case "POST /api/agent-imports/plans":
						var plan contract.PlanAgentImportRequest
						if err := json.NewDecoder(req.Body).Decode(&plan); err != nil || plan.SourceID != "a" {
							t.Errorf("plan request = %+v, err = %v", plan, err)
						}
						res.Body.WriteString(`{"id":"p","digest":"d","items":[
							{"id":"safe","kind":"note","selected":true,"entered":true,"reason":"included"},
							{"id":"other","kind":"skill","selected":false,"reason":"suspicious"}]}`)
					case "POST /api/agent-imports/plans/p/apply":
						call := applied.Add(1)
						var apply contract.ApplyAgentImportRequest
						if err := json.NewDecoder(req.Body).Decode(&apply); err != nil || apply.Digest != "d" ||
							!slices.Equal(apply.Selection, []string{"safe"}) {
							t.Errorf("apply request = %+v, err = %v", apply, err)
						}
						fmt.Fprintf(res.Body, `{"agent":"review","created":%t,"source_may_still_run":true}`, call < 3)
					default:
						t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
						res.WriteHeader(http.StatusNotFound)
					}
					return res.Result(), nil
				})},
			}
			deps := newWorkspaceTestDeps(t, client)
			out, warnings, err := executeRootCommand(t, deps, "agent", "import", "--from", "hermes", flag, "-o", "json")
			if !strings.Contains(warnings, "Close OpenBot and try again.") {
				t.Fatalf("missing retry guidance: %s", warnings)
			}
			if err != nil || !json.Valid([]byte(out)) {
				t.Fatalf("output = %q, err = %v", out, err)
			}
			if flag == "--dry-run" && (applied.Load() != 0 || !strings.Contains(out, "suspicious")) ||
				flag == "--yes" && (applied.Load() != 1 || !strings.Contains(out, "source_may_still_run")) {
				t.Fatalf("apply calls = %d, output = %s", applied.Load(), out)
			}
			if flag == "--dry-run" {
				return
			}
			// N5. Only the third response reports an existing agent.
			for _, kept := range []bool{false, true} {
				out, _, err = executeRootCommand(t, deps, "agent", "import", "--from", "hermes", flag)
				const repeat = "This agent was already here. The import added the selected items."
				if err != nil || strings.Contains(out, repeat) != kept || strings.Contains(out, "heartbeat") {
					t.Fatalf("kept = %t, output = %q, err = %v", kept, out, err)
				}
			}
		})
	}
}

func TestAgentInstanceMoveCommands(t *testing.T) {
	t.Parallel()
	// Each command must preserve the selected scope, request method, and exit code.
	const start = "/api/agent-instances/ainst-test/computer-move"
	const status = "/api/agent-instance-moves/im_1"
	next := time.Date(2027, 1, 3, 1, 15, 0, 0, time.UTC)
	const preview = `{"phase":"preflight","eligible":false,"agent_name":"triage","target":{"computer_name":"studio"},` +
		`"moves":[{"code":"checks","detail":"2027-01-03T01:15:00Z"}],` +
		`"usage":{"day":{"usd":"3.10","usd_limit":"10"}},"missing":[{"code":"vault","name":"TOKEN"}],` +
		`"blockers":[{"code":"approval","resource_id":"approve-1"}]}`
	for _, tc := range []struct {
		name, args, method, path, body string
		code                           int
		want                           []string
	}{
		{"Should show a blocked preview without starting", "triage --global --to studio --dry-run",
			"POST", start + "/preflight", preview, 2,
			[]string{"studio", "$3.10 / $10", "TOKEN", "approve-1", humanTimestamp(next.Local())}},
		{"Should name the Git actions for the project folder", "triage --global --to studio --dry-run",
			"POST", start + "/preflight", `{"phase":"preflight","eligible":false,"blockers":[` +
				`{"code":"uncommitted_work","session_id":"main"},{"code":"unpushed_work","session_id":"main"}]}`, 2,
			[]string{"Commit the changes in the project folder", "Push the commits from the project folder", "main"}},
		{"Should start a confirmed move", "triage --global --to studio --yes -o json",
			"POST", start, `{"move_id":"im_1","phase":"freeze"}`, 0, []string{"im_1", "freeze"}},
		{"Should report failure after acceptance", "status im_1 -o json",
			"GET", status, `{"phase":"failed","error_code":"move_superseded"}`, 1, []string{"move_superseded"}},
		{"Should report cancellation", "cancel im_1 -o json",
			"POST", status + "/cancel", `{"phase":"canceled"}`, 3, []string{"canceled"}},
		{"Should restore the local copy with explicit confirmation", "restore-here im_1 --yes -o json",
			"POST", status + "/restore-here", `{"phase":"restoring"}`, 0, []string{"restoring"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			client := &daemonClient{target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					res := httptest.NewRecorder()
					res.Header().Set("Content-Type", "application/json")
					switch req.URL.Path {
					case "/api/agent-instances":
						if req.URL.Query().Get("workspace") != "@user" {
							t.Errorf("scope = %s", req.URL)
						}
						res.Body.WriteString(`{"instances":[{"id":"ainst-test","agent_name":"triage"}]}`)
					case contract.ComputersPath:
						res.Body.WriteString(`{"computers":[{"id":"pc-1","name":"studio"}]}`)
					case tc.path:
						calls++
						if req.Method != tc.method {
							t.Errorf("method = %s", req.Method)
						}
						if strings.HasPrefix(tc.path, start) {
							var body contract.AgentInstanceMoveRequest
							if err := json.NewDecoder(req.Body).
								Decode(&body); err != nil ||
								body.TargetComputerID != "pc-1" {
								t.Errorf("destination = %+v, error = %v", body, err)
							}
						}
						res.Body.WriteString(tc.body)
					default:
						t.Errorf("unexpected request %s", req.URL)
					}
					return res.Result(), nil
				})}}
			args := strings.Fields("agent instance move-to-computer " + tc.args)
			out, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
			if calls != 1 || cliExitCodeForError(err) != tc.code {
				t.Fatalf("calls = %d, error = %v, output = %s", calls, err, out)
			}
			for _, part := range tc.want {
				if !strings.Contains(out, part) {
					t.Errorf("missing %q in %s", part, out)
				}
			}
		})
	}
}
