package tools

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/toolmeta"
)

// ExtensionToolApproval declares optional held-action fields for one extension tool.
type ExtensionToolApproval struct {
	Editable       []EditableField `toml:"editable,omitempty"        json:"editable,omitempty"`
	IdempotencyKey string          `toml:"idempotency_key,omitempty" json:"idempotency_key,omitempty"`
	Payment        bool            `toml:"payment,omitempty"         json:"payment,omitempty"`
}

// ExtensionToolRuntimeDescriptor is the runtime reconciliation proof for an extension tool.
type ExtensionToolRuntimeDescriptor struct {
	Approval            *ExtensionToolApproval `json:"approval,omitempty"`
	Profile             string                 `json:"profile,omitempty"`
	ID                  ToolID                 `json:"id"`
	Handler             string                 `json:"handler"`
	Description         string                 `json:"description,omitempty"`
	FriendlyVerb        string                 `json:"friendly_verb,omitempty"`
	Preview             string                 `json:"preview,omitempty"`
	InputSchema         json.RawMessage        `json:"input_schema,omitempty"`
	ResultComponent     string                 `json:"result_component,omitempty"`
	OutputSchema        json.RawMessage        `json:"output_schema,omitempty"`
	InputSchemaDigest   string                 `json:"input_schema_digest"`
	OutputSchemaDigest  string                 `json:"output_schema_digest,omitempty"`
	ReadOnly            bool                   `json:"read_only"`
	Risk                RiskClass              `json:"risk"`
	RequiresInteraction bool                   `json:"requires_interaction"`
	Capabilities        []string               `json:"capabilities,omitempty"`
	Command             *ExtensionCommandSpec  `json:"command,omitempty"`
}

// Validate checks runtime reconciliation metadata for an extension tool.
func (d ExtensionToolRuntimeDescriptor) Validate() error {
	if err := d.ID.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(d.Handler) == "" {
		return NewValidationError("handler", ReasonHandlerMissing, "handler is required")
	}
	if err := toolmeta.ValidateDescriptorMetadata(d.FriendlyVerb, d.Preview); err != nil {
		return NewValidationError("presentation", ReasonRuntimeDescriptorMismatch, err.Error())
	}
	if strings.TrimSpace(d.InputSchemaDigest) == "" {
		return NewValidationError(
			"input_schema_digest",
			ReasonRuntimeDescriptorMismatch,
			"input schema digest is required",
		)
	}
	if err := d.Risk.Validate("risk"); err != nil {
		return err
	}
	return nil
}

// ToolCaller identifies who caused the daemon to invoke an extension tool.
type ToolCaller struct {
	Kind      string `json:"kind"`
	SessionID string `json:"session_id,omitempty"`
}

// ExtensionToolCallRequest is the extension host call request.
type ExtensionToolCallRequest struct {
	ToolID           ToolID                       `json:"tool_id"`
	Handler          string                       `json:"handler"`
	SessionID        string                       `json:"session_id,omitempty"`
	InvocationID     string                       `json:"invocation_id,omitempty"`
	Caller           ToolCaller                   `json:"caller,omitzero"`
	SubjectSessionID string                       `json:"subject_session_id,omitempty"`
	TrustedWorkspace *ExtensionToolWorkspaceScope `json:"trusted_workspace,omitempty"`
	Input            json.RawMessage              `json:"input"`
}

// ExtensionToolWorkspaceScope is daemon-authenticated invocation context, separate from tool input.
type ExtensionToolWorkspaceScope struct {
	ID   string `json:"id"`
	Root string `json:"root"`
}

// ExtensionProvideToolsResponse is the extension host runtime descriptor response.
type ExtensionProvideToolsResponse struct {
	Tools []ExtensionToolRuntimeDescriptor `json:"tools"`
}

// ExtensionToolCallResponse is the extension host call response.
type ExtensionToolCallResponse struct {
	Result ToolResult `json:"result"`
}

// MCPReadOnlyOverrideOrigin identifies who declared an MCP read-only override.
type MCPReadOnlyOverrideOrigin string

const (
	MCPReadOnlyOverrideAgentDefinition MCPReadOnlyOverrideOrigin = "agent_definition"
	MCPReadOnlyOverrideOperatorConfig  MCPReadOnlyOverrideOrigin = "operator_config"
)

// MCPToolDescriptor describes one externally discovered MCP tool.
type MCPToolDescriptor struct {
	ReadOnlyOverrideOrigin MCPReadOnlyOverrideOrigin `json:"read_only_override_origin"`
	ReadOnlyOverride       bool                      `json:"read_only_override"`
	Destructive            bool                      `json:"destructive"`
	Editable               []EditableField           `json:"editable,omitempty"`
	IdempotencyKey         string                    `json:"idempotency_key,omitempty"`
	IdempotentHint         bool                      `json:"idempotent_hint,omitzero"`
	Payment                bool                      `json:"payment,omitzero"`
	ID                     ToolID                    `json:"id"`
	RawName                string                    `json:"raw_name"`
	Title                  string                    `json:"title,omitempty"`
	FriendlyVerb           string                    `json:"friendly_verb,omitempty"`
	Preview                string                    `json:"preview,omitempty"`
	Description            string                    `json:"description,omitempty"`
	InputSchema            json.RawMessage           `json:"input_schema"`
	OutputSchema           json.RawMessage           `json:"output_schema,omitempty"`
	Source                 SourceRef                 `json:"source"`
	ReadOnly               bool                      `json:"read_only"`
}

// MCPToolCallRequest is the daemon-owned MCP adapter call request.
type MCPToolCallRequest struct {
	ToolID      ToolID          `json:"tool_id"`
	RawToolName string          `json:"raw_tool_name"`
	Input       json.RawMessage `json:"input"`
	// SessionID names the CompozyOS session whose calls share one MCP session on a remote server.
	SessionID string `json:"session_id,omitempty"`
}

// MCPToolCallResponse is the daemon-owned MCP adapter call response.
type MCPToolCallResponse struct {
	Result ToolResult `json:"result"`
}

// MCPAuthRefreshFailure is the redacted record of a failed MCP OAuth renewal.
type MCPAuthRefreshFailure struct {
	Class         string    `json:"class"`
	HTTPStatus    int       `json:"http_status,omitempty"`
	OAuthError    string    `json:"oauth_error,omitempty"`
	GrantRejected bool      `json:"grant_rejected"`
	Attempts      int       `json:"attempts"`
	OccurredAt    time.Time `json:"occurred_at"`
}

// MCPAuthStatus is a redacted auth diagnostic for external MCP sources.
type MCPAuthStatus struct {
	Disabled     bool       `json:"disabled,omitzero"`
	Owner        string     `json:"owner,omitempty"`
	Scope        string     `json:"scope,omitempty"`
	WorkspaceID  string     `json:"workspace_id,omitempty"`
	ServerName   string     `json:"server_name"`
	Status       string     `json:"status"`
	AuthType     string     `json:"auth_type,omitempty"`
	ClientID     string     `json:"client_id,omitempty"`
	Scopes       []string   `json:"scopes,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	Refreshable  bool       `json:"refreshable"`
	TokenPresent bool       `json:"token_present"`
	Diagnostic   string     `json:"diagnostic,omitempty"`
	// LastRefreshFailure is the latest failed renewal of the current grant, if any.
	LastRefreshFailure *MCPAuthRefreshFailure `json:"last_refresh_failure,omitempty"`
	// Inherited reports that the caller's workspace or profile has no own definition and this
	// status belongs to the broader scope that declares the server and owns its credential.
	Inherited bool `json:"inherited,omitempty"`
}
