package contract

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/tools"
)

// ToolDescriptorPayload is the public descriptor shape exposed by daemon APIs.
type ToolDescriptorPayload struct {
	CheckInWritable     bool                  `json:"check_in_writable"`
	Access              string                `json:"access"`
	ToolID              tools.ToolID          `json:"tool_id"`
	Backend             ToolBackendRefPayload `json:"backend"`
	DisplayTitle        string                `json:"display_title,omitempty"`
	FriendlyVerb        string                `json:"friendly_verb,omitempty"`
	Preview             string                `json:"preview,omitempty"`
	Description         string                `json:"description"`
	InputSchema         json.RawMessage       `json:"input_schema"`
	OutputSchema        json.RawMessage       `json:"output_schema,omitempty"`
	OutputViews         *tools.ResultViews    `json:"output_views,omitempty"`
	InputSchemaDigest   string                `json:"input_schema_digest"`
	OutputSchemaDigest  string                `json:"output_schema_digest,omitempty"`
	Source              ToolSourceRefPayload  `json:"source"`
	Visibility          tools.Visibility      `json:"visibility"`
	Risk                tools.RiskClass       `json:"risk"`
	RemoteScope         remoteproto.Scope     `json:"remote_scope,omitempty"`
	ReadOnly            bool                  `json:"read_only"`
	Destructive         bool                  `json:"destructive"`
	OpenWorld           bool                  `json:"open_world"`
	RequiresInteraction bool                  `json:"requires_interaction"`
	ConcurrencySafe     bool                  `json:"concurrency_safe"`
	MaxResultBytes      int64                 `json:"max_result_bytes,omitzero"`
	Toolsets            []tools.ToolsetID     `json:"toolsets,omitempty"`
	Tags                []string              `json:"tags,omitempty"`
	SearchHints         []string              `json:"search_hints,omitempty"`
}

// ToolBackendRefPayload identifies the executable backend without leaking backend secrets.
type ToolBackendRefPayload struct {
	Kind                 tools.BackendKind `json:"kind"`
	ExtensionID          string            `json:"extension_id,omitempty"`
	Handler              string            `json:"handler,omitempty"`
	MCPServer            string            `json:"mcp_server,omitempty"`
	MCPTool              string            `json:"mcp_tool,omitempty"`
	NativeName           string            `json:"native_name,omitempty"`
	RequiresCapabilities []string          `json:"requires_capabilities,omitempty"`
}

// ToolSourceRefPayload preserves descriptor provenance without alternate identities.
type ToolSourceRefPayload struct {
	Kind            tools.SourceKind `json:"kind"`
	Owner           string           `json:"owner"`
	RawServerName   string           `json:"raw_server_name,omitempty"`
	RawToolName     string           `json:"raw_tool_name,omitempty"`
	ResourceID      string           `json:"resource_id,omitempty"`
	ResourceVersion string           `json:"resource_version,omitempty"`
	WorkspaceID     string           `json:"workspace_id,omitempty"`
	Scope           string           `json:"scope,omitempty"`
}

// ToolAvailabilityPayload records composable runtime availability diagnostics.
type ToolAvailabilityPayload struct {
	Registered  bool               `json:"registered"`
	Enabled     bool               `json:"enabled"`
	Available   bool               `json:"available"`
	Authorized  bool               `json:"authorized"`
	Executable  bool               `json:"executable"`
	Conflicted  bool               `json:"conflicted"`
	ReasonCodes []tools.ReasonCode `json:"reason_codes,omitempty"`
}

// ToolPolicyDecisionPayload records effective policy and availability decisions for a caller.
type ToolPolicyDecisionPayload struct {
	VisibleToOperator    bool               `json:"visible_to_operator"`
	VisibleToSession     bool               `json:"visible_to_session"`
	Callable             bool               `json:"callable"`
	ApprovalRequired     bool               `json:"approval_required"`
	SystemPermissionMode string             `json:"system_permission_mode,omitempty"`
	SessionPolicyResult  string             `json:"session_policy_result,omitempty"`
	AgentPolicyResult    string             `json:"agent_policy_result,omitempty"`
	RegistryPolicyResult string             `json:"registry_policy_result,omitempty"`
	SourcePolicyResult   string             `json:"source_policy_result,omitempty"`
	AvailabilityResult   string             `json:"availability_result,omitempty"`
	HookResult           string             `json:"hook_result,omitempty"`
	ReasonCodes          []tools.ReasonCode `json:"reason_codes,omitempty"`
}

// ToolPayload is one public registry projection row.
type ToolPayload struct {
	Descriptor   ToolDescriptorPayload     `json:"descriptor"`
	Availability ToolAvailabilityPayload   `json:"availability"`
	Decision     ToolPolicyDecisionPayload `json:"decision"`
}

// ToolsResponse returns a registry projection.
type ToolsResponse struct {
	Tools      []ToolPayload `json:"tools"`
	Offset     int           `json:"offset,omitzero"`
	Count      int           `json:"count"`
	Total      int           `json:"total"`
	NextOffset int           `json:"next_offset,omitzero"`
	HasMore    bool          `json:"has_more"`
}

