// Package tools defines canonical Tool Registry contracts.
package tools

import (
	"context"
	"encoding/json"
	"slices"
)

// BackendKind identifies the executable backend class.
type BackendKind string

const (
	// BackendNativeGo executes a daemon-compiled Go handler.
	BackendNativeGo BackendKind = "native_go"
	// BackendExtensionHost executes through the extension host subprocess runtime.
	BackendExtensionHost BackendKind = "extension_host"
	// BackendMCP executes through daemon-owned MCP client adapters.
	BackendMCP BackendKind = "mcp"
)

// Validate ensures the backend kind is documented.
func (k BackendKind) Validate(field string) error {
	switch k {
	case BackendNativeGo, BackendExtensionHost, BackendMCP:
		return nil
	default:
		return NewValidationError(field, ReasonBackendNotExecutable, "unsupported backend kind")
	}
}

// BackendRef binds a descriptor to its executable backend.
type BackendRef struct {
	Kind                 BackendKind `json:"kind"`
	ExtensionID          string      `json:"extension_id,omitempty"`
	Handler              string      `json:"handler,omitempty"`
	MCPServer            string      `json:"mcp_server,omitempty"`
	MCPTool              string      `json:"mcp_tool,omitempty"`
	NativeName           string      `json:"native_name,omitempty"`
	RequiresCapabilities []string    `json:"requires_capabilities,omitempty"`
}

// Validate ensures the backend reference has the fields required for its kind.
func (b BackendRef) Validate(field string) error {
	if err := b.Kind.Validate(field + ".kind"); err != nil {
		return err
	}
	switch b.Kind {
	case BackendNativeGo:
		if b.NativeName == "" {
			return NewValidationError(
				field+".native_name",
				ReasonDependencyMissing,
				"native backend requires native_name",
			)
		}
	case BackendExtensionHost:
		if b.ExtensionID == "" {
			return NewValidationError(
				field+".extension_id",
				ReasonExtensionInactive,
				"extension_host backend requires extension_id",
			)
		}
		if b.Handler == "" {
			return NewValidationError(field+".handler", ReasonHandlerMissing, "extension_host backend requires handler")
		}
	case BackendMCP:
		if b.MCPServer == "" {
			return NewValidationError(field+".mcp_server", ReasonMCPUnreachable, "mcp backend requires mcp_server")
		}
		if b.MCPTool == "" {
			return NewValidationError(field+".mcp_tool", ReasonDependencyMissing, "mcp backend requires mcp_tool")
		}
	}
	return nil
}

// SourceKind identifies the provenance class for a descriptor.
type SourceKind string

const (
	// SourceBuiltin marks daemon-defined tools.
	SourceBuiltin SourceKind = "builtin"
	// SourceMCP marks tools discovered from MCP servers.
	SourceMCP SourceKind = "mcp"
	// SourceExtension marks tools provided by extensions.
	SourceExtension SourceKind = "extension"
	// SourceDynamic marks future runtime-assembled tools.
	SourceDynamic SourceKind = "dynamic"
)

// ToolSource preserves the public source-name type used by existing resource contracts.
type ToolSource = SourceKind

const (
	// ToolSourceBuiltin marks daemon-defined tools.
	ToolSourceBuiltin = SourceBuiltin
	// ToolSourceMCP marks tools discovered from MCP servers.
	ToolSourceMCP = SourceMCP
	// ToolSourceExtension marks tools provided by extensions.
	ToolSourceExtension = SourceExtension
	// ToolSourceDynamic marks future runtime-assembled tools.
	ToolSourceDynamic = SourceDynamic
)

// String returns the stable source kind text.
func (k SourceKind) String() string {
	return string(k)
}

// Validate ensures the source kind is documented.
func (k SourceKind) Validate(field string) error {
	switch k {
	case SourceBuiltin, SourceMCP, SourceExtension, SourceDynamic:
		return nil
	default:
		return NewValidationError(field, ReasonSourceDisabled, "unsupported source kind")
	}
}

