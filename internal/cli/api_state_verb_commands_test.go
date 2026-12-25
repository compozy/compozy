package cli

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/resources"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestAPIStateTransitionCommandsExposeExactLeaves(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
	}{
		{name: "ShouldExposeAgentHeartbeatWake", args: []string{"agent", "heartbeat", "wake"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := newRootCommand(commandDeps{})
			cmd, remaining, err := root.Find(tt.args)
			if err != nil {
				t.Fatalf("Find(%v) error = %v", tt.args, err)
			}
			if len(remaining) != 0 {
				t.Fatalf("Find(%v) remaining args = %v, want none", tt.args, remaining)
			}
			if cmd == nil {
				t.Fatalf("Find(%v) command = nil", tt.args)
			}
			if got := strings.TrimSpace(cmd.CommandPath()); got != "compozy "+strings.Join(tt.args, " ") {
				t.Fatalf("command path = %q, want %q", got, "compozy "+strings.Join(tt.args, " "))
			}
		})
	}
}

func TestAPIStateTransitionCommandsCallDaemonClient(t *testing.T) {
	t.Parallel()

	t.Run("ShouldApproveSessionThroughUDSClient", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			approveSessionFn: func(_ context.Context, id string, request SessionApprovalRequest) (SessionApprovalRecord, error) {
				if id != "sess-1" {
					t.Fatalf("session id = %q, want sess-1", id)
				}
				if request.RequestID != "req-1" || request.Decision != "allow-once" {
					t.Fatalf("approval request = %#v", request)
				}
				return SessionApprovalRecord{
					Outcome:   "applied",
					RequestID: request.RequestID,
					Decision:  request.Decision,
				}, nil
			},
		}
		stdout, stderr, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"session",
			"approve",
			"sess-1",
			"--request-id",
			"req-1",
			"--decision",
			"allow-once",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("session approve error = %v; stderr=%s", err, stderr)
		}
		var payload struct {
			SessionID string `json:"session_id"`
			Outcome   string `json:"outcome"`
			RequestID string `json:"request_id"`
			Decision  string `json:"decision"`
		}
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("decode stdout %q: %v", stdout, err)
		}
		if payload.SessionID != "sess-1" || payload.Outcome != "applied" ||
			payload.RequestID != "req-1" || payload.Decision != "allow-once" {
			t.Fatalf("session approval payload = %#v", payload)
		}
	})

	t.Run("ShouldDeleteResourceThroughUDSClient", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			deleteResourceFn: func(_ context.Context, kind string, id string, request ResourceDeleteRequest) error {
				if kind != "agent" || id != "general" || request.ExpectedVersion != 7 {
					t.Fatalf("delete resource = %q/%q %#v, want agent/general version 7", kind, id, request)
				}
				return nil
			},
		}
		stdout, stderr, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"resource",
			"delete",
			"agent",
			"general",
			"--expected-version",
			"7",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("resource delete error = %v; stderr=%s", err, stderr)
		}
		var payload struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("decode stdout %q: %v", stdout, err)
		}
		if payload.Status != "deleted" {
			t.Fatalf("delete payload = %#v", payload)
		}
	})

	t.Run("ShouldPutResourceThroughUDSClient", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			putResourceFn: func(_ context.Context, kind string, id string, request ResourcePutRequest) (ResourceRecord, error) {
				if kind != "agent" || id != "general" {
					t.Fatalf("put resource = %q/%q, want agent/general", kind, id)
				}
				if request.Scope.Kind != resources.ResourceScopeKindWorkspace || request.Scope.ID != "ws-1" {
					t.Fatalf("resource scope = %#v, want workspace ws-1", request.Scope)
				}
				if string(request.Spec) != `{"name":"general"}` {
					t.Fatalf("resource spec = %s, want compact general spec", request.Spec)
				}
				return ResourceRecord{
					Kind:    resources.ResourceKind("agent"),
					ID:      "general",
					Version: 1,
					Scope: resources.ResourceScope{
						Kind: resources.ResourceScopeKindWorkspace,
						ID:   "ws-1",
					},
					Spec:      request.Spec,
					CreatedAt: time.Unix(1, 0).UTC(),
					UpdatedAt: time.Unix(2, 0).UTC(),
				}, nil
			},
		}
		stdout, stderr, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"resource",
			"put",
			"agent",
			"general",
			"--scope",
			"workspace",
			"--workspace",
			"ws-1",
			"--spec",
			`{"name":"general"}`,
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("resource put error = %v; stderr=%s", err, stderr)
		}
		var payload struct {
			Record ResourceRecord `json:"record"`
		}
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("decode stdout %q: %v", stdout, err)
		}
		if payload.Record.ID != "general" || payload.Record.Version != 1 {
			t.Fatalf("put payload = %#v", payload)
		}
	})

	t.Run("ShouldEnableAndDisableSkillsThroughUDSClient", func(t *testing.T) {
		t.Parallel()

		var calls []string
		client := &stubClient{
			enableSkillFn: func(_ context.Context, name string, query SkillQuery) (SkillActionRecord, error) {
				calls = append(calls, "enable:"+name+":"+query.Workspace)
				return SkillActionRecord{OK: true}, nil
			},
			disableSkillFn: func(_ context.Context, name string, query SkillQuery) (SkillActionRecord, error) {
				calls = append(calls, "disable:"+name+":"+query.Workspace)
				return SkillActionRecord{OK: true}, nil
			},
		}
		deps := newWorkspaceTestDeps(t, client)
		if _, stderr, err := executeRootCommand(
			t,
			deps,
			"skill",
			"enable",
			"qa",
			"--workspace",
			"ws-1",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("skill enable error = %v; stderr=%s", err, stderr)
		}
		if _, stderr, err := executeRootCommand(
			t,
			deps,
			"skill",
			"disable",
			"qa",
			"--workspace",
			"ws-1",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("skill disable error = %v; stderr=%s", err, stderr)
		}
		if want := []string{"enable:qa:ws-1", "disable:qa:ws-1"}; !reflect.DeepEqual(calls, want) {
			t.Fatalf("skill calls = %#v, want %#v", calls, want)
		}
	})

	t.Run("ShouldApproveToolThroughUDSClient", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			createToolApprovalFn: func(_ context.Context, id string, request ToolApprovalRequest) (ToolApprovalRecord, error) {
				if id != toolspkg.ToolIDToolInfo.String() {
					t.Fatalf("tool id = %q, want %q", id, toolspkg.ToolIDToolInfo)
				}
				if request.SessionID != "sess-1" || request.WorkspaceID != "ws-1" || request.AgentName != "general" {
					t.Fatalf("tool approval scope = %#v", request)
				}
				if string(request.Input) != `{"tool_id":"compozy__skill_view"}` {
					t.Fatalf("tool approval input = %s", request.Input)
				}
				return ToolApprovalRecord{
					ApprovalToken: "compozy_tool_approval_test",
					ToolID:        toolspkg.ToolIDToolInfo,
					InputDigest:   "sha256:test",
					ExpiresAt:     time.Unix(3, 0).UTC(),
				}, nil
			},
		}
		stdout, stderr, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"tool",
			"approve",
			toolspkg.ToolIDToolInfo.String(),
			"--session",
			"sess-1",
			"--workspace",
			"ws-1",
			"--agent",
			"general",
			"--input",
			`{"tool_id":"compozy__skill_view"}`,
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("tool approve error = %v; stderr=%s", err, stderr)
		}
		var payload struct {
			Approval ToolApprovalRecord `json:"approval"`
		}
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("decode stdout %q: %v", stdout, err)
		}
		if payload.Approval.ApprovalToken != "compozy_tool_approval_test" {
			t.Fatalf("tool approval payload = %#v", payload)
		}
	})
}

