package contract

import "time"

// MCPAuthNoticeTarget selects the exact server in Settings → MCP servers for reauthorization.
type MCPAuthNoticeTarget struct {
	Owner      string `json:"owner"`
	ServerName string `json:"server_name"`
	Scope      string `json:"scope"       enum:"user,profile,workspace,workspace_profile"`
	// ScopeID is empty for user, the profile name for profile, the workspace ID for
	// workspace, or <workspace_id>@pf:<profile_name> for workspace_profile.
	ScopeID string `json:"scope_id,omitempty"`
}

// MCPAuthNoticePayload is the redacted diagnosis and repair target shared by bell and desktop delivery.
type MCPAuthNoticePayload struct {
	Target     MCPAuthNoticeTarget `json:"target"`
	HTTPStatus int                 `json:"http_status"`
	OAuthError string              `json:"oauth_error"`
}

// MCPAuthGrantRejectedEventPayload is the live-only mcp_auth_grant_rejected catalog event.
type MCPAuthGrantRejectedEventPayload struct {
	NotificationID string               `json:"notification_id"`
	ProfileID      string               `json:"profile_id"`
	ProfileName    string               `json:"profile_name"`
	WorkspaceID    string               `json:"workspace_id"`
	Title          string               `json:"title"`
	Body           string               `json:"body"`
	At             time.Time            `json:"at"`
	MCPAuth        MCPAuthNoticePayload `json:"mcp_auth"`
}
