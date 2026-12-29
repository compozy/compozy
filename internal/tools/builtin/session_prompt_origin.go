package builtin

import (
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
)

// The union has no top-level "type": each closed branch is an object, and compact result views
// reject an open top-level object.
const sessionPromptOriginSchema = `{"oneOf":[` + sessionSenderOriginSchema +
	`,` + componentSenderOriginSchema + `,` + extensionSenderOriginSchema + `,` + operatorSenderOriginSchema + `]}`

const extensionSenderOriginSchema = `{
 "type":"object",
 "required":["kind","provenance"],
 "properties":{
  "kind":{"type":"string","enum":["` + acp.PromptOriginKindExtension + `"]},
  "provenance":{"type":"string","pattern":"` + acp.ExtensionPromptProvenancePattern + `"}
 },
 "additionalProperties":false
}`

const operatorSenderOriginSchema = `{
 "type":"object",
 "required":["kind","session_id","workspace_id","hop"],
 "properties":{
  "kind":{"type":"string","enum":["` + acp.PromptOriginKindOperator + `"]},
  "session_id":{"type":"string","maxLength":0},
  "workspace_id":{"type":"string","maxLength":0},
  "hop":{"type":"integer","minimum":0,"maximum":0}
 },
 "additionalProperties":false
}`

const sessionSenderOriginSchema = `{
 "type":"object",
 "required":["kind","session_id","workspace_id","hop"],
 "properties":{
 "kind":{"type":"string","enum":["` + acp.PromptOriginKindSession + `"]},
 "session_id":{"type":"string"},"workspace_id":{"type":"string"},
 "agent_name":{"type":"string"},"title_at_send":{"type":"string"},
 "hop":{"type":"integer","minimum":1,"maximum":64},
 "notify_on_complete":{"type":"boolean"},"reply_watch_id":{"type":"string"},
 "in_reply_to":{"type":"string"}
 },"additionalProperties":false
}`

const componentSenderOriginSchema = `{
 "type":"object",
 "required":["kind","provenance"],
 "properties":{
  "kind":{"type":"string","enum":["` + acp.PromptOriginKindComponent + `"]},
  "provenance":{"type":"string","pattern":"` + contract.ComponentPromptProvenancePattern + `"},
  "title_at_send":{"type":"string"}
 },
 "additionalProperties":false
}`