func TestResourceLanguage(t *testing.T) {
	t.Run("Should present resource kinds and provenance without rewriting IDs or specs", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		item := ResourceRecord{
			Kind: "agent", ID: "running", Version: 1234,
			Scope:  resources.ResourceScope{Kind: "profile", ID: "active"},
			Owner:  resources.ResourceOwner{Kind: "operator", ID: "pending"},
			Source: resources.ResourceSource{Kind: "extension", ID: "user"},
			Spec:   json.RawMessage(`{"state":"running"}`), CreatedAt: fixedTestNow, UpdatedAt: fixedTestNow,
		}
		for _, bundle := range []outputBundle{resourceBundle(item), resourceListBundle([]ResourceRecord{item})} {
			got, err := bundle.human()
			for _, want := range []string{
				"agente (agent)", "running", "1.234", "perfil:active", "operador:pending", "extensão:user",
			} {
				if err != nil || !strings.Contains(got, want) {
					t.Fatalf("human record = %q, want %q, err = %v", got, want, err)
				}
			}
			toon, err := bundle.toon()
			if err != nil || !strings.Contains(toon, "profile:active") || !strings.Contains(toon, "1234") ||
				!strings.Contains(toon, "extension:user") || strings.Contains(toon, "agente (agent)") {
				t.Fatalf("TOON = %q, err = %v", toon, err)
			}
		}
		got, err := resourceBundle(item).human()
		if err != nil || !strings.Contains(got, "03/04/2026") || !strings.Contains(got, string(item.Spec)) {
			t.Fatalf("resource detail = %q, err = %v", got, err)
		}
	})

	t.Run("Should preserve extension kinds and IDs in removal reports", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := resourceDeleteBundle("custom.running", "active", 1234)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "custom.running") || !strings.Contains(got, "active") ||
			!strings.Contains(got, "excluído") || !strings.Contains(got, "1.234") {
			t.Fatalf("human result = %q, err = %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "deleted") || !strings.Contains(toon, "1234") {
			t.Fatalf("TOON = %q, err = %v", toon, err)
		}
	})
}

func TestResourceValidationLanguage(t *testing.T) {
	t.Run("Should keep the rejected scope value and the validation cause", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newWorkspaceTestDeps(t, &stubClient{})
		_, _, err := executeRootCommand(t, deps, "resource", "list", "--scope-kind", "active")
		if !errors.Is(err, resources.ErrValidation) || !strings.Contains(err.Error(), "scope_kind") {
			t.Fatalf("scope error = %v", err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, `--scope-kind: "active"`) ||
			!strings.Contains(got, "user, workspace, profile ou workspace_profile") {
			t.Fatalf("human scope error = %q", got)
		}
	})

	t.Run("Should keep JSON syntax errors when the spec flag is invalid", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := compactResourceJSON("spec", "{")
		syntax, ok := errors.AsType[*json.SyntaxError](err)
		if !ok || !strings.Contains(err.Error(), "invalid --spec JSON") {
			t.Fatalf("spec error = %v", err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "JSON inválido em --spec: "+syntax.Error()) {
			t.Fatalf("human spec error = %q", got)
		}
	})
}
