package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	apitest "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/tools/builtin"
)

const (
	nativeRecoveryToken          = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	nativeCheckpointListInput    = `{"workspace":"ws-1","session_id":"sess-1","q":"full prompt","limit":2,"cursor":"page"}`
	nativeCheckpointPreviewInput = `{"workspace":"ws-1","session_id":"sess-1","message_id":"msg","files_limit":1,"files_cursor":"page"}`
	nativeCheckpointRestoreInput = `{"workspace":"ws-1","session_id":"sess-1","message_id":"msg","expected_epoch":0,` +
		`"expected_generation":2,"expected_max_sequence":7,"idempotency_key":"rewind","restore_files":true,` +
		`"expected_restore_plan_digest":"sha256:plan","stop_if_running":true,"expected_turn_id":"turn"}`
)

func testNativeCheckpointTools(t *testing.T) {
	t.Helper()
	t.Parallel()
	t.Run("Should bind operator recovery to the inspected records", testNativeCheckpointRecovery)
	t.Run("Should preserve reusable draft content in both rewind views", testNativeCheckpointDraft)
	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDSessionCheckpoints, toolspkg.ToolIDSessionRewindPreview, toolspkg.ToolIDSessionRewind,
	} {
		if scope, ok := builtin.RemoteToolScope(id.String()); !ok || scope != remoteproto.ScopeSessions {
			t.Fatalf("remote scope for %s = %q, %t", id, scope, ok)
		}
	}
	for _, tc := range []struct {
		name        string
		read, write bool
	}{
		{"sessions only", false, false}, {"file read", true, false}, {"file write without read", false, true}, {"file read and write", true, true},
	} {
		t.Run("Should restrict results for "+tc.name, func(t *testing.T) {
			t.Parallel()
			scopes := []remoteproto.Scope{remoteproto.ScopeSessions}
			if tc.read {
				scopes = append(scopes, remoteproto.ScopeFilesR)
			}
			if tc.write {
				scopes = append(scopes, remoteproto.ScopeFilesW)
			}
			ctx := apitest.RemoteRequestContext(t, scopes...)
			sessions := nativeTestSessionManager("ws-1")
			sessions.SessionOwnerFn = func(_ context.Context, id string) (store.SessionOwner, error) {
				owner := store.SessionOwner{SessionID: id, WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID}
				if id == "hidden" {
					owner.ProfileID = "foreign-profile"
				}
				if id == "foreign" {
					owner.WorkspaceID = "ws-2"
				}
				return owner, nil
			}
			conflicts := []session.CheckpointConflict{
				{SessionID: "visible", Title: "token=secret-title"},
				{SessionID: "hidden", Title: "private title"},
			}
			var reads, writes int
			var failure string
			sessions.ListCheckpointsFn = func(_ context.Context, id string, opts session.ListCheckpointsOptions) (session.CheckpointsResult, error) {
				reads++
				if id != "sess-1" || opts.Query != "full prompt" || opts.Limit != 2 || opts.Cursor != "page" ||
					opts.Access.DenyFileRead == tc.read {
					t.Fatalf("list %q = %+v", id, opts)
				}
				return session.CheckpointsResult{
					SessionID:           id,
					MaxSequence:         7,
					NextCursor:          "next",
					ConflictingSessions: conflicts,
					Checkpoints: []session.Checkpoint{
						{MessageID: "msg", PromptPreview: "token=secret-prompt", CheckoutRoot: "/private/repo"},
					},
				}, nil
			}
			sessions.PreviewRewindFn = func(_ context.Context, id string, opts session.PreviewRewindOptions) (session.RewindPreview, error) {
				reads++
				if id != "sess-1" || opts.MessageID != "msg" || opts.FilesLimit != 1 || opts.FilesCursor != "page" ||
					opts.Access.DenyFileRead == tc.read ||
					!opts.Access.CanReadSession("visible") ||
					opts.Access.CanReadSession("hidden") ||
					opts.Access.CanReadSession("foreign") {
					t.Fatalf("preview %q = %+v", id, opts)
				}
				return session.RewindPreview{
					TargetMessageID:      "msg",
					TargetPromptPreview:  "token=secret-prompt",
					RecoveryCheckoutRoot: "/workspace",
					RecoveryToken:        nativeRecoveryToken,
					MaxSequence:          7,
					ConflictingSessions:  conflicts,
					RestorePlanDigest:    "sha256:plan",
					FileRestoreEligible:  true,
					FilesToRestore:       []sessioncheckpoint.FileChange{{Path: "private/file.go", Action: "modified"}},
				}, nil
			}
			sessions.RewindFn = func(_ context.Context, id string, opts session.ConversationRewindOptions) (session.ConversationRewindResult, error) {
				writes++
				if !tc.write || id != "sess-1" || !opts.RestoreFiles || !opts.StopIfRunning ||
					opts.ExpectedTurnID != "turn" ||
					opts.ExpectedRestorePlanDigest != "sha256:plan" ||
					opts.Access.DenyFileRead == tc.read {
					t.Fatalf("rewind %q = %+v", id, opts)
				}
				return session.ConversationRewindResult{}, &session.RewindError{
					Code: failure,
					Details: map[string]string{
						"path":                   "private/file.go",
						"visible_conflict_count": "1",
						"has_hidden_conflicts":   "true",
						"rolled_back":            "true",
						"recovery_checkout_root": "/workspace",
						"recovery_token":         nativeRecoveryToken,
					},
				}
			}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Sessions: sessions, Workspaces: nativeTestWorkspaceService(t),
			}, nativeApproveAllPolicyInputs())
			scope := toolspkg.Scope{Operator: true, WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID}
			call := func(id toolspkg.ToolID, input string, view toolspkg.ResultView) (toolspkg.ToolResult, error) {
				t.Helper()
				return registry.Call(
					ctx,
					scope,
					toolspkg.CallRequest{ToolID: id, Input: json.RawMessage(input), View: view},
				)
			}
			for _, view := range []toolspkg.ResultView{toolspkg.ResultViewCompact, toolspkg.ResultViewFull} {
				list, err := call(toolspkg.ToolIDSessionCheckpoints, nativeCheckpointListInput, view)
				if err != nil {
					t.Fatalf("checkpoints: %v", err)
				}
				preview, err := call(toolspkg.ToolIDSessionRewindPreview, nativeCheckpointPreviewInput, view)
				if err != nil {
					t.Fatalf("preview: %v", err)
				}
				requireNativeCheckpointReads(t, list, preview, tc.read)
			}
			for _, id := range []string{"hidden", "foreign"} {
				for tool, input := range map[toolspkg.ToolID]string{
					toolspkg.ToolIDSessionCheckpoints:   nativeCheckpointListInput,
					toolspkg.ToolIDSessionRewindPreview: nativeCheckpointPreviewInput,
				} {
					_, err := call(tool, strings.Replace(input, "sess-1", id, 1), toolspkg.ResultViewCompact)
					requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
				}
			}
			if reads != 4 || writes != 0 {
				t.Fatalf("checkpoint calls = %d reads and %d writes", reads, writes)
			}
			if !tc.write {
				_, err := call(toolspkg.ToolIDSessionRewind, nativeCheckpointRestoreInput, toolspkg.ResultViewCompact)
				requireNativeCheckpointFailure(t, err, "remote_scope_required", http.StatusForbidden, nil)
				if writes != 0 {
					t.Fatalf("unauthorized restores = %d", writes)
				}
				return
			}
			var recovery map[string]string
			changed := map[string]string{"refresh_preview": "true"}
			if tc.read {
				recovery = map[string]string{
					"recovery_checkout_root": "/workspace",
					"recovery_token":         nativeRecoveryToken,
				}
				changed["recovery_checkout_root"] = "/workspace"
				changed["recovery_token"] = nativeRecoveryToken
			}
			for _, refusal := range []struct {
				code    string
				status  int
				details map[string]string
			}{
				{"rewind_plan_changed", http.StatusConflict, changed},
				{"rewind_recovery_incomplete", http.StatusConflict, recovery},
				{"rewind_shared_workspace", http.StatusConflict, map[string]string{"has_hidden_conflicts": "true", "visible_conflict_count": "1"}},
				{"rewind_file_restore_failed", http.StatusInternalServerError, map[string]string{"rolled_back": "true"}},
			} {
				failure = refusal.code
				_, err := call(toolspkg.ToolIDSessionRewind, nativeCheckpointRestoreInput, toolspkg.ResultViewCompact)
				requireNativeCheckpointFailure(t, err, refusal.code, refusal.status, refusal.details)
			}
			if writes != 4 {
				t.Fatalf("restore calls = %d", writes)
			}
		})
	}
}

