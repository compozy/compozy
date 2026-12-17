package testutil

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

const (
	checkpointBase    = "/api/workspaces/ws-workspace/sessions/sess-123"
	checkpointFences  = `"message_id":"msg","idempotency_key":"idem","expected_epoch":0,"expected_generation":2,"expected_max_sequence":8`
	checkpointRestore = `{` + checkpointFences + `,"restore_files":true,"expected_restore_plan_digest":"sha256:plan","stop_if_running":true,"expected_turn_id":"turn"}`
)

type checkpointRouter func(t *testing.T, manager *StubSessionManager, remote bool) http.Handler

// RunCheckpointTransportTests verifies the same requests on HTTP and UDS.
func RunCheckpointTransportTests(t *testing.T, router checkpointRouter) {
	t.Helper()
	t.Run("Should select active events by default and honor explicit archive filters", func(t *testing.T) {
		t.Parallel()
		var got store.EventArchiveFilter
		manager := checkpointManager()
		manager.EventsFn = func(_ context.Context, _ string, query store.EventQuery) ([]store.SessionEvent, error) {
			got = query.Archive
			return nil, nil
		}
		engine := router(t, manager, false)
		for _, tc := range []struct {
			query string
			want  store.EventArchiveFilter
		}{
			{"", store.EventArchiveUnarchived}, {"?archive=active", store.EventArchiveUnarchived},
			{"?archive=archived", store.EventArchiveArchived}, {"?archive=all", store.EventArchiveAll},
		} {
			got = "unexpected"
			rec := PerformRequest(t, engine, http.MethodGet, checkpointBase+"/events"+tc.query, nil)
			if rec.Code != http.StatusOK || got != tc.want {
				t.Fatalf("events%s = %d %q, want %q: %s", tc.query, rec.Code, got, tc.want, rec.Body)
			}
		}
	})
	t.Run("Should route checkpoint search and file pagination without changing the session", func(t *testing.T) {
		t.Parallel()
		manager := checkpointManager()
		manager.ListCheckpointsFn = func(_ context.Context, id string, opts session.ListCheckpointsOptions) (session.CheckpointsResult, error) {
			if id != "sess-123" || opts.Query != "full prompt" || opts.Limit != 2 || opts.Access.DenyFileRead {
				t.Fatalf("list %q = %+v", id, opts)
			}
			if opts.Cursor == "old" {
				return session.CheckpointsResult{}, &session.RewindError{Code: "checkpoint_cursor_stale"}
			}
			if opts.Cursor != "page" {
				t.Fatalf("cursor = %q", opts.Cursor)
			}
			return session.CheckpointsResult{
				SessionID:   id,
				MaxSequence: 9,
				NextCursor:  "next",
				Checkpoints: []session.Checkpoint{{MessageID: "msg"}},
			}, nil
		}
		manager.PreviewRewindFn = func(_ context.Context, id string, opts session.PreviewRewindOptions) (session.RewindPreview, error) {
			if id != "sess-123" || opts.MessageID != "msg" || opts.FilesCursor != "files" || opts.FilesLimit != 1 ||
				opts.Access.DenyFileRead {
				t.Fatalf("preview %q = %+v", id, opts)
			}
			return checkpointPreview(), nil
		}
		engine := router(t, manager, false)
		path := checkpointBase + "/checkpoints?q=full+prompt&limit=2&cursor="
		rec := PerformRequest(t, engine, http.MethodGet, path+"page", nil)
		var page contract.SessionCheckpointsResponse
		DecodeJSONResponse(t, rec, &page)
		if rec.Code != http.StatusOK || page.NextCursor != "next" || page.MaxSequence != 9 ||
			len(page.Checkpoints) != 1 ||
			page.Checkpoints[0].MessageID != "msg" {
			t.Fatalf("checkpoints = %d %s", rec.Code, rec.Body)
		}
		rec = PerformRequest(t, engine, http.MethodGet, path+"old", nil)
		requireCheckpointError(t, rec, http.StatusConflict, "checkpoint_cursor_stale")
		rec = PerformRequest(
			t,
			engine,
			http.MethodPost,
			checkpointBase+"/rewind/preview",
			[]byte(`{"message_id":"msg","files_cursor":"files","files_limit":1}`),
		)
		requireCheckpointPreview(t, rec, true)
	})
	t.Run("Should authorize User checkpoints without loading or repairing runtime state", func(t *testing.T) {
		t.Parallel()
		manager := &StubSessionManager{
			SessionOwnerFn: func(_ context.Context, id string) (store.SessionOwner, error) {
				owner := store.SessionOwner{SessionID: id, ProfileID: store.DefaultProfileID}
				if id == "foreign" {
					owner.ProfileID = "other-profile"
				}
				return owner, nil
			},
			StatusFn: func(context.Context, string) (*session.Info, error) {
				t.Fatal("checkpoint reads must not load runtime state")
				return nil, session.ErrSessionNotFound
			},
			ListCheckpointsFn: func(_ context.Context, id string, _ session.ListCheckpointsOptions) (session.CheckpointsResult, error) {
				if id != "user" {
					t.Fatalf("unauthorized list for %q", id)
				}
				return session.CheckpointsResult{SessionID: id, RewindEligible: true}, nil
			},
		}
		engine := router(t, manager, false)
		rec := PerformRequest(t, engine, http.MethodGet, "/api/workspaces/@user/sessions/user/checkpoints", nil)
		var page contract.SessionCheckpointsResponse
		DecodeJSONResponse(t, rec, &page)
		if rec.Code != http.StatusOK || page.SessionID != "user" || !page.RewindEligible || page.FileRestoreSupported {
			t.Fatalf("User checkpoints = %d %s", rec.Code, rec.Body)
		}
		for _, path := range []string{"/api/workspaces/@user/sessions/foreign/checkpoints", "/api/workspaces/ws-workspace/sessions/user/checkpoints"} {
			requireCheckpointError(
				t,
				PerformRequest(t, engine, http.MethodGet, path, nil),
				http.StatusNotFound,
				"session_not_found",
			)
		}
	})
	runRewindFailures(t, router)
	runRemoteRewind(t, router)
	runCheckoutRecovery(t, router)
}

