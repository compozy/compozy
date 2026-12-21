package transcript

import (
	"encoding/json"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
)

// UIMessageText returns the concatenated visible text parts for one UI message.
func UIMessageText(message UIMessage) string {
	parts := make([]string, 0, len(message.Parts))
	for _, part := range message.Parts {
		if part.Type != uiPartText {
			continue
		}
		if strings.TrimSpace(part.Text) == "" {
			continue
		}
		parts = append(parts, part.Text)
	}
	return strings.Join(parts, "\n")
}

// JoinUIMessageText joins visible text parts across all messages with newlines.
func JoinUIMessageText(messages []UIMessage) string {
	parts := make([]string, 0, len(messages))
	for _, message := range messages {
		if text := strings.TrimSpace(UIMessageText(message)); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

type storedCanonicalEventPayload struct {
	canonicalEventPayload
	LegacyToolCallID json.RawMessage `json:"toolCallId"`
}

func decodeStoredCanonicalPayload(raw []byte) (canonicalEventPayload, bool, error) {
	var stored storedCanonicalEventPayload
	err := json.Unmarshal(raw, &stored)
	if err == nil || stored.Schema == CanonicalSchema {
		return stored.canonicalEventPayload, len(stored.LegacyToolCallID) > 0, err
	}
	payload, err := decodeAgentEventPayload(raw)
	return payload, false, err
}

func decodeStoredEvent(storedEvent store.SessionEvent) *decodedStoredEvent {
	return decodeStoredEventWith(storedEvent, nil)
}

// decodeStoredEventWith lets a caller drop canonical fields that it does not read, because
// redaction of large tool payloads dominates the decode. A nil prepare keeps every field.
func decodeStoredEventWith(
	storedEvent store.SessionEvent, prepare func(*canonicalEventPayload),
) *decodedStoredEvent {
	if storedEvent.Type == store.SessionReplySentEvent {
		return decodeSentReply(storedEvent)
	}
	if storedEvent.Type == store.ComponentBlockEvent {
		return decodeComponentEvent(storedEvent)
	}
	trimmed := strings.TrimSpace(storedEvent.Content)
	if trimmed != "" {
		if payload, hasLegacyToolCallID, err := decodeStoredCanonicalPayload([]byte(trimmed)); err == nil {
			if prepare != nil {
				prepare(&payload)
			}
			agent := agentEventFromCanonicalPayload(&payload)
			if payload.Schema == CanonicalSchema &&
				payload.Type != events.TranscriptMarkerCreated &&
				payload.Type != events.TranscriptMarkerRedacted &&
				(payload.ToolCallID != "" || !hasLegacyToolCallID) {
				parsed := parsedEventFromCanonicalPayload(storedEvent, &payload, agent)
				decoded := &decodedStoredEvent{
					stored: storedEvent,
					parsed: parsed,
					agent:  agent,
				}
				fillDecodedAgentDefaults(decoded, storedEvent)
				return decoded
			}
			decoded := &decodedStoredEvent{
				stored: storedEvent,
				parsed: parseEvent(storedEvent),
				agent:  agent,
			}
			fillDecodedAgentDefaults(decoded, storedEvent)
			return decoded
		}
	}

	parsed := parseEvent(storedEvent)
	decoded := &decodedStoredEvent{
		stored: storedEvent,
		parsed: parsed,
	}
	if trimmed == "" {
		decoded.agent = acp.AgentEvent{}
	} else {
		decoded.agent = fallbackAgentEvent(parsed, storedEvent)
	}
	fillDecodedAgentDefaults(decoded, storedEvent)
	decoded.agent = RedactAgentEvent(decoded.agent)
	return decoded
}

func parsedEventFromCanonicalPayload(
	storedEvent store.SessionEvent,
	payload *canonicalEventPayload,
	redactedAgent acp.AgentEvent,
) event {
	parsed := event{
		ID:                 strings.TrimSpace(storedEvent.ID),
		TurnID:             strings.TrimSpace(storedEvent.TurnID),
		Type:               firstNonEmpty(payload.Type, strings.TrimSpace(storedEvent.Type)),
		Timestamp:          storedEvent.Timestamp.UTC(),
		Text:               redactedAgent.Text,
		Attachments:        redactedAgent.Attachments(),
		BrowserAnnotations: redactedAgent.BrowserAnnotations(),
		StopReason:         redactedAgent.StopReason,
		Error:              redactDisplayString(payload.Error),
		Runtime:            redactedAgent.Runtime,
		ToolCallID:         redactStructuralString(payload.ToolCallID),
		ToolName:           redactStructuralString(firstNonEmpty(payload.ToolName, payload.Title)),
		ToolInput:          redactedAgent.ToolInput(),
	}
	if payload.AuthoredText != "" {
		parsed.Text = redactDisplayString(payload.AuthoredText)
	}
	if redactedAgent.Failure != nil && !redactedAgent.Failure.IsZero() {
		parsed.Failure = redactedAgent.Failure
	}
	if payload.ToolResult != nil {
		parsed.ToolResult = redactTranscriptToolResult(payload.ToolResult)
	}
	parsed.ToolError = payload.ToolError || strings.TrimSpace(payload.Error) != ""
	if parsed.ToolResult != nil && strings.TrimSpace(parsed.ToolResult.Error) != "" {
		parsed.ToolError = true
	}
	return parsed
}

func fillDecodedAgentDefaults(decoded *decodedStoredEvent, storedEvent store.SessionEvent) {
	if strings.TrimSpace(decoded.agent.Type) == "" {
		decoded.agent.Type = decoded.parsed.Type
	}
	if strings.TrimSpace(decoded.agent.SessionID) == "" {
		decoded.agent.SessionID = strings.TrimSpace(storedEvent.SessionID)
	}
	if strings.TrimSpace(decoded.agent.TurnID) == "" {
		decoded.agent.TurnID = firstNonEmpty(
			strings.TrimSpace(decoded.parsed.TurnID),
			strings.TrimSpace(storedEvent.TurnID),
		)
	}
	if decoded.agent.Timestamp.IsZero() && !storedEvent.Timestamp.IsZero() {
		decoded.agent.Timestamp = storedEvent.Timestamp.UTC()
	}
	if strings.TrimSpace(decoded.agent.Text) == "" {
		decoded.agent.Text = decoded.parsed.Text
	}
	if strings.TrimSpace(decoded.agent.ToolCallID) == "" {
		decoded.agent.ToolCallID = decoded.parsed.ToolCallID
	}
	if strings.TrimSpace(decoded.agent.Title) == "" {
		decoded.agent.Title = decoded.parsed.ToolName
	}
	if strings.TrimSpace(decoded.agent.Error) == "" && decoded.parsed.ToolResult != nil {
		decoded.agent.Error = firstNonEmpty(decoded.parsed.ToolResult.Error, decoded.parsed.Text)
	}
	if decoded.agent.Usage != nil {
		decoded.agent.Usage.Sequence = storedEvent.Sequence
	}
}

func fallbackAgentEvent(parsed event, storedEvent store.SessionEvent) acp.AgentEvent {
	event := acp.AgentEvent{
		Type:       parsed.Type,
		SessionID:  strings.TrimSpace(storedEvent.SessionID),
		TurnID:     firstNonEmpty(strings.TrimSpace(parsed.TurnID), strings.TrimSpace(storedEvent.TurnID)),
		Timestamp:  storedEvent.Timestamp.UTC(),
		Text:       parsed.Text,
		Title:      parsed.ToolName,
		ToolCallID: parsed.ToolCallID,
	}

	content := strings.TrimSpace(storedEvent.Content)
	if content == "" {
		return event
	}
	if json.Valid([]byte(content)) {
		event.Raw = acp.CloneRawMessage(json.RawMessage(content))

		var payload map[string]any
		if err := json.Unmarshal([]byte(content), &payload); err == nil {
			event = event.WithRequestID(firstNonEmpty(
				nestedString(payload, "request_id"),
				nestedString(payload, "requestId"),
			))
			event.Action = nestedString(payload, "action")
			event.Resource = nestedString(payload, "resource")
			event.Decision = nestedString(payload, "decision")
			event.Error = firstNonEmpty(nestedString(payload, "error"), event.Error)
			event.StopReason = nestedString(payload, "stop_reason")
			event.PromptStopReason = acp.PromptStopReason(nestedString(payload, "prompt_stop_reason"))
		}
	}

	return event
}

func (d *decodedStoredEvent) dataPayload() json.RawMessage {
	if d == nil {
		return nil
	}
	payload := UIAgentEventPayloadFromEvent(d.agent)
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil
	}
	return json.RawMessage(encoded)
}

// AssignedToolEvent decodes upgrade events with the same legacy ID and update rules as the projector.
// The event carries routing and permission facts only. It omits the tool output and the raw payload.
func AssignedToolEvent(stored store.SessionEvent) (acp.AgentEvent, bool) {
	decoded := decodeStoredEventWith(stored, func(payload *canonicalEventPayload) {
		payload.Text, payload.AuthoredText = "", ""
		payload.ToolResult, payload.Raw = nil, nil
	})
	return decoded.agent, decoded.parsed.Type == acp.EventTypeToolCall && followsToolRoute(decoded)
}
