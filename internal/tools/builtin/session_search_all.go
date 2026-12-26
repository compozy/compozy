package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func sessionSearchAllDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(toolspkg.ToolIDSessionSearchAll, "session_search_all", "Session Search All",
		"Search the titles and the messages of every session of one project, also archived sessions. "+
			"Each row names one top-level session with its best match. With file: or cmd: and no other word, "+
			"targets has the sessions that used the file or ran the command. To read around a match, call "+
			"compozy__session_search with match=words, or compozy__session_history, for match.session_id. "+
			"When index.state is not ready, some messages can be missing.",
		sessionSearchAllInputSchema, toolspkg.RiskRead, true, false, false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions}, []string{sessionsSessionsKey, descriptorKeywordSearch},
		[]string{"search all sessions", "find past conversation"})
	descriptor.OutputSchema = json.RawMessage(sessionSearchAllOutputSchema)
	return descriptor
}

const sessionSearchAllInputSchema = `{
 "type":"object","required":["q"],
 "properties":{
  "q":{"type":"string","minLength":1,"maxLength":512,
   "description":"Words to find. Every word must match in one message or title. ` +
	`Supports \"exact phrase\", from:me, from:agent, project:, agent:, before:, after:, is:, file: and cmd:. ` +
	`A date is YYYY-MM-DD, or an age such as 7d or 2w."},
  "workspace":{"type":"string","description":"Project to search. Omit it to use the project of the calling session."},
  "archive":{"type":"string","enum":["include","only","exclude"],"default":"include"},
  "badge":{"type":"string","description":"Comma-separated session badges to match before the result limit."},
  "include_self":{"type":"boolean","default":false,"description":"Include the calling session."},
  "limit":{"type":"integer","minimum":1,"maximum":50,"default":10}
 },"additionalProperties":false
}`

const sessionSearchAllRowProperties = `"session_id":{"type":"string"},"title":{"type":"string"},
    "agent_name":{"type":"string"},"workspace_id":{"type":"string"},"archived":{"type":"boolean"},
    "match_count":{"type":"integer","minimum":0}`

const sessionSearchAllRowRequired = `"session_id","title","agent_name","workspace_id","archived","match_count"`

const sessionSearchAllMessageMatch = `"match":{"type":"object",
     "required":["session_id","sequence","author","at","snippet"],
     "additionalProperties":false,"properties":{"session_id":{"type":"string"},
      "session_title":{"type":"string"},"agent_name":{"type":"string"},"sequence":{"type":"integer"},
      "author":{"type":"string","enum":["operator","agent","session","automation"]},
      "sender_title":{"type":"string"},"at":{"type":"string","format":"date-time"},
      "snippet":{"type":"string"}}}`

const sessionSearchAllOutputSchema = `{
 "type":"object","required":["query","sessions","messages","targets","truncated","index"],
 "properties":{
  "query":{"type":"object","required":["terms","filters"],"additionalProperties":false,"properties":{
   "terms":{"type":"array","items":{"type":"object","required":["text"],"additionalProperties":false,
    "properties":{"text":{"type":"string"}}}},
   "filters":{"type":"array","items":{"type":"object","required":["key","value","status"],
    "additionalProperties":false,"properties":{"key":{"type":"string"},"value":{"type":"string"},
     "status":{"type":"string","enum":["applied","unknown_value","invalid_value"]}}}}}},
  "sessions":{"type":"array","items":{"type":"object","required":[` + sessionSearchAllRowRequired + `],
   "additionalProperties":false,"properties":{` + sessionSearchAllRowProperties + `,
    ` + sessionSearchAllMessageMatch + `}}},
  "messages":{"type":"array","items":{"type":"object","required":[` + sessionSearchAllRowRequired + `,"match"],
   "additionalProperties":false,"properties":{` + sessionSearchAllRowProperties + `,
    ` + sessionSearchAllMessageMatch + `}}},
  "targets":{"type":"array","items":{"type":"object","required":[` + sessionSearchAllRowRequired + `,"match"],
   "additionalProperties":false,"properties":{` + sessionSearchAllRowProperties + `,
    "match":{"type":"object","required":["session_id","kind","action","target","uses","sequence","at"],
     "additionalProperties":false,"properties":{"session_id":{"type":"string"},
      "session_title":{"type":"string"},"agent_name":{"type":"string"},
      "kind":{"type":"string","enum":["file","command"]},
      "action":{"type":"string","enum":["read","edit","write","delete","move","execute"]},
      "target":{"type":"string"},"uses":{"type":"integer","minimum":0},"sequence":{"type":"integer"},
      "at":{"type":"string","format":"date-time"}}}}}},
  "truncated":{"type":"object","required":["sessions","messages","targets"],"additionalProperties":false,
   "properties":{"sessions":{"type":"boolean"},"messages":{"type":"boolean"},"targets":{"type":"boolean"}}},
  "index":{"type":"object","required":["state","indexed_sessions","total_sessions"],"additionalProperties":false,
   "properties":{"state":{"type":"string","enum":["ready","building","degraded","unavailable"]},
    "indexed_sessions":{"type":"integer","minimum":0},"total_sessions":{"type":"integer","minimum":0}}}
 },"additionalProperties":false
}`