func checkpointManager() *StubSessionManager {
	return &StubSessionManager{
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			info := NewSessionInfo(id)
			if id == "hidden" {
				info.ProfileID = "other-profile"
			}
			return info, nil
		},
	}
}

func checkpointPreview() session.RewindPreview {
	return session.RewindPreview{
		TargetMessageID:     "msg",
		DiscardedMessages:   4,
		MaxSequence:         9,
		RestorePlanDigest:   "sha256:plan",
		FileRestoreEligible: true,
		FilesToRestore: []sessioncheckpoint.FileChange{
			{Path: "private/file.go", Action: "modified", Insertions: 2},
		},
		ConflictingSessions: []session.CheckpointConflict{
			{SessionID: "visible", Title: "Visible"},
			{SessionID: "hidden", Title: "Secret title"},
		},
	}
}

func requireCheckpointPreview(t *testing.T, rec *httptest.ResponseRecorder, read bool) {
	t.Helper()
	var preview contract.SessionRewindPreviewResponse
	DecodeJSONResponse(t, rec, &preview)
	if rec.Code != http.StatusOK || preview.TargetMessageID != "msg" || preview.DiscardedMessages != 4 ||
		preview.MaxSequence != 9 ||
		!preview.HasHiddenConflicts ||
		len(preview.ConflictingSessions) != 1 ||
		preview.ConflictingSessions[0].SessionID != "visible" ||
		strings.Contains(rec.Body.String(), "Secret title") ||
		preview.FileRestoreEligible != read {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body)
	}
	if read {
		if preview.RestorePlanDigest != "sha256:plan" || len(preview.FilesToRestore) != 1 ||
			preview.FilesToRestore[0].Path != "private/file.go" {
			t.Fatalf("missing file page: %s", rec.Body)
		}
	} else if preview.FileRestoreIneligibleReason != "files_read_scope_required" ||
		strings.Contains(
			rec.Body.String(),
			`"files_to_restore"`,
		) || strings.Contains(rec.Body.String(), "restore_plan_digest") || strings.Contains(rec.Body.String(), "private/") {
		t.Fatalf("preview without file access = %s", rec.Body)
	}
}

