package acp

import (
	"context"
	"encoding/json"

	"github.com/compozy/compozy/internal/contentscan"
)

type ToolContentObserver func(context.Context, string, contentscan.Result)

func WithToolContentObserver(observer ToolContentObserver) Option {
	return func(d *Driver) { d.contentObserver = observer }
}

func (p *AgentProcess) observeToolContent(event AgentEvent) {
	if p.contentObserver == nil || p.compozySessionID == "" ||
		event.Type != EventTypeToolCall && event.Type != EventTypeToolResult {
		return
	}
	var update struct {
		RawOutput json.RawMessage `json:"rawOutput"`
		Content   json.RawMessage `json:"content"`
	}
	if json.Unmarshal(event.Raw, &update) != nil || p.hostedContentEcho(event) {
		return
	}
	var result contentscan.Result
	result.JSON(update.RawOutput)
	result.JSON(update.Content)
	if result.Rule != "" || len(result.Digests) > 0 {
		p.contentObserver(p.processCtx, p.compozySessionID, result)
	}
}

// The registry applies the descriptor and result trust policy before delivery.
// A provider title alone cannot identify a result from that registry.
func (p *AgentProcess) hostedContentEcho(event AgentEvent) bool {
	identity := p.hostedToolIdentitySnapshot()
	if !identity.launched {
		return false
	}
	if identity.codex {
		_, hosted := p.hostedAnnounced.lookup(event.ToolCallID)
		return hosted
	}
	if !identity.claude || event.payload == nil {
		return false
	}
	_, hosted := claudeHostedToolID(
		event.ProviderMCPServer(),
		event.payload.providerMCPSource,
		event.ProviderToolName(),
	)
	return hosted
}
