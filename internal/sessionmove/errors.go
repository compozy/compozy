package sessionmove

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	localComputer              = "local"
	moveTargetUnavailableCode  = "move_target_unavailable"
	moveRefused                = "refused"
	moveScopeMissingCode       = "move_scope_missing"
	moveNotFoundCode           = "move_not_found"
	movePrepareInterruptedCode = "move_prepare_interrupted"
	decisionCommit             = "commit"
	decisionAbort              = "abort"
	moveRequestNotFoundCode    = "move_request_not_found"
)

type Error struct {
	Status    int
	Computers []contract.ComputerMoveRequestComputerPayload
	Preview   *contract.ReleaseCheckoutPreview
	contract.ComputerMoveRefusal
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func refusal(code, message string) *Error {
	return &Error{
		Status:  errorStatus(code),
		Code:    code,
		Message: message,
	}
}

func errorStatus(code string) int {
	switch code {
	case "invalid_request", "move_same_computer":
		return http.StatusBadRequest
	case "move_requires_pro":
		return http.StatusPaymentRequired
	case moveScopeMissingCode, "move_operator_only":
		return http.StatusForbidden
	case moveNotFoundCode, "computer_not_found", "move_request_not_found":
		return http.StatusNotFound
	case "move_bundle_too_large":
		return http.StatusRequestEntityTooLarge
	case "move_source_key_unavailable",
		movePrepareInterruptedCode,
		"move_target_not_admitting",
		moveTargetUnavailableCode:
		if code == moveTargetUnavailableCode {
			return http.StatusConflict
		}
		return http.StatusServiceUnavailable
	case "move_timeout":
		return http.StatusGatewayTimeout
	case projectCloneFailed:
		return http.StatusBadGateway
	case "move_writer_stop_failed", "internal_error":
		return http.StatusInternalServerError
	default:
		return http.StatusConflict
	}
}

func Failure(err error) *Error {
	if failure, ok := errors.AsType[*Error](err); ok {
		return failure
	}
	if stale, ok := errors.AsType[*worktree.MoveReleaseStaleError](err); ok {
		failure := refusal("release_preview_stale", "The worktree changed after review.")
		preview := releasePreview(stale.Preview)
		failure.Preview = &preview
		return failure
	}
	if slow, ok := errors.AsType[*worktree.ErrMoveGitTimeout](err); ok {
		return refusal("move_timeout", "The Git command "+slow.Command+" did not finish in the time limit of "+
			"session.move.phase_timeout. Set a longer limit on the two computers, then try again.")
	}
	switch {
	case errors.Is(err, worktree.ErrMoveReleasePreviewStale):
		return refusal("release_preview_stale", "The worktree changed after review.")
	case errors.Is(err, worktree.ErrMoveCheckoutInUse):
		return refusal("move_checkout_in_use", "Another session is using the worktree.")
	case errors.Is(err, context.DeadlineExceeded):
		return refusal("move_timeout", "A computer did not answer in time.")
	case errors.Is(err, remoteproto.ErrMoveProtocolUnsupported):
		return refusal("move_unsupported_version", "Update the computer to move sessions there.")
	case errors.Is(err, session.ErrSessionNotFound):
		return refusal("move_not_eligible", "The source session could not be found.")
	case errors.Is(err, worktree.ErrBranchHeld):
		return refusal("move_branch_held", diagnostics.RedactAndBound(err.Error(), 512))
	case errors.Is(err, remoteproto.ErrMoveDecisionInvalid):
		return refusal("move_decision_invalid", "The decision does not match this move.")
	}
	if changed, ok := errors.AsType[*session.ErrMoveWritersChanged](err); ok {
		failure := refusal("move_writers_changed", "The running processes changed. Review them again.")
		failure.Writers, failure.WritersRevision = PublicWriters(changed.Current), changed.Revision
		return failure
	}
	if closed, ok := errors.AsType[*session.ErrMoveRequestClosed](err); ok {
		failure := refusal("move_request_closed", closed.Error())
		failure.ComputerMoveRefusal.Status, failure.SupersededBy = closed.Status, closed.SupersededBy
		return failure
	}
	if transport, ok := errors.AsType[*worktree.ErrMoveOriginTransportUnsupported](err); ok {
		return refusal(
			"move_origin_transport_unsupported",
			"The project's origin uses "+transport.Scheme+". Only HTTPS and SSH origins can be cloned.",
		)
	}
	if code := session.MoveErrorCode(err); code != "" {
		return refusal(code, moveMessage(code, err))
	}
	return refusal("internal_error", "The computer could not process the move.")
}

func moveSourceMessage(code string) string {
	switch code {
	case "move_not_eligible":
		return "Open the original top-level user session to move it to another computer."
	case "move_profile_unavailable":
		return "Choose an available profile on the destination and try again."
	case "move_lfs_unpushed":
		return "Push the Git LFS objects to the remote and try again."
	case "move_capture_unstable":
		return "Files changed during the move. Pause edits and running processes, then try again."
	case "move_branch_race":
		return "The branch changed during the move. Review the latest checkout and try again."
	case "move_bundle_prerequisite_missing":
		return "Fetch the missing commits on the destination and try again."
	case "move_live_descendants":
		return "Close open side chats and stop this session’s subagents or child sessions, then try again."
	case "move_shallow_repository":
		return "The computers don’t share enough Git history. " +
			"Run git fetch --unshallow origin on the source, then try again."
	case "move_worktree_shared":
		return "Another session uses this worktree. Archive that session or change its worktree, then try again."
	case "move_session_busy_interaction":
		return "Answer this session’s pending question or permission request, then try again."
	case "move_goal_active":
		return "Finish or clear this session’s goal, then try again."
	case "move_detached_head":
		return "Create or switch to a branch in the source checkout, then try again."
	case "move_operation_in_progress":
		return worktree.MoveOperationAdvice
	case "move_no_origin":
		return "Set an HTTPS or SSH origin for the project, then try again."
	case "move_not_git":
		return "Open a session in a Git project to move it to another computer."
	case "move_queued_input":
		return "Clear or send its queued messages first."
	}
	return ""
}

func movePolicyMessage(err error) string {
	switch {
	case errors.Is(err, session.ErrMovePolicyChanged):
		return "Session permissions changed. Review the move again before continuing."
	case errors.Is(err, session.ErrMoveAttachmentsUnavailable):
		return "Attachment storage is unavailable on the destination. Restore storage there or choose another computer."
	}
	message := "The computers couldn’t match this session’s permissions. " +
		"Update CompozyOS on both computers and try again."
	if pathErr, ok := errors.AsType[*session.MovePolicyPathError](err); ok &&
		strings.TrimSpace(pathErr.Path) != "" {
		message = "Register the matching workspace directory on the target or remove the unavailable " +
			"extra directory, then try again. Blocking directory: " + diagnostics.RedactAndBound(pathErr.Path, 256)
	}
	return message
}

func moveMessage(code string, err error) string {
	if message := moveSourceMessage(code); message != "" {
		return message
	}
	switch code {
	case "move_committed":
		return "The move is committed and cannot be canceled."
	case "move_aborted":
		return "The move was canceled."
	case "move_request_not_found":
		return "This move request doesn't exist."
	case remoteproto.MoveCanceledByInputCode:
		return "Move canceled because you sent a message."
	case "move_not_found":
		return "No computer knows this move."
	case "move_conflict":
		return "This move id was used with different data."
	case "move_policy_unsupported":
		return movePolicyMessage(err)
	case "move_unsupported_version":
		return "Update the target computer to a version that can resolve this session's extra directories."
	case "move_task_claim":
		return "Wait for the session's Loop execution to finish before moving it."
	case "move_source_key_unavailable":
		return "Could not confirm the source computer's identity with Compozy Cloud."
	case "move_source_key_invalid":
		return "The source computer's identity key changed. Link it again."
	case "move_prepare_interrupted":
		return "The target restarted or disconnected during preparation."
	case "move_timeout":
		return "A computer did not answer in time."
	case projectCloneFailed:
		_, detail, _ := strings.Cut(err.Error(), ": ")
		return "Could not add the project on the target computer. Set up Git access there and try again. " +
			diagnostics.RedactAndBound(cmp.Or(detail, "Clone failed."), 512)
	}
	if _, message, ok := strings.Cut(err.Error(), ": "); ok {
		return diagnostics.RedactAndBound(message, 512)
	}
	return strings.ReplaceAll(strings.TrimPrefix(code, "move_"), "_", " ")
}

// PublicWriters projects writer details and their confirmation IDs.
func PublicWriters(writers []session.MoveWriter) []contract.ComputerMoveWriterPayload {
	result := make([]contract.ComputerMoveWriterPayload, 0, len(writers))
	for _, w := range writers {
		result = append(
			result,
			contract.ComputerMoveWriterPayload{ID: w.ApprovalID(), Kind: w.Kind, Name: w.Name, Command: w.Command},
		)
	}
	return result
}