func requireCheckpointError(
	t *testing.T,
	rec *httptest.ResponseRecorder,
	status int,
	code string,
) contract.ErrorPayload {
	t.Helper()
	var refusal contract.ErrorPayload
	DecodeJSONResponse(t, rec, &refusal)
	if rec.Code != status || refusal.Code != code || strings.Contains(rec.Body.String(), "private/") ||
		strings.Contains(rec.Body.String(), "permission denied") {
		t.Fatalf("response = %d %s, want %d %q without file details", rec.Code, rec.Body, status, code)
	}
	return refusal
}

func runRewindFailures(t *testing.T, router checkpointRouter) {
	t.Helper()
	for _, tc := range []struct {
		code   string
		status int
		cause  error
	}{
		{"rewind_outcome_unknown", http.StatusServiceUnavailable, session.ErrRewindOutcomeUnknown},
		{"rewind_recovery_incomplete", http.StatusConflict, &session.RewindError{
			Code: "rewind_recovery_incomplete", Details: map[string]string{"recovery_checkout_root": "/workspace", "path": "private/file.go"},
		}},
		{"rewind_fence_conflict", http.StatusConflict, session.ErrConversationRewindFenceConflict},
		{"rewind_session_busy", http.StatusConflict, session.ErrConversationRewindBusy},
		{"rewind_managed_session", http.StatusConflict, session.ErrConversationRewindManaged},
		{"rewind_expected_turn_required", http.StatusBadRequest, &session.RewindError{Code: "rewind_expected_turn_required"}},
		{"rewind_file_restore_failed", http.StatusInternalServerError, fmt.Errorf("permission denied: /private/path: %w", &session.RewindError{
			Code: "rewind_file_restore_failed", Details: map[string]string{"rolled_back": "true", "path": "/private/path"},
		})},
	} {
		t.Run("Should preserve the public error for "+tc.code, func(t *testing.T) {
			t.Parallel()
			manager := checkpointManager()
			manager.RewindFn = func(_ context.Context, id string, opts session.ConversationRewindOptions) (session.ConversationRewindResult, error) {
				if id != "sess-123" || opts.ExpectedMaxSequence != 8 || opts.ExpectedGeneration != 2 ||
					opts.ExpectedEpoch != 0 {
					t.Fatalf("rewind %q = %+v", id, opts)
				}
				return session.ConversationRewindResult{}, tc.cause
			}
			body := `{` + checkpointFences + `,"stop_if_running":true}`
			if tc.code == "rewind_file_restore_failed" || tc.code == "rewind_recovery_incomplete" {
				body = checkpointRestore
			}
			rec := PerformRequest(t, router(t, manager, false), http.MethodPost, checkpointBase+"/rewind", []byte(body))
			refusal := requireCheckpointError(t, rec, tc.status, tc.code)
			if tc.code == "rewind_recovery_incomplete" &&
				(len(refusal.Details) != 1 || refusal.Details["recovery_checkout_root"] != "/workspace") {
				t.Fatalf("recovery details = %#v", refusal.Details)
			}
			if tc.code == "rewind_outcome_unknown" && (!refusal.Retryable || len(refusal.Details) > 0) {
				t.Fatalf("unknown outcome must remain retryable: %+v", refusal)
			}
			if tc.code == "rewind_file_restore_failed" &&
				(len(refusal.Details) != 1 || refusal.Details["rolled_back"] != "true") {
				t.Fatalf("restore details = %#v", refusal.Details)
			}
		})
	}
}

