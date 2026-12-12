package transcript

import "github.com/compozy/compozy/internal/acp"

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
