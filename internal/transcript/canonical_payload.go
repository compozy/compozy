package transcript

import (
	"encoding/json"
	"time"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolmeta"
)

type canonicalEventPayload struct {
	CanonicalToolID      string                             `json:"canonical_tool_id,omitempty"`
	ToolCategory         string                             `json:"tool_category,omitempty"`
	MCPServer            string                             `json:"mcp_server,omitempty"`
	MCPTool              string                             `json:"mcp_tool,omitempty"`
	ToolTarget           string                             `json:"tool_target,omitempty"`
	ToolVisibility       string                             `json:"tool_visibility,omitempty"`
	ToolOutcome          string                             `json:"tool_outcome,omitempty"`
	ToolIdentityStrength uint8                              `json:"tool_identity_strength,omitempty"`
	ToolPresentation     *toolmeta.ToolPresentationSnapshot `json:"tool_presentation,omitempty"`
	ProviderToolCallID   string                             `json:"provider_tool_call_id,omitempty"`
	OriginalDenialActor  string                             `json:"original_denial_actor,omitempty"`
	ParentToolCallID     string                             `json:"parent_tool_call_id,omitempty"`
	ProviderToolName     string                             `json:"provider_tool_name,omitempty"`
	Schema               string                             `json:"schema,omitempty"`
	Type                 string                             `json:"type,omitempty"`
	SessionID            string                             `json:"session_id,omitempty"`
	TurnID               string                             `json:"turn_id,omitempty"`
	MessageID            string                             `json:"message_id,omitempty"`
	RequestID            string                             `json:"request_id,omitempty"`
	store.EventCorrelation
	CompactionTerminal       bool                             `json:"terminal,omitzero"`
	CompactionID             string                           `json:"compaction_id,omitempty"`
	Status                   string                           `json:"status,omitempty"`
	Summary                  string                           `json:"summary,omitempty"`
	Timestamp                time.Time                        `json:"timestamp"`
	Text                     string                           `json:"text,omitempty"`
	AuthoredText             string                           `json:"authored_text,omitempty"`
	Title                    string                           `json:"title,omitempty"`
	ToolName                 string                           `json:"tool_name,omitempty"`
	ToolKind                 string                           `json:"tool_kind,omitempty"`
	ToolCallID               string                           `json:"tool_call_id,omitempty"`
	ToolInput                json.RawMessage                  `json:"tool_input,omitempty"`
	ToolResult               *ToolResult                      `json:"tool_result,omitzero"`
	ToolError                bool                             `json:"tool_error,omitzero"`
	ProviderToolAsync        bool                             `json:"provider_tool_async,omitzero"`
	StopReason               string                           `json:"stop_reason,omitempty"`
	PromptStopReason         acp.PromptStopReason             `json:"prompt_stop_reason,omitempty"`
	Action                   string                           `json:"action,omitempty"`
	Resource                 string                           `json:"resource,omitempty"`
	Decision                 string                           `json:"decision,omitempty"`
	ResolvedBy               string                           `json:"resolved_by,omitempty"`
	Resolver                 *store.InteractionResolver       `json:"resolver,omitempty"`
	Error                    string                           `json:"error,omitempty"`
	Failure                  *store.SessionFailure            `json:"failure,omitempty"`
	ProviderError            *acp.ProviderErrorDiagnostic     `json:"provider_error,omitzero"`
	Synthetic                *acp.PromptSyntheticMeta         `json:"synthetic,omitempty"`
	Origin                   *acp.PromptOriginMeta            `json:"origin,omitempty"`
	Goal                     *acp.GoalPromptMeta              `json:"goal,omitempty"`
	AvailableCommands        []store.SessionAdvertisedCommand `json:"available_commands,omitempty"`
	SkillInvocations         []commandpkg.Invocation          `json:"skill_invocations,omitempty"`
	Mentions                 []mention.Mention                `json:"mentions,omitempty"`
	Attachments              []acp.EventAttachment            `json:"attachments,omitempty"`
	BrowserAnnotations       json.RawMessage                  `json:"browser_annotations,omitempty"`
	Delivery                 *acp.DeliveryManifest            `json:"delivery,omitzero"`
	Usage                    *acp.TokenUsage                  `json:"usage,omitempty"`
	CanonicalUsageProjection bool                             `json:"canonical_usage_projection,omitempty"`
	ProviderUsageMissing     bool                             `json:"provider_usage_missing,omitempty"`
	Runtime                  *acp.RuntimeActivity             `json:"runtime,omitzero"`
	PromptRuntime            *acp.PromptRuntime               `json:"prompt_runtime,omitzero"`
	NativeTask               *nativeTaskPayload               `json:"native_task,omitempty"`
	Raw                      json.RawMessage                  `json:"raw,omitempty"`
}
