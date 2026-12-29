package transcript

import (
	"encoding/json"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

// UIAgentEventPayload mirrors the prompt-stream data payload shape.
type UIAgentEventPayload struct {
	ProviderToolCallID  string                       `json:"provider_tool_call_id,omitempty"`
	OriginalDenialActor string                       `json:"original_denial_actor,omitempty"`
	ParentToolCallID    string                       `json:"parent_tool_call_id,omitempty"`
	ProviderToolName    string                       `json:"provider_tool_name,omitempty"`
	CompactionID        string                       `json:"compaction_id,omitempty"`
	Status              string                       `json:"status,omitempty"`
	Summary             string                       `json:"summary,omitempty"`
	Terminal            bool                         `json:"terminal,omitzero"`
	Type                string                       `json:"type"`
	SessionID           string                       `json:"session_id,omitempty"`
	TurnID              string                       `json:"turn_id,omitempty"`
	RequestID           string                       `json:"request_id,omitempty"`
	Timestamp           string                       `json:"timestamp,omitempty"`
	Text                string                       `json:"text,omitempty"`
	Title               string                       `json:"title,omitempty"`
	ToolCallID          string                       `json:"tool_call_id,omitempty"`
	StopReason          string                       `json:"stop_reason,omitempty"`
	PromptStopReason    acp.PromptStopReason         `json:"prompt_stop_reason,omitempty"`
	Action              string                       `json:"action,omitempty"`
	Resource            string                       `json:"resource,omitempty"`
	Decision            string                       `json:"decision,omitempty"`
	ResolvedBy          string                       `json:"resolved_by,omitempty"`
	Resolver            *store.InteractionResolver   `json:"resolver,omitempty"`
	Error               string                       `json:"error,omitempty"`
	Failure             *store.SessionFailure        `json:"failure,omitempty"`
	ProviderError       *acp.ProviderErrorDiagnostic `json:"provider_error,omitzero"`
	Goal                *acp.GoalPromptMeta          `json:"goal,omitempty"`
	Delivery            *acp.DeliveryManifest        `json:"delivery,omitzero"`
	Usage               *UITokenUsagePayload         `json:"usage,omitzero"`
	Runtime             *acp.RuntimeActivity         `json:"runtime,omitzero"`
	Raw                 json.RawMessage              `json:"raw,omitempty"`
}

// UIAgentEventPayloadFromEvent converts an ACP event into the prompt-stream data payload.
func UIAgentEventPayloadFromEvent(event acp.AgentEvent) UIAgentEventPayload {
	event = RedactAgentEvent(event)
	payload := UIAgentEventPayload{
		Type: event.Type, SessionID: event.SessionID, TurnID: event.TurnID,
		RequestID:           event.RequestIDValue(),
		ProviderToolCallID:  redactStructuralString(event.ProviderToolCallID()),
		OriginalDenialActor: event.OriginalDenialActor(),
		ParentToolCallID:    event.ParentToolCallID(),
		ProviderToolName:    event.ProviderToolName(),
		Status:              event.ToolStatus(),
		Text:                event.Text, Title: event.Title, ToolCallID: event.ToolCallID, StopReason: event.StopReason,
		PromptStopReason: event.PromptStopReason, Action: event.Action, Resource: event.Resource,
		Decision: event.Decision, ResolvedBy: event.ResolvedByValue(), Resolver: event.Resolver(),
		Error: event.Error, Failure: store.CloneSessionFailure(event.Failure),
		ProviderError: acp.CloneProviderErrorDiagnostic(event.ProviderError),
		Goal:          event.GoalPromptMeta(),
		Delivery:      event.DeliveryManifest(),
		Usage:         uiTokenUsagePayloadFromUsage(event.Usage), Runtime: cloneRuntimeActivity(event.Runtime),
		Raw: payloadJSONBytes(event.Raw),
	}
	if event.Compaction != nil {
		payload.CompactionID = event.Compaction.CompactionID
		payload.Status = event.Compaction.Status
		payload.Summary = boundedCompactionSummary(event.Compaction.Summary)
		payload.Error = event.Compaction.Error
		payload.Terminal = event.Compaction.Terminal
	}
	if !event.Timestamp.IsZero() {
		payload.Timestamp = event.Timestamp.UTC().Format(time.RFC3339Nano)
	}
	return payload
}
