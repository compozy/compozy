package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestRoleLanguage(t *testing.T) {
	t.Run("Should translate role diagnostics and preserve configured routes and raw mode names", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		role := RoleRecord{
			Role:           "auto_title",
			Enabled:        true,
			ResolutionMode: contract.RoleResolutionModeInherit,
			Timeout:        new("1.5s"),
			Agent:          new("pending"),
			Provider:       new("high"),
			FallbackChain: []contract.RoleFallbackStatus{
				{Provider: "backup", Model: "waiting", ReasoningEffort: "medium"},
			},
			Provenance: map[string]string{"provider": "workspace_profile"},
			Diagnostics: []contract.RoleDiagnostic{
				{Code: contract.CodeRoleAgentNotFound, Agent: "pending", Message: "Agent \"pending\" is not available"},
				{
					Code:    contract.CodeProviderDisabled,
					Message: (&compozyconfig.ProviderDisabledError{Provider: "high"}).Error(),
				},
				{Code: "custom", Message: "waiting"},
			},
		}
		list, err := roleListBundle([]RoleRecord{role}).human()
		if err != nil || !strings.Contains(list, "herdada") || !strings.Contains(list, "sim") {
			t.Fatalf("roles list = %q, error = %v", list, err)
		}
		bundle := roleBundle(role)
		human, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"1,5s", "médio", "perfil do workspace", "O agente \"pending\" está indisponível",
			"O provedor \"high\" está desativado", "compozy config set providers.high.enabled true", "waiting",
		} {
			if !strings.Contains(human, want) {
				t.Fatalf("missing %q in %q", want, human)
			}
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "auto_title,true,inherit,pending,high") ||
			!strings.Contains(toon, "backup,waiting,medium") || !strings.Contains(toon, "provider,workspace_profile") {
			t.Fatalf("TOON = %q, error = %v", toon, err)
		}
	})
}

func TestRolesCommands(t *testing.T) {
	t.Parallel()

	t.Run("Should render the role roster as the public JSON contract", func(t *testing.T) {
		t.Parallel()

		provider := "anthropic"
		model := "claude-opus-4-1"
		roles := []RoleRecord{
			{Role: "auto_title", Enabled: true, ResolutionMode: contract.RoleResolutionModeBuiltin,
				Provider: &provider, Model: &model,
				FallbackChain: []contract.RoleFallbackStatus{{
					Provider: "backup", Model: "backup-model", ReasoningEffort: "low",
				}},
				Provenance: map[string]string{"provider": "global", "model": "workspace"},
				Diagnostics: []contract.RoleDiagnostic{{
					Code: "role_agent_not_found", Message: "configured agent is unavailable", Agent: "missing",
				}}},
		}
		deps := newWorkspaceTestDeps(t, &stubClient{
			listRolesFn: func(_ context.Context, query RoleQuery) ([]RoleRecord, error) {
				if query.Workspace != "workspace-a" {
					t.Fatalf("ListRoles() workspace = %q, want workspace-a", query.Workspace)
				}
				return roles, nil
			},
		})

		stdout, stderr, err := executeRootCommand(
			t,
			deps,
			"roles", "list", "--workspace", "workspace-a", "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(roles list) error = %v; stderr=%s", err, stderr)
		}
		var got []RoleRecord
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("json.Unmarshal(roles list) error = %v; stdout=%s", err, stdout)
		}
		if !reflect.DeepEqual(got, roles) {
			t.Fatalf("roles list = %#v, want %#v", got, roles)
		}
	})

	t.Run("Should show one workspace-scoped role as JSON", func(t *testing.T) {
		t.Parallel()

		agent := "catalog-agent"
		provider := "anthropic"
		model := "claude-sonnet"
		role := RoleRecord{
			Role:           "auto_title",
			Enabled:        true,
			ResolutionMode: contract.RoleResolutionModeCatalog,
			Agent:          &agent,
			Provider:       &provider,
			Model:          &model,
			FallbackChain: []contract.RoleFallbackStatus{{
				Provider: "backup", Model: "fallback-model", ReasoningEffort: "medium",
				Command:            "CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp",
				CommandFingerprint: "sha256:abc",
			}},
			Provenance: map[string]string{"agent": "workspace", "provider": "global"},
			Diagnostics: []contract.RoleDiagnostic{{
				Code: "role_warning", Message: "fallback configured", Agent: agent,
			}},
		}
		deps := newWorkspaceTestDeps(t, &stubClient{
			getRoleFn: func(_ context.Context, name string, query RoleQuery) (RoleRecord, error) {
				if name != "auto_title" || query.Workspace != "workspace-b" {
					t.Fatalf("GetRole() role/workspace = %q/%q, want auto_title/workspace-b", name, query.Workspace)
				}
				return role, nil
			},
		})

		stdout, stderr, err := executeRootCommand(
			t,
			deps,
			"roles", "show", "auto_title", "--workspace", "workspace-b", "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(roles show) error = %v; stderr=%s", err, stderr)
		}
		var got RoleRecord
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("json.Unmarshal(roles show) error = %v; stdout=%s", err, stdout)
		}
		if !reflect.DeepEqual(got, role) {
			t.Fatalf("roles show = %#v, want %#v", got, role)
		}
	})

	t.Run("Should print the fallback route command column in human output", func(t *testing.T) {
		t.Parallel()

		command := "CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp"
		provider := "claude"
		model := "haiku-4-5"
		deps := newWorkspaceTestDeps(t, &stubClient{
			getRoleFn: func(context.Context, string, RoleQuery) (RoleRecord, error) {
				return RoleRecord{
					Role:           "auto_title",
					Enabled:        true,
					ResolutionMode: contract.RoleResolutionModeInherit,
					Provider:       &provider,
					Model:          &model,
					FallbackChain: []contract.RoleFallbackStatus{
						{Provider: "claude", Model: "haiku-4-5", Command: command},
						{Provider: "cursor", Model: "grok-4.6", ReasoningEffort: "high"},
					},
				}, nil
			},
		})

		stdout, stderr, err := executeRootCommand(t, deps, "roles", "show", "auto_title")
		if err != nil {
			t.Fatalf("executeRootCommand(roles show human) error = %v; stderr=%s", err, stderr)
		}
		for _, want := range []string{"Fallback Chain", "Command", command, "grok-4.6"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("roles show human output missing %q:\n%s", want, stdout)
			}
		}
	})

	t.Run("Should render role_unknown as a structured nonzero failure", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getRoleFn: func(_ context.Context, name string, _ RoleQuery) (RoleRecord, error) {
				if name != "dream" {
					t.Fatalf("role lookup = %q, want dream", name)
				}
				return RoleRecord{}, &daemonAPIError{
					statusCode: http.StatusNotFound,
					payload: contract.ErrorPayload{
						Error: "role is not supported",
						Diagnostic: &contract.DiagnosticItem{
							Code:    contract.CodeRoleUnknown,
							Message: "role is not supported",
						},
					},
				}
			},
		})

		exitCode, stdout, stderr := executeRootCommandWithExit(
			t,
			deps,
			"roles", "show", "dream", "-o", "json",
		)
		if exitCode != agentidentity.ExitUnavailable || stdout != "" {
			t.Fatalf("roles show unknown exit/stdout = %d/%q, want nonzero/empty", exitCode, stdout)
		}
		var payload contract.ErrorPayload
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(role error) error = %v; stderr=%s", err, stderr)
		}
		if payload.Diagnostic == nil || payload.Diagnostic.Code != contract.CodeRoleUnknown {
			t.Fatalf("roles show unknown payload = %#v, want role_unknown", payload)
		}
	})
}
