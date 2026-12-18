package tools

import (
	"fmt"
	"strings"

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

// RequiresMCPAuthentication identifies a sign-in or refresh failure.
func (reason ReasonCode) RequiresMCPAuthentication() bool {
	switch reason {
	case ReasonMCPAuthRequired,
		ReasonMCPAuthExpired,
		ReasonMCPAuthInvalid,
		ReasonMCPAuthRefreshFailed:
		return true
	default:
		return false
	}
}

// MCPAuthenticationFailure uses diagnostic text only for recovery of records without a code.
func MCPAuthenticationFailure(code, reason string) bool {
	if code != "" {
		return ReasonCode(code).RequiresMCPAuthentication() || ReasonCode(code) == ReasonMCPAuthUnconfigured
	}
	reason = strings.ToLower(reason)
	return strings.Contains(reason, "mcp_auth_") || strings.Contains(reason, "mcp auth") ||
		strings.Contains(reason, "mcp authentication") ||
		strings.Contains(reason, "needs sign-in") || strings.Contains(reason, "sign-in was ended") ||
		strings.Contains(reason, "requires authorization") ||
		strings.Contains(reason, "requires additional authorization scopes") ||
		strings.Contains(reason, "token is expired") || strings.Contains(reason, "login required")
}