// ToolSummaryMediaType identifies the compact JSON projection of the registry.
const ToolSummaryMediaType = "application/vnd.compozy.tool-summary+json"

// ToolSummaryDescriptor has the fields that a picker or a CLI table displays.
type ToolSummaryDescriptor struct {
	ToolID          tools.ToolID          `json:"tool_id"`
	DisplayTitle    string                `json:"display_title,omitempty"`
	Access          string                `json:"access"`
	CheckInWritable bool                  `json:"check_in_writable"`
	Backend         ToolBackendRefPayload `json:"backend"`
	Source          ToolSourceRefPayload  `json:"source"`
}

type ToolSummaryDecision struct {
	Callable    bool               `json:"callable"`
	ReasonCodes []tools.ReasonCode `json:"reason_codes,omitempty"`
}

type ToolSummary struct {
	Descriptor   ToolSummaryDescriptor   `json:"descriptor"`
	Availability ToolAvailabilityPayload `json:"availability"`
	Decision     ToolSummaryDecision     `json:"decision"`
}

type ToolSummariesResponse struct {
	Tools   []ToolSummary `json:"tools"`
	Count   int           `json:"count"`
	Total   int           `json:"total"`
	HasMore bool          `json:"has_more"`
}

// ToolResponse returns one registry tool projection.
type ToolResponse struct {
	Tool ToolPayload `json:"tool"`
}

