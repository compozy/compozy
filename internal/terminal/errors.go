package terminal

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

const (
	errorMessageExpired              = "terminal has expired"
	errorMessageExited               = "terminal has exited"
	errorMessageGenerationFenced     = "terminal action came from a stale runtime generation"
	errorMessageInputAlreadyResolved = "terminal input request is already resolved"
	errorMessageInputRequiresHidden  = "redacted input requires a foreground program that is already hiding input"
	errorMessageNotFound             = "terminal not found"
	errorMessageNotInteractive       = "terminal is not interactive"
	errorMessageShuttingDown         = "terminal manager is shutting down"
)

var (
	ErrNotFound                = errors.New("terminal not found")
	ErrRequiresWorkspace       = errors.New("terminal requires workspace")
	ErrGenerationFenced        = errors.New("terminal generation fenced")
	ErrWriteAttachmentRequired = errors.New("terminal write attachment required")
	ErrNotInteractive          = errors.New("terminal not interactive")
	ErrApprovalRequired        = errors.New("terminal approval required")
	ErrPolicyDenied            = errors.New("terminal command denied by policy")
	ErrInputNotFound           = errors.New("terminal input request not found")
	ErrInputAnswered           = errors.New("terminal input request already answered")
	ErrInputSuperseded         = errors.New("terminal input request superseded")
	ErrInputResolved           = errors.New("terminal input request resolved without an answer")
	ErrInputResolving          = errors.New("terminal input request resolution in progress")
	ErrInputLimit              = errors.New("terminal input request limit reached")
	ErrInputRequiresHidden     = errors.New("terminal redacted input requires hidden input")
	ErrWaitTimeout             = errors.New("terminal wait timeout")
	ErrExited                  = errors.New("terminal exited")
	ErrActivityChanged         = errors.New("terminal activity changed")
	ErrExpired                 = errors.New("terminal expired")
	ErrLimitReached            = errors.New("terminal limit reached")
	ErrSubscriberLimit         = errors.New("terminal subscriber limit reached")
	ErrSlowConsumer            = errors.New("terminal subscriber is a slow consumer")
	ErrInvalidCwd              = errors.New("terminal invalid cwd")
	ErrInteractive             = errors.New("terminal interactive unavailable")
	ErrApprovalRejected        = errors.New("terminal approval rejected")
	ErrRecording               = errors.New("terminal recording unavailable")
	ErrJournalUnavailable      = errors.New("terminal journal unavailable")
	ErrShuttingDown            = errors.New("terminal manager shutting down")
	ErrUnsupported             = errors.New("terminal operation unsupported")
	ErrTicketInvalid           = errors.New("terminal attach ticket invalid")
	ErrTicketExpired           = errors.New("terminal attach ticket expired")
	ErrRunIdentityIncomplete   = errors.New("terminal agent run identity incomplete")
	ErrServiceUnavailable      = errors.New("terminal service unavailable")
	ErrWorktreeNotFound        = errors.New("terminal worktree not found")
	ErrWorktreeNotReady        = errors.New("terminal worktree not ready")
	ErrWorktreeMissing         = errors.New("terminal worktree missing")
)

// ErrorCode is the closed public terminal failure vocabulary.
type ErrorCode string

