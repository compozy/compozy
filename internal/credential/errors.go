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
	return ErrSourceUnavailable.Code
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
	ErrApprovalPending       = &Error{Code: "credential_approval_pending", Status: 403}
	ErrOwnerUnavailable      = &Error{Code: "credential_owner_unavailable", Status: 409}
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

var messages = map[string]string{
	ErrNotFound.Code:       "CompozyOS did not find this credential record.",
	ErrSourceMissing.Code:  "1Password is not connected. Connect it in Vault → 1Password.",
	ErrSourceRejected.Code: "1Password refused the token. Connect a new one in Vault → 1Password.",
	ErrSourceRateLimited.Code: "1Password reached its request limit for this account. " +
		"Wait before you try again.",
	ErrSourceUnavailable.Code: "1Password did not answer in time. Nothing started. Try again.",
	ErrSourceChanged.Code: "The 1Password connection changed during this operation. " +
		"Check it, then try again.",
	ErrItemNotFound.Code:          "1Password does not have this item in a vault that agents can read.",
	ErrFieldNotFound.Code:         "This 1Password item does not have this field.",
	ErrRefAmbiguous.Code:          "Two 1Password items have this name. Use the item ID.",
	ErrRefInvalid.Code:            "This reference is not valid. Use op://vault/item/field.",
	ErrApproverMissing.Code:       "No device can approve. Set up a device in Vault → 1Password.",
	ErrApproverUnconfirmed.Code:   "This device is not confirmed. Confirm it on a device that already approves.",
	ErrApproverProofRequired.Code: "Another device already approves. Confirm this one there.",
	ErrApproverSyncedKey.Code: "This key syncs between devices. " +
		"Use the CompozyOS app, the phone or a key that stays on this device.",
	ErrApprovalRequired.Code: "No active access covers this use. The agent must ask for approval.",
	ErrApprovalPending.Code:  "Review the credential request. After approval, run the command again.",
	ErrOwnerUnavailable.Code: "The original session cannot use this credential. Start a new command in an active session.",
	ErrUseMismatch.Code:      "The approval is for one exact command. This command is different.",
	ErrRecentlyDenied.Code: "You denied this request a short time ago. " +
		"The agent must wait before it asks again.",
	ErrSourceNoVault.Code:  "This token cannot read a vault. Create a service account with access to one vault.",
	ErrRequestLimit.Code:   "This session has 5 open requests. Answer one of them first.",
	ErrCommandTooLong.Code: "The command is too long to show on the approval device. Put it in a script.",
	ErrBindingInvalid.Code: "This credential request is not correct. " +
		"Use 1 to 8 credentials with different, allowed names. A request also needs a purpose.",
	ErrTerminalLimit.Code:     "This terminal used the maximum number of credentials. Open a new terminal.",
	ErrValueTooLarge.Code:     "The value is larger than 8 KB. The command did not start.",
	ErrPromptVisible.Code:     "The prompt shows the typed text. CompozyOS sent nothing.",
	ErrPromptMissing.Code:     "No hidden prompt is open in this terminal.",
	ErrApprovalInvalid.Code:   "This approval did not match the request. Open the request again.",
	ErrClockSkew.Code:         "The clock of this device is wrong. Set it to automatic, then try again.",
	ErrOriginUnsupported.Code: "Open CompozyOS at localhost or at the hosted address to set up this device.",
	ErrChallengeExpired.Code:  "The setup took too long or started before a reset. Start again.",
	ErrCodeMismatch.Code:      "This code is not the code of the device. Check both screens.",
	ErrAlreadyResolved.Code:   "This request already has a result.",
	ErrOperatorOnly.Code:      "Only you can do this. An agent cannot.",
	ErrSessionRequired.Code:   "Run this command in a session.",
	ErrRemoteUnsupported.Code: "Run the session on the computer that needs the credential.",
	ErrUnsupported.Code: "This computer has an older CompozyOS. " +
		"Update it. CompozyOS did not send the command.",
}

func (e *Error) Message() string {
	if message, ok := messages[e.Code]; ok {
		return message
	}
	return e.Code
}
