package compozysdk

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	typesToolIDKey = "tool_id"
)

// SDKName is advertised during extension initialization.
const SDKName = "github.com/compozy/compozy/sdk/go"

// SDKVersion is the public SDK protocol implementation version.
const SDKVersion = "0.1.0"

// ProtocolVersion is the CompozyOS extension subprocess protocol version.
const ProtocolVersion = "1"

// MinCompozyVersion is the oldest CompozyOS daemon supported by this SDK release.
const MinCompozyVersion = "0.3.0-beta.1"

// CapabilityToolProvider is the provide surface for executable extension-host tools.
const CapabilityToolProvider = "tool.provider"

// CapabilityProvideWatchSource is the provide surface for loop watch-source polling.
const CapabilityProvideWatchSource = "loop.watch_source"

// CapabilityProvideForgeProvider is the public forge integration surface.
const CapabilityProvideForgeProvider = "forge.provider"

// CapabilityProvideViewProvider provides programmable palette views or session panels.
const CapabilityProvideViewProvider = "view.provider"

// ExtensionServiceMethodProvideTools is the runtime descriptor service method.
const ExtensionServiceMethodProvideTools = "provide_tools"

// ExtensionServiceMethodToolsCall is the tool invocation service method.
const ExtensionServiceMethodToolsCall = "tools/call"

// ExtensionServiceMethodWatchPoll is the watch-source poll service method.
const ExtensionServiceMethodWatchPoll = "watch/poll"

const (
	// ExtensionServiceMethodForgeCapabilities reports provider vocabulary and availability.
	ExtensionServiceMethodForgeCapabilities = "forge/capabilities"
	// ExtensionServiceMethodForgeStatus reads pull request state for one branch.
	ExtensionServiceMethodForgeStatus = "forge/status"
	// ExtensionServiceMethodForgePRCreate creates or returns one pull request.
	ExtensionServiceMethodForgePRCreate = "forge/pr_create"
)

const (
	initializeMethod  = "initialize"
	healthCheckMethod = "health_check"
	shutdownMethod    = "shutdown"
)

var segmentedIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(?:__[a-z][a-z0-9_]*)*$`)

// ToolID is the canonical public tool identity.
type ToolID string

// Validate ensures the tool id follows the canonical CompozyOS grammar.
func (id ToolID) Validate() error {
	value := string(id)
	switch {
	case value == "":
		return NewInvalidParamsError("tool_id is required", nil)
	case len(value) > 64:
		return NewInvalidParamsError("tool_id exceeds 64 characters", map[string]any{typesToolIDKey: value})
	case strings.Contains(value, "___"):
		return NewInvalidParamsError("tool_id uses ambiguous reserved separator", map[string]any{typesToolIDKey: value})
	case !segmentedIDPattern.MatchString(value):
		return NewInvalidParamsError(
			"tool_id must use lowercase __-separated segments",
			map[string]any{typesToolIDKey: value},
		)
	default:
		for segment := range strings.SplitSeq(value, "__") {
			if segment == "" {
				return NewInvalidParamsError(
					"tool_id contains an empty segment",
					map[string]any{typesToolIDKey: value},
				)
			}
			if strings.HasPrefix(segment, "_") || strings.HasSuffix(segment, "_") {
				return NewInvalidParamsError(
					"tool_id segment uses reserved underscore boundary",
					map[string]any{typesToolIDKey: value},
				)
			}
		}
		return nil
	}
}

// RiskClass classifies tool execution safety.
type RiskClass string

const (
	// RiskRead marks read-only behavior.
	RiskRead RiskClass = "read"
	// RiskMutating marks state-changing behavior.
	RiskMutating RiskClass = "mutating"
	// RiskDestructive marks destructive state-changing behavior.
	RiskDestructive RiskClass = "destructive"
)

// ExtensionDefinition describes one extension process implementation.
type ExtensionDefinition struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	// MinCompozyVersion is the oldest CompozyOS daemon this extension supports.
	//
	// Empty keeps MinCompozyVersion, the floor of the SDK release that built the
	// extension. `compozy extension build` writes the higher of the two floors to
	// the generated manifest, so a declared floor never lowers the SDK's own.
	MinCompozyVersion   string              `json:"min_compozy_version,omitempty"`
	RequiresEnv         []string            `json:"requires_env,omitempty"`
	Inputs              []Input             `json:"inputs,omitempty"`
	Profiles            []DescribeProfile   `json:"profiles,omitempty"`
	Resources           DescribeResources   `json:"resources,omitempty"` //nolint:modernize // omitempty is a no-op on this struct; omitzero would drop the zero DescribeResources object from the wire.
	Subprocess          DescribeSubprocess  `json:"subprocess"`
	Capabilities        CapabilitiesConfig  `json:"capabilities"`
	Permissions         PermissionsConfig   `json:"permissions"`
	SupportedHookEvents []DescribeHookEvent `json:"supported_hook_events,omitempty"`
	Metadata            map[string]string   `json:"metadata,omitempty"`
}

// AutomationTemplateDeclaration supplies a sample and filters for a registered reader.
type AutomationTemplateDeclaration = contracts.AutomationTemplateDeclaration

// DescribeResources declares source-relative static resource paths shipped by an extension.
type DescribeResources = contracts.DescribeResources

// DescribeProfile declares one profile seeded by an SDK-built extension.
type DescribeProfile = contracts.DescribeProfile

// DescribeProfileDefaults declares defaults seeded with a described profile.
type DescribeProfileDefaults = contracts.DescribeProfileDefaults

// DescribeProfileCredential declares one profile setup requirement.
type DescribeProfileCredential = contracts.DescribeProfileCredential

// DescribeResourcePath binds a static resource path to an optional profile.
type DescribeResourcePath = contracts.DescribeResourcePath

// DescribeHookEvent binds a supported hook event to an optional profile.
type DescribeHookEvent = contracts.DescribeHookEvent

// CapabilitiesConfig lists extension-provided capability surfaces.
type CapabilitiesConfig struct {
	Provides []string `json:"provides,omitempty"`
}

// PermissionsConfig lists required Host API methods.
type PermissionsConfig struct {
	Requires []HostAPIMethod `json:"requires,omitempty"`
}

// InitializeRequest is the CompozyOS -> extension session contract request.
type InitializeRequest struct {
	ProtocolVersion           string                 `json:"protocol_version"`
	SupportedProtocolVersions []string               `json:"supported_protocol_versions"`
	CompozyVersion            string                 `json:"compozy_version"`
	SessionNonce              string                 `json:"session_nonce"`
	Extension                 InitializeExtension    `json:"extension"`
	Capabilities              InitializeCapabilities `json:"capabilities"`
	Methods                   InitializeMethods      `json:"methods"`
	Runtime                   InitializeRuntime      `json:"runtime"`
}

// InitializeExtension identifies the launched extension.
type InitializeExtension struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	SourceTier string `json:"source_tier"`
}

// InitializeCapabilities carries runtime-granted capabilities.
type InitializeCapabilities struct {
	Provides              []string        `json:"provides"`
	GrantedPermissions    []HostAPIMethod `json:"granted_permissions"`
	GrantedResourceKinds  []string        `json:"granted_resource_kinds"`
	GrantedResourceScopes []string        `json:"granted_resource_scopes"`
}

// InitializeMethods lists callable method families for the session.
type InitializeMethods struct {
	DaemonRequests    []string `json:"daemon_requests"`
	ExtensionServices []string `json:"extension_services"`
}

// InitializeRuntime carries runtime intervals and deadlines.
type InitializeRuntime struct {
	HealthCheckIntervalMS int64 `json:"health_check_interval_ms"`
	HealthCheckTimeoutMS  int64 `json:"health_check_timeout_ms"`
	ShutdownTimeoutMS     int64 `json:"shutdown_timeout_ms"`
	DefaultHookTimeoutMS  int64 `json:"default_hook_timeout_ms"`
	DefaultViewTimeoutMS  int64 `json:"default_view_timeout_ms,omitzero"`
}

// InitializeResponse is the extension -> CompozyOS initialize acknowledgment.
type InitializeResponse struct {
	ProtocolVersion      string                  `json:"protocol_version"`
	ExtensionInfo        InitializeExtensionInfo `json:"extension_info"`
	AcceptedCapabilities AcceptedCapabilities    `json:"accepted_capabilities"`
	ImplementedMethods   []string                `json:"implemented_methods"`
	SupportedHookEvents  []string                `json:"supported_hook_events"`
	HeartbeatSourceKinds []HeartbeatSourceKind   `json:"heartbeat_source_kinds,omitempty"`
	WatchSourceKinds     []string                `json:"watch_source_kinds,omitempty"`
	CmdPaletteViews      []string                `json:"cmd_palette_views,omitempty"`
	Supports             InitializeSupports      `json:"supports"`
}

// InitializeExtensionInfo identifies the running extension implementation.
type InitializeExtensionInfo struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	SDKName    string `json:"sdk_name,omitempty"`
	SDKVersion string `json:"sdk_version,omitempty"`
}

// AcceptedCapabilities is the subset the extension accepted for this session.
type AcceptedCapabilities struct {
	Provides    []string        `json:"provides"`
	Permissions []HostAPIMethod `json:"permissions"`
}

// InitializeSupports advertises optional protocol features.
type InitializeSupports struct {
	HealthCheck bool `json:"health_check"`
}

// ExtensionSession is the accepted initialization state visible to handlers.
type ExtensionSession struct {
	InitializeRequest    InitializeRequest
	InitializeResponse   InitializeResponse
	Runtime              InitializeRuntime
	AcceptedCapabilities AcceptedCapabilities
}

// HealthCheckResult is returned by health_check handlers.
type HealthCheckResult struct {
	Healthy bool                       `json:"healthy"`
	Message string                     `json:"message,omitempty"`
	Details map[string]json.RawMessage `json:"details,omitempty"`
}

// ShutdownRequest is sent before signal escalation.
type ShutdownRequest struct {
	Reason     string `json:"reason"`
	DeadlineMS int64  `json:"deadline_ms"`
}

// ShutdownResponse acknowledges cooperative shutdown.
type ShutdownResponse struct {
	Acknowledged bool `json:"acknowledged"`
}

// ToolOptions configures one function-backed extension tool.
type ToolOptions struct {
	Approval             *ExtensionToolApproval
	Profile              string
	ID                   ToolID
	Description          string
	FriendlyVerb         string
	Preview              string
	InputSchema          any
	ResultComponent      string
	OutputSchema         any
	ReadOnly             bool
	Risk                 RiskClass
	RequiresInteraction  bool
	Capabilities         []string
	SensitiveInputFields []string
	Command              *ExtensionCommandSpec
}

// ExtensionCommandSpec presents an extension tool as an operator-facing command.
type ExtensionCommandSpec = contracts.ExtensionCommandSpec

// ExtensionToolRuntimeDescriptor is the runtime proof descriptor returned by provide_tools.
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
	Command             *ExtensionCommandSpec  `json:"command,omitzero"`
}

// DescribeSubprocess declares the generated bundle's process entrypoint.
type DescribeSubprocess = contracts.DescribeSubprocess

// ExtensionProvideToolsResponse is returned by provide_tools.
type ExtensionProvideToolsResponse struct {
	Tools []ExtensionToolRuntimeDescriptor `json:"tools"`
}

// ExtensionToolCallRequest is sent by CompozyOS for tools/call.
type ExtensionToolCallRequest struct {
	ToolID           ToolID                       `json:"tool_id"`
	Handler          string                       `json:"handler"`
	SessionID        string                       `json:"session_id,omitempty"`
	InvocationID     string                       `json:"invocation_id,omitempty"`
	Caller           ToolCaller                   `json:"caller,omitzero"`
	SubjectSessionID string                       `json:"subject_session_id,omitempty"`
	TrustedWorkspace *ExtensionToolWorkspaceScope `json:"trusted_workspace,omitzero"`
	Input            json.RawMessage              `json:"input"`
}

// ToolCaller is the daemon-stamped actor that invoked the tool.
type ToolCaller = contracts.ToolCaller

// ExtensionToolWorkspaceScope is daemon-authenticated invocation context.
type ExtensionToolWorkspaceScope = contracts.ExtensionToolWorkspaceScope

// ClarifyQuestion asks one question or presents Questions as a single ordered form.
type ClarifyQuestion struct {
	Question           string        `json:"question,omitempty"`
	Description        string        `json:"description,omitempty"`
	Choices            []string      `json:"choices,omitempty"`
	ChoiceDescriptions []string      `json:"choice_descriptions,omitempty"`
	ChoicesOnly        bool          `json:"choices_only,omitzero"`
	Recommended        *int          `json:"recommended,omitzero"`
	Questions          []ClarifyItem `json:"questions,omitempty"`
	// Multiple marks the question as answered with a set of choices.
	Multiple bool `json:"multiple,omitempty"`
}

// ClarifyItem is one field in an extension questionnaire.
type ClarifyItem = contracts.ClarifyItem

// ClarifyItemAnswer carries a zero-based choice or the operator's text.
type ClarifyItemAnswer = contracts.ClarifyItemAnswer

// ClarifyAnswer distinguishes operator cancellation from timeout and ordered answers.
type ClarifyAnswer = contracts.ClarifyAnswer

// ExtensionToolCallResponse wraps a tool result.
type ExtensionToolCallResponse struct {
	Result ToolResult `json:"result"`
}

// WatchSourceOptions reserves future watch-source registration options.
type WatchSourceOptions struct{}

// WatchPollRequest is sent by CompozyOS for watch/poll.
type WatchPollRequest struct {
	Spec                json.RawMessage `json:"spec"`
	ExpectedStateDigest string          `json:"expected_state_digest,omitempty"`
}

// WatchPollResponse is returned by a watch-source handler.
type WatchPollResponse struct {
	Ready bool `json:"ready"`
	// EventKey is the required stable delivery identity. CompozyOS trims it, normalizes it to UTF-8 NFC,
	// and rejects empty values or values longer than 256 bytes.
	EventKey    string          `json:"event_key"`
	StateDigest string          `json:"state_digest,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
	SettledAt   *time.Time      `json:"settled_at,omitempty"`
}

