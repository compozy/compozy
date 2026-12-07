package acp

import (
	"encoding/json"
	"fmt"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/redact"
)

func (p *AgentProcess) handleSessionUpdate(params json.RawMessage) error {
	p.sessionStateMu.Lock()
	defer p.sessionStateMu.Unlock()
	return p.handleSessionUpdateLocked(params)
}

func (p *AgentProcess) handleSessionUpdateLocked(params json.RawMessage) error {
	var raw wireSessionNotification
	if err := json.Unmarshal(params, &raw); err != nil {
		return fmt.Errorf("acp: decode session/update notification: %w", err)
	}
	var envelope wireSessionUpdateEnvelope
	if err := json.Unmarshal(raw.Update, &envelope); err != nil {
		return fmt.Errorf("acp: decode session/update envelope: %w", err)
	}
	if retained, err := p.retainUnboundSessionState(params, raw.SessionID, envelope.SessionUpdate); retained {
		return err
	}
	switch p.routeSessionUpdate(raw.SessionID) {
	case sessionUpdateRouteFork:
		p.captureForkSessionUpdate(params, raw.SessionID, envelope.SessionUpdate)
		return nil
	case sessionUpdateRouteForeign:
		p.dropForeignSessionTraffic(raw.SessionID, envelope.SessionUpdate)
		return nil
	case sessionUpdateRouteBound:
	}
	if sessionContentUpdate(envelope.SessionUpdate) && p.currentPrompt() == nil {
		p.observeIdleHostedToolCall(params, envelope.SessionUpdate)
		p.dropIdleSessionUpdate(envelope.SessionUpdate)
		return nil
	}
	if envelope.SessionUpdate == "user_message_chunk" {
		return nil
	}

	if envelope.SessionUpdate == "usage_update" {
		var update wireUsageUpdate
		if err := json.Unmarshal(raw.Update, &update); err != nil {
			return fmt.Errorf("acp: decode usage_update: %w", err)
		}
		usage := p.validatedUsage(tokenUsageFromUsageUpdate(p.activeTurnID(), update))
		if !usage.IsZero() {
			merged := p.mergePromptUsage(usage)
			return p.emitSessionStateEvent(AgentEvent{
				Type:      EventTypeUsage,
				SessionID: string(raw.SessionID),
				TurnID:    merged.TurnID,
				Timestamp: usage.Timestamp,
				Usage:     &merged,
				Raw:       redact.ClaimTokensJSON(raw.Update),
			})
		}
		return nil
	}

	if envelope.SessionUpdate == "compaction_update" || envelope.SessionUpdate == "compaction_summary_chunk" {
		return p.handleCompactionUpdate(raw, envelope.SessionUpdate)
	}
	if !knownSessionUpdate(envelope.SessionUpdate) {
		p.emitUnknownSessionUpdate(raw, envelope.SessionUpdate)
		return nil
	}

	var notification acpsdk.SessionNotification
	if err := json.Unmarshal(params, &notification); err != nil {
		return fmt.Errorf("acp: decode session notification: %w", err)
	}
	if notification.Update.ConfigOptionUpdate != nil {
		p.setConfigOptions(sessionConfigOptionsFromSDK(notification.Update.ConfigOptionUpdate.ConfigOptions))
	}
	if notification.Update.CurrentModeUpdate != nil {
		mode := string(notification.Update.CurrentModeUpdate.CurrentModeId)
		if p.executionPolicy == ExecutionPolicyTriage &&
			triageReadOnlyMode(p.permissionModeProvider(), []string{mode}) == "" {
			err := fmt.Errorf("%w: provider changed triage mode to %q", ErrTriageUnsupported, mode)
			p.promptMu.Lock()
			p.triagePolicyErr = err
			active := p.activePrompt
			p.promptMu.Unlock()
			if active != nil {
				active.failIngest(err)
			}
			return err
		}
		p.setConfigOptionCurrent(sessionConfigModeKey, mode)
	}
	p.observeHostedToolCall(notification.Update)
	event, err := p.translateSessionUpdate(notification, raw.Update, p.activeTurnID())
	if err != nil {
		return err
	}
	if sessionStateUpdate(envelope.SessionUpdate) {
		return p.emitSessionStateEvent(event)
	}
	event = p.markToolEventPrechecked(event)
	if !p.emitPromptEvent(event) {
		p.dropIdleSessionUpdate(envelope.SessionUpdate)
	}
	return nil
}

