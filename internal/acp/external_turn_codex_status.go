package acp

import (
	"encoding/json"
	"strings"
)

const (
	codexThreadIdle   = "idle"
	codexThreadActive = "active"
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

// Remember idle on the current sink. A later active transition can belong
// to a new turn even before the old prompt RPC finishes draining.
func (p *AgentProcess) observeCodexThreadStatus(active *activePromptState, rawUpdate json.RawMessage) {
	status := codexThreadStatusType(rawUpdate)
	if status != codexThreadIdle && status != codexThreadActive {
		return
	}
	p.promptMu.Lock()
	if active != nil {
		active.codexIdle = status == codexThreadIdle
	}
	p.promptMu.Unlock()
	if active != nil && status == codexThreadIdle {
		if boundary := active.externalBoundary.Load(); boundary != nil {
			boundary.signalIdle()
		}
	}
}
