package terminal

import "github.com/compozy/compozy/internal/credential"

// CredentialMessage returns public guidance without source or process diagnostics.
func CredentialMessage(err *credential.Error) string {
	switch err.Code {
	case credential.ErrApprovalRequired.Code:
		return "No approval covers this use. Call compozy__credential_request."
	case credential.ErrUseMismatch.Code:
		return "This approval covers a different command or prompt. Request approval again."
	case credential.ErrBindingInvalid.Code:
		return "Use distinct allowed names and at most one stdin field in a hidden command."
	case credential.ErrTerminalLimit.Code:
		return "This terminal used 32 different values. Open a new terminal."
	case credential.ErrPromptVisible.Code:
		return "The prompt shows typed text. The terminal received no credential."
	case credential.ErrPromptMissing.Code:
		return "No hidden prompt is open in this terminal."
	case credential.ErrSessionRequired.Code:
		return "Run this in an active session."
	case credential.ErrValueTooLarge.Code:
		return "The credential exceeds 8 KB."
	case credential.ErrSourceMissing.Code:
		return "Connect 1Password in Vault."
	case credential.ErrSourceUnavailable.Code:
		return "1Password is unavailable. The command did not start."
	case credential.ErrSourceRejected.Code:
		return "1Password refused the token. Connect a new token."
	case credential.ErrSourceChanged.Code:
		return "The 1Password connection changed. Check access again."
	case credential.ErrSourceRateLimited.Code:
		return "1Password reached the request limit. Wait before you try again."
	case credential.ErrRefInvalid.Code:
		return "Use op://vault/item/field."
	case credential.ErrRefAmbiguous.Code:
		return "Use the item ID to select one item."
	case credential.ErrFieldNotFound.Code:
		return "1Password could not find the field."
	case credential.ErrItemNotFound.Code:
		return "1Password could not find the item."
	case credential.ErrCommandTooLong.Code:
		return "The command, folder and environment exceed 4 KB. Use a script."
	}
	return err.Message()
}
