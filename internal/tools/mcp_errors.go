package tools

import "fmt"

// MCPAuthRequiredError gives callers a stable repair action for signed-out servers.
func MCPAuthRequiredError(id ToolID, name string) error {
	return NewToolError(
		"mcp_auth_required",
		id,
		fmt.Sprintf("%s needs sign-in. Sign in to %s in CompozyOS (Settings → MCP servers).", name, name),
		ErrToolUnavailable,
		ReasonMCPAuthRequired,
	)
}

// MCPAuthSignInEndedError tells callers that the provider ended the grant, so only a new sign-in helps.
func MCPAuthSignInEndedError(id ToolID, name string, reason string) error {
	return NewToolError(
		"mcp_auth_required",
		id,
		fmt.Sprintf(
			"%s's sign-in was ended by the provider (%s). Sign in to %s again in CompozyOS (Settings → MCP servers).",
			name, reason, name,
		),
		ErrToolUnavailable,
		ReasonMCPAuthRequired,
	)
}
