package transcript

import (
	"encoding/json"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

func redactPromptOrigin(meta *acp.PromptOriginMeta) *acp.PromptOriginMeta {
	m := acp.ClonePromptOriginMeta(meta)
	if m == nil {
		return nil
	}
	m.SessionID = redactStructuralString(m.SessionID)
	if m.IsExtension() {
		// Retain the hop for turn recovery, but only admissions and queued inputs
		// need the invoking session and the delivery fence.
		m.InvocationSessionID = ""
		m.AfterTurnOnly = false
	}
	m.WorkspaceID = redactStructuralString(m.WorkspaceID)
	m.AgentName = redactDisplayString(m.AgentName)
	m.TitleAtSend = redactDisplayString(m.TitleAtSend)
	m.ReplyWatchID = redactStructuralString(m.ReplyWatchID)
	m.InReplyTo = redactStructuralString(m.InReplyTo)
	m.Provenance = redactStructuralString(m.Provenance)
	return m
}

// DisplayEventContent keeps the recovery hop in the ledger only. Project just
// the input origin so unknown fields and exact JSON numbers survive public reads.
func DisplayEventContent(event store.SessionEvent) string {
	if event.Type != acp.EventTypeUserMessage && event.Type != acp.EventTypeSyntheticReentry {
		return event.Content
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(event.Content), &fields); err != nil || len(fields["origin"]) == 0 {
		return event.Content
	}
	var origin acp.PromptOriginMeta
	if err := json.Unmarshal(fields["origin"], &origin); err != nil || !origin.IsExtension() {
		return event.Content
	}
	display, err := json.Marshal(redactPromptOrigin(&origin).DisplayOrigin())
	if err != nil {
		return "null"
	}
	fields["origin"] = display
	content, err := json.Marshal(fields)
	if err != nil {
		return "null"
	}
	return string(content)
}
