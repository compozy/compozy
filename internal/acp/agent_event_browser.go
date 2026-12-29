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

// BrowserPromptPage contains the display fields of a browser action.
type BrowserPromptPage struct {
	TabID          string `json:"tab_id,omitempty"`
	Title          string `json:"title,omitempty"`
	URL            string `json:"url,omitempty"`
	ArtifactID     string `json:"artifact_id,omitempty"`
	BrowserProfile string `json:"browser_profile,omitempty"`
	Ephemeral      *bool  `json:"ephemeral,omitzero"`
}

type browserPromptOutput struct {
	BrowserPromptPage
	BrowserArtifact BrowserPromptPage `json:"browser_artifact,omitzero"`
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
				BrowserPromptPage: browserPageFields(v),
				BrowserArtifact:   browserPageFields(v["browser_artifact"]),
			}
			if output.TabID != "" || output.BrowserArtifact.TabID != "" {
				return output, true
			}
		}
		keys := [...]string{
			"structuredContent", "structured", "raw_output", "rawOutput", "result", contentField, textContentType,
		}
		for _, key := range keys {
			if output, ok := findBrowserPromptOutput(v[key], depth-1); ok {
				return output, true
			}
		}
	}
	return browserPromptOutput{}, false
}

func browserPageFields(value any) BrowserPromptPage {
	var record map[string]any
	switch v := value.(type) {
	case map[string]any:
		record = v
	case string:
		if json.Unmarshal([]byte(v), &record) != nil {
			return BrowserPromptPage{}
		}
	}
	field := func(key string) string {
		if text, ok := record[key].(string); ok {
			return text
		}
		return ""
	}
	page := BrowserPromptPage{
		TabID: field("tab_id"), Title: field("title"), URL: field("url"),
		ArtifactID: field("artifact_id"), BrowserProfile: field("browser_profile"),
	}
	if ephemeral, ok := record["ephemeral"].(bool); ok {
		page.Ephemeral = &ephemeral
	}
	page.filter()
	return page
}

func (p *BrowserPromptPage) filter() {
	p.TabID = diagnostics.RedactExact(actor.RedactClaimTokens(p.TabID))
	if !browserTabID.MatchString(p.TabID) {
		*p = BrowserPromptPage{}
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

// BrowserResultPage reads the same provider fields for a stored result and a live event.
func BrowserResultPage(raw, input map[string]any) (BrowserPromptPage, bool) {
	output, ok := findBrowserPromptOutput(raw, browserResultSearchDepth+1)
	if !ok {
		output, ok = findBrowserPromptOutput(raw["stdout"], browserResultSearchDepth)
	}
	page := output.BrowserPromptPage
	if output.BrowserArtifact.TabID != "" {
		page = output.BrowserArtifact
	}
	if !ok {
		tabID, valid := input["tab_id"].(string)
		if !valid || !browserTabID.MatchString(tabID) {
			return BrowserPromptPage{}, false
		}
		page.TabID = tabID
	}
	if strings.TrimSpace(page.URL) == "" {
		page.URL = stringMapValue(input, "url")
	}
	if private, valid := input["ephemeral"].(bool); (valid && private) || page.BrowserProfile == "incognito" {
		ephemeral := true
		page.Ephemeral = &ephemeral
	}
	page.URL = strings.TrimSpace(page.URL)
	page.Title = strings.TrimSpace(page.Title)
	lower := strings.ToLower(page.Title)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		page.Title = ""
	}
	return page, true
}
