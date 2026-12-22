package acp

import (
	"bytes"
	"encoding/json/v2"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/toolmeta"
)

var (
	browserTabID      = regexp.MustCompile(`^brw_[0-9a-z]+$`)
	browserArtifactID = regexp.MustCompile(`^bart_[0-9A-Za-z]+$`)
)

type browserPromptPage struct {
	TabID          string `json:"tab_id,omitempty"`
	Title          string `json:"title,omitempty"`
	URL            string `json:"url,omitempty"`
	ArtifactID     string `json:"artifact_id,omitempty"`
	BrowserProfile string `json:"browser_profile,omitempty"`
	Ephemeral      *bool  `json:"ephemeral,omitzero"`
}

type browserPromptOutput struct {
	browserPromptPage
	BrowserArtifact browserPromptPage `json:"browser_artifact,omitzero"`
}

func hostedBrowserTool(id toolmeta.ToolIdentity) bool {
	// Rank 4 comes from a registry name or provider metadata. A presentation title ranks at most 2.
	return id.Strength == 4 && id.MCPServer == toolmeta.HostedServerName &&
		strings.HasPrefix(id.CanonicalToolID, "compozy__browser_")
}

// WithBrowserToolResult keeps only display fields. Codex can send the call ID without the tool name.
func (e AgentEvent) WithBrowserToolResult(rawOutput []byte, content, stdout string) AgentEvent {
	id := e.ToolIdentity()
	anonymous := id.CanonicalToolID == "" && strings.TrimSpace(e.ToolCallID) != "" &&
		e.ToolName() == "" && e.ProviderToolName() == "" && e.Title == ""
	if e.Type != EventTypeToolResult || !anonymous && !hostedBrowserTool(id) {
		return e
	}
	data := browserPromptResult(rawOutput)
	for _, text := range []string{content, stdout} {
		if len(data) == 0 && strings.Contains(text, "tab_id") {
			data = browserPromptResult([]byte(text))
		}
	}
	if len(data) == 0 {
		return e
	}
	payload := e.clonePayload()
	payload.browserToolResult = data
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// BrowserToolResult requires the identity that the prompt encoder merged for this call ID.
func (e AgentEvent) BrowserToolResult(call toolmeta.ToolIdentity) []byte {
	if !hostedBrowserTool(call) {
		return nil
	}
	return CloneRawMessage(e.currentPayload().browserToolResult)
}

const browserResultSearchDepth = 6

func browserPromptResult(raw []byte) []byte {
	var value any
	if !bytes.Contains(raw, []byte("tab_id")) || json.Unmarshal(raw, &value) != nil {
		return nil
	}
	output, ok := findBrowserPromptOutput(value, browserResultSearchDepth)
	if !ok {
		return nil
	}
	data, err := json.Marshal(struct {
		RawOutput browserPromptOutput `json:"raw_output"`
	}{RawOutput: output})
	if err != nil {
		return nil
	}
	return data
}

// Search only provider envelopes. Prefer structured MCP data over its text copy.
func findBrowserPromptOutput(value any, depth int) (browserPromptOutput, bool) {
	if depth == 0 {
		return browserPromptOutput{}, false
	}
	switch v := value.(type) {
	case string:
		text := strings.TrimSpace(v)
		var decoded any
		if (strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[")) &&
			json.Unmarshal([]byte(text), &decoded) == nil {
			return findBrowserPromptOutput(decoded, depth-1)
		}
	case []any:
		for _, item := range v {
			if output, ok := findBrowserPromptOutput(item, depth-1); ok {
				return output, true
			}
		}
	case map[string]any:
		if v["tab_id"] != nil || v["browser_artifact"] != nil {
			output := browserPromptOutput{
				browserPromptPage: browserPageFields(v),
				BrowserArtifact:   browserPageFields(v["browser_artifact"]),
			}
			if output.TabID != "" || output.BrowserArtifact.TabID != "" {
				return output, true
			}
		}
		keys := [...]string{"structuredContent", "structured", "raw_output", "rawOutput", "result", "content", "text"}
		for _, key := range keys {
			if output, ok := findBrowserPromptOutput(v[key], depth-1); ok {
				return output, true
			}
		}
	}
	return browserPromptOutput{}, false
}

func browserPageFields(value any) browserPromptPage {
	record, _ := value.(map[string]any)
	if text, ok := value.(string); ok && json.Unmarshal([]byte(text), &record) != nil {
		return browserPromptPage{}
	}
	var page browserPromptPage
	page.TabID, _ = record["tab_id"].(string)
	page.Title, _ = record["title"].(string)
	page.URL, _ = record["url"].(string)
	page.ArtifactID, _ = record["artifact_id"].(string)
	page.BrowserProfile, _ = record["browser_profile"].(string)
	if ephemeral, ok := record["ephemeral"].(bool); ok {
		page.Ephemeral = &ephemeral
	}
	page.filter()
	return page
}

func (p *browserPromptPage) filter() {
	p.TabID = diagnostics.RedactExact(actor.RedactClaimTokens(p.TabID))
	if !browserTabID.MatchString(p.TabID) {
		*p = browserPromptPage{}
		return
	}
	p.ArtifactID = diagnostics.RedactExact(actor.RedactClaimTokens(p.ArtifactID))
	if !browserArtifactID.MatchString(p.ArtifactID) {
		p.ArtifactID = ""
	}
	p.Title = diagnostics.Redact(actor.RedactClaimTokens(p.Title))
	p.URL = diagnostics.Redact(actor.RedactClaimTokens(p.URL))
	p.BrowserProfile = diagnostics.Redact(actor.RedactClaimTokens(p.BrowserProfile))
}
