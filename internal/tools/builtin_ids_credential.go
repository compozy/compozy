package tools

const (
	ToolsetIDCredentials    ToolsetID = "compozy__credentials"        //nolint:gosec // Public tool name.
	ToolIDCredentialList    ToolID    = "compozy__credential_list"    //nolint:gosec // Public tool name.
	ToolIDCredentialRequest ToolID    = "compozy__credential_request" //nolint:gosec // Public tool name.
	ToolIDCredentialStatus  ToolID    = "compozy__credential_status"  //nolint:gosec // Public tool name.
	ToolIDCredentialCancel  ToolID    = "compozy__credential_cancel"  //nolint:gosec // Public tool name.
)

// RequiresPromptRun identifies tools that must wait for the hosted run binding on resume.
func RequiresPromptRun(id ToolID) bool {
	switch id {
	case ToolIDCredentialList, ToolIDCredentialRequest, ToolIDCredentialStatus, ToolIDCredentialCancel:
		return true
	default:
		return IsTerminalTool(id)
	}
}
