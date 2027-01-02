package contract

import (
	"encoding/json"
	"strconv"

	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

// TerminalErrorCode is the closed public vocabulary for terminal domain outcomes.
type TerminalErrorCode string

const (
	TerminalErrorNotFound                 TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeNotFound)
	TerminalErrorProfileSelectionConflict TerminalErrorCode = TerminalErrorCode(
		terminalpkg.ErrorCodeProfileSelectionConflict,
	)
	TerminalErrorProfileSessionConflict TerminalErrorCode = TerminalErrorCode(
		terminalpkg.ErrorCodeProfileSessionConflict,
	)
	TerminalErrorRequiresWorkspace      TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeRequiresWorkspace)
	TerminalErrorProfileArchived        TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeProfileArchived)
	TerminalErrorProfileUnavailable     TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeProfileUnavailable)
	TerminalErrorLimitReached           TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeLimitReached)
	TerminalErrorSubscriberLimitReached TerminalErrorCode = TerminalErrorCode(
		terminalpkg.ErrorCodeSubscriberLimitReached,
	)
	TerminalErrorExited                 TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeExited)
	TerminalErrorRunChanged             TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeRunChanged)
	TerminalErrorRunning                TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeRunning)
	TerminalErrorRestartableSecret      TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeRestartableSecret)
	TerminalErrorRestartableStdin       TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeRestartableStdin)
	TerminalErrorRunAgainUnavailable    TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeRunAgainUnavailable)
	TerminalErrorActivityChanged        TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeActivityChanged)
	TerminalErrorExpired                TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeExpired)
	TerminalErrorInteractiveUnavailable TerminalErrorCode = TerminalErrorCode(
		terminalpkg.ErrorCodeInteractiveUnavailable,
	)
	TerminalErrorNotInteractive       TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeNotInteractive)
	TerminalErrorInvalidCwd           TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeInvalidCwd)
	TerminalErrorTimeoutOutOfRange    TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeTimeoutOutOfRange)
	TerminalErrorGenerationFenced     TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeGenerationFenced)
	TerminalErrorApprovalRejected     TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeApprovalRejected)
	TerminalErrorTicketInvalid        TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeTicketInvalid)
	TerminalErrorTicketExpired        TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeTicketExpired)
	TerminalErrorInputRequestNotFound TerminalErrorCode = TerminalErrorCode(
		terminalpkg.ErrorCodeInputRequestNotFound,
	)
	TerminalErrorInputRequestAnswered TerminalErrorCode = TerminalErrorCode(
		terminalpkg.ErrorCodeInputRequestAnswered,
	)
	TerminalErrorInputRequestSuperseded TerminalErrorCode = TerminalErrorCode(
		terminalpkg.ErrorCodeInputRequestSuperseded,
	)
	TerminalErrorInputRequestLimitReached TerminalErrorCode = TerminalErrorCode(
		terminalpkg.ErrorCodeInputRequestLimitReached,
	)
	TerminalErrorInputRequestRequiresHidden TerminalErrorCode = TerminalErrorCode(
		terminalpkg.ErrorCodeInputRequestRequiresHidden,
	)
	TerminalErrorRecordingAlreadyStarted TerminalErrorCode = TerminalErrorCode(
		terminalpkg.ErrorCodeRecordingAlreadyStarted,
	)
	TerminalErrorRecordingNotActive   TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeRecordingNotActive)
	TerminalErrorRecordingUnavailable TerminalErrorCode = TerminalErrorCode(
		terminalpkg.ErrorCodeRecordingUnavailable,
	)
	TerminalErrorSlowConsumer       TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeSlowConsumer)
	TerminalErrorJournalUnavailable TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeJournalUnavailable)
	TerminalErrorWorktreeNotFound   TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeWorktreeNotFound)
	TerminalErrorWorktreeNotReady   TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeWorktreeNotReady)
	TerminalErrorWorktreeMissing    TerminalErrorCode = TerminalErrorCode(terminalpkg.ErrorCodeWorktreeMissing)
)

// TerminalErrorCodeValues returns the frozen terminal error vocabulary in contract order.
func TerminalErrorCodeValues() []string {
	return terminalpkg.ErrorCodeValues()
}

// IsTerminalErrorCode reports whether code belongs to the frozen public vocabulary.
func IsTerminalErrorCode(code TerminalErrorCode) bool {
	return terminalpkg.IsErrorCode(terminalpkg.ErrorCode(code))
}

// TerminalErrorDetail is the shared terminal failure envelope. Code is a
// TerminalErrorCode for domain outcomes and a truthful generic string for
// transport failures.
type TerminalErrorDetail struct {
	Code    string                `json:"code"`
	Message string                `json:"message"`
	Details *TerminalErrorDetails `json:"details,omitzero"`
}

// TerminalErrorDetails preserves actionable domain metadata without parsing messages.
type TerminalErrorDetails struct {
	Run      int          `json:"run,omitzero"`
	Reason   string       `json:"reason,omitempty"`
	Current  *int         `json:"current,omitzero"`
	Max      *int         `json:"max,omitzero"`
	Path     string       `json:"path,omitempty"`
	Mode     TerminalMode `json:"mode,omitempty"`
	Platform string       `json:"platform,omitempty"`
	Action   string       `json:"action,omitempty"`
}

// TerminalErrorResponse wraps every public terminal failure in one envelope.
type TerminalErrorResponse struct {
	Error TerminalErrorDetail `json:"error"`
}

// TerminalErrorDetailsFromDomain projects only public, non-secret error metadata.
func TerminalErrorDetailsFromDomain(err *terminalpkg.Error) *TerminalErrorDetails {
	if err == nil {
		return nil
	}
	details := &TerminalErrorDetails{
		Run: err.Run, Reason: err.Reason,
		Path: err.Path, Mode: TerminalMode(err.Mode), Platform: err.Platform, Action: err.Action,
	}
	if err.Max > 0 {
		current, maximum := err.Current, err.Max
		details.Current, details.Max = &current, &maximum
	}
	if details.Run == 0 && details.Reason == "" && details.Current == nil && details.Path == "" &&
		details.Mode == "" && details.Platform == "" && details.Action == "" {
		return nil
	}
	return details
}

// TerminalErrorToolDetailsFromDomain projects terminal metadata into the
// generic tool-error details object without deriving fields from message text.
func TerminalErrorToolDetailsFromDomain(err *terminalpkg.Error) map[string]json.RawMessage {
	details := TerminalErrorDetailsFromDomain(err)
	if details == nil {
		return nil
	}
	result := make(map[string]json.RawMessage, 6)
	if details.Run > 0 {
		result["run"] = json.RawMessage(strconv.Itoa(details.Run))
	}
	if details.Current != nil {
		result["current"] = json.RawMessage(strconv.Itoa(*details.Current))
	}
	if details.Max != nil {
		result["max"] = json.RawMessage(strconv.Itoa(*details.Max))
	}
	for key, value := range map[string]string{
		"path": details.Path, "mode": string(details.Mode), "platform": details.Platform,
		"action": details.Action, "reason": details.Reason,
	} {
		if value != "" {
			result[key] = json.RawMessage(strconv.Quote(value))
		}
	}
	return result
}
