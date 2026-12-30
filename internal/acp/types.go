// Package acp provides the Compozy ACP client implementation.
package acp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mcpbridge"
	authproviders "github.com/compozy/compozy/internal/providers"
	speedpkg "github.com/compozy/compozy/internal/speed"
)

const (
	// EventTypeUserMessage is emitted when the agent echoes a user message chunk.
	EventTypeUserMessage = "user_message"
	// EventTypeSyntheticReentry is emitted for daemon-originated synthetic prompt input.
	EventTypeSyntheticReentry = "synthetic_reentry"
	// EventTypeAgentMessage is emitted for assistant message chunks.
	EventTypeAgentMessage = "agent_message"
	// EventTypeThought is emitted for assistant thought chunks.
	EventTypeThought = "thought"
	// EventTypeToolCall is emitted when a tool call starts or is updated in-flight.
	EventTypeToolCall = "tool_call"
	// EventTypeToolResult is emitted when a tool call finishes.
	EventTypeToolResult = "tool_result"
	// EventTypePlan is emitted for plan updates.
	EventTypePlan = "plan"
	// EventTypePermission is emitted when the daemon applies a permission decision.
	EventTypePermission = "permission"
	// EventTypeClarify is emitted for daemon-owned clarification lifecycle transitions.
	EventTypeClarify = "clarify"
	// EventTypeUsage is emitted when unstable usage metadata is reported.
	EventTypeUsage = "usage"
	// EventTypeSystem is emitted for system-level ACP updates.
	EventTypeSystem = "system"
	// EventTypeRuntimeProgress is emitted by Compozy while a prompt remains active.
	EventTypeRuntimeProgress = "runtime_progress"
	// EventTypeRuntimeWarning reports stale prompt activity or auxiliary runtime cleanup failures.
	EventTypeRuntimeWarning = "runtime_warning"
	// EventTypeRuntimeRecoveryStarted is emitted before an automatic runtime recovery attempt.
	EventTypeRuntimeRecoveryStarted = "runtime_recovery_started"
	// EventTypeRuntimeRecoverySucceeded is emitted after an automatic runtime recovery resumes the turn.
	EventTypeRuntimeRecoverySucceeded = "runtime_recovery_succeeded"
	// EventTypeRuntimeRecoveryExhausted is emitted after all automatic runtime recovery attempts fail.
	EventTypeRuntimeRecoveryExhausted = "runtime_recovery_exhausted"
	// EventTypeDone is emitted when a prompt turn finishes.
	EventTypeDone = "done"
	// EventTypeError is emitted when prompt processing fails.
	EventTypeError = "error"
	// SystemEventTitleAvailableCommandsUpdate replaces the provider-advertised command set.
	SystemEventTitleAvailableCommandsUpdate = "available_commands_update"
)

// RuntimeApplicationStrategy identifies where provider runtime options must be applied.
type RuntimeApplicationStrategy string

const (
	// RuntimeApplicationSessionConfig applies options through ACP session config methods.
	RuntimeApplicationSessionConfig RuntimeApplicationStrategy = "session_config"
	// RuntimeApplicationLaunchArg compiles options into the subprocess launch command.
	RuntimeApplicationLaunchArg RuntimeApplicationStrategy = "launch_arg"
	// RuntimeApplicationProviderManaged leaves runtime selection to the provider-owned bridge.
	RuntimeApplicationProviderManaged RuntimeApplicationStrategy = "provider_managed"
)

// RuntimeLiveApplication identifies when a provider honors a session_config change sent
// while its process is live.
type RuntimeLiveApplication string

const (
	// RuntimeLiveApplyNextStep means the running turn uses the change from the agent's next model step.
	RuntimeLiveApplyNextStep RuntimeLiveApplication = "next_step"
	// RuntimeLiveApplyNextTurn means the provider stores the change and honors it from its next turn.
	RuntimeLiveApplyNextTurn RuntimeLiveApplication = "next_turn"
)

