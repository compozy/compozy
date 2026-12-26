package credential

import "errors"

type Error struct {
	Code    string
	Status  int
	Details map[string]any
}

func (e *Error) Error() string { return e.Code }
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}
func (e *Error) With(details map[string]any) *Error {
	return &Error{Code: e.Code, Status: e.Status, Details: details}
}
func ErrorCode(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return "credential_source_unavailable"
}

var (
	ErrNotFound              = &Error{Code: "credential_not_found", Status: 404}
	ErrSourceMissing         = &Error{Code: "credential_source_missing", Status: 409}
	ErrSourceRejected        = &Error{Code: "credential_source_rejected", Status: 409}
	ErrSourceRateLimited     = &Error{Code: "credential_source_rate_limited", Status: 429}
	ErrSourceUnavailable     = &Error{Code: "credential_source_unavailable", Status: 503}
	ErrSourceChanged         = &Error{Code: "credential_source_changed", Status: 409}
	ErrItemNotFound          = &Error{Code: "credential_item_not_found", Status: 404}
	ErrFieldNotFound         = &Error{Code: "credential_field_not_found", Status: 404}
	ErrRefAmbiguous          = &Error{Code: "credential_ref_ambiguous", Status: 409}
	ErrRefInvalid            = &Error{Code: "credential_ref_invalid", Status: 400}
	ErrApproverMissing       = &Error{Code: "credential_approver_missing", Status: 409}
	ErrApproverUnconfirmed   = &Error{Code: "credential_approver_unconfirmed", Status: 403}
	ErrApproverProofRequired = &Error{Code: "credential_approver_proof_required", Status: 403}
	ErrApproverSyncedKey     = &Error{Code: "credential_approver_synced_key", Status: 400}
	ErrApprovalRequired      = &Error{Code: "credential_approval_required", Status: 403}
	ErrUseMismatch           = &Error{Code: "credential_use_mismatch", Status: 403}
	ErrRecentlyDenied        = &Error{Code: "credential_recently_denied", Status: 409}
	ErrSourceNoVault         = &Error{Code: "credential_source_no_vault", Status: 409}
	ErrRequestLimit          = &Error{Code: "credential_request_limit", Status: 429}
	ErrCommandTooLong        = &Error{Code: "credential_command_too_long", Status: 400}
	ErrBindingInvalid        = &Error{Code: "credential_binding_invalid", Status: 400}
	ErrTerminalLimit         = &Error{Code: "credential_terminal_limit", Status: 409}
	ErrValueTooLarge         = &Error{Code: "credential_value_too_large", Status: 409}
	ErrPromptVisible         = &Error{Code: "credential_prompt_visible", Status: 409}
	ErrPromptMissing         = &Error{Code: "credential_prompt_missing", Status: 409}
	ErrApprovalInvalid       = &Error{Code: "credential_approval_invalid", Status: 403}
	ErrClockSkew             = &Error{Code: "credential_clock_skew", Status: 403}
	ErrOriginUnsupported     = &Error{Code: "credential_origin_unsupported", Status: 400}
	ErrChallengeExpired      = &Error{Code: "credential_challenge_expired", Status: 409}
	ErrCodeMismatch          = &Error{Code: "credential_code_mismatch", Status: 409}
	ErrAlreadyResolved       = &Error{Code: "credential_already_resolved", Status: 409}
	ErrOperatorOnly          = &Error{Code: "credential_operator_only", Status: 403}
	ErrSessionRequired       = &Error{Code: "credential_session_required", Status: 400}
	ErrRemoteUnsupported     = &Error{Code: "credential_remote_unsupported", Status: 400}
	ErrUnsupported           = &Error{Code: "credential_unsupported", Status: 1}
)
