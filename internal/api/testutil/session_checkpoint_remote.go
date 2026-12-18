package testutil

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
)

const checkpointPreviewPath = "/rewind/preview"
const sensitiveCheckoutRoot = "/tmp/token=super-secret"

type remoteRewindCase struct {
	name        string
	read, write bool
}

type checkpointRequest func(method, path, body string) *httptest.ResponseRecorder

func runRemoteRewind(t *testing.T, router checkpointRouter) {
	t.Helper()
	for _, tc := range []remoteRewindCase{
		{"sessions only", false, false},
		{"file read", true, false},
		{"file write without read", false, true},
		{"file read and write", true, true},
	} {
		t.Run("Should apply remote permissions for "+tc.name, func(t *testing.T) {
			t.Parallel()
			scopes := []remoteproto.Scope{remoteproto.ScopeSessions}
			if tc.read {
				scopes = append(scopes, remoteproto.ScopeFilesR)
			}
			if tc.write {
				scopes = append(scopes, remoteproto.ScopeFilesW)
			}
			ctx := RemoteRequestContext(t, scopes...)
			manager := checkpointManager()

			tc.stubReads(t, manager)
			var calls int
			var code string
			tc.stubRestore(t, manager, &calls, &code)
			engine := router(t, manager, true)
			request := func(method, path, body string) *httptest.ResponseRecorder {
				t.Helper()
				req := httptest.NewRequestWithContext(ctx, method, checkpointBase+path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				engine.ServeHTTP(rec, req)
				return rec
			}

			tc.requireReadAccess(t, request)
			if !tc.write {
				requireCheckpointError(
					t,
					request(http.MethodPost, "/rewind", checkpointRestore),
					http.StatusForbidden,
					"remote_scope_required",
				)
				if calls != 0 {
					t.Fatalf("unauthorized restores = %d", calls)
				}
				return
			}

			tc.requireRestore(t, request, &code)
		})
	}
}

func (tc remoteRewindCase) stubReads(t *testing.T, manager *StubSessionManager) {
	t.Helper()
	manager.ListCheckpointsFn = func(
		_ context.Context, id string, opts session.ListCheckpointsOptions,
	) (session.CheckpointsResult, error) {
		if opts.Access.DenyFileRead == tc.read || opts.Limit != 50 {
			t.Fatalf("list options = %+v", opts)
		}
		return session.CheckpointsResult{
			SessionID:           id,
			Checkpoints:         []session.Checkpoint{{MessageID: checkpointMessageID, CheckoutRoot: "/private/repo"}},
			ConflictingSessions: checkpointPreview().ConflictingSessions,
		}, nil
	}
	manager.PreviewRewindFn = func(
		_ context.Context, _ string, opts session.PreviewRewindOptions,
	) (session.RewindPreview, error) {
		if opts.FilesLimit != 200 || opts.Access.DenyFileRead == tc.read ||
			!opts.Access.CanReadSession(checkpointVisibleID) ||
			opts.Access.CanReadSession("hidden") {
			t.Fatal("preview received incorrect access")
		}
		if opts.MessageID == "blocked" || opts.MessageID == "sensitive" {
			root := "/private/checkout"
			if opts.MessageID == "sensitive" {
				root = sensitiveCheckoutRoot
			}
			return session.RewindPreview{
				TargetMessageID:             opts.MessageID,
				FileRestoreIneligibleReason: "recovery_incomplete",
				RecoveryCheckoutRoot:        root,
				RecoveryToken:               checkpointToken,
			}, nil
		}
		return checkpointPreview(), nil
	}
}

func (tc remoteRewindCase) stubRestore(t *testing.T, manager *StubSessionManager, calls *int, code *string) {
	t.Helper()
	manager.RewindFn = func(
		_ context.Context, id string, opts session.ConversationRewindOptions,
	) (session.ConversationRewindResult, error) {
		if !opts.RestoreFiles {
			if opts.StopIfRunning || opts.ExpectedTurnID != "" || opts.ExpectedRestorePlanDigest != "" {
				t.Fatalf("unexpected options for conversation rewind: %+v", opts)
			}
			return session.ConversationRewindResult{
				Session:         NewSession(id),
				TargetMessageID: opts.MessageID,
			}, nil
		}
		(*calls)++
		if !tc.write || !opts.StopIfRunning || opts.ExpectedTurnID != "turn" ||
			opts.ExpectedRestorePlanDigest != checkpointPlanDigest || opts.Access.DenyFileRead == tc.read {
			t.Fatalf("restore %q = %+v", id, opts)
		}
		if *code != "" {
			details := map[string]string{
				checkpointPathKey:        checkpointPrivateFile,
				"visible_conflict_count": "1", "has_hidden_conflicts": checkpointTrue,
				"recovery_checkout_root": fixtureWorkspace,
			}
			if *code == checkpointRecoveryIncomplete {
				details["recovery_token"] = checkpointToken
			}
			return session.ConversationRewindResult{}, &session.RewindError{Code: *code, Details: details}
		}
		return session.ConversationRewindResult{
			Session:           NewSession(id),
			FilesRestored:     true,
			StoppedActiveTurn: true,
			DiscardedTurns:    2,
			DiscardedMessages: 4,
			RestorePlanDigest: checkpointPlanDigest,
		}, nil
	}
}

func (tc remoteRewindCase) requireReadAccess(t *testing.T, request checkpointRequest) {
	t.Helper()
	rec := request(http.MethodGet, "/checkpoints", "")
	var page contract.SessionCheckpointsResponse
	DecodeJSONResponse(t, rec, &page)
	if rec.Code != http.StatusOK || !page.HasHiddenConflicts || len(page.ConflictingSessions) != 1 ||
		page.ConflictingSessions[0].SessionID != checkpointVisibleID ||
		strings.Contains(rec.Body.String(), "private/") != tc.read ||
		strings.Contains(rec.Body.String(), "Secret title") {
		t.Fatalf("remote checkpoints = %d %s", rec.Code, rec.Body)
	}
	requireCheckpointPreview(t, request(http.MethodPost, checkpointPreviewPath, `{"message_id":"msg"}`), tc.read)
	rec = request(http.MethodPost, checkpointPreviewPath, `{"message_id":"blocked"}`)
	var blocked contract.SessionRewindPreviewResponse
	DecodeJSONResponse(t, rec, &blocked)
	if rec.Code != http.StatusOK || (blocked.RecoveryCheckoutRoot == "/private/checkout") != tc.read ||
		(blocked.RecoveryToken == checkpointToken) != tc.read ||
		strings.Contains(rec.Body.String(), "recovery_token") != tc.read ||
		strings.Contains(rec.Body.String(), "recovery_checkout_root") != tc.read {
		t.Fatalf("recovery preview = %d %s", rec.Code, rec.Body)
	}
	rec = request(http.MethodPost, checkpointPreviewPath, `{"message_id":"sensitive"}`)
	var sensitive contract.SessionRewindPreviewResponse
	DecodeJSONResponse(t, rec, &sensitive)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "recovery_checkout_root") ||
		(sensitive.RecoveryToken == checkpointToken) != tc.read || (!tc.read && sensitive.RecoveryToken != "") {
		t.Fatalf("redacted recovery preview = %d %s", rec.Code, rec.Body)
	}
	rec = request(http.MethodPost, "/rewind", `{`+checkpointFences+`}`)
	var conversation contract.SessionConversationRewindResponse
	DecodeJSONResponse(t, rec, &conversation)
	if rec.Code != http.StatusOK || conversation.Rewind.TargetMessageID != checkpointMessageID ||
		conversation.Rewind.FilesRestored {
		t.Fatalf("conversation rewind = %d %s", rec.Code, rec.Body)
	}
}

