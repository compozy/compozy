package core

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

const (
	rewindSessionMoved       = "session_moved"
	rewindRecoveryIncomplete = "rewind_recovery_incomplete"
	rewindOutcomeUnknown     = "rewind_outcome_unknown"
	rewindRestoreFailed      = "rewind_file_restore_failed"
	rewindPlanChanged        = "rewind_plan_changed"
	rewindSharedWorkspace    = "rewind_shared_workspace"
	rewindScopeRequired      = "remote_scope_required"
	rewindDigestRequired     = "rewind_plan_digest_required"
	rewindTargetInvalid      = "rewind_target_invalid"
)

var rewindRefusals = map[string]struct {
	status  int
	message string
}{
	"session_not_found":       {http.StatusNotFound, "Session not found."},
	"rewind_target_not_found": {http.StatusNotFound, "Checkpoint message not found in this session."},
	rewindTargetInvalid:       {http.StatusBadRequest, "Selected message cannot be used as a rewind checkpoint."},
	"invalid_cursor":          {http.StatusBadRequest, "The cursor is invalid. Request the first page again."},
	rewindDigestRequired: {
		http.StatusBadRequest,
		"Preview the rewind first and pass expected_restore_plan_digest to restore files.",
	},
	"rewind_expected_turn_required": {
		http.StatusBadRequest,
		"Preview the rewind first and pass expected_turn_id to stop the active turn.",
	},
	rewindScopeRequired: {
		http.StatusForbidden,
		"File restoration requires the files:write scope on this device.",
	},
	"rewind_managed_session":  {http.StatusConflict, "Managed sessions cannot be rewound."},
	deriveCodeSessionArchived: {http.StatusConflict, "Unarchive this session before rewinding."},
	rewindSessionMoved:        {http.StatusConflict, "This session moved to another computer."},
	"rewind_session_busy": {
		http.StatusConflict,
		"This session is still working. Stop the current turn or retry with stop_if_running.",
	},
	"rewind_stop_timeout": {
		http.StatusConflict,
		"The active turn did not stop in time. Wait for it to settle and try again.",
	},
	"rewind_pending_inputs": {http.StatusConflict, "Clear queued messages before rewinding this session."},
	"rewind_fence_conflict": {http.StatusConflict, "The conversation changed. Refresh and try again."},
	rewindPlanChanged: {
		http.StatusConflict,
		"Workspace files changed since the preview. Refresh the preview and confirm again.",
	},
	"rewind_skipped_path_conflict": {
		http.StatusConflict,
		"An excluded or oversized file conflicts with file restoration. Rewind conversation only instead.",
	},
	rewindOutcomeUnknown: {
		http.StatusServiceUnavailable,
		"The daemon could not confirm the rewind. Retry the same request with the same idempotency key.",
	},
	rewindRecoveryIncomplete: {
		http.StatusConflict,
		"A previous file restore did not finish recovering. Inspect the checkout before restoring files again.",
	},
	"checkpoint_cursor_stale": {
		http.StatusConflict,
		"The session checkpoints changed. Reload from the first page.",
	},
	"rewind_idempotency_conflict": {
		http.StatusConflict,
		"This idempotency key was already used for a different rewind request.",
	},
	rewindSharedWorkspace: {
		http.StatusConflict,
		"File restore requires an isolated checkout. Another session shares this checkout. Rewind conversation only instead.",
	},
	"rewind_files_unavailable": {
		http.StatusConflict,
		"No file snapshot is available for this checkpoint. Rewind conversation only instead.",
	},
	"rewind_checkout_mismatch": {
		http.StatusConflict,
		"This session moved to a different worktree after that checkpoint. Rewind conversation only or switch back first.",
	},
	"rewind_checkout_unavailable": {
		http.StatusConflict,
		"The session checkout directory is no longer available on disk.",
	},
	rewindRestoreFailed: {
		http.StatusInternalServerError,
		"Could not restore workspace files from the checkpoint snapshot. No conversation changes were committed.",
	},
}

// Scope common session errors to rewind so other operations retain their existing public codes.
func CheckpointError(ctx context.Context, err error) error {
	if typed, ok := errors.AsType[*session.RewindError](err); ok {
		if checkpointFileReadDenied(ctx) {
			switch typed.Code {
			case rewindRecoveryIncomplete:
				return session.ErrRewindRecoveryIncomplete
			case rewindPlanChanged:
				return session.ErrRewindPlanChanged
			}
		}
		return err
	}
	switch {
	case errors.Is(err, session.ErrSessionNotFound), errors.Is(err, store.ErrSessionNotFound):
		return &session.RewindError{Code: "session_not_found"}
	case errors.Is(err, session.ErrSessionArchived), errors.Is(err, store.ErrSessionArchived):
		return &session.RewindError{Code: deriveCodeSessionArchived}
	case session.MoveErrorCode(err) == rewindSessionMoved:
		return &session.RewindError{Code: rewindSessionMoved}
	default:
		return err
	}
}

func rewindCode(err error) string {
	if refusal, ok := errors.AsType[*session.RewindError](err); ok {
		return refusal.Code
	}
	switch {
	case errors.Is(err, store.ErrConversationRewindTargetNotFound):
		return "rewind_target_not_found"
	case errors.Is(err, store.ErrConversationRewindTargetInvalid):
		return rewindTargetInvalid
	case errors.Is(err, session.ErrConversationRewindManaged):
		return "rewind_managed_session"
	case errors.Is(err, session.ErrConversationRewindBusy):
		return "rewind_session_busy"
	case errors.Is(err, session.ErrConversationRewindFenceConflict),
		errors.Is(err, store.ErrConversationRewindFenceConflict):
		return "rewind_fence_conflict"
	case errors.Is(err, store.ErrConversationRewindIdempotencyConflict):
		return "rewind_idempotency_conflict"
	default:
		return ""
	}
}

// Only scalar, validated recovery flags may cross a device or workspace boundary.
func enrichConversationRewindError(payload *contract.ErrorPayload, err error) bool {
	code := rewindCode(err)
	refusal, known := rewindRefusals[code]
	if !known {
		return false
	}
	payload.Code, payload.Error = code, refusal.message
	var details map[string]string
	if typed, ok := errors.AsType[*session.RewindError](err); ok {
		details = typed.Details
	}
	switch code {
	case rewindRecoveryIncomplete, rewindPlanChanged:
		const rootKey, tokenKey = "recovery_checkout_root", "recovery_token"
		root, token := recoveryEvidence(details[rootKey], details[tokenKey])
		if token != "" {
			payload.Details = map[string]string{tokenKey: token}
			if root != "" {
				payload.Details[rootKey] = root
			}
		}
		if code == rewindPlanChanged {
			if payload.Details == nil {
				payload.Details = make(map[string]string)
			} else {
				payload.Error = "The recovery records changed. Inspect the checkout again before you acknowledge recovery."
			}
			payload.Details["refresh_preview"] = trueValue
		}
	case rewindOutcomeUnknown:
		payload.Retryable = true
	case rewindSharedWorkspace:
		count, parseErr := strconv.ParseUint(details["visible_conflict_count"], 10, 64)
		if parseErr != nil {
			count = 0
		}
		payload.Details = map[string]string{
			"has_hidden_conflicts":   strconv.FormatBool(details["has_hidden_conflicts"] != "false"),
			"visible_conflict_count": strconv.FormatUint(count, 10),
		}
	case rewindRestoreFailed:
		payload.Details = map[string]string{"rolled_back": strconv.FormatBool(details["rolled_back"] == trueValue)}
	}
	return true
}
