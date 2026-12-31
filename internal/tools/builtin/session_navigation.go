package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func sessionSearchDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(toolspkg.ToolIDSessionSearch, "session_search", "Session Search",
		"Search the retained messages of one session. match=literal finds the text as typed; match=words finds "+
			"messages that have every word. Bounded results report truncation. "+
			"Use compozy__session_search_all to search every session.",
		sessionSearchInputSchema, toolspkg.RiskRead, true, false, false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions}, []string{sessionsSessionsKey, descriptorKeywordSearch},
		[]string{"session search", "find in conversation"})
	descriptor.OutputSchema = json.RawMessage(sessionSearchOutputSchema)
	return descriptor
}

func sessionOutlineDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(toolspkg.ToolIDSessionOutline, "session_outline", "Session Outline",
		"Read retained operator messages with sender when known, sequence, turn, timestamp and reply preview.",
		sessionIDInputSchema, toolspkg.RiskRead, true, false, false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions}, []string{sessionsSessionsKey, "outline"},
		[]string{"session outline", "message trail"})
	descriptor.OutputSchema = json.RawMessage(sessionOutlineOutputSchema)
	return descriptor
}

const sessionSearchInputSchema = `{
 "type":"object","required":["session_id","q"],
 "properties":{
  "workspace":{"type":"string"},"session_id":{"type":"string"},
  "q":{"type":"string","minLength":1,"maxLength":4096},
  "match":{"type":"string","enum":["literal","words"],"default":"literal"},
  "limit":{"type":"integer","minimum":0,"maximum":1000,"default":200}
 },"additionalProperties":false
}`

const navigationOriginSchema = `{"type":"object","required":["kind"],"additionalProperties":false,
    "properties":{"kind":{"type":"string","enum":["session","extension","operator","component"]},
     "session_id":{"type":"string"},"agent_name":{"type":"string"},
     "title_at_send":{"type":"string"},"provenance":{"type":"string"}}}`

const sessionSearchOutputSchema = `{
 "type":"object","required":["matches","truncated"],
 "properties":{
  "matches":{"type":"array","items":{
   "type":"object","required":["sequence","turn_id","role","snippet"],
   "properties":{"sequence":{"type":"integer"},"turn_id":{"type":"string"},
    "role":{"type":"string"},"snippet":{"type":"string"},
    "origin":` + navigationOriginSchema + `,
    "part_index":{"type":"integer","minimum":0},"field":{"type":"string"},
    "segments":{"type":"array","items":{"type":"object","required":["text"],"additionalProperties":false,
     "properties":{"text":{"type":"string"},"hit":{"type":"boolean"}}}}},"additionalProperties":false
  }},"truncated":{"type":"boolean"}
 },"additionalProperties":false
}`

const sessionOutlineOutputSchema = `{
 "type":"object","required":["entries"],
 "properties":{"entries":{"type":"array","items":{
  "type":"object","required":["sequence","turn_id","preview","reply_preview","at"],
  "properties":{"sequence":{"type":"integer"},"turn_id":{"type":"string"},
   "preview":{"type":"string"},"reply_preview":{"type":"string"},
   "origin":` + navigationOriginSchema + `,
   "at":{"type":"string","format":"date-time"}},"additionalProperties":false
 }}},"additionalProperties":false
}`
