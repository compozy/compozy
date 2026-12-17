package acp

import "github.com/compozy/compozy/internal/redact"

const (
	sessionUpdateAgentMessage   = "agent_message_chunk"
	sessionUpdateAgentThought   = "agent_thought_chunk"
	sessionUpdateToolCallUpdate = "tool_call_update"
	sessionUpdateUserMessage    = "user_message_chunk"
	sessionUpdateCurrentMode    = "current_mode_update"
	sessionUpdateUsage          = "usage_update"
	sessionUpdateSessionInfo    = "session_info_update"
)

func knownSessionUpdate(kind string) bool {
	switch kind {
	case sessionUpdateUserMessage, sessionUpdateAgentMessage, sessionUpdateAgentThought,
		EventTypeToolCall, sessionUpdateToolCallUpdate, EventTypePlan, "plan_update", "plan_removed",
		EventTypeAvailableCommands, sessionUpdateCurrentMode, sessionUpdateConfigOption,
		sessionUpdateSessionInfo, sessionUpdateUsage:
		return true
	default:
		return false
	}
}

func (p *AgentProcess) emitUnknownSessionUpdate(raw wireSessionNotification, kind string) {
	p.compactionMu.Lock()
	if p.unknownUpdates == nil {
		p.unknownUpdates = make(map[string]struct{})
	}
	_, seen := p.unknownUpdates[kind]
	p.unknownUpdates[kind] = struct{}{}
	p.compactionMu.Unlock()
	if !seen && p.logger != nil {
		p.logger.Warn(
			"acp.session_update.unknown",
			"session_id",
			raw.SessionID,
			"session_update",
			redact.ClaimTokens(kind),
		)
	}
	p.emitRawSystemUpdate(raw, kind)
}

func (p *AgentProcess) emitRawSystemUpdate(raw wireSessionNotification, kind string) {
	p.emitPromptEvent(AgentEvent{
		Type: EventTypeSystem, SessionID: string(raw.SessionID), TurnID: p.activeTurnID(),
		Timestamp: timeNowUTC(), Title: redact.ClaimTokens(kind), Raw: redact.ClaimTokensJSON(raw.Update),
	})
}