// captureForkSessionUpdate hands a clone-id notification to the open fork
// capture. It never touches the bound session's turn, stream, or config state.
func (p *AgentProcess) captureForkSessionUpdate(params json.RawMessage, id acpsdk.SessionId, kind string) {
	if !knownSessionUpdate(kind) {
		p.dropForeignSessionTraffic(id, kind)
		return
	}
	var notification acpsdk.SessionNotification
	if err := json.Unmarshal(params, &notification); err != nil {
		p.dropForeignSessionTraffic(id, kind)
		return
	}
	if !p.captureForkUpdate(notification) {
		p.dropForeignSessionTraffic(id, kind)
	}
}

func sessionContentUpdate(kind string) bool {
	switch kind {
	case "user_message_chunk", "agent_message_chunk", "agent_thought_chunk", "tool_call", "tool_call_update",
		"plan", "plan_update", "plan_removed":
		return true
	default:
		return false
	}
}

func sessionStateUpdate(kind string) bool {
	switch kind {
	case "available_commands_update", "current_mode_update", "config_option_update", "session_info_update", "usage_update":
		return true
	default:
		return false
	}
}

// Announcements bypass prompt queues to preserve receive order across turn boundaries.
func (p *AgentProcess) emitSessionStateEvent(event AgentEvent) error {
	if event.Type != EventTypeAvailableCommands || p.sessionStateHandler == nil {
		if p.emitPromptEvent(event) || p.sessionStateHandler == nil {
			return nil
		}
	}
	if p.processCtx != nil && p.processCtx.Err() != nil {
		return nil
	}
	event.TurnID = ""
	if event.Usage != nil {
		usage := *event.Usage
		usage.TurnID = ""
		event.Usage = &usage
	}
	return p.sessionStateHandler(event)
}

// observeIdleHostedToolCall keeps the hosted approval announcement of a tool call that
// arrives after its turn settled, because the approval request can still follow it.
func (p *AgentProcess) observeIdleHostedToolCall(params json.RawMessage, kind string) {
	if kind != "tool_call" && kind != "tool_call_update" {
		return
	}
	var notification acpsdk.SessionNotification
	if err := json.Unmarshal(params, &notification); err != nil {
		return
	}
	p.observeHostedToolCall(notification.Update)
}

func (p *AgentProcess) dropIdleSessionUpdate(kind string) {
	dropped := p.idleUpdatesDropped.Add(1)
	p.usageLogger().Debug("acp: dropped session update without an active prompt",
		"session_update", redact.ClaimTokens(kind), "provider", p.providerName, "dropped_total", dropped)
}

func (p *AgentProcess) retainUnboundSessionState(
	params json.RawMessage, id acpsdk.SessionId, kind string,
) (bool, error) {
	if p.sessionStateHandler == nil || !sessionStateUpdate(kind) || p.boundSessionRoute() != "" {
		return false, nil
	}
	if p.sessionStateRejected {
		p.dropForeignSessionTraffic(id, kind)
		return true, nil
	}
	if len(p.pendingSessionState) >= 128 || len(params) > defaultIngestMaxBytes-p.pendingSessionStateBytes {
		return true, ErrIngestSaturated
	}
	p.pendingSessionState = append(p.pendingSessionState, CloneRawMessage(params))
	p.pendingSessionStateBytes += len(params)
	return true, nil
}
