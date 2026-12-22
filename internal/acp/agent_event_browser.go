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

// WithBrowserToolResult retains only the page fields the live transcript can display.
func (e AgentEvent) WithBrowserToolResult(rawOutput []byte, content, stdout string) AgentEvent {
	id := e.ToolIdentity()
	// Presentation titles can suggest a tool name but cannot establish a hosted tool identity.
	if e.Type != EventTypeToolResult || id.Strength != 4 || id.MCPServer != toolmeta.HostedServerName ||
		!strings.HasPrefix(id.CanonicalToolID, "compozy__browser_") {
		return e
	}
	rawOutput = bytes.TrimSpace(rawOutput)
	if len(rawOutput) != 0 && rawOutput[0] == '"' {
		var text string
		if json.Unmarshal(rawOutput, &text) == nil {
			rawOutput = []byte(text)
		}
	}
	data := browserPromptResult(rawOutput)
	for _, text := range []string{content, stdout} {
		if len(data) == 0 && strings.HasPrefix(strings.TrimSpace(text), "{") {
			data = browserPromptResult([]byte(text))
		}
	}
	payload := e.clonePayload()
	payload.browserToolResult = data
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

func (e AgentEvent) BrowserToolResult() []byte {
	return CloneRawMessage(e.currentPayload().browserToolResult)
}

func browserPromptResult(raw []byte) []byte {
	var output browserPromptOutput
	if len(raw) == 0 || json.Unmarshal(raw, &output) != nil {
		return nil
	}
	output.browserPromptPage.filter()
	output.BrowserArtifact.filter()
	if output.TabID == "" && output.BrowserArtifact.TabID == "" {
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
