package tools

import (
	"fmt"
	"slices"
)

func denialErrorForView(view *ToolView) error {
	id := view.Descriptor.ID
	reasons := view.Decision.ReasonCodes
	if view.Availability.Conflicted {
		return NewToolError(
			ErrorCodeConflict,
			id,
			fmt.Sprintf("tool %q is conflicted", id),
			ErrToolConflict,
			reasons...)
	}
	if view.Descriptor.Source.Kind == SourceMCP && slices.Contains(reasons, ReasonMCPAuthRequired) &&
		!slices.Contains(reasons, ReasonSessionDenied) {
		return MCPAuthRequiredError(
			id,
			firstNonEmpty(view.Descriptor.Source.RawServerName, view.Descriptor.Source.Owner),
		)
	}
	if slices.Contains(reasons, ReasonSessionRequired) {
		return NewOperatorToolError(
			ErrorCodeDenied,
			id,
			fmt.Sprintf("tool %q requires a session", id),
			ErrToolDenied,
			SessionRequiredCause,
			SessionRequiredRecovery,
			reasons...,
		)
	}
	if slices.Contains(reasons, ReasonCheckInWriteNotAllowed) {
		message := "A check-in can't change anything in another place. Give the work to the main session."
		denial := NewToolError(ErrorCodeDenied, id, message, ErrToolDenied, reasons...)
		denial.PublicMessage = message
		return denial
	}
	if slices.Contains(reasons, ReasonWorkspaceAccessDenied) {
		return workspaceAccessDeniedError(id)
	}
	if !view.Availability.Executable {
		return NewToolError(
			ErrorCodeUnavailable,
			id,
			fmt.Sprintf("tool %q is unavailable", id),
			ErrToolUnavailable,
			reasons...,
		)
	}
	if slices.Contains(reasons, ReasonApprovalRequired) {
		return NewToolError(
			ErrorCodeApprovalRequired,
			id,
			fmt.Sprintf("tool %q requires approval", id),
			ErrToolApprovalRequired,
			reasons...,
		)
	}
	return NewToolError(ErrorCodeDenied, id, fmt.Sprintf("tool %q is denied", id), ErrToolDenied, reasons...)
}