// WatchSourceRequest is passed to a typed watch-source handler.
type WatchSourceRequest[TSpec any] struct {
	Kind                string
	Spec                TSpec
	RawSpec             json.RawMessage
	ExpectedStateDigest string
	Context             ExtensionContext
	Host                *HostAPI
	Session             ExtensionSession
}

// WatchSourceHandlerFunc handles one typed watch-source poll.
type WatchSourceHandlerFunc[TSpec any] func(context.Context, WatchSourceRequest[TSpec]) (WatchPollResponse, error)

// ToolContent is one typed content block returned by a tool.
type ToolContent struct {
	Type     string                     `json:"type"`
	Text     string                     `json:"text,omitempty"`
	Data     json.RawMessage            `json:"data,omitempty"`
	MIMEType string                     `json:"mime_type,omitempty"`
	Metadata map[string]json.RawMessage `json:"metadata,omitempty"`
}

// ArtifactRef points to a durable tool output artifact.
type ArtifactRef struct {
	URI      string `json:"uri"`
	Name     string `json:"name,omitempty"`
	MIMEType string `json:"mime_type,omitempty"`
	Bytes    int64  `json:"bytes,omitzero"`
}

// Redaction records a redaction applied to a result.
type Redaction struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
	Bytes  int64  `json:"bytes,omitzero"`
}