// SourceRef preserves provenance without creating alternate tool identities.
type SourceRef struct {
	Kind            SourceKind `json:"kind"`
	Owner           string     `json:"owner"`
	RawServerName   string     `json:"raw_server_name,omitempty"`
	RawToolName     string     `json:"raw_tool_name,omitempty"`
	ResourceID      string     `json:"resource_id,omitempty"`
	ResourceVersion string     `json:"resource_version,omitempty"`
	ProfileID       string     `json:"profile_id,omitempty"`
	WorkspaceID     string     `json:"workspace_id,omitempty"`
	Scope           string     `json:"scope,omitempty"`
}

// Validate ensures source provenance can support deterministic diagnostics.
func (s SourceRef) Validate(field string) error {
	if err := s.Kind.Validate(field + ".kind"); err != nil {
		return err
	}
	if s.Owner == "" {
		return NewValidationError(field+".owner", ReasonSourceDisabled, "source owner is required")
	}
	if s.Kind == SourceMCP && (s.RawServerName == "" || s.RawToolName == "") {
		return NewValidationError(field, ReasonMCPUnreachable, "mcp sources require raw server and tool names")
	}
	return nil
}

// Visibility identifies which surfaces may display a descriptor.
type Visibility string

const (
	// VisibilityInternal limits a tool to daemon-internal use.
	VisibilityInternal Visibility = "internal"
	// VisibilityOperator exposes a tool to operator diagnostics.
	VisibilityOperator Visibility = "operator"
	// VisibilitySession exposes a tool to session-scoped views.
	VisibilitySession Visibility = "session"
	// VisibilityModel exposes a tool to model-visible projections.
	VisibilityModel Visibility = "model"
)

// Validate ensures the visibility is documented.
func (v Visibility) Validate(field string) error {
	switch v {
	case VisibilityInternal, VisibilityOperator, VisibilitySession, VisibilityModel:
		return nil
	default:
		return NewValidationError(field, ReasonPolicyDenied, "unsupported visibility")
	}
}

// RiskClass classifies the safety posture of a tool.
type RiskClass string

const (
	// RiskRead marks read-only local inspection.
	RiskRead RiskClass = "read"
	// RiskMutating marks state-changing behavior.
	RiskMutating RiskClass = "mutating"
	// RiskOpenWorld marks access to arbitrary external state.
	RiskOpenWorld RiskClass = "open_world"
	// RiskDestructive marks destructive or irreversible behavior.
	RiskDestructive RiskClass = "destructive"
)

// Validate ensures the risk class is documented.
func (r RiskClass) Validate(field string) error {
	switch r {
	case RiskRead, RiskMutating, RiskOpenWorld, RiskDestructive:
		return nil
	default:
		return NewValidationError(field, ReasonPolicyDenied, "unsupported risk class")
	}
}

// Registry owns tool discovery and dispatch for all surfaces.
type Registry interface {
	List(ctx context.Context, scope Scope) ([]ToolView, error)
	Search(ctx context.Context, scope Scope, q SearchQuery) ([]ToolView, error)
	Get(ctx context.Context, scope Scope, id ToolID) (ToolView, error)
	Call(ctx context.Context, scope Scope, req CallRequest) (ToolResult, error)
}

// Handle is the executable runtime contract for one tool.
type Handle interface {
	Descriptor() Descriptor
	Availability(ctx context.Context, scope Scope) Availability
	Call(ctx context.Context, req CallRequest) (ToolResult, error)
}

// Provider contributes descriptors and executable handles from one source.
type Provider interface {
	ID() SourceRef
	List(ctx context.Context, scope Scope) ([]Descriptor, error)
	Resolve(ctx context.Context, scope Scope, id ToolID) (Handle, bool, error)
}

// NativeToolFunc is the daemon-compiled function signature for native tools.
type NativeToolFunc func(ctx context.Context, scope Scope, req CallRequest) (ToolResult, error)