func runRemoteRewind(t *testing.T, router checkpointRouter) {
	t.Helper()
	for _, tc := range []struct {
		name        string
		read, write bool
	}{
		{"sessions only", false, false}, {"file read", true, false}, {"file write without read", false, true}, {"file read and write", true, true},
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
			manager.ListCheckpointsFn = func(_ context.Context, id string, opts session.ListCheckpointsOptions) (session.CheckpointsResult, error) {
				if opts.Access.DenyFileRead == tc.read || opts.Limit != 50 {
					t.Fatalf("list options = %+v", opts)
				}
				return session.CheckpointsResult{
					SessionID: id, Checkpoints: []session.Checkpoint{{MessageID: "msg", CheckoutRoot: "/private/repo"}},
					ConflictingSessions: checkpointPreview().ConflictingSessions,
				}, nil
			}
			manager.PreviewRewindFn = func(_ context.Context, _ string, opts session.PreviewRewindOptions) (session.RewindPreview, error) {
				if opts.FilesLimit != 200 || opts.Access.DenyFileRead == tc.read ||
					!opts.Access.CanReadSession("visible") ||
					opts.Access.CanReadSession("hidden") {
					t.Fatal("preview received incorrect access")
				}
				if opts.MessageID == "blocked" {
					return session.RewindPreview{
						TargetMessageID:             "blocked",
						FileRestoreIneligibleReason: "recovery_incomplete",
						RecoveryCheckoutRoot:        "/private/checkout",
					}, nil
				}
				return checkpointPreview(), nil
			}
			var calls int
			var code string
			manager.RewindFn = func(_ context.Context, id string, opts session.ConversationRewindOptions) (session.ConversationRewindResult, error) {
				if !opts.RestoreFiles {
					if opts.StopIfRunning || opts.ExpectedTurnID != "" || opts.ExpectedRestorePlanDigest != "" {
						t.Fatalf("unexpected options for conversation rewind: %+v", opts)
					}
					return session.ConversationRewindResult{
						Session:         NewSession(id),
						TargetMessageID: opts.MessageID,
					}, nil
				}
				calls++
				if !tc.write || !opts.RestoreFiles || !opts.StopIfRunning || opts.ExpectedTurnID != "turn" ||
					opts.ExpectedRestorePlanDigest != "sha256:plan" || opts.Access.DenyFileRead == tc.read {
					t.Fatalf("restore %q = %+v", id, opts)
				}
				if code != "" {
					return session.ConversationRewindResult{}, &session.RewindError{
						Code: code,
						Details: map[string]string{
							"path": "private/file.go", "visible_conflict_count": "1", "has_hidden_conflicts": "true",
							"recovery_checkout_root": "/workspace",
						},
					}
				}
				return session.ConversationRewindResult{
					Session:           NewSession(id),
					FilesRestored:     true,
					StoppedActiveTurn: true,
					DiscardedTurns:    2,
					DiscardedMessages: 4,
					RestorePlanDigest: "sha256:plan",
				}, nil
			}
			engine := router(t, manager, true)
			request := func(method, path, body string) *httptest.ResponseRecorder {
				t.Helper()
				req := httptest.NewRequestWithContext(ctx, method, checkpointBase+path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				engine.ServeHTTP(rec, req)
				return rec
			}
			rec := request(http.MethodGet, "/checkpoints", "")
			var page contract.SessionCheckpointsResponse
			DecodeJSONResponse(t, rec, &page)
			if rec.Code != http.StatusOK || !page.HasHiddenConflicts || len(page.ConflictingSessions) != 1 ||
				page.ConflictingSessions[0].SessionID != "visible" ||
				strings.Contains(rec.Body.String(), "private/") != tc.read ||
				strings.Contains(rec.Body.String(), "Secret title") {
				t.Fatalf("remote checkpoints = %d %s", rec.Code, rec.Body)
			}
			requireCheckpointPreview(t, request(http.MethodPost, "/rewind/preview", `{"message_id":"msg"}`), tc.read)
			rec = request(http.MethodPost, "/rewind/preview", `{"message_id":"blocked"}`)
			var blocked contract.SessionRewindPreviewResponse
			DecodeJSONResponse(t, rec, &blocked)
			if rec.Code != http.StatusOK || (blocked.RecoveryCheckoutRoot == "/private/checkout") != tc.read ||
				strings.Contains(rec.Body.String(), "recovery_checkout_root") != tc.read {
				t.Fatalf("recovery preview = %d %s", rec.Code, rec.Body)
			}
			rec = request(http.MethodPost, "/rewind", `{`+checkpointFences+`}`)
			var conversation contract.SessionConversationRewindResponse
			DecodeJSONResponse(t, rec, &conversation)
			if rec.Code != http.StatusOK || conversation.Rewind.TargetMessageID != "msg" ||
				conversation.Rewind.FilesRestored {
				t.Fatalf("conversation rewind = %d %s", rec.Code, rec.Body)
			}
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
			for _, failure := range []string{"rewind_plan_changed", "rewind_shared_workspace", "rewind_recovery_incomplete"} {
				code = failure
				refusal := requireCheckpointError(
					t,
					request(http.MethodPost, "/rewind", checkpointRestore),
					http.StatusConflict,
					code,
				)
				if code == "rewind_recovery_incomplete" &&
					(refusal.Details["recovery_checkout_root"] == "/workspace") != tc.read {
					t.Fatalf("recovery target for file read %t = %+v", tc.read, refusal.Details)
				}
				if code == "rewind_plan_changed" &&
					(len(refusal.Details) != 1 || refusal.Details["refresh_preview"] != "true") {
					t.Fatalf("plan details = %#v", refusal.Details)
				}
				if code == "rewind_shared_workspace" &&
					(len(refusal.Details) != 2 || refusal.Details["visible_conflict_count"] != "1" || refusal.Details["has_hidden_conflicts"] != "true") {
					t.Fatalf("conflict details = %#v", refusal.Details)
				}
			}
			code = ""
			rec = request(http.MethodPost, "/rewind", checkpointRestore)
			var result contract.SessionConversationRewindResponse
			DecodeJSONResponse(t, rec, &result)
			if rec.Code != http.StatusOK || !result.Rewind.FilesRestored || !result.Rewind.StoppedActiveTurn ||
				result.Rewind.DiscardedTurns != 2 || result.Rewind.DiscardedMessages != 4 || (result.Rewind.RestorePlanDigest != "") != tc.read {
				t.Fatalf("restore = %d %s", rec.Code, rec.Body)
			}
		})
	}
}

