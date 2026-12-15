package tools

import (
	"fmt"

	"github.com/compozy/compozy/internal/deadentity"
)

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

func invalidMCPToolIDError() error {
	return NewValidationError(
		"tool_id",
		ReasonIDInvalidFormat,
		"mcp tool id must have mcp server and tool segments",
	)
}

// MCPDiscoveryFailureClass maps structured MCP errors into reliability signals.
func MCPDiscoveryFailureClass(err error) deadentity.FailureClass {
	reason, ok := ReasonOf(err)
	if !ok {
		return deadentity.FailureTransient
	}
	switch reason {
	case ReasonDependencyMissing,
		ReasonMCPUnreachable,
		ReasonMCPAuthUnconfigured,
		ReasonMCPAuthRequired,
		ReasonMCPAuthExpired,
		ReasonMCPAuthInvalid,
		ReasonSourceDisabled:
		return deadentity.FailurePermanent
	default:
		return deadentity.FailureTransient
	}
}
