package acp

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/redact"
)

// The SDK discards malformed optional patches in session_info_update.
// These fields also gate turn completion here. Null and omitted fields remain valid.
type sessionInfoFields struct {
	Title     *string                    `json:"title"`
	UpdatedAt *string                    `json:"updatedAt"`
	Meta      map[string]json.RawMessage `json:"_meta"`
}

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
	if kind == sessionUpdateSessionInfo {
		// Validate before a handoff can use the thread status, including on replay.
		var fields sessionInfoFields
		if err := json.Unmarshal(raw.Update, &fields); err != nil {
			return fmt.Errorf("acp: decode session notification: %w", err)
		}
	}
	update := &boundSessionUpdate{params: params, raw: raw, kind: kind}
	if replay != nil {
		// Process exit can retire a handoff before its sink detaches.
		state := persistentSessionUpdate(kind)
		p.promptMu.RLock()
		sink := replay.sink
		live := p.asyncResume == replay && sink != nil && p.activePrompt == sink && (!state || replay.failure == nil)
		p.promptMu.RUnlock()
		if live {
			return p.handleBoundSessionUpdate(sink, update)
		}
		if state {
			return p.handleBoundSessionUpdate(nil, update)
		}
		return nil
	}
	return p.routeBoundSessionUpdate(p.captureSessionTarget(update), update)
}

// Keep the decoded notification only during this dispatch. The bounded handoff
// retains the wire bytes alone and decodes them again for event delivery.
type boundSessionUpdate struct {
	params  json.RawMessage
	raw     wireSessionNotification
	kind    string
	decoded *acpsdk.SessionNotification
}

// Decode the common text shapes directly. The SDK handles all other shapes.
func (u *boundSessionUpdate) plainText() *acpsdk.SessionNotification {
	if u.kind != sessionUpdateAgentMessage && u.kind != sessionUpdateAgentThought {
		return nil
	}
	var wire struct {
		Meta      acpsdk.Meta       `json:"_meta"`
		SessionID *acpsdk.SessionId `json:"sessionId"`
		Update    struct {
			Meta      acpsdk.Meta       `json:"_meta"`
			Kind      string            `json:"sessionUpdate"`
			MessageID *acpsdk.MessageId `json:"messageId"`
			Content   struct {
				Meta acpsdk.Meta `json:"_meta"`
				Type string      `json:"type"`
				Text *string     `json:"text"`
			} `json:"content"`
		} `json:"update"`
	}
	// Preserve metadata as raw JSON at all three levels. Unknown members,
	// annotations, ambiguous keys and mixed content retain the SDK path.
	if err := jsonv2.Unmarshal(u.params, &wire, jsonv2.RejectUnknownMembers(true)); err != nil ||
		wire.Update.Content.Type != textContentType || wire.Update.Kind != u.kind || wire.Update.Content.Text == nil ||
		wire.SessionID == nil || *wire.SessionID != u.raw.SessionID {
		return nil
	}
	result := &acpsdk.SessionNotification{SessionId: *wire.SessionID, Meta: wire.Meta}
	block := acpsdk.ContentBlock{Text: &acpsdk.ContentBlockText{
		Type: textContentType, Text: *wire.Update.Content.Text, Meta: wire.Update.Content.Meta,
	}}
	if u.kind == sessionUpdateAgentMessage {
		result.Update.AgentMessageChunk = &acpsdk.SessionUpdateAgentMessageChunk{
			SessionUpdate: u.kind, Content: block, MessageId: wire.Update.MessageID, Meta: wire.Update.Meta,
		}
	} else {
		result.Update.AgentThoughtChunk = &acpsdk.SessionUpdateAgentThoughtChunk{
			SessionUpdate: u.kind, Content: block, MessageId: wire.Update.MessageID, Meta: wire.Update.Meta,
		}
	}
	return result
}

func (u *boundSessionUpdate) decode() (*acpsdk.SessionNotification, error) {
	if u.decoded == nil {
		u.decoded = u.plainText()
	}
	if u.decoded == nil {
		var notification acpsdk.SessionNotification
		if err := json.Unmarshal(u.params, &notification); err != nil {
			return nil, fmt.Errorf("acp: decode session notification: %w", err)
		}
		u.decoded = &notification
	}
	return u.decoded, nil
}

// Control responses and approval requests can arrive before a resumed turn
// attaches. Observe their inputs once, on receipt. Replay owns only the event.
func (p *AgentProcess) observeBoundSessionState(update *boundSessionUpdate) error {
	switch update.kind {
	case sessionUpdateConfigOption, sessionUpdateCurrentMode, EventTypeToolCall, sessionUpdateToolCallUpdate:
		notification, err := update.decode()
		if err != nil {
			return err
		}
		switch update.kind {
		case sessionUpdateConfigOption:
			if config := notification.Update.ConfigOptionUpdate; config != nil {
				p.setConfigOptions(sessionConfigOptionsFromSDK(config.ConfigOptions))
			}
		case sessionUpdateCurrentMode:
			return p.applySessionModeUpdate(*notification)
		default:
			p.observeHostedToolCall(notification.Update)
		}
	}
	return nil
}

func persistentSessionUpdate(kind string) bool {
	return kind == EventTypeAvailableCommands || kind == sessionUpdateCurrentMode || kind == sessionUpdateConfigOption
}

// Assign one place in arrival order to each state update or entire resume batch.
// No callback or channel wait runs under promptMu.
type sessionStateOrder struct {
	before <-chan struct{}
	done   chan struct{}
}

func (p *AgentProcess) orderSessionStateLocked() sessionStateOrder {
	order := sessionStateOrder{before: p.sessionStateTail, done: make(chan struct{})}
	p.sessionStateTail = order.done
	return order
}

func (o sessionStateOrder) wait() {
	if o.before != nil {
		<-o.before
	}
}

func (p *AgentProcess) handleBoundSessionUpdate(active *activePromptState, update *boundSessionUpdate) error {
	raw, kind := update.raw, update.kind
	if sessionContentUpdate(kind) && active == nil {
		p.dropIdleSessionUpdate(kind)
		return nil
	}
	if kind == sessionUpdateUserMessage {
		return nil
	}

	if kind == sessionUpdateTokenUsage {
		return p.handleModelUsage(active, update)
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

	notification, err := update.decode()
	if err != nil {
		return err
	}
	// Only a validated Codex status can complete an adapter-started turn on ACP v1.
	if kind == sessionUpdateSessionInfo {
		p.observeCodexThreadStatus(active, raw.Update)
	}
	event, err := p.translateSessionUpdate(*notification, raw.Update, active)
	if err != nil {
		return err
	}
	if sessionStateUpdate(kind) {
		return p.emitSessionStateEvent(active, kind, event)
	}
	p.observeToolContent(event)
	event = p.markToolEventPrechecked(event)
	p.observeRepeatedCall(event)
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
	case sessionUpdateTokenUsage, sessionUpdateUserMessage,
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

func (p *AgentProcess) applySessionModeUpdate(notification acpsdk.SessionNotification) error {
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
	return nil
}
