package contract

import (
	"encoding/json"

	"github.com/compozy/compozy/internal/acp"
)

const ComponentPromptProvenancePattern = `^component:ext[.].+$`

type PromptOriginMeta struct {
	ComputerID       string `json:"computer_id,omitempty"`
	ComputerName     string `json:"computer_name,omitempty"`
	ProfileID        string `json:"profile_id,omitempty"`
	Provenance       string `json:"provenance,omitempty"`
	Kind             string `json:"kind"`
	SessionID        string `json:"session_id"`
	WorkspaceID      string `json:"workspace_id"`
	AgentName        string `json:"agent_name,omitempty"`
	TitleAtSend      string `json:"title_at_send,omitempty"`
	Hop              int    `json:"hop"`
	NotifyOnComplete bool   `json:"notify_on_complete,omitempty"`
	ReplyWatchID     string `json:"reply_watch_id,omitempty"`
	InReplyTo        string `json:"in_reply_to,omitempty"`
}

// MarshalJSON omits session-only fields for extension and component input.
func (m *PromptOriginMeta) MarshalJSON() ([]byte, error) {
	if m.Kind == acp.PromptOriginKindExtension {
		return json.Marshal(acp.PromptOriginMeta{Kind: m.Kind, Provenance: m.Provenance})
	}
	if m.Kind == acp.PromptOriginKindComponent {
		return json.Marshal(struct {
			Kind        string `json:"kind"`
			Provenance  string `json:"provenance"`
			TitleAtSend string `json:"title_at_send,omitempty"`
		}{Kind: m.Kind, Provenance: m.Provenance, TitleAtSend: m.TitleAtSend})
	}
	type sessionOrigin PromptOriginMeta
	return json.Marshal(sessionOrigin(*m))
}
