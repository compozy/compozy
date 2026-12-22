package acp

import "encoding/json"

var emptyAgentEventPayload agentEventPayload

// currentPayload returns the optional facts for a read. A setter that would store the present value
// uses it to keep the shared payload, because most events carry few of these facts.
func (e *AgentEvent) currentPayload() *agentEventPayload {
	if e.payload == nil {
		return &emptyAgentEventPayload
	}
	return e.payload
}

// WithProviderToolMetadata preserves provider attribution independently of tool display names.
func (e AgentEvent) WithProviderToolMetadata(parentToolCallID, providerToolName, status string) AgentEvent {
	if current := e.currentPayload(); parentToolCallID == current.parentToolCallID &&
		providerToolName == current.providerToolName && status == current.toolStatus {
		return e
	}
	payload := e.clonePayload()
	payload.parentToolCallID = parentToolCallID
	payload.providerToolName = providerToolName
	payload.toolStatus = status
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// ParentToolCallID identifies the provider tool whose subagent produced this event.
func (e AgentEvent) ParentToolCallID() string {
	if e.payload == nil {
		return ""
	}
	return e.payload.parentToolCallID
}

// ProviderToolName returns the provider's tool identity, independent of its title.
func (e AgentEvent) ProviderToolName() string {
	if e.payload == nil {
		return ""
	}
	return e.payload.providerToolName
}

// ToolStatus returns the provider's observed tool lifecycle status.
func (e AgentEvent) ToolStatus() string {
	if e.payload == nil {
		return ""
	}
	return e.payload.toolStatus
}

// WithProviderToolAsync marks a tool result as the provider's receipt for work
// it launched in the background, not that work's outcome.
func (e AgentEvent) WithProviderToolAsync() AgentEvent {
	payload := e.clonePayload()
	payload.providerToolAsync = true
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// ProviderToolAsync reports whether the provider launched the tool's work in the background.
func (e AgentEvent) ProviderToolAsync() bool {
	return e.payload != nil && e.payload.providerToolAsync
}

// WithSubagentCard carries the subagent card (`data-compozy-subagent` payload)
// the transcript projection derives from this event's persisted form, for live
// surfaces that only see the decoded event (the prompt stream).
func (e AgentEvent) WithSubagentCard(card json.RawMessage) AgentEvent {
	payload := e.clonePayload()
	payload.subagentCard = CloneRawMessage(card)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// SubagentCard returns the projected subagent card, when the event has one.
func (e AgentEvent) SubagentCard() json.RawMessage {
	if e.payload == nil {
		return nil
	}
	return CloneRawMessage(e.payload.subagentCard)
}

func (e AgentEvent) WithSessionMessageCard(card json.RawMessage) AgentEvent {
	payload := e.clonePayload()
	payload.sessionMessageCard = CloneRawMessage(card)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

func (e AgentEvent) SessionMessageCard() json.RawMessage {
	if e.payload == nil {
		return nil
	}
	return CloneRawMessage(e.payload.sessionMessageCard)
}

func (e AgentEvent) WithPermissionAttribution(providerToolCallID, originalDenialActor string) AgentEvent {
	if providerToolCallID == "" && originalDenialActor == "" {
		return e
	}
	payload := e.clonePayload()
	payload.providerToolCallID, payload.originalDenialActor = providerToolCallID, originalDenialActor
	e.payload = payload
	return e
}

func (e AgentEvent) ProviderToolCallID() string {
	if e.payload == nil {
		return ""
	}
	return e.payload.providerToolCallID
}

func (e AgentEvent) OriginalDenialActor() string {
	if e.payload == nil {
		return ""
	}
	return e.payload.originalDenialActor
}