func requireNativeCheckpointReads(t *testing.T, list, preview toolspkg.ToolResult, read bool) {
	t.Helper()
	for _, result := range []toolspkg.ToolResult{list, preview} {
		body := string(result.Structured)
		if strings.Contains(body, "secret-") || strings.Contains(body, "private title") ||
			strings.Contains(body, "private/") != read {
			t.Fatalf("checkpoint visibility = %s", body)
		}
	}
	var page contract.SessionCheckpointsResponse
	if err := json.Unmarshal(list.Structured, &page); err != nil {
		t.Fatal(err)
	}
	if page.SessionID != "sess-1" || page.MaxSequence != 7 || page.NextCursor != "next" || len(page.Checkpoints) != 1 ||
		page.Checkpoints[0].MessageID != "msg" || !page.HasHiddenConflicts || len(page.ConflictingSessions) != 1 || page.ConflictingSessions[0].SessionID != "visible" {
		t.Fatalf("checkpoints = %s", list.Structured)
	}
	var plan contract.SessionRewindPreviewResponse
	if err := json.Unmarshal(preview.Structured, &plan); err != nil {
		t.Fatal(err)
	}
	if plan.TargetMessageID != "msg" || plan.MaxSequence != 7 || !plan.HasHiddenConflicts ||
		len(plan.ConflictingSessions) != 1 ||
		plan.ConflictingSessions[0].SessionID != "visible" ||
		plan.FileRestoreEligible != read ||
		(plan.RecoveryCheckoutRoot == "/workspace") != read ||
		(plan.RecoveryToken == nativeRecoveryToken) != read ||
		(!read && (plan.RecoveryToken != "" || plan.RecoveryCheckoutRoot != "")) ||
		(plan.RestorePlanDigest != "") != read ||
		(len(plan.FilesToRestore) == 1) != read ||
		(!read && plan.FileRestoreIneligibleReason != "files_read_scope_required") {
		t.Fatalf("preview = %s", preview.Structured)
	}
}

