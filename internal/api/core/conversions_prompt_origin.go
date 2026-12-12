package core

import (
	"encoding/json"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/transcript"
)

func promptOriginPayload(origin *acp.PromptOriginMeta) *contract.PromptOriginMeta {
	event := transcript.RedactAgentEvent((acp.AgentEvent{}).WithPromptOrigin(origin))
	redacted := event.PromptOrigin().DisplayOrigin()
	if redacted == nil {
		return nil
	}
	return &contract.PromptOriginMeta{
		Kind: redacted.Kind, SessionID: redacted.SessionID, WorkspaceID: redacted.WorkspaceID,
		AgentName: redacted.AgentName, TitleAtSend: redacted.TitleAtSend, Hop: redacted.Hop,
		NotifyOnComplete: redacted.NotifyOnComplete, ReplyWatchID: redacted.ReplyWatchID,
		InReplyTo: redacted.InReplyTo, Provenance: redacted.Provenance,
	}
}

func sessionEventInputMetadata(content string) (*contract.PromptOriginMeta, string) {
	event, err := transcript.UnmarshalAgentEvent(content)
	if err != nil {
		return nil, ""
	}
	return promptOriginPayload(event.PromptOrigin()), event.Synthetic.InputKind()
}

func storedPromptOriginPayload(raw json.RawMessage) *contract.PromptOriginMeta {
	if len(raw) == 0 {
		return nil
	}
	var origin acp.PromptOriginMeta
	if err := json.Unmarshal(raw, &origin); err != nil {
		return nil
	}
	return promptOriginPayload(&origin)
}
