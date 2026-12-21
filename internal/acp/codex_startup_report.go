package acp

import (
	"net/url"
	"strings"
	"uuid"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	hostedCodexProvider = "codex"
	codexStartupSkip    = "Codex config already defines an MCP server with this name"
	hostedReasonLimit   = 512
)

// ConsumeCodexStartupReport suppresses synthetic calls even when the emitting launch has expired.
func (p *HostedProvenance) ConsumeCodexStartupReport(
	generation int64, provider string, update acpsdk.SessionUpdate,
) bool {
	if provider != hostedCodexProvider || update.ToolCall == nil {
		return false
	}
	server, ok := codexStartupServer(update.ToolCall)
	if !ok {
		return false
	}
	var text string
	for _, item := range update.ToolCall.Content {
		if item.Content != nil && item.Content.Content.Text != nil {
			text = item.Content.Content.Text.Text
			break
		}
	}
	p.MarkStartupReport(generation, server, strings.Contains(text, codexStartupSkip), text)
	return true
}

func codexStartupServer(call *acpsdk.SessionUpdateToolCall) (string, bool) {
	if call.Kind != acpsdk.ToolKindOther || call.Status != acpsdk.ToolCallStatusFailed {
		return "", false
	}
	rest, ok := strings.CutPrefix(string(call.ToolCallId), "mcp_startup.")
	if !ok {
		return "", false
	}
	encoded, id, ok := strings.CutLast(rest, ".")
	if !ok || encoded == "" {
		return "", false
	}
	if _, err := uuid.Parse(id); err != nil {
		return "", false
	}
	server, err := url.PathUnescape(encoded)
	if err != nil || call.Title != "mcp__"+server+"__startup" {
		return "", false
	}
	return server, true
}

func hostedStartupReason(text string) string {
	text = strings.TrimSpace(text)
	if prefix, rest, ok := strings.Cut(text, "]"); ok &&
		(prefix == "[codex-acp" || strings.HasPrefix(prefix, "[codex-acp ")) {
		text = rest
	}
	// Do not retain the unbounded input through a substring in the event queue.
	return strings.Clone(diagnostics.RedactAndBound(text, hostedReasonLimit))
}