// MCPStartupHooks controls the hosted tool launch across ACP process attempts.
type MCPStartupHooks struct {
	Activate  func(context.Context) error
	Renew     func(context.Context) ([]compozyconfig.MCPServer, error)
	StartHTTP func(context.Context, compozyconfig.MCPServer) (*mcpbridge.Bridge, error)
}

// Value gives each launch a copy so that configuring one attempt cannot change the others.
func (h *MCPStartupHooks) Value() MCPStartupHooks {
	if h == nil {
		return MCPStartupHooks{}
	}
	return *h
}

// StartOpts defines how to launch and initialize an ACP agent process.
type StartOpts struct {
	PermissionPolicy  *StartPermissionPolicy
	AgentName         string
	CompozySessionID  string
	WorkspaceID       string
	ProfileID         string
	RuntimeGeneration int64
	Command           string
	Cwd               string
	AdditionalDirs    []string
	// Env inherits when nil; explicit empty excludes parent entries except OS-required variables.
	Env                    []string
	MCPServers             []compozyconfig.MCPServer
	Permissions            compozyconfig.PermissionMode
	SystemPrompt           string
	StartupManifest        StartupManifest
	SystemPromptDelivery   SystemPromptDeliveryMode
	PreferredModel         string
	ReasoningEffort        string
	Speed                  speedpkg.Speed
	ACPOptions             []SessionConfigOptionSelection
	RuntimeStrategy        RuntimeApplicationStrategy
	LaunchModelID          string
	ResumeSessionID        string
	Launcher               Launcher
	ToolHost               ToolHost
	ToolGateway            ToolExecutionGateway
	ProviderName           string
	ProviderConfig         *compozyconfig.ProviderConfig
	ProviderAuthEnv        *authproviders.ProbeEnv
	ProviderRoute          ProviderRoute
	ModelOwners            map[string]string
	ModelFilterProvider    string
	PermissionEventHandler func(AgentEvent, bool)
	MCPStartup             *MCPStartupHooks
	FinalizeStartup        func(context.Context) (string, StartupManifest, error)
	CheckInTools           bool
	Inspection             bool
	// InputOnly marks a daemon-owned child that only transforms its prompt. The
	// Claude Agent Bridge then skips built-in tools, user MCP servers, plugins,
	// skills, hooks, and instruction files; other providers ignore it. Tool and
	// hosted-MCP denial come from the verdict-only runtime mode, not this flag.
	InputOnly bool
	// LeanEnvironment excludes unrelated Claude MCP servers, connectors and auto-memory.
	LeanEnvironment bool
	// IsolateProviderMCP excludes the operator's own Claude MCP servers and claude.ai
	// connectors, so the session sees only the servers CompozyOS passes and governs.
	// It keeps auto-memory, which LeanEnvironment also turns off.
	IsolateProviderMCP bool
	// ManagedProviderMCP suppresses strict MCP configuration when machine policy owns the servers.
	ManagedProviderMCP bool
	// ShellWaitGuard marks a session that can call compozy__terminal_exec and
	// compozy__monitor_create, so a provider hook may refuse a foreground shell
	// wait and redirect it. It stays false when policy withholds either tool.
	ShellWaitGuard bool
	// ForwardTraceParent hands the provider the acp.process.spawn span's TRACEPARENT; the caller sets it when
	// observability.otel.forward_to_providers forwards OTLP export variables to this provider.
	ForwardTraceParent bool

	launchIdentity *preparedLaunchIdentity
}

// SystemPromptDeliveryMode records how Compozy delivered startup system guidance to
// the provider harness.
type SystemPromptDeliveryMode string

const (
	// SystemPromptDeliveryFirstTurnPrefix means Compozy embedded startup system
	// guidance in the first ACP prompt because generic ACP has no system role.
	SystemPromptDeliveryFirstTurnPrefix SystemPromptDeliveryMode = "first_turn_prefix"
	// SystemPromptDeliveryNative means the provider received startup system
	// guidance through a provider-native system-prompt channel.
	SystemPromptDeliveryNative SystemPromptDeliveryMode = "native"
)