// ExtensionToolInvoker invokes out-of-process extension tool providers.
type ExtensionToolInvoker interface {
	ProvideTools(ctx context.Context, extensionID string) ([]ExtensionToolRuntimeDescriptor, error)
	CallTool(ctx context.Context, extensionID string, req ExtensionToolCallRequest) (ToolResult, error)
}

// MCPCallExecutor lists and calls MCP tools without exposing credential material.
type MCPCallExecutor interface {
	ListTools(ctx context.Context, source SourceRef) ([]MCPToolDescriptor, error)
	CallTool(ctx context.Context, source SourceRef, req MCPToolCallRequest) (ToolResult, error)
}

// MCPAuthStatusProvider returns redacted MCP auth status for diagnostics.
// definitionOwner selects an explicit definition when source has no ResourceID.
type MCPAuthStatusProvider interface {
	Status(ctx context.Context, source SourceRef, definitionOwner string) (MCPAuthStatus, error)
}

// PolicyEvaluator computes the effective policy decision for a descriptor.
type PolicyEvaluator interface {
	Evaluate(ctx context.Context, scope Scope, d Descriptor) (EffectiveToolDecision, error)
}

// ResultProcessor sanitizes provider output before hooks and finalizes the public result once afterward.
type ResultProcessor interface {
	Sanitize(ctx context.Context, d Descriptor, result ToolResult) (ToolResult, error)
	Finalize(ctx context.Context, scope Scope, d Descriptor, result ToolResult) (ToolResult, error)
}

// HookRunner runs typed registry hooks around dispatch.
type HookRunner interface {
	PreCall(
		ctx context.Context,
		scope Scope,
		descriptor Descriptor,
		call CallRequest,
	) (CallRequest, EffectiveToolDecision, error)
	PostCall(
		ctx context.Context,
		scope Scope,
		descriptor Descriptor,
		call CallRequest,
		result ToolResult,
	) (ToolResult, error)
	// PostError returns the annotated call failure and any hook execution failure separately.
	PostError(ctx context.Context, scope Scope, descriptor Descriptor, call CallRequest, err error) (error, error)
}

// ApprovalBridge mediates approval-required calls before provider execution.
// Implementations may annotate call and view through the supplied pointers;
// dispatch preserves those annotations for the provider and event ledger.
type ApprovalBridge interface {
	RequestToolApproval(ctx context.Context, scope Scope, call *CallRequest, view *ToolView) error
}

// CallInputBinder rewrites trusted scope into tool input before schema validation.
type CallInputBinder interface {
	BindCallInput(
		ctx context.Context,
		scope Scope,
		descriptor Descriptor,
		input json.RawMessage,
	) (json.RawMessage, error)
}

// CallInputAuthorizer authorizes the final bound input after hooks and schema validation.
type CallInputAuthorizer interface {
	AuthorizeCallInput(
		ctx context.Context,
		scope Scope,
		descriptor Descriptor,
		call CallRequest,
	) error
}

// Scope identifies the caller context used for projections and dispatch.
type Scope struct {
	// RemoteCaller identifies the agent behind a device with operator authority.
	RemoteCaller *RemoteCaller `json:"-"`
	// AgentShell is true for a request from the shell of a managed session. The caller is then not a person,
	// but every other part of the scope stays the one of the operator.
	AgentShell bool `json:"-"`
	// ShellSessionID names the session of that shell. It can only lower the permission level of the request.
	ShellSessionID string `json:"-"`
	// Automation records trusted hosted launch provenance for extension caller attribution.
	Automation  bool `json:"-"`
	AllProfiles bool `json:"-"`
	// ProfileSwitchAuthorized is set by the daemon after the workspace-access policy admitted a
	// call's profile or all_profiles selection; it is never decoded from caller input.
	ProfileSwitchAuthorized bool   `json:"-"`
	ProfileID               string `json:"profile_id,omitempty"`
	WorkspaceID             string `json:"workspace_id,omitempty"`
	SessionID               string `json:"session_id,omitempty"`
	RunID                   string `json:"run_id,omitempty"`
	Generation              int64  `json:"generation,omitzero"`
	AgentName               string `json:"agent_name,omitempty"`
	ActorKind               string `json:"actor_kind,omitempty"`
	Operator                bool   `json:"operator,omitzero"`
}

