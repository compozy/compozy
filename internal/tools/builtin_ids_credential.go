package tools

const (
	ToolsetIDCredentials    ToolsetID = "compozy__credentials"
	ToolIDCredentialList    ToolID    = "compozy__credential_list"
	ToolIDCredentialRequest ToolID    = "compozy__credential_request"
	ToolIDCredentialStatus  ToolID    = "compozy__credential_status"
	ToolIDCredentialCancel  ToolID    = "compozy__credential_cancel"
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
