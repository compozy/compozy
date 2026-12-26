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

func (e *Error) Message() string {
	switch e.Code {
	case "credential_not_found":
		return "CompozyOS did not find this credential record."
	case "credential_source_missing":
		return "1Password is not connected. Connect it in Vault → 1Password."
	case "credential_source_rejected":
		return "1Password refused the token. Connect a new one in Vault → 1Password."
	case "credential_source_rate_limited":
		return "1Password reached its request limit for this account. Wait before you try again."
	case "credential_source_unavailable":
		return "1Password did not answer in time. Nothing started. Try again."
	case "credential_source_changed":
		return "The 1Password connection changed during this operation. Check it, then try again."
	case "credential_item_not_found":
		return "1Password does not have this item in a vault that agents can read."
	case "credential_field_not_found":
		return "This 1Password item does not have this field."
	case "credential_ref_ambiguous":
		return "Two 1Password items have this name. Use the item ID."
	case "credential_ref_invalid":
		return "This reference is not valid. Use op://vault/item/field."
	case "credential_approver_missing":
		return "No device can approve. Set up a device in Vault → 1Password."
	case "credential_approver_unconfirmed":
		return "This device is not confirmed. Confirm it on a device that already approves."
	case "credential_approver_proof_required":
		return "Another device already approves. Confirm this one there."
	case "credential_approver_synced_key":
		return "This key syncs between devices. Use the CompozyOS app, the phone or a key that stays on this device."
	case "credential_approval_required":
		return "No active access covers this use. The agent must ask for approval."
	case "credential_use_mismatch":
		return "The approval is for one exact command. This command is different."
	case "credential_recently_denied":
		return "You denied this request a short time ago. The agent must wait before it asks again."
	case "credential_source_no_vault":
		return "This token cannot read a vault. Create a service account with access to one vault."
	case "credential_request_limit":
		return "This session has 5 open requests. Answer one of them first."
	case "credential_command_too_long":
		return "The command is too long to show on the approval device. Put it in a script."
	case "credential_binding_invalid":
		return "Two credentials use the same name, or CompozyOS does not allow this name."
	case "credential_terminal_limit":
		return "This terminal used the maximum number of credentials. Open a new terminal."
	case "credential_value_too_large":
		return "The value is larger than 8 KB. The command did not start."
	case "credential_prompt_visible":
		return "The prompt shows the typed text. CompozyOS sent nothing."
	case "credential_prompt_missing":
		return "No hidden prompt is open in this terminal."
	case "credential_approval_invalid":
		return "This approval did not match the request. Open the request again."
	case "credential_clock_skew":
		return "The clock of this device is wrong. Set it to automatic, then try again."
	case "credential_origin_unsupported":
		return "Open CompozyOS at localhost or at the hosted address to set up this device."
	case "credential_challenge_expired":
		return "The setup took too long or started before a reset. Start again."
	case "credential_code_mismatch":
		return "This code is not the code of the device. Check both screens."
	case "credential_already_resolved":
		return "This request already has a result."
	case "credential_operator_only":
		return "Only you can do this. An agent cannot."
	case "credential_session_required":
		return "Run this command in a session."
	case "credential_remote_unsupported":
		return "Run the session on the computer that needs the credential."
	case "credential_unsupported":
		return "This computer has an older CompozyOS. Update it. CompozyOS did not send the command."
	}
	return e.Code
}
