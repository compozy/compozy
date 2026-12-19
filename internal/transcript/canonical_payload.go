package transcript

import (
	"encoding/json"
	"time"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/store"
)

type canonicalEventPayload struct {
	ParentToolCallID string `json:"parent_tool_call_id,omitempty"`
	ProviderToolName string `json:"provider_tool_name,omitempty"`
	Schema           string `json:"schema,omitempty"`
	Type             string `json:"type,omitempty"`
	SessionID        string `json:"session_id,omitempty"`
	TurnID           string `json:"turn_id,omitempty"`
	MessageID        string `json:"message_id,omitempty"`
	RequestID        string `json:"request_id,omitempty"`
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
