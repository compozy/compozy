package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func sessionTraceDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(toolspkg.ToolIDSessionTrace, "session_trace", "Session Trace",
		"Read the turns and tool calls of a session with times and states, without tool input or output. "+
			"Use before for older calls and after for changed calls.",
		sessionTraceInputSchema, toolspkg.RiskRead, true, false, false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions}, []string{sessionsSessionsKey, "trace"},
		[]string{"session trace", "tool call times"})
	descriptor.OutputSchema = json.RawMessage(sessionTraceOutputSchema)
	return descriptor
}

const sessionTraceInputSchema = `{
 "type":"object","required":["session_id"],
 "properties":{
  "workspace":{"type":"string"},"session_id":{"type":"string"},
  "limit":{"type":"integer","minimum":1,"maximum":1000,"default":200},
  "before":{"type":"string","description":"next_before of the last page. Do not use it with after."},
  "after":{"type":"string","description":"next_after of the last answer. Do not use it with before."},
  "since":{"type":"string","format":"date-time"},
  "until":{"type":"string","format":"date-time"}
 },"additionalProperties":false
}`

const sessionTraceOutputSchema = `{
 "type":"object","required":["session_id","turns","has_more"],
 "properties":{
  "session_id":{"type":"string"},
  "turns":{"type":"array","items":{
   "type":"object","required":["turn_id","sequence","changed_sequence","started_at","calls"],
   "properties":{
    "turn_id":{"type":"string"},"sequence":{"type":"integer"},"changed_sequence":{"type":"integer"},
    "started_at":{"type":"string","format":"date-time"},"ended_at":{"type":"string","format":"date-time"},
    "end_reason":{"type":"string"},"tokens":{"type":"integer"},
    "calls":{"type":"array","items":{
     "type":"object","required":["id","sequence","changed_sequence","tool","kind","status","started_at"],
     "properties":{
      "id":{"type":"string"},"sequence":{"type":"integer"},"changed_sequence":{"type":"integer"},
      "tool":{"type":"string"},"kind":{"type":"string"},"target":{"type":"string"},
      "status":{"type":"string","enum":["running","done","failed","stopped","background","unknown"]},
      "started_at":{"type":"string","format":"date-time"},"ended_at":{"type":"string","format":"date-time"},
      "error":{"type":"string"}},"additionalProperties":false
    }}},"additionalProperties":false
  }},
  "next_before":{"type":"string"},"next_after":{"type":"string"},
  "has_more":{"type":"boolean"},"reset":{"type":"boolean"}
 },"additionalProperties":false
}`
