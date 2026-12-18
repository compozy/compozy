package testutil

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

const (
	recoveryCheckoutRootKey      = "recovery_checkout_root"
	checkpointTrue               = "true"
	checkpointMessageID          = "msg"
	checkpointStaleValue         = "old"
	checkpointPathKey            = "path"
	checkpointSessionID          = "sess-123"
	checkpointPrivateFile        = "private/file.go"
	checkpointVisibleID          = "visible"
	checkpointPlanDigest         = "sha256:plan"
	checkpointRecoveryIncomplete = "rewind_recovery_incomplete"
	checkpointRestoreFailed      = "rewind_file_restore_failed"
	checkpointPlanChanged        = "rewind_plan_changed"
	checkpointToken              = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	checkpointBase               = "/api/workspaces/ws-workspace/sessions/" + checkpointSessionID
	checkpointFences             = `"message_id":"msg","idempotency_key":"idem","expected_epoch":0,` +
		`"expected_generation":2,"expected_max_sequence":8`
	checkpointRestore = `{` + checkpointFences +
		`,"restore_files":true,"expected_restore_plan_digest":"sha256:plan",` +
		`"stop_if_running":true,"expected_turn_id":"turn"}`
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
	runCheckpointPagination(t, router)
	runUserCheckpoints(t, router)
	runRewindFailures(t, router)
	runRemoteRewind(t, router)
	runCheckoutRecovery(t, router)
}

func runCheckpointPagination(t *testing.T, router checkpointRouter) {
	t.Helper()
	t.Run("Should route checkpoint search and file pagination without changing the session", func(t *testing.T) {
		t.Parallel()
		manager := checkpointManager()
		manager.ListCheckpointsFn = func(
			_ context.Context, id string, opts session.ListCheckpointsOptions,
		) (session.CheckpointsResult, error) {
			if id != checkpointSessionID || opts.Query != "full prompt" ||
				opts.Limit != 2 || opts.Access.DenyFileRead {
				t.Fatalf("list %q = %+v", id, opts)
			}
			if opts.Cursor == checkpointStaleValue {
				return session.CheckpointsResult{}, &session.RewindError{Code: "checkpoint_cursor_stale"}
			}
			if opts.Cursor != "page" {
				t.Fatalf("cursor = %q", opts.Cursor)
			}
			return session.CheckpointsResult{
				SessionID:   id,
				MaxSequence: 9,
				NextCursor:  "next",
				Checkpoints: []session.Checkpoint{{MessageID: checkpointMessageID}},
			}, nil
		}
		manager.PreviewRewindFn = func(
			_ context.Context, id string, opts session.PreviewRewindOptions,
		) (session.RewindPreview, error) {
			if id != checkpointSessionID || opts.MessageID != checkpointMessageID ||
				opts.FilesCursor != "files" || opts.FilesLimit != 1 ||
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
			page.Checkpoints[0].MessageID != checkpointMessageID {
			t.Fatalf("checkpoints = %d %s", rec.Code, rec.Body)
		}
		rec = PerformRequest(t, engine, http.MethodGet, path+checkpointStaleValue, nil)
		requireCheckpointError(t, rec, http.StatusConflict, "checkpoint_cursor_stale")
		rec = PerformRequest(
			t,
			engine,
			http.MethodPost,
			checkpointBase+checkpointPreviewPath,
			[]byte(`{"message_id":"msg","files_cursor":"files","files_limit":1}`),
		)
		requireCheckpointPreview(t, rec, true)
	})
}

func runUserCheckpoints(t *testing.T, router checkpointRouter) {
	t.Helper()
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
			ListCheckpointsFn: func(
				_ context.Context, id string, _ session.ListCheckpointsOptions,
			) (session.CheckpointsResult, error) {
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
		for _, path := range []string{
			"/api/workspaces/@user/sessions/foreign/checkpoints",
			"/api/workspaces/ws-workspace/sessions/user/checkpoints",
		} {
			requireCheckpointError(
				t,
				PerformRequest(t, engine, http.MethodGet, path, nil),
				http.StatusNotFound,
				"session_not_found",
			)
		}
	})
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
		TargetMessageID:     checkpointMessageID,
		DiscardedMessages:   4,
		MaxSequence:         9,
		RestorePlanDigest:   checkpointPlanDigest,
		FilesNextCursor:     "file-page-2",
		FilesTruncated:      true,
		TotalFilesToRestore: 2,
		FileRestoreEligible: true,
		FilesToRestore: []sessioncheckpoint.FileChange{
			{Path: checkpointPrivateFile, Action: "modified", Insertions: 2},
		},
		ConflictingSessions: []session.CheckpointConflict{
			{SessionID: checkpointVisibleID, Title: "Visible"},
			{SessionID: "hidden", Title: "Secret title"},
		},
	}
}

