package acp

import (
	"encoding/json"
	"strings"
)

// codexThreadStatusType extracts the codex app-server thread status type
// ("idle", "active", "systemError", ...) from a session_info_update update
// payload. The shape is produced by codex-acp's
// createCodexSessionInfoUpdate({ threadStatus }) on every protocol version.
func codexThreadStatusType(rawUpdate json.RawMessage) string {
	var envelope struct {
		Meta *struct {
			Codex *struct {
				ThreadStatus *struct {
					Type string `json:"type"`
				} `json:"threadStatus"`
			} `json:"codex"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(rawUpdate, &envelope); err != nil || envelope.Meta == nil ||
		envelope.Meta.Codex == nil || envelope.Meta.Codex.ThreadStatus == nil {
		return ""
	}
	return strings.TrimSpace(envelope.Meta.Codex.ThreadStatus.Type)
}

// observeCodexThreadStatus feeds a codex thread status update to the active
// external-turn boundary, if any. Ordinary prompt turns have no boundary and
// ignore it; their termination already comes from the prompt RPC response.
func (p *AgentProcess) observeCodexThreadStatus(rawUpdate json.RawMessage) {
	if codexThreadStatusType(rawUpdate) != "idle" {
		return
	}
	p.promptMu.RLock()
	active := p.activePrompt
	p.promptMu.RUnlock()
	if active != nil {
		if boundary := active.externalBoundary.Load(); boundary != nil {
			boundary.signalIdle()
		}
	}
}