func requireNativeCheckpointFailure(t *testing.T, err error, code string, status int, want map[string]string) {
	t.Helper()
	refusal, ok := errors.AsType[*toolspkg.ToolError](err)
	if !ok || string(refusal.Code) != code || refusal.HTTPStatus != status ||
		strings.Contains(refusal.PublicMessage, "private/") ||
		len(refusal.RemoteDetails) != len(want) {
		t.Fatalf("rewind error = %+v, want %s (%d)", err, code, status)
	}
	for key, value := range want {
		var got string
		if err := json.Unmarshal(refusal.RemoteDetails[key], &got); err != nil || got != value {
			t.Fatalf("detail %q = %q, %v, want %q", key, got, err, value)
		}
	}
}

func testNativeCheckpointRecovery(t *testing.T) {
	t.Helper()
	t.Parallel()
	const id = toolspkg.ToolIDSessionCheckpointsRecover
	if scope, ok := builtin.RemoteToolScope(id.String()); !ok || scope != remoteproto.ScopeFilesW {
		t.Fatalf("remote scope for %s = %q, %t", id, scope, ok)
	}
	sessions := nativeTestSessionManager("ws-1")
	calls := 0
	ids := []string{"rec-1", "rec-2"}
	sessions.RecoverCheckoutRewindFn = func(
		_ context.Context, workspaceID, profile, root, token string, acknowledge bool,
	) (session.CheckoutRecoveryResult, error) {
		calls++
		if workspaceID != "ws-1" || profile != store.DefaultProfileID || root != "/workspace" || !acknowledge {
			t.Fatalf("recovery = %q %q %q %t", workspaceID, profile, root, acknowledge)
		}
		if token == "stale" {
			return session.CheckoutRecoveryResult{}, &session.RewindError{
				Code:    "rewind_plan_changed",
				Details: map[string]string{"recovery_checkout_root": root, "recovery_token": nativeRecoveryToken},
			}
		}
		if token != nativeRecoveryToken {
			t.Fatalf("unexpected recovery token %q", token)
		}
		return session.CheckoutRecoveryResult{
			AcknowledgedRecords: 2, AcknowledgedRecoveryIDs: ids, UnpinnedRefs: 1, PendingCleanupRefs: 1,
		}, nil
	}
	registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
		Sessions: sessions, Workspaces: nativeTestWorkspaceService(t),
	}, nativeApproveAllPolicyInputs())
	operator := toolspkg.Scope{Operator: true, WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID}
	agent := operator
	agent.SessionID = "sess-1"
	input := `{"workspace":"ws-1","checkout_root":"/workspace","acknowledge":true,` +
		`"recovery_token":"` + nativeRecoveryToken + `"}`
	call := func(ctx context.Context, scope toolspkg.Scope, body string) (toolspkg.ToolResult, error) {
		t.Helper()
		return registry.Call(ctx, scope, toolspkg.CallRequest{ToolID: id, Input: json.RawMessage(body)})
	}
	_, err := call(t.Context(), agent, input)
	requireNativeCheckpointFailure(t, err, "operator_only", http.StatusForbidden, nil)
	_, err = call(core.ContextWithAppToken(t.Context(), apptoken.Token{}), operator, input)
	requireNativeCheckpointFailure(t, err, "operator_only", http.StatusForbidden, nil)
	_, err = (&nativeComputerForwarder{}).ResolveComputer(t.Context(), agent,
		toolspkg.Descriptor{ID: id}, toolspkg.CallRequest{ToolID: id, ForwardComputer: "remote"})
	requireNativeCheckpointFailure(t, err, "operator_only", http.StatusForbidden, nil)
	_, err = call(apitest.RemoteRequestContext(t, remoteproto.ScopeFilesR), operator, input)
	requireNativeCheckpointFailure(t, err, "remote_scope_required", http.StatusForbidden, nil)
	for _, invalid := range []string{
		`{"workspace":"ws-1","checkout_root":"/workspace","acknowledge":true}`,
		strings.Replace(input, nativeRecoveryToken, " ", 1),
		strings.Replace(input, "/workspace", "relative", 1),
		strings.Replace(input, "true", "false", 1),
	} {
		_, err = call(t.Context(), operator, invalid)
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
	}
	if calls != 0 {
		t.Fatalf("invalid requests reached recovery %d times", calls)
	}
	stale := strings.Replace(input, nativeRecoveryToken, "stale", 1)
	_, err = call(apitest.RemoteRequestContext(t, remoteproto.ScopeFilesW), operator, stale)
	requireNativeCheckpointFailure(t, err, "rewind_plan_changed", http.StatusConflict,
		map[string]string{"refresh_preview": "true"})
	_, err = call(t.Context(), operator, stale)
	requireNativeCheckpointFailure(t, err, "rewind_plan_changed", http.StatusConflict, map[string]string{
		"refresh_preview": "true", "recovery_checkout_root": "/workspace", "recovery_token": nativeRecoveryToken,
	})
	result, err := call(t.Context(), operator, input)
	if err != nil {
		t.Fatal(err)
	}
	var receipt contract.CheckoutRewindRecoverResponse
	if err := json.Unmarshal(result.Structured, &receipt); err != nil {
		t.Fatal(err)
	}
	if calls != 3 || !receipt.Recovered || receipt.CheckoutRoot != "/workspace" ||
		!slices.Equal(receipt.AcknowledgedRecoveryIDs, ids) || receipt.AcknowledgedRecords != 2 ||
		receipt.UnpinnedRefs != 1 || receipt.PendingCleanupRefs != 1 {
		t.Fatalf("recovery calls = %d, receipt = %s", calls, result.Structured)
	}
}