// Validate ensures the start options are minimally usable.
func (o StartOpts) Validate() error {
	if err := compozyconfig.ValidatePermissionRules(o.PermissionRulesValue()); err != nil {
		return err
	}
	if err := o.validateBase(); err != nil {
		return err
	}
	if err := validateSessionConfigOptionSelections(o.ACPOptions); err != nil {
		return fmt.Errorf("acp: validate start ACP options: %w", err)
	}
	provider := o.ProviderName
	if o.ProviderConfig != nil {
		provider = o.ProviderConfig.RuntimeProviderName(provider)
	}
	return ValidateACPModePermissions(provider, o.ACPOptions, o.Permissions)
}

// ValidateACPModePermissions keeps unrestricted provider modes behind the effective
// session permission policy at both start and live runtime changes.
func ValidateACPModePermissions(
	provider string,
	options []SessionConfigOptionSelection,
	permissions compozyconfig.PermissionMode,
) error {
	for _, option := range options {
		if compozyconfig.IsUnrestrictedACPOption(provider, option.ID, option.ValueID) &&
			permissions != compozyconfig.PermissionModeApproveAll {
			if option.ID != sessionConfigModeKey {
				return fmt.Errorf(
					"acp: unrestricted ACP option %q=%q requires approve-all permissions",
					option.ID,
					option.ValueID,
				)
			}
			return fmt.Errorf("acp: unrestricted ACP mode %q requires approve-all permissions", option.ValueID)
		}
	}
	return nil
}

func (o StartOpts) validateBase() error {
	switch {
	case strings.TrimSpace(o.AgentName) == "":
		return errors.New("acp: agent name is required")
	case strings.TrimSpace(o.Command) == "":
		return errors.New("acp: command is required")
	case strings.TrimSpace(o.Cwd) == "":
		return errors.New("acp: cwd is required")
	}
	for i, dir := range o.AdditionalDirs {
		trimmed := strings.TrimSpace(dir)
		if trimmed == "" {
			continue
		}
		if !filepath.IsAbs(trimmed) {
			return fmt.Errorf("acp: additional_dirs[%d] must be absolute", i)
		}
	}

	mode := o.Permissions
	if mode == "" {
		mode = compozyconfig.PermissionModeApproveReads
	}
	if err := mode.Validate("start.permissions"); err != nil {
		return err
	}

	for i, server := range o.MCPServers {
		if err := server.Validate(fmt.Sprintf("start.mcp_servers[%d]", i)); err != nil {
			return err
		}
	}
	switch o.RuntimeStrategy {
	case "", RuntimeApplicationSessionConfig, RuntimeApplicationLaunchArg, RuntimeApplicationProviderManaged:
	default:
		return fmt.Errorf("acp: invalid runtime application strategy %q", o.RuntimeStrategy)
	}
	switch o.SystemPromptDelivery {
	case "", SystemPromptDeliveryFirstTurnPrefix, SystemPromptDeliveryNative:
		return validateNativeAgyToolPolicy(o)
	default:
		return fmt.Errorf("acp: invalid system prompt delivery %q", o.SystemPromptDelivery)
	}
}

// PromptRequest describes one prompt turn sent to an active ACP session.
type PromptRequest struct {
	TurnID                    string
	RunID                     string
	Generation                int64
	Model                     string // session model; labels compozy.session.ttft only
	Message                   string
	Maintenance               bool
	AgentCommand              bool
	Sections                  []PromptSection
	Attachments               []PromptAttachment
	SessionReferences         string               // rendered session-references block; empty when none
	MentionLinks              []PromptResourceLink // distinct file/folder targets, first-mention order
	MentionDelivery           PromptMentionDelivery
	Meta                      PromptMeta
	ActivityReporter          PromptActivityReporter
	ActivityHeartbeatInterval time.Duration
}

// BypassesContext preserves native commands without advancing ordinary prompt context delivery.
func (r PromptRequest) BypassesContext() bool {
	return r.Maintenance || r.AgentCommand
}

// PromptAttachment carries resolved attachment bytes into the ACP boundary.
type PromptAttachment struct {
	Name     string
	MIMEType string
	Data     []byte
}