func (tc remoteRewindCase) requireRestore(t *testing.T, request checkpointRequest, code *string) {
	t.Helper()
	for _, failure := range []string{
		checkpointPlanChanged, "rewind_shared_workspace", checkpointRecoveryIncomplete,
	} {
		*code = failure
		refusal := requireCheckpointError(
			t,
			request(http.MethodPost, "/rewind", checkpointRestore),
			http.StatusConflict,
			failure,
		)
		tc.requireRestoreDetails(t, failure, refusal.Details)
	}
	*code = ""
	rec := request(http.MethodPost, "/rewind", checkpointRestore)
	var result contract.SessionConversationRewindResponse
	DecodeJSONResponse(t, rec, &result)
	if rec.Code != http.StatusOK || !result.Rewind.FilesRestored || !result.Rewind.StoppedActiveTurn ||
		result.Rewind.DiscardedTurns != 2 || result.Rewind.DiscardedMessages != 4 ||
		(result.Rewind.RestorePlanDigest != "") != tc.read {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body)
	}
}

func (tc remoteRewindCase) requireRestoreDetails(t *testing.T, failure string, details map[string]string) {
	t.Helper()
	if failure == checkpointRecoveryIncomplete &&
		((details["recovery_checkout_root"] == fixtureWorkspace) != tc.read ||
			(details["recovery_token"] == checkpointToken) != tc.read ||
			(!tc.read && len(details) != 0)) {
		t.Fatalf("recovery target for file read %t = %+v", tc.read, details)
	}
	if failure == checkpointPlanChanged &&
		(len(details) != 1 || details["refresh_preview"] != checkpointTrue) {
		t.Fatalf("plan details = %#v", details)
	}
	if failure == "rewind_shared_workspace" &&
		(len(details) != 2 || details["visible_conflict_count"] != "1" ||
			details["has_hidden_conflicts"] != checkpointTrue) {
		t.Fatalf("conflict details = %#v", details)
	}
}
