package acp

import (
	"encoding/json"
	"fmt"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/redact"
)

func (p *AgentProcess) handleSessionUpdate(params json.RawMessage) error {
	return p.routeSessionNotification(params, nil)
}

func (p *AgentProcess) routeSessionNotification(params json.RawMessage, replay *asyncResumeHandoff) error {
	var raw wireSessionNotification
	if err := json.Unmarshal(params, &raw); err != nil {
		return fmt.Errorf("acp: decode session/update notification: %w", err)
	}
	var envelope wireSessionUpdateEnvelope
	if err := json.Unmarshal(raw.Update, &envelope); err != nil {
		return fmt.Errorf("acp: decode session/update envelope: %w", err)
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
	kind := envelope.SessionUpdate
	if replay != nil {
		// A failed predecessor has no sink. Preserve only session state.
		if replay.sink == nil && sessionContentUpdate(kind) {
			return nil
		}
		return p.handleBoundSessionUpdate(replay.sink, params, raw, kind)
	}
	// Capture the sink with the handoff. If it detaches during decode,
	// this update must not use a replacement turn.
	p.promptMu.RLock()
	active, pending := p.activePrompt, p.asyncResume
	p.promptMu.RUnlock()
	if pending != nil {
		if staged, err := p.stageAsyncResume(pending, params, raw.Update, kind); err != nil || staged {
			return err
		}
	}
	return p.handleBoundSessionUpdate(active, params, raw, kind)
}

func (p *AgentProcess) handleBoundSessionUpdate(
	active *activePromptState, params json.RawMessage, raw wireSessionNotification, kind string,
) error {
	if sessionContentUpdate(kind) && active == nil {
		p.observeIdleHostedToolCall(params, kind)
		p.dropIdleSessionUpdate(kind)
		return nil
	}
	if kind == sessionUpdateUserMessage {
		return nil
	}

	if kind == sessionUpdateUsage {
		return p.handleSessionUsageUpdate(active, raw, kind)
	}

	if kind == "compaction_update" || kind == "compaction_summary_chunk" {
		return p.handleCompactionUpdate(active, raw, kind)
	}
	if !knownSessionUpdate(kind) {
		p.emitUnknownSessionUpdate(active, raw, kind)
		return nil
	}

	var notification acpsdk.SessionNotification
	if err := json.Unmarshal(params, &notification); err != nil {
		return fmt.Errorf("acp: decode session notification: %w", err)
	}
	// Feed the codex thread idle report to an adapter-started external turn so
	// it can synthesize its missing terminal Done on ACP v1 (#2170). This runs
	// only after the typed notification decode succeeds: an update whose SDK
	// fields are invalid (e.g. a numeric title) must not mark the boundary idle
	// and settle a turn the SDK rejects (#2220 review).
	if kind == sessionUpdateSessionInfo {
		p.observeCodexThreadStatus(active, raw.Update)
	}
	if notification.Update.ConfigOptionUpdate != nil {
		p.setConfigOptions(sessionConfigOptionsFromSDK(notification.Update.ConfigOptionUpdate.ConfigOptions))
	}
	if err := p.applySessionModeUpdate(active, notification); err != nil {
		return err
	}

	p.observeHostedToolCall(notification.Update)
	event, err := p.translateSessionUpdate(notification, raw.Update, active)
	if err != nil {
		return err
	}
	if sessionStateUpdate(kind) {
		return p.emitSessionStateEvent(active, kind, event)
	}
	event = p.markToolEventPrechecked(event)
	if !p.emitToPrompt(active, event) {
		p.dropIdleSessionUpdate(kind)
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
	case sessionUpdateUserMessage,
		sessionUpdateAgentMessage,
		sessionUpdateAgentThought,
		EventTypeToolCall,
		sessionUpdateToolCallUpdate,
		EventTypePlan,
		"plan_update",
		"plan_removed":
		return true
	default:
		return false
	}
}

func sessionStateUpdate(kind string) bool {
	switch kind {
	case EventTypeAvailableCommands,
		sessionUpdateCurrentMode,
		sessionUpdateConfigOption,
		sessionUpdateSessionInfo,
		sessionUpdateUsage:
		return true
	default:
		return false
	}
}

func (p *AgentProcess) emitSessionStateEvent(active *activePromptState, kind string, event AgentEvent) error {
	if event.Type == EventTypeAvailableCommands {
		p.storeAdvertisedCommands(acpsdk.SessionId(event.SessionID), event.AvailableCommandSet().Values())
	}
	if p.emitToPrompt(active, event) {
		return nil
	}
	if event.Type == EventTypeAvailableCommands && p.boundSessionRoute() == acpsdk.SessionId(event.SessionID) {
		if handler := p.sessionStateHandler.Load(); handler != nil {
			(*handler)(p)
		}
		return nil
	}
	p.dropIdleSessionUpdate(kind)
	return nil
}

// observeIdleHostedToolCall keeps the hosted approval announcement of a tool call that
// arrives after its turn settled, because the approval request can still follow it.
func (p *AgentProcess) observeIdleHostedToolCall(params json.RawMessage, kind string) {
	if kind != EventTypeToolCall && kind != sessionUpdateToolCallUpdate {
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

func (p *AgentProcess) handleSessionUsageUpdate(
	active *activePromptState,
	raw wireSessionNotification,
	kind string,
) error {
	var update wireUsageUpdate
	if err := json.Unmarshal(raw.Update, &update); err != nil {
		return fmt.Errorf("acp: decode usage_update: %w", err)
	}
	usage := p.validatedUsage(tokenUsageFromUsageUpdate(active.id(), update))
	if usage.IsZero() {
		return nil
	}
	merged := active.mergePromptUsage(usage)
	return p.emitSessionStateEvent(active, kind, AgentEvent{
		Type: EventTypeUsage, SessionID: string(raw.SessionID), TurnID: merged.TurnID,
		Timestamp: usage.Timestamp, Usage: &merged, Raw: redact.ClaimTokensJSON(raw.Update),
	})
}

func (p *AgentProcess) applySessionModeUpdate(
	active *activePromptState,
	notification acpsdk.SessionNotification,
) error {
	if notification.Update.CurrentModeUpdate != nil {
		mode := string(notification.Update.CurrentModeUpdate.CurrentModeId)
		if p.executionPolicy == ExecutionPolicyTriage &&
			triageReadOnlyMode(p.permissionModeProvider(), []string{mode}) == "" {
			err := fmt.Errorf("%w: provider changed triage mode to %q", ErrTriageUnsupported, mode)
			p.promptMu.Lock()
			p.triagePolicyErr = err
			p.promptMu.Unlock()
			if active != nil {
				active.failIngest(err)
			}
			return err
		}
		p.setConfigOptionCurrent(sessionConfigModeKey, mode)
	}
	return nil
}