// Validate ensures the prompt request can be sent to the agent.
func (r PromptRequest) Validate() error {
	if strings.TrimSpace(r.TurnID) == "" {
		return errors.New("acp: prompt turn id is required")
	}
	runID := strings.TrimSpace(r.RunID)
	if (runID == "") != (r.Generation == 0) || r.Generation < 0 {
		return errors.New("acp: prompt run identity is incomplete")
	}
	if strings.TrimSpace(r.Message) == "" && len(r.Attachments) == 0 {
		return errors.New("acp: prompt message is required")
	}
	for index, attachment := range r.Attachments {
		attachmentClass := classifyPromptAttachmentMIME(attachment.MIMEType)
		if len(attachment.Data) == 0 && attachmentClass != promptAttachmentText {
			return fmt.Errorf("acp: prompt attachment %d: %w", index, ErrPromptAttachmentDataRequired)
		}
		if attachmentClass == promptAttachmentUnsupported {
			return fmt.Errorf(
				"acp: prompt attachment %d mime type %q: %w",
				index,
				strings.TrimSpace(attachment.MIMEType),
				ErrPromptAttachmentMIMEUnsupported,
			)
		}
	}
	if r.ActivityHeartbeatInterval < 0 {
		return errors.New("acp: prompt activity heartbeat interval must be zero or positive")
	}
	if err := r.Meta.Validate(); err != nil {
		return err
	}
	return nil
}

// PromptActivityReporter receives runtime activity observed while a prompt is in flight.
type PromptActivityReporter func(PromptActivityReport)

// PromptActivityReport is a low-frequency runtime heartbeat emitted by the driver.
type PromptActivityReport struct {
	Timestamp time.Time
	Kind      string
	Detail    string
}

// Caps captures the usable capabilities exposed by an ACP agent.
type Caps struct {
	AgentName                     string
	AgentVersion                  string
	PermissionModeDegraded        bool
	SteerCapability               compozyconfig.SteerCapability
	SupportsHTTPMCP               bool
	SupportsProviders             bool
	SupportsLoadSession           bool
	SupportsCloseSession          bool
	SupportsForkSession           bool
	SupportsResumeSession         bool
	supportsInitialConfigOptions  bool
	supportsAdditionalDirectories bool
	PromptImage                   bool
	PromptAudio                   bool
	PromptEmbeddedContext         bool
	SupportedModes                []string
	ConfigOptions                 []SessionConfigOption
	SpeedResolution               *speedpkg.Resolution
}

// CloneCaps returns a deep copy of ACP caps.
func CloneCaps(caps Caps) Caps {
	return Caps{
		AgentName:                     caps.AgentName,
		AgentVersion:                  caps.AgentVersion,
		PermissionModeDegraded:        caps.PermissionModeDegraded,
		SteerCapability:               caps.SteerCapability,
		SupportsHTTPMCP:               caps.SupportsHTTPMCP,
		SupportsProviders:             caps.SupportsProviders,
		SupportsLoadSession:           caps.SupportsLoadSession,
		SupportsCloseSession:          caps.SupportsCloseSession,
		SupportsForkSession:           caps.SupportsForkSession,
		SupportsResumeSession:         caps.SupportsResumeSession,
		supportsInitialConfigOptions:  caps.supportsInitialConfigOptions,
		supportsAdditionalDirectories: caps.supportsAdditionalDirectories,
		PromptImage:                   caps.PromptImage,
		PromptAudio:                   caps.PromptAudio,
		PromptEmbeddedContext:         caps.PromptEmbeddedContext,
		SupportedModes:                append([]string(nil), caps.SupportedModes...),
		ConfigOptions:                 CloneSessionConfigOptions(caps.ConfigOptions),
		SpeedResolution:               speedpkg.CloneResolution(caps.SpeedResolution),
	}
}

// TokenUsage captures per-turn usage reported by the agent.
type TokenUsage struct {
	Meta             map[string]any
	Sequence         int64
	TurnID           string
	InputTokens      *int64
	OutputTokens     *int64
	TotalTokens      *int64
	ThoughtTokens    *int64
	CacheReadTokens  *int64
	CacheWriteTokens *int64
	ContextUsed      *int64
	ContextSize      *int64
	CostAmount       *float64
	// ReportedCostAmount retains the adapter counter after CostAmount is normalized per turn.
	ReportedCostAmount *float64 `json:",omitzero"`
	CostCurrency       *string
	Timestamp          time.Time
}

