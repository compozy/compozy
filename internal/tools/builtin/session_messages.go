package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func sessionMessagesDescriptor() toolspkg.Descriptor {
	d := nativeDescriptor(toolspkg.ToolIDSessionMessages, "session_messages", "Session Messages",
		"List deliveries to sessions on this computer without message text. "+
			"Use since for an RFC 3339 time within seven days. The default is one hour ago. "+
			"Use next_cursor as cursor for the next page. A hidden sender has no identity fields.",
		`{"type":"object","properties":{
 "workspace":{"type":"string"},"scope":{"type":"string","enum":["all"]},
 "since":{"type":"string","format":"date-time"},"limit":{"type":"integer","minimum":1,"maximum":500,"default":100},
 "cursor":{"type":"string"}},"additionalProperties":false}`,
		toolspkg.RiskRead, true, false, false, []toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, "messages"}, []string{"delivery receipts", "received messages"})
	d.OutputSchema = json.RawMessage(`{"type":"object","required":["messages","next_cursor"],"properties":{
 "next_cursor":{"type":"string"},"messages":{"type":"array","items":{
 "type":"object","required":["id","kind","created_at","from","to"],"properties":{
 "id":{"type":"string","pattern":"^rcpt_[0-9a-f]{32}$"},"kind":{"type":"string","enum":["message","answer","file"]},
 "created_at":{"type":"string","format":"date-time"},
 "from":{"type":"object","properties":{"hidden":{"type":"boolean"},"kind":{"type":"string"},
 "computer_id":{"type":"string"},"computer_name":{"type":"string"},"session_id":{"type":"string"},
 "workspace_id":{"type":"string"},"title":{"type":"string"},"agent_name":{"type":"string"}},` +
		`"additionalProperties":false},
 "to":{"type":"object","required":["session_id","workspace_id"],"properties":{
 "session_id":{"type":"string"},"workspace_id":{"type":"string"}},"additionalProperties":false}
 },"additionalProperties":false}}},"additionalProperties":false}`)
	return d
}