// SearchQuery describes a registry search request.
type SearchQuery struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitzero"`
}

// ToolView is a descriptor plus effective diagnostics for a caller.
type ToolView struct {
	Descriptor   Descriptor            `json:"descriptor"`
	Availability Availability          `json:"availability"`
	Decision     EffectiveToolDecision `json:"decision"`
}

// CallRequest is the canonical dispatch request.
type CallRequest struct {
	operation            *operationCall
	automationEffects    AutomationEffects
	disposition          *approvalDisposition
	replay               *approvedDispatch
	RoutedBy             ToolID          `json:"-"`
	ExpectedExtension    string          `json:"-"`
	ForwardComputer      string          `json:"-"`
	View                 ResultView      `json:"-"`
	PinnedView           ResultView      `json:"-"`
	ToolID               ToolID          `json:"tool_id"`
	ToolCallID           string          `json:"tool_call_id,omitempty"`
	TurnID               string          `json:"turn_id,omitempty"`
	RunID                string          `json:"run_id,omitempty"`
	Generation           int64           `json:"generation,omitzero"`
	ProfileID            string          `json:"profile_id,omitempty"`
	SessionID            string          `json:"session_id,omitempty"`
	WorkspaceID          string          `json:"workspace_id,omitempty"`
	AgentName            string          `json:"agent_name,omitempty"`
	ActorKind            string          `json:"actor_kind,omitempty"`
	CorrelationID        string          `json:"correlation_id,omitempty"`
	Input                json.RawMessage `json:"input"`
	SensitiveInputFields []string        `json:"sensitive_input_fields,omitempty"`
	ApprovalToken        string          `json:"approval_token,omitempty"`
	PersonApproved       bool            `json:"-"` // Exact person approval for this request.
	ApprovalGranted      bool            `json:"-"`
	ApprovalLabel        string          `json:"-"`
	TrustedWorkspaceRoot string          `json:"-"`
	TrustedWorktreeID    string          `json:"-"`
}

// EffectiveToolDecision records the combined policy and availability decision.
type EffectiveToolDecision struct {
	VisibleToOperator    bool         `json:"visible_to_operator"`
	VisibleToSession     bool         `json:"visible_to_session"`
	Callable             bool         `json:"callable"`
	ApprovalRequired     bool         `json:"approval_required"`
	SystemPermissionMode string       `json:"system_permission_mode,omitempty"`
	SessionPolicyResult  string       `json:"session_policy_result,omitempty"`
	AgentPolicyResult    string       `json:"agent_policy_result,omitempty"`
	RegistryPolicyResult string       `json:"registry_policy_result,omitempty"`
	SourcePolicyResult   string       `json:"source_policy_result,omitempty"`
	AvailabilityResult   string       `json:"availability_result,omitempty"`
	HookResult           string       `json:"hook_result,omitempty"`
	ReasonCodes          []ReasonCode `json:"reason_codes,omitempty"`
}

// ToolCallEventKind identifies one structured dispatch observability event.
type ToolCallEventKind string

const (
	// ToolCallStarted reports that dispatch passed identity resolution and began.
	ToolCallStarted ToolCallEventKind = "tool.call_started"
	// ToolCallCompleted reports successful provider execution and result limiting.
	ToolCallCompleted ToolCallEventKind = "tool.call_completed"
	// ToolCallFailed reports schema, hook, backend, cancellation, or timeout failures.
	ToolCallFailed ToolCallEventKind = "tool.call_failed"
	// ToolCallDenied reports policy, availability, approval, conflict, or hook denial.
	ToolCallDenied ToolCallEventKind = "tool.call_denied"
	// ToolResultTruncated reports deterministic result truncation.
	ToolResultTruncated ToolCallEventKind = "tool.result_truncated"
)