func runCheckoutRecovery(t *testing.T, router checkpointRouter) {
	t.Helper()
	t.Run("Should require operator acknowledgement for checkout recovery", func(t *testing.T) {
		t.Parallel()
		const path = "/api/workspaces/ws-workspace/checkpoints/recover"
		manager := checkpointManager()
		calls := 0
		manager.RecoverCheckoutRewindFn = func(_ context.Context, workspaceID, profileID, root string, acknowledge bool) (session.CheckoutRecoveryResult, error) {
			calls++
			if workspaceID != "ws-workspace" || profileID != store.DefaultProfileID || root != "/workspace" ||
				!acknowledge {
				t.Fatalf("recovery = %q %q %q %t", workspaceID, profileID, root, acknowledge)
			}
			return session.CheckoutRecoveryResult{AcknowledgedRecords: 3, UnpinnedRefs: 2, PendingCleanupRefs: 1}, nil
		}
		engine := router(t, manager, false)
		body := []byte(`{"checkout_root":"/workspace","acknowledge":true}`)
		rec := PerformRequestWithHeaders(
			t,
			engine,
			http.MethodPost,
			path,
			body,
			map[string]string{agentidentity.HeaderSessionID: "sess-123"},
		)
		if rec.Code != http.StatusForbidden || calls != 0 {
			t.Fatalf("agent recovery = %d %s, calls = %d", rec.Code, rec.Body, calls)
		}
		rec = PerformRequestWithHeaders(
			t,
			engine,
			http.MethodPost,
			path,
			body,
			map[string]string{"Authorization": "Bearer cpz_app_fixture"},
		)
		if rec.Code != http.StatusForbidden || calls != 0 {
			t.Fatalf("app recovery = %d %s, calls = %d", rec.Code, rec.Body, calls)
		}
		rec = PerformRequest(t, engine, http.MethodPost, path, []byte(`{"checkout_root":"/workspace"}`))
		if rec.Code != http.StatusBadRequest || calls != 0 {
			t.Fatalf("unconfirmed recovery = %d %s, calls = %d", rec.Code, rec.Body, calls)
		}
		rec = PerformRequest(t, engine, http.MethodPost, path, body)
		var response contract.CheckoutRewindRecoverResponse
		DecodeJSONResponse(t, rec, &response)
		if rec.Code != http.StatusOK || !response.Recovered || response.UnpinnedRefs != 2 ||
			response.AcknowledgedRecords != 3 ||
			response.PendingCleanupRefs != 1 ||
			response.CheckoutRoot != "/workspace" ||
			calls != 1 {
			t.Fatalf("recovery = %d %s, calls = %d", rec.Code, rec.Body, calls)
		}
	})
}
