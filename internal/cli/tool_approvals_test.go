package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestToolApprovalLanguage(t *testing.T) {
	t.Run("Should translate the decision and date but preserve access scopes and identifiers", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		grant := toolApprovalGrantCLIRecord()
		grant.AccessScope = "active"
		bundle := toolApprovalGrantListBundle(ToolApprovalGrantListRecord{Grants: []ToolApprovalGrantRecord{grant}})
		text, err := bundle.human()
		if err != nil || !strings.Contains(text, "permitir") || !strings.Contains(text, "15/07/2026") ||
			!strings.Contains(text, "active") || !strings.Contains(text, grant.ToolID.String()) {
			t.Fatalf("grant output = %q, %v", text, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "allow") || !strings.Contains(toon, formatTime(grant.LastUsedAt)) {
			t.Fatalf("grant TOON = %q, %v", toon, err)
		}
	})
}

func TestToolApprovalGrantCommands(t *testing.T) {
	t.Parallel()

	t.Run("Should set an agent-wide approval as structured JSON", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			setToolApprovalGrantFn: func(
				_ context.Context,
				workspaceID string,
				request ToolApprovalGrantSetRequest,
			) (ToolApprovalGrantRecord, error) {
				if workspaceID != "ws-1" || request.ToolID != "compozy__approval_probe" {
					t.Fatalf("SetToolApprovalGrant workspace/tool = %q/%q", workspaceID, request.ToolID)
				}
				if request.Decision != toolspkg.ApprovalGrantAllow ||
					request.Scope != toolspkg.ApprovalGrantScopeAgent || request.AgentName != "codex" {
					t.Fatalf("SetToolApprovalGrant request = %#v, want agent-wide allow", request)
				}
				grant := toolApprovalGrantCLIRecord()
				grant.InputDigest = ""
				return grant, nil
			},
		}
		stdout, _, err := executeRootCommand(
			t,
			newDefaultProfileWorkspaceTestDeps(t, client),
			"tool",
			"approvals",
			"set",
			"compozy__approval_probe",
			"--workspace",
			"ws-1",
			"--decision",
			"allow",
			"--scope",
			"agent",
			"--agent",
			"codex",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("tool approvals set error = %v", err)
		}
		var payload ToolApprovalGrantRecord
		decodeJSONOutput(t, stdout, &payload)
		if payload.ID != "grant-1" || payload.AgentName != "codex" || payload.InputDigest != "" {
			t.Fatalf("tool approvals set payload = %#v, want agent-wide grant", payload)
		}
	})

	t.Run("Should reject an agent on tool-wide scope before calling the daemon", func(t *testing.T) {
		t.Parallel()

		_, _, err := executeRootCommand(
			t,
			newDefaultProfileWorkspaceTestDeps(t, &stubClient{}),
			"tool",
			"approvals",
			"set",
			"compozy__approval_probe",
			"--workspace",
			"ws-1",
			"--decision",
			"allow",
			"--scope",
			"tool",
			"--agent",
			"codex",
		)
		if err == nil {
			t.Fatal("tool approvals set with tool scope and agent error = nil")
		}
	})

	t.Run("Should list remembered approvals as structured JSON", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			listToolApprovalGrantsFn: func(
				_ context.Context,
				workspaceID string,
			) (ToolApprovalGrantListRecord, error) {
				if workspaceID != "ws-1" {
					t.Fatalf("ListToolApprovalGrants workspace_id = %q, want ws-1", workspaceID)
				}
				grant := toolApprovalGrantCLIRecord()
				return ToolApprovalGrantListRecord{Grants: []ToolApprovalGrantRecord{grant}, Total: 1}, nil
			},
		}
		stdout, _, err := executeRootCommand(
			t,
			newDefaultProfileWorkspaceTestDeps(t, client),
			"tool",
			"approvals",
			"list",
			"--workspace",
			"ws-1",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("tool approvals list error = %v", err)
		}
		var payload ToolApprovalGrantListRecord
		decodeJSONOutput(t, stdout, &payload)
		if payload.Total != 1 || len(payload.Grants) != 1 || payload.Grants[0].ID != "grant-1" {
			t.Fatalf("tool approvals list payload = %#v", payload)
		}
	})

	t.Run("Should revoke one remembered approval as structured JSON", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			revokeToolApprovalGrantFn: func(_ context.Context, workspaceID, id string) error {
				if workspaceID != "ws-1" || id != "grant-1" {
					t.Fatalf("RevokeToolApprovalGrant(%q, %q), want ws-1/grant-1", workspaceID, id)
				}
				return nil
			},
		}
		stdout, _, err := executeRootCommand(
			t,
			newDefaultProfileWorkspaceTestDeps(t, client),
			"tool",
			"approvals",
			"revoke",
			"grant-1",
			"--workspace",
			"ws-1",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("tool approvals revoke error = %v", err)
		}
		var payload struct {
			RevokedID   string `json:"revoked_id"`
			WorkspaceID string `json:"workspace_id"`
		}
		decodeJSONOutput(t, stdout, &payload)
		if payload.RevokedID != "grant-1" || payload.WorkspaceID != "ws-1" {
			t.Fatalf("tool approvals revoke payload = %#v", payload)
		}
	})

	t.Run("Should send the selected profile for set and revoke mutations", func(t *testing.T) {
		t.Parallel()

		const profileName = "marketing"
		client := &stubClient{
			listProfilesFn: func(context.Context) ([]contract.Profile, error) {
				return []contract.Profile{{ID: "profile-marketing", Name: profileName, State: "active"}}, nil
			},
			setToolApprovalGrantFn: func(
				ctx context.Context,
				_ string,
				_ ToolApprovalGrantSetRequest,
			) (ToolApprovalGrantRecord, error) {
				if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != profileName {
					t.Fatalf("SetToolApprovalGrant() profile = %q, want %q", got, profileName)
				}
				return toolApprovalGrantCLIRecord(), nil
			},
			revokeToolApprovalGrantFn: func(ctx context.Context, _, _ string) error {
				if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != profileName {
					t.Fatalf("RevokeToolApprovalGrant() profile = %q, want %q", got, profileName)
				}
				return nil
			},
		}
		deps := newWorkspaceTestDeps(t, client)
		if _, _, err := executeRootCommand(
			t, deps,
			"tool", "approvals", "set", "compozy__approval_probe",
			"--workspace", "ws-1", "--decision", "allow", "--scope", "tool",
			"--profile", profileName, "-o", "json",
		); err != nil {
			t.Fatalf("tool approvals set selected profile error = %v", err)
		}
		if _, _, err := executeRootCommand(
			t, deps,
			"tool", "approvals", "revoke", "grant-1",
			"--workspace", "ws-1", "--profile", profileName, "-o", "json",
		); err != nil {
			t.Fatalf("tool approvals revoke selected profile error = %v", err)
		}
	})

	t.Run("Should infer the workspace from cwd", func(t *testing.T) {
		t.Parallel()

		var listedWorkspaceID string
		client := &stubClient{
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				if ref != "/workspace/project" {
					t.Fatalf("GetWorkspace() ref = %q, want cwd", ref)
				}
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{ID: "ws-cwd", RootDir: ref},
				}, nil
			},
			listToolApprovalGrantsFn: func(
				_ context.Context,
				workspaceID string,
			) (ToolApprovalGrantListRecord, error) {
				listedWorkspaceID = workspaceID
				return ToolApprovalGrantListRecord{}, nil
			},
		}

		if _, _, err := executeRootCommand(
			t,
			newDefaultProfileWorkspaceTestDeps(t, client),
			"tool",
			"approvals",
			"list",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("tool approvals list error = %v", err)
		}
		if listedWorkspaceID != "ws-cwd" {
			t.Fatalf("ListToolApprovalGrants() workspace = %q, want ws-cwd", listedWorkspaceID)
		}
	})
}

func toolApprovalGrantCLIRecord() ToolApprovalGrantRecord {
	now := time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC)
	return ToolApprovalGrantRecord{
		ID:          "grant-1",
		ProfileName: "default",
		WorkspaceID: "ws-1",
		AgentName:   "codex",
		ToolID:      toolspkg.ToolID("compozy__approval_probe"),
		InputDigest: "sha256:abc",
		Decision:    toolspkg.ApprovalGrantAllow,
		CreatedAt:   now,
		LastUsedAt:  now,
	}
}
