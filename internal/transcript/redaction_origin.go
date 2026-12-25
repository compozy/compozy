package transcript

import (
	"encoding/json"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolmeta"
)

func redactPromptOrigin(meta *acp.PromptOriginMeta) *acp.PromptOriginMeta {
	m := acp.ClonePromptOriginMeta(meta)
	if m == nil {
		return nil
	}
	m.SessionID = redactStructuralString(m.SessionID)
	if m.IsExtension() {
		// Retain the hop for turn recovery, but only admissions and queued inputs
		// need the invoking session and the delivery fence.
		m.InvocationSessionID = ""
		m.AfterTurnOnly = false
	}
	m.WorkspaceID = redactStructuralString(m.WorkspaceID)
	m.AgentName = redactDisplayString(m.AgentName)
	m.TitleAtSend = redactDisplayString(m.TitleAtSend)
	m.ReplyWatchID = redactStructuralString(m.ReplyWatchID)
	m.InReplyTo = redactStructuralString(m.InReplyTo)
	m.Provenance = redactStructuralString(m.Provenance)
	return m
}

// DisplayEventContent keeps the recovery hop in the ledger only. Project just
// the input origin so unknown fields and exact JSON numbers survive public reads.
func DisplayEventContent(event store.SessionEvent) string {
	if event.Type != acp.EventTypeUserMessage && event.Type != acp.EventTypeSyntheticReentry {
		return event.Content
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(event.Content), &fields); err != nil || len(fields["origin"]) == 0 {
		return event.Content
	}
	var origin acp.PromptOriginMeta
	if err := json.Unmarshal(fields["origin"], &origin); err != nil || !origin.IsExtension() {
		return event.Content
	}
	display, err := json.Marshal(redactPromptOrigin(&origin).DisplayOrigin())
	if err != nil {
		return jsonNullLiteral
	}
	fields["origin"] = display
	content, err := json.Marshal(fields)
	if err != nil {
		return jsonNullLiteral
	}
	return string(content)
}

// DisplayToolEvent holds one decode of a stored tool event for its identifier and display content.
type DisplayToolEvent struct {
	event   store.SessionEvent
	decoded *decodedStoredEvent
}

// NewDisplayToolEvent decodes a stored tool event.
func NewDisplayToolEvent(event store.SessionEvent) DisplayToolEvent {
	return DisplayToolEvent{event: event, decoded: decodeStoredEvent(event)}
}

// ToolCallID returns the decoded tool call identifier, if any.
func (e DisplayToolEvent) ToolCallID() string {
	return strings.TrimSpace(e.decoded.parsed.ToolCallID)
}

// Content adds display facts to a copy of the envelope. Raw streams never call it.
func (e DisplayToolEvent) Content(parts []UIMessagePart) string {
	event, decoded := e.event, e.decoded
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(event.Content), &fields) != nil || fields == nil {
		return event.Content
	}
	var part UIMessagePart
	for _, candidate := range parts {
		if candidate.ToolCallID != "" && candidate.ToolCallID == decoded.parsed.ToolCallID {
			part = candidate
			break
		}
	}
	if part.ToolCallID == "" {
		part.mergeStoredTool(decoded)
	}
	id := part.ToolIdentity()
	// A call announcement does not claim a later result.
	if event.Type == acp.EventTypeToolCall {
		id.Outcome = decoded.agent.ToolIdentity().Outcome
	}
	display, err := json.Marshal(struct {
		toolmeta.ToolIdentity
		Presentation *ToolPresentationPart `json:"tool_presentation,omitempty"`
	}{id, part.ToolPresentation})
	if err != nil {
		return event.Content
	}
	var additions map[string]json.RawMessage
	if json.Unmarshal(display, &additions) != nil {
		return event.Content
	}
	for key, value := range additions {
		if key == "tool_kind" && len(fields[key]) != 0 {
			continue
		}
		fields[key] = value
	}
	content, err := json.Marshal(fields)
	if err != nil {
		return event.Content
	}
	return string(content)
}