const (
	ErrorCodeNotFound                   ErrorCode = "terminal_not_found"
	ErrorCodeProfileSelectionConflict   ErrorCode = "profile_selection_conflict"
	ErrorCodeProfileSessionConflict     ErrorCode = "profile_session_conflict"
	ErrorCodeRequiresWorkspace          ErrorCode = "terminal_requires_workspace"
	ErrorCodeProfileArchived            ErrorCode = "profile_archived"
	ErrorCodeProfileUnavailable         ErrorCode = "profile_unavailable"
	ErrorCodeLimitReached               ErrorCode = "terminal_limit_reached"
	ErrorCodeSubscriberLimitReached     ErrorCode = "subscriber_limit_reached"
	ErrorCodeExited                     ErrorCode = "terminal_exited"
	ErrorCodeRunChanged                 ErrorCode = "terminal_run_changed"
	ErrorCodeRunning                    ErrorCode = "terminal_running"
	ErrorCodeRestartableSecret          ErrorCode = "restartable_command_has_secret"
	ErrorCodeRestartableStdin           ErrorCode = "restartable_stdin_credential"
	ErrorCodeRunAgainUnavailable        ErrorCode = "run_again_unavailable"
	ErrorCodeActivityChanged            ErrorCode = "terminal_activity_changed"
	ErrorCodeExpired                    ErrorCode = "terminal_expired"
	ErrorCodeInteractiveUnavailable     ErrorCode = "terminal_interactive_unavailable"
	ErrorCodeNotInteractive             ErrorCode = "terminal_not_interactive"
	ErrorCodeInvalidCwd                 ErrorCode = "invalid_cwd"
	ErrorCodeTimeoutOutOfRange          ErrorCode = "timeout_out_of_range"
	ErrorCodeGenerationFenced           ErrorCode = "generation_fenced"
	ErrorCodeApprovalRejected           ErrorCode = "approval_rejected"
	ErrorCodeTicketInvalid              ErrorCode = "ticket_invalid"
	ErrorCodeTicketExpired              ErrorCode = "ticket_expired"
	ErrorCodeInputRequestNotFound       ErrorCode = "input_request_not_found"
	ErrorCodeInputRequestAnswered       ErrorCode = "input_request_already_answered"
	ErrorCodeInputRequestSuperseded     ErrorCode = "input_request_superseded"
	ErrorCodeInputRequestLimitReached   ErrorCode = "input_request_limit_reached"
	ErrorCodeInputRequestRequiresHidden ErrorCode = "input_request_requires_hidden_input"
	ErrorCodeRecordingAlreadyStarted    ErrorCode = "recording_already_started"
	ErrorCodeRecordingNotActive         ErrorCode = "recording_not_active"
	ErrorCodeRecordingUnavailable       ErrorCode = "recording_unavailable"
	ErrorCodeSlowConsumer               ErrorCode = "slow_consumer"
	ErrorCodeJournalUnavailable         ErrorCode = "journal_unavailable"
	ErrorCodeWorktreeNotFound           ErrorCode = "worktree_not_found"
	ErrorCodeWorktreeNotReady           ErrorCode = "worktree_not_ready"
	ErrorCodeWorktreeMissing            ErrorCode = "worktree_missing"
)

var errorCodeValues = [...]ErrorCode{
	ErrorCodeNotFound, ErrorCodeProfileSelectionConflict, ErrorCodeProfileSessionConflict,
	ErrorCodeRequiresWorkspace, ErrorCodeProfileArchived, ErrorCodeProfileUnavailable,
	ErrorCodeLimitReached, ErrorCodeSubscriberLimitReached, ErrorCodeExited, ErrorCodeActivityChanged, ErrorCodeExpired,
	ErrorCodeInteractiveUnavailable, ErrorCodeNotInteractive, ErrorCodeInvalidCwd,
	ErrorCodeTimeoutOutOfRange, ErrorCodeGenerationFenced, ErrorCodeApprovalRejected,
	ErrorCodeTicketInvalid, ErrorCodeTicketExpired, ErrorCodeInputRequestNotFound,
	ErrorCodeInputRequestAnswered, ErrorCodeInputRequestSuperseded, ErrorCodeInputRequestLimitReached,
	ErrorCodeInputRequestRequiresHidden,
	ErrorCodeRecordingAlreadyStarted, ErrorCodeRecordingNotActive, ErrorCodeRecordingUnavailable, ErrorCodeSlowConsumer,
	ErrorCodeJournalUnavailable,
	ErrorCodeWorktreeNotFound, ErrorCodeWorktreeNotReady, ErrorCodeWorktreeMissing,
	ErrorCodeRunChanged, ErrorCodeRunning, ErrorCodeRunAgainUnavailable,
	ErrorCodeRestartableSecret, ErrorCodeRestartableStdin,
}

func inputRequiresHiddenError(cause error) *Error {
	return &Error{
		Code: ErrorCodeInputRequestRequiresHidden, Message: errorMessageInputRequiresHidden,
		Err: errors.Join(ErrInputRequiresHidden, cause),
	}
}

func ErrorCodeValues() []string {
	values := make([]string, len(errorCodeValues))
	for index, code := range errorCodeValues[:] {
		values[index] = string(code)
	}
	return values
}

func IsErrorCode(code ErrorCode) bool {
	return slices.Contains(errorCodeValues[:], code)
}

type Error struct {
	Run      int
	Reason   string
	Code     ErrorCode
	Message  string
	Current  int
	Max      int
	Path     string
	Mode     Mode
	Platform string
	Action   string
	Err      error
}

func (e *Error) Error() string {
	if e == nil {
		return "terminal error"
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("terminal: %s", e.Code)
}

func newTerminalError(code ErrorCode, message string, err error) *Error {
	return &Error{Code: code, Message: message, Err: err}
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func requestContextError(ctx context.Context, operation string) error {
	if ctx == nil {
		return fmt.Errorf("terminal: %s context is required", operation)
	}
	if err := ctx.Err(); err != nil {
		return context.Cause(ctx)
	}
	return nil
}