// RuntimeActivity is the structured activity payload attached to Compozy runtime
// progress and warning events.
type RuntimeActivity struct {
	TurnID             string     `json:"turn_id,omitempty"`
	TurnSource         string     `json:"turn_source,omitempty"`
	TurnStartedAt      *time.Time `json:"turn_started_at,omitempty"`
	DeadlineAt         *time.Time `json:"deadline_at,omitempty"`
	LastActivityAt     *time.Time `json:"last_activity_at,omitempty"`
	LastActivityKind   string     `json:"last_activity_kind,omitempty"`
	LastActivityDetail string     `json:"last_activity_detail,omitempty"`
	CurrentTool        string     `json:"current_tool,omitempty"`
	ToolCallID         string     `json:"tool_call_id,omitempty"`
	LastProgressAt     *time.Time `json:"last_progress_at,omitempty"`
	IterationCurrent   int        `json:"iteration_current,omitzero"`
	IterationMax       int        `json:"iteration_max,omitzero"`
	IdleSeconds        int64      `json:"idle_seconds,omitzero"`
	ElapsedSeconds     int64      `json:"elapsed_seconds,omitzero"`
	ElapsedMS          int64      `json:"elapsed_ms,omitzero"`
}

// Merge overlays non-nil usage fields from other into the receiver.
func (u TokenUsage) Merge(other TokenUsage) TokenUsage {
	merged := u
	if other.Meta != nil {
		merged.Meta = other.Meta
	}
	if other.Sequence != 0 {
		merged.Sequence = other.Sequence
	}
	if turnID := strings.TrimSpace(other.TurnID); turnID != "" {
		merged.TurnID = turnID
	}
	merged.InputTokens = chooseInt64(other.InputTokens, merged.InputTokens)
	merged.OutputTokens = chooseInt64(other.OutputTokens, merged.OutputTokens)
	merged.TotalTokens = chooseInt64(other.TotalTokens, merged.TotalTokens)
	merged.ThoughtTokens = chooseInt64(other.ThoughtTokens, merged.ThoughtTokens)
	merged.CacheReadTokens = chooseInt64(other.CacheReadTokens, merged.CacheReadTokens)
	merged.CacheWriteTokens = chooseInt64(other.CacheWriteTokens, merged.CacheWriteTokens)
	merged.ContextUsed = chooseInt64(other.ContextUsed, merged.ContextUsed)
	merged.ContextSize = chooseInt64(other.ContextSize, merged.ContextSize)
	merged.CostAmount = chooseFloat64(other.CostAmount, merged.CostAmount)
	merged.ReportedCostAmount = chooseFloat64(other.ReportedCostAmount, merged.ReportedCostAmount)
	merged.CostCurrency = chooseString(other.CostCurrency, merged.CostCurrency)
	if !other.Timestamp.IsZero() {
		merged.Timestamp = other.Timestamp
	}
	return merged
}

// IsZero reports whether the usage payload carries any reported values.
func (u TokenUsage) IsZero() bool {
	return u.InputTokens == nil &&
		u.OutputTokens == nil &&
		u.TotalTokens == nil &&
		u.ThoughtTokens == nil &&
		u.CacheReadTokens == nil &&
		u.CacheWriteTokens == nil &&
		u.ContextUsed == nil &&
		u.ContextSize == nil &&
		u.CostAmount == nil &&
		u.ReportedCostAmount == nil &&
		u.CostCurrency == nil
}

func chooseInt64(primary, fallback *int64) *int64 {
	if primary != nil {
		return primary
	}
	return fallback
}

func chooseFloat64(primary, fallback *float64) *float64 {
	if primary != nil {
		return primary
	}
	return fallback
}

func chooseString(primary, fallback *string) *string {
	if primary != nil {
		return primary
	}
	return fallback
}