func testNativeCheckpointDraft(t *testing.T) {
	t.Helper()
	t.Parallel()
	const prompt = "Use the fixture AbCdEf0123456789GhIjKlMnOpQrStUvWxYz.\n  Preserve this line.\n"
	sessions := nativeTestSessionManager("ws-1")
	sessions.RewindFn = func(
		_ context.Context, id string, _ session.ConversationRewindOptions,
	) (session.ConversationRewindResult, error) {
		return session.ConversationRewindResult{
			Session: apitest.NewSession(id), TargetMessageID: "msg",
			DraftText: prompt + "token=secret-draft compozy_claim_secret-123",
		}, nil
	}
	registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
		Sessions: sessions, Workspaces: nativeTestWorkspaceService(t),
	}, nativeApproveAllPolicyInputs())
	scope := toolspkg.Scope{Operator: true, WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID}
	for _, view := range []toolspkg.ResultView{toolspkg.ResultViewCompact, toolspkg.ResultViewFull} {
		result, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionRewind, Input: json.RawMessage(nativeCheckpointRestoreInput), View: view,
		})
		if err != nil {
			t.Fatal(err)
		}
		var receipt contract.SessionConversationRewindResponse
		if err := json.Unmarshal(result.Structured, &receipt); err != nil {
			t.Fatal(err)
		}
		draft := receipt.Rewind.DraftText
		if !strings.HasPrefix(draft, prompt) || strings.Contains(draft, "secret") ||
			strings.Contains(result.Preview, prompt) {
			t.Fatalf("draft = %q, preview = %q", draft, result.Preview)
		}
	}
}