// ToolResult is the canonical result envelope for tool handlers.
type ToolResult struct {
	Content    []ToolContent              `json:"content,omitempty"`
	Structured json.RawMessage            `json:"structured,omitempty"`
	Preview    string                     `json:"preview,omitempty"`
	Artifacts  []ArtifactRef              `json:"artifacts,omitempty"`
	Metadata   map[string]json.RawMessage `json:"metadata,omitempty"`
	Redactions []Redaction                `json:"redactions,omitempty"`
	Truncated  bool                       `json:"truncated"`
	Bytes      int64                      `json:"bytes"`
	DurationMS int64                      `json:"duration_ms"`
}

func (d ExtensionDefinition) validate() error {
	if strings.TrimSpace(d.Name) == "" {
		return NewInvalidParamsError("extension name is required", nil)
	}
	if strings.TrimSpace(d.Version) == "" {
		return NewInvalidParamsError("extension version is required", nil)
	}
	return nil
}

func normalizeStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		clean := strings.TrimSpace(value)
		if clean == "" {
			continue
		}
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		normalized = append(normalized, clean)
	}
	slices.Sort(normalized)
	return normalized
}

func ensureSubset(label string, requested []string, granted []string) error {
	grantedSet := make(map[string]struct{}, len(granted))
	for _, value := range granted {
		grantedSet[strings.TrimSpace(value)] = struct{}{}
	}
	var missing []string
	for _, value := range requested {
		if _, ok := grantedSet[value]; !ok {
			missing = append(missing, value)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return NewCapabilityDeniedError(map[string]any{
		"field":    label,
		"required": missing,
		"granted":  granted,
	})
}

func validateProvidedMethodCoverage(provides []string, implemented []string) error {
	implementedSet := make(map[string]struct{}, len(implemented))
	for _, method := range implemented {
		implementedSet[method] = struct{}{}
	}
	for _, capability := range provides {
		for _, method := range contracts.RequiredMethods(capability) {
			if _, ok := implementedSet[method]; !ok {
				return NewInternalError("capability " + capability + " requires method " + method)
			}
		}
	}
	return nil
}
