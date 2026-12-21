package acp

import (
	"strings"
	"testing"
	"unicode/utf8"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/redact"
)

func startupUpdate(text string) acpsdk.SessionUpdate {
	return acpsdk.SessionUpdate{ToolCall: &acpsdk.SessionUpdateToolCall{
		ToolCallId: "mcp_startup.heygen.58826eac-75e8-4af2-8777-37f874448945",
		Title:      "mcp__heygen__startup",
		Kind:       acpsdk.ToolKindOther,
		Status:     acpsdk.ToolCallStatusFailed,
		Content:    []acpsdk.ToolCallContent{acpsdk.ToolContent(acpsdk.TextBlock(text))},
	}}
}

func TestConsumeCodexStartupReport(t *testing.T) {
	t.Parallel()
	t.Run("Should consume the decoded server failure before the first prompt", func(t *testing.T) {
		t.Parallel()
		p := newProvenance(t, "heygen")
		update := startupUpdate("[codex-acp forwarded startup error] MCP server failed to start")
		update.ToolCall.ToolCallId = "mcp_startup.h%65ygen.58826eac-75e8-4af2-8777-37f874448945"
		if !p.ConsumeCodexStartupReport(1, "codex", update) {
			t.Fatal("synthetic call reached the transcript")
		}
		e := nextHostedEvent(t, p, HostedStartupReport, 1)
		if e.ServerName != "heygen" || e.Skipped || e.Reason != "MCP server failed to start" ||
			p.MarkPromptDispatched(1) != 2 {
			t.Fatalf("unexpected report %#v", e)
		}
	})
	t.Run("Should retain ordinary startup tools and malformed probes as tool events", func(t *testing.T) {
		t.Parallel()
		p := newProvenance(t, "heygen")
		update := startupUpdate("failed")
		if p.ConsumeCodexStartupReport(1, "claude", update) ||
			p.ConsumeCodexStartupReport(1, "codex", acpsdk.SessionUpdate{}) {
			t.Fatal("accepted a foreign update")
		}
		for _, change := range []func(*acpsdk.SessionUpdateToolCall){
			func(c *acpsdk.SessionUpdateToolCall) { c.ToolCallId = "call_123" },
			func(c *acpsdk.SessionUpdateToolCall) { c.Title = "mcp__other__startup" },
			func(c *acpsdk.SessionUpdateToolCall) { c.Title = "mcp__heygen__other" },
			func(c *acpsdk.SessionUpdateToolCall) { c.ToolCallId = "mcp_startup.heygen.invalid" },
			func(c *acpsdk.SessionUpdateToolCall) {
				c.ToolCallId = "mcp_startup.%ZZ.58826eac-75e8-4af2-8777-37f874448945"
			},
			func(c *acpsdk.SessionUpdateToolCall) { c.Kind = acpsdk.ToolKindExecute },
			func(c *acpsdk.SessionUpdateToolCall) { c.Status = acpsdk.ToolCallStatusCompleted },
		} {
			u := startupUpdate("failed")
			change(u.ToolCall)
			if p.ConsumeCodexStartupReport(1, "codex", u) {
				t.Errorf("consumed ordinary event %#v", u.ToolCall)
			}
		}
		if p.MarkPromptDispatched(1) != 1 {
			t.Fatal("ordinary event changed provenance")
		}
	})
	t.Run("Should drop superseded reports and bound redacted reasons on a UTF-8 boundary", func(t *testing.T) {
		t.Parallel()
		p := newProvenance(t, "heygen")
		if !p.ConsumeCodexStartupReport(0, "codex", startupUpdate("stale")) {
			t.Fatal("stale synthetic call became a tool row")
		}
		const secret = "test_very_private_token_123456789"
		text := "[codex-acp] Bearer " + secret + " " + strings.Repeat("界 ", 512)
		if !p.ConsumeCodexStartupReport(1, "codex", startupUpdate(text)) {
			t.Fatal("missing report")
		}
		e := nextHostedEvent(t, p, HostedStartupReport, 1)
		if !utf8.ValidString(e.Reason) || len(e.Reason) > 512 || len(e.Reason) < 509 ||
			strings.Contains(e.Reason, secret) || !strings.Contains(e.Reason, redact.Marker) {
			t.Fatal("reason exceeded the byte limit, broke UTF-8 or exposed a credential")
		}
	})
	t.Run("Should keep a Codex configuration conflict final after a list and delivery", func(t *testing.T) {
		t.Parallel()
		p := newProvenance(t, "heygen")
		update := startupUpdate("[codex-acp] MCP server was not started, because the " +
			"Codex config already defines an MCP server with this name.")
		if !p.ConsumeCodexStartupReport(1, "codex", update) {
			t.Fatal("missing skip report")
		}
		if e := nextHostedEvent(t, p, HostedStartupReport, 1); !e.Skipped || strings.HasPrefix(e.Reason, "[codex-acp") {
			t.Fatalf("skip report = %#v", e)
		}
		r := testListReceipt("heygen")
		acknowledgeList(t, p, r)
		if _, err := p.MarkDelivered(r); err != nil {
			t.Fatal(err)
		}
		if p.Attribute(codexListCall("heygen"), nil).Hosted || p.MarkStartupReport(1, "heygen", false, "later") != 0 {
			t.Fatal("later evidence overwrote a skip")
		}
		nextHostedEvent(t, p, HostedListRequested, 2)
		if e := nextHostedEvent(t, p, HostedDelivered, 3); !e.Skipped {
			t.Fatal("delivery restored a skipped source")
		}
	})
}