func requireCheckpointPreview(t *testing.T, rec *httptest.ResponseRecorder, read bool) {
	t.Helper()
	var preview contract.SessionRewindPreviewResponse
	DecodeJSONResponse(t, rec, &preview)
	if rec.Code != http.StatusOK || preview.TargetMessageID != checkpointMessageID ||
		preview.DiscardedMessages != 4 || preview.MaxSequence != 9 ||
		!preview.HasHiddenConflicts ||
		len(preview.ConflictingSessions) != 1 ||
		preview.ConflictingSessions[0].SessionID != checkpointVisibleID ||
		strings.Contains(rec.Body.String(), "Secret title") ||
		preview.FileRestoreEligible != read {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body)
	}
	requireCheckpointFiles(t, rec, &preview, read)
}

func requireCheckpointFiles(
	t *testing.T, rec *httptest.ResponseRecorder, preview *contract.SessionRewindPreviewResponse, read bool,
) {
	t.Helper()
	if read {
		if preview.RestorePlanDigest != checkpointPlanDigest || len(preview.FilesToRestore) != 1 ||
			preview.FilesNextCursor != "file-page-2" || !preview.FilesTruncated || preview.TotalFilesToRestore != 2 ||
			preview.FilesToRestore[0].Path != checkpointPrivateFile {
			t.Fatalf("missing file page: %s", rec.Body)
		}
	} else if preview.FileRestoreIneligibleReason != "files_read_scope_required" ||
		preview.FilesNextCursor != "" || preview.FilesTruncated || preview.TotalFilesToRestore != 0 ||
		strings.Contains(rec.Body.String(), `"files_to_restore"`) ||
		strings.Contains(rec.Body.String(), "restore_plan_digest") ||
		strings.Contains(rec.Body.String(), "private/") {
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
		{checkpointRecoveryIncomplete, http.StatusConflict, &session.RewindError{
			Code: checkpointRecoveryIncomplete, Details: map[string]string{
				recoveryCheckoutRootKey: fixtureWorkspace, "recovery_token": checkpointToken,
				checkpointPathKey: checkpointPrivateFile,
			},
		}},
		{"rewind_fence_conflict", http.StatusConflict, session.ErrConversationRewindFenceConflict},
		{"rewind_session_busy", http.StatusConflict, session.ErrConversationRewindBusy},
		{"rewind_managed_session", http.StatusConflict, session.ErrConversationRewindManaged},
		{"rewind_expected_turn_required", http.StatusBadRequest, &session.RewindError{Code: "rewind_expected_turn_required"}},
		{checkpointRestoreFailed, http.StatusInternalServerError, fmt.Errorf(
			"permission denied: /private/path: %w",
			&session.RewindError{
				Code:    checkpointRestoreFailed,
				Details: map[string]string{"rolled_back": checkpointTrue, checkpointPathKey: "/private/path"},
			})},
	} {
		t.Run("Should preserve the public error for "+tc.code, func(t *testing.T) {
			t.Parallel()
			manager := checkpointManager()
			manager.RewindFn = func(
				_ context.Context, id string, opts session.ConversationRewindOptions,
			) (session.ConversationRewindResult, error) {
				if id != checkpointSessionID || opts.ExpectedMaxSequence != 8 || opts.ExpectedGeneration != 2 ||
					opts.ExpectedEpoch != 0 {
					t.Fatalf("rewind %q = %+v", id, opts)
				}
				return session.ConversationRewindResult{}, tc.cause
			}
			body := `{` + checkpointFences + `,"stop_if_running":true}`
			if tc.code == checkpointRestoreFailed || tc.code == checkpointRecoveryIncomplete {
				body = checkpointRestore
			}
			rec := PerformRequest(t, router(t, manager, false), http.MethodPost, checkpointBase+"/rewind", []byte(body))
			refusal := requireCheckpointError(t, rec, tc.status, tc.code)
			if tc.code == checkpointRecoveryIncomplete &&
				(len(refusal.Details) != 2 || refusal.Details[recoveryCheckoutRootKey] != fixtureWorkspace ||
					refusal.Details["recovery_token"] != checkpointToken) {
				t.Fatalf("recovery details = %#v", refusal.Details)
			}
			if tc.code == "rewind_outcome_unknown" && (!refusal.Retryable || len(refusal.Details) > 0) {
				t.Fatalf("unknown outcome must remain retryable: %+v", refusal)
			}
			if tc.code == checkpointRestoreFailed &&
				(len(refusal.Details) != 1 || refusal.Details["rolled_back"] != checkpointTrue) {
				t.Fatalf("restore details = %#v", refusal.Details)
			}
		})
	}
}