// RemoteToolCallOrigin identifies the verified caller on the source computer.
type RemoteToolCallOrigin struct {
	RemoteComputerID string `json:"remote_computer_id,omitempty"`
	RemoteDeviceID   string `json:"remote_device_id,omitempty"`
	RemoteSessionID  string `json:"remote_session_id,omitempty"`
	RemoteAgent      string `json:"remote_agent,omitempty"`
}

// ToolCallEvent is the redacted dispatch event envelope emitted by Registry.Call.
type ToolCallEvent struct {
	ComputerID string `json:"computer_id,omitempty"`
	*RemoteToolCallOrigin
	ApprovalLabel        string            `json:"approval_label,omitempty"`
	RoutedBy             ToolID            `json:"routed_by,omitempty"`
	SubagentID           string            `json:"subagent_id,omitempty"`
	Kind                 ToolCallEventKind `json:"kind"`
	ToolID               ToolID            `json:"tool_id"`
	DisplayTitle         string            `json:"display_title,omitempty"`
	SourceKind           SourceKind        `json:"source_kind,omitempty"`
	SourceOwner          string            `json:"source_owner,omitempty"`
	ProfileID            string            `json:"profile_id,omitempty"`
	WorkspaceID          string            `json:"workspace_id,omitempty"`
	SessionID            string            `json:"session_id,omitempty"`
	TurnID               string            `json:"turn_id,omitempty"`
	RunID                string            `json:"run_id,omitempty"`
	Generation           int64             `json:"generation,omitzero"`
	AgentName            string            `json:"agent_name,omitempty"`
	ActorKind            string            `json:"actor_kind,omitempty"`
	Risk                 RiskClass         `json:"risk,omitempty"`
	ReadOnly             bool              `json:"read_only"`
	Destructive          bool              `json:"destructive"`
	OpenWorld            bool              `json:"open_world"`
	ApprovalMode         string            `json:"approval_mode,omitempty"`
	Decision             string            `json:"decision,omitempty"`
	ReasonCodes          []ReasonCode      `json:"reason_codes,omitempty"`
	DurationMS           int64             `json:"duration_ms,omitzero"`
	ResultBytes          int64             `json:"result_bytes,omitzero"`
	Truncated            bool              `json:"truncated"`
	CorrelationID        string            `json:"correlation_id,omitempty"`
	ErrorCode            ErrorCode         `json:"error_code,omitempty"`
	InputDigest          string            `json:"input_digest,omitempty"`
	RedactedInputFields  []string          `json:"redacted_input_fields,omitempty"`
	ResultDigest         string            `json:"result_digest,omitempty"`
	ResultRedactionPaths []string          `json:"result_redaction_paths,omitempty"`
}

// ToolEventSink receives redacted dispatch events from the registry.
type ToolEventSink interface {
	EmitToolEvent(ctx context.Context, event ToolCallEvent) error
}

// ValidateProvider rejects nil or malformed providers before registry use.
func ValidateProvider(provider Provider) error {
	if isNilInterface(provider) {
		return NewValidationError("provider", ReasonDependencyMissing, "provider is required")
	}
	source := provider.ID()
	if err := source.Validate("provider.id"); err != nil {
		return err
	}
	return nil
}

// ValidateHandle rejects nil or malformed handles before dispatch.
func ValidateHandle(handle Handle) error {
	if isNilInterface(handle) {
		return NewValidationError("handle", ReasonBackendNotExecutable, "handle is required")
	}
	if err := handle.Descriptor().Validate(); err != nil {
		return err
	}
	return nil
}

func cloneRawMessage(src json.RawMessage) json.RawMessage {
	if len(src) == 0 {
		return nil
	}
	return slices.Clone(src)
}

func cloneStrings(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	return slices.Clone(src)
}

func cloneToolsets(src []ToolsetID) []ToolsetID {
	if len(src) == 0 {
		return nil
	}
	return slices.Clone(src)
}
