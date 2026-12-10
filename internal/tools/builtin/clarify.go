package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const clarifyInputSchema = `{
	"type":"object",
	"required":["question"],
	"properties":{
		"question":{"type":"string","minLength":1},
		"choices":{
			"type":"array",
			"maxItems":8,
			"uniqueItems":true,
			"items":{"type":"string","minLength":1}
		},
		"multiple":{"type":"boolean","default":false}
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
		"fallback":{"type":"boolean"}
	},
	"additionalProperties":false
}`

func clarifyDescriptors() []toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDClarify,
		"clarify",
		"Clarify",
		"Ask the user one bounded question and wait for the answer or configured timeout.",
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
