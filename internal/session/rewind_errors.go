package session

import "strconv"

// RewindError carries only client-safe text and scalar details.
type RewindError struct {
	Code    string
	Message string
	Details map[string]string
}

func (e *RewindError) Error() string { return e.Message }

func (e *RewindError) Is(target error) bool {
	other, ok := target.(*RewindError)
	return ok && other != nil && e.Code != "" && e.Code == other.Code
}

var (
	ErrConversationRewindPendingInputs = &RewindError{
		Code:    "rewind_pending_inputs",
		Message: "Clear queued messages before rewinding this session.",
	}
	ErrConversationRewindStopTimeout = &RewindError{
		Code:    "rewind_stop_timeout",
		Message: "The active turn did not stop in time. Wait for it to settle and try again.",
	}
	ErrRewindExpectedTurnRequired = &RewindError{
		Code:    "rewind_expected_turn_required",
		Message: "Preview the rewind first and pass expected_turn_id to stop the active turn.",
	}
	ErrRewindPlanDigestRequired = &RewindError{
		Code:    "rewind_plan_digest_required",
		Message: "Preview the rewind first and pass expected_restore_plan_digest to restore files.",
	}
	ErrCheckpointCursorStale = &RewindError{
		Code:    "checkpoint_cursor_stale",
		Message: "The session checkpoints changed. Reload from the first page.",
	}
	ErrInvalidCheckpointCursor = &RewindError{
		Code:    "invalid_cursor",
		Message: "Use a cursor from the previous page.",
	}
	ErrRewindPlanChanged = &RewindError{
		Code:    "rewind_plan_changed",
		Message: "Workspace files changed since the preview. Refresh the preview and confirm again.",
		Details: map[string]string{"refresh_preview": "true"},
	}
	ErrRewindSkippedPathConflict = &RewindError{
		Code:    "rewind_skipped_path_conflict",
		Message: "An excluded or oversized file conflicts with file restoration. Rewind conversation only instead.",
	}
	ErrRewindOutcomeUnknown = &RewindError{
		Code:    "rewind_outcome_unknown",
		Message: "The daemon could not confirm the rewind. Retry the same request with the same idempotency key.",
	}
	ErrRewindRecoveryIncomplete = &RewindError{
		Code:    "rewind_recovery_incomplete",
		Message: "A previous file restore did not finish recovering. Inspect the checkout before restoring files again.",
	}
	ErrRewindFilesUnavailable = &RewindError{
		Code:    "rewind_files_unavailable",
		Message: "No file snapshot is available for this checkpoint. Rewind conversation only instead.",
	}
	ErrRewindCheckoutMismatch = &RewindError{
		Code: "rewind_checkout_mismatch",
		Message: "This session moved to a different worktree after that checkpoint. " +
			"Rewind conversation only or switch back first.",
	}
	ErrRewindCheckoutUnavailable = &RewindError{
		Code:    "rewind_checkout_unavailable",
		Message: "The session checkout directory is no longer available on disk.",
	}
)

func sharedCheckoutError(visible int, hidden bool) *RewindError {
	return &RewindError{
		Code: "rewind_shared_workspace",
		Message: "File restore requires an isolated checkout. Another session shares this checkout. " +
			"Rewind conversation only instead.",
		Details: map[string]string{
			"has_hidden_conflicts":   strconv.FormatBool(hidden),
			"visible_conflict_count": strconv.Itoa(visible),
		},
	}
}

func restoreFailedError(rolledBack bool) *RewindError {
	return &RewindError{
		Code:    "rewind_file_restore_failed",
		Message: "Could not restore workspace files from the checkpoint snapshot. No conversation changes were committed.",
		Details: map[string]string{"rolled_back": strconv.FormatBool(rolledBack)},
	}
}