// ToolSearchRequest filters the scoped registry projection.
type ToolSearchRequest struct {
	Offset      int    `json:"offset,omitzero"`
	Query       string `json:"query"`
	Limit       int    `json:"limit,omitzero"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	AgentName   string `json:"agent_name,omitempty"`
}

// ToolInvokeRequest executes a concrete tool call through registry dispatch.
// Remote device calls must omit session_id, agent_name, turn_id and approval_token.
type ToolInvokeRequest struct {
	RemoteCaller         *remoteproto.RemoteCaller `json:"remote_caller,omitempty"`
	ComputerProof        string                    `json:"computer_proof,omitempty"`
	SessionID            string                    `json:"session_id,omitempty"`
	WorkspaceID          string                    `json:"workspace_id,omitempty"`
	AgentName            string                    `json:"agent_name,omitempty"`
	ToolCallID           string                    `json:"tool_call_id,omitempty"`
	TurnID               string                    `json:"turn_id,omitempty"`
	CorrelationID        string                    `json:"correlation_id,omitempty"`
	Input                json.RawMessage           `json:"input"`
	SensitiveInputFields []string                  `json:"sensitive_input_fields,omitempty"`
	ApprovalToken        string                    `json:"approval_token,omitempty"`
}

// ToolInvokeResponse is the stable result envelope returned by invoke endpoints.
type ToolInvokeResponse struct {
	Meta       *ToolInvokeMetadata    `json:"_meta,omitempty"`
	ToolID     tools.ToolID           `json:"tool_id"`
	Status     string                 `json:"status"`
	Result     tools.ToolResult       `json:"result"`
	Truncated  bool                   `json:"truncated"`
	DurationMS int64                  `json:"duration_ms"`
	Events     []ToolCallEventPayload `json:"events"`
}

type ToolInvokeMetadata struct {
	ComputerID remoteproto.ComputerID `json:"computer_id"`
}

// ToolArtifactPageResponse is one exact byte page from a retained oversized result.
type ToolArtifactPageResponse struct {
	Artifact   tools.ArtifactRef `json:"artifact"`
	Offset     int64             `json:"offset"`
	Bytes      int64             `json:"bytes"`
	TotalBytes int64             `json:"total_bytes"`
	DataBase64 string            `json:"data_base64"`
	NextOffset int64             `json:"next_offset"`
	EOF        bool              `json:"eof"`
}

// ToolCallEventPayload is a redacted dispatch event surfaced when a handler can collect events.
type ToolCallEventPayload struct {
	Kind                 tools.ToolCallEventKind `json:"kind"`
	ToolID               tools.ToolID            `json:"tool_id"`
	DisplayTitle         string                  `json:"display_title,omitempty"`
	SourceKind           tools.SourceKind        `json:"source_kind,omitempty"`
	SourceOwner          string                  `json:"source_owner,omitempty"`
	WorkspaceID          string                  `json:"workspace_id,omitempty"`
	SessionID            string                  `json:"session_id,omitempty"`
	AgentName            string                  `json:"agent_name,omitempty"`
	Risk                 tools.RiskClass         `json:"risk,omitempty"`
	ReadOnly             bool                    `json:"read_only"`
	Destructive          bool                    `json:"destructive"`
	OpenWorld            bool                    `json:"open_world"`
	ApprovalMode         string                  `json:"approval_mode,omitempty"`
	Decision             string                  `json:"decision,omitempty"`
	ReasonCodes          []tools.ReasonCode      `json:"reason_codes,omitempty"`
	DurationMS           int64                   `json:"duration_ms,omitzero"`
	ResultBytes          int64                   `json:"result_bytes,omitzero"`
	Truncated            bool                    `json:"truncated"`
	CorrelationID        string                  `json:"correlation_id,omitempty"`
	ErrorCode            tools.ErrorCode         `json:"error_code,omitempty"`
	InputDigest          string                  `json:"input_digest,omitempty"`
	RedactedInputFields  []string                `json:"redacted_input_fields,omitempty"`
	ResultDigest         string                  `json:"result_digest,omitempty"`
	ResultRedactionPaths []string                `json:"result_redaction_paths,omitempty"`
}

// ToolApprovalRequest requests one local approval reference for a concrete invocation.
type ToolApprovalRequest struct {
	SessionID   string          `json:"session_id"`
	WorkspaceID string          `json:"workspace_id,omitempty"`
	AgentName   string          `json:"agent_name,omitempty"`
	Input       json.RawMessage `json:"input,omitempty"`
	InputDigest string          `json:"input_digest,omitempty"`
}

// ToolApprovalPayload is the only response shape that can expose a raw approval token.
type ToolApprovalPayload struct {
	ApprovalToken string       `json:"approval_token"`
	ExpiresAt     time.Time    `json:"expires_at"`
	ToolID        tools.ToolID `json:"tool_id"`
	InputDigest   string       `json:"input_digest"`
}

// ToolApprovalResponse returns one approval reference.
type ToolApprovalResponse struct {
	Approval ToolApprovalPayload `json:"approval"`
}

// ToolsetPayload describes one named toolset and its expansion state.
type ToolsetPayload struct {
	ID            tools.ToolsetID    `json:"id"`
	Tools         []string           `json:"tools,omitempty"`
	Toolsets      []tools.ToolsetID  `json:"toolsets,omitempty"`
	ExpandedTools []tools.ToolID     `json:"expanded_tools,omitempty"`
	Status        string             `json:"status"`
	ReasonCodes   []tools.ReasonCode `json:"reason_codes,omitempty"`
}

// ToolsetsResponse returns the known toolset catalog projection.
type ToolsetsResponse struct {
	Toolsets []ToolsetPayload `json:"toolsets"`
}

// ToolsetResponse returns one toolset projection.
type ToolsetResponse struct {
	Toolset ToolsetPayload `json:"toolset"`
}

// ToolErrorPayload is the structured error envelope for tool registry routes.
type ToolErrorPayload struct {
	InputSchema     json.RawMessage `json:"input_schema,omitempty"`
	Retryable       bool            `json:"retryable,omitzero"`
	ClientMessageID string          `json:"client_message_id,omitempty"`
	ProviderError   string          `json:"provider_error,omitempty"`

	Code          tools.ErrorCode            `json:"code"`
	Message       string                     `json:"message"`
	ToolID        tools.ToolID               `json:"tool_id,omitempty"`
	ReasonCodes   []tools.ReasonCode         `json:"reason_codes,omitempty"`
	Layer         string                     `json:"layer,omitempty"`
	Details       map[string]json.RawMessage `json:"details,omitempty"`
	PartialResult *tools.ToolResult          `json:"partial_result,omitzero"`
}

// ToolErrorResponse returns one structured tool error.
type ToolErrorResponse struct {
	Error ToolErrorPayload `json:"error"`
}

const (
	ToolOperatorCauseDetailKey    = "operator_cause"
	ToolOperatorRecoveryDetailKey = "operator_recovery"
)

// ToolOperatorFailureDetails projects explicitly authored operator-safe remediation.
func ToolOperatorFailureDetails(failure *tools.OperatorFailure) map[string]json.RawMessage {
	if failure == nil {
		return nil
	}
	details := make(map[string]json.RawMessage, 2)
	if cause := strings.TrimSpace(failure.Cause); cause != "" {
		details[ToolOperatorCauseDetailKey] = json.RawMessage(strconv.Quote(cause))
	}
	if recovery := strings.TrimSpace(failure.Recovery); recovery != "" {
		details[ToolOperatorRecoveryDetailKey] = json.RawMessage(strconv.Quote(recovery))
	}
	if len(details) == 0 {
		return nil
	}
	return details
}

// FilterToolOperatorFailureDetails retains only the two explicitly safe remediation fields.
func FilterToolOperatorFailureDetails(details map[string]json.RawMessage) map[string]json.RawMessage {
	if len(details) == 0 {
		return nil
	}
	filtered := make(map[string]json.RawMessage, 2)
	for _, key := range []string{ToolOperatorCauseDetailKey, ToolOperatorRecoveryDetailKey} {
		raw, ok := details[key]
		if !ok {
			continue
		}
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			continue
		}
		if value = strings.TrimSpace(value); value != "" {
			filtered[key] = json.RawMessage(strconv.Quote(value))
		}
	}
	if len(filtered) == 0 {
		return nil
	}
	return filtered
}
