package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const clarifyItemFields = `
 "question":{"type":"string","minLength":1,"description":"A short question shown as the title."},
 "description":{"type":"string","description":"Why this decision matters or what the answer changes."},
 "choices":{"type":"array","maxItems":8,"uniqueItems":true,"items":{"type":"string","minLength":1}},
 "choices_only":{"type":"boolean","description":"Only accept a listed choice."},
 "recommended":{"type":"integer","minimum":0,"maximum":7,
   "description":"Zero-based suggested choice. Never preselects an answer."},
 "choice_descriptions":{"type":"array","maxItems":8,"items":{"type":"string"},
   "description":"One detail per choice, in the same order."},
 "multiple":{"type":"boolean","default":false,
   "description":"Accept a set of choices instead of a single one."}
`

const clarifyInputSchema = `{
 "type":"object",
 "not":{"anyOf":[
  {"not":{"anyOf":[{"required":["question"]},{"required":["questions"]}]}},
  {"required":["questions"],"anyOf":[{"required":["question"]},{"required":["description"]},{"required":["choices"]},
   {"required":["recommended"]},{"required":["choices_only"]},{"required":["choice_descriptions"]},
   {"required":["multiple"]}]}
 ]},
 "properties":{
  "mode":{"type":"string","enum":["blocking","nonblocking"],
   "description":"Use blocking (default) when you need the answer before continuing. ` +
	`Use nonblocking only when you have independent work to do."},
  "questions":{"type":"array","minItems":1,"maxItems":20,
   "items":{"type":"object","required":["question"],"properties":{` + clarifyItemFields + `},
   "additionalProperties":false}},
  ` + clarifyItemFields + `
 },
 "additionalProperties":false
}`

const clarifyOutputSchema = `{
 "type":"object",
 "required":["choice","choice_indices","text","fallback"],
 "properties":{
  "choice":{"type":["integer","null"],"minimum":0},
  "choice_indices":{"type":"array","items":{"type":"integer","minimum":0}},
  "text":{"type":"string"},
  "fallback":{"type":"boolean"},
  "canceled":{"type":"boolean"},
  "pending":{"type":"boolean"},
  "pending_request_id":{"type":"string"},
  "answers":{"type":"array","items":{"type":"object","required":["choice","choice_indices","text"],
   "properties":{"choice":{"type":["integer","null"],"minimum":0},
    "choice_indices":{"type":"array","items":{"type":"integer","minimum":0}},
    "text":{"type":"string"}},
   "additionalProperties":false}}
 },
 "additionalProperties":false
}`

func clarifyDescriptors() []toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDClarify,
		"clarify",
		"Clarify",
		"Ask up to 20 questions together. Only one request can be open per session. "+
			"Use blocking to pause until the user answers, cancels, "+
			"or the wait expires. Use nonblocking to continue independent work and receive answers later. "+
			"Answers are in question order. If canceled, do not repeat the request or assume an answer.",
		clarifyInputSchema,
		toolspkg.RiskRead,
		true,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDClarify},
		[]string{"clarify", "question", "human input"},
		[]string{"ask user", "choose option", "request clarification"},
	)
	descriptor.OutputSchema = json.RawMessage(clarifyOutputSchema)
	descriptor.RequiresInteraction = false
	return []toolspkg.Descriptor{descriptor}
}
