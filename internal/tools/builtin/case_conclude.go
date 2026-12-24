package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

const caseConcludeDescription = "State what you concluded about your own task when that task belongs to a case. " +
	"kind is no_action, spec_recommended, rejected (you refuse the task) or withdraw (take back what you stated " +
	"for this attempt). Only the operator can state resolved. Your reply stays as it is. " +
	"signal_keys is needed only when your task has several signals. Experimental."

const caseConcludeSchema = `{"type":"object","required":["kind"],"properties":{` +
	`"kind":{"type":"string","description":"no_action, spec_recommended, rejected or withdraw"},` +
	`"note":{"type":"string","maxLength":500},` +
	`"signal_keys":{"type":"array","items":{"type":"string","minLength":1},"maxItems":100}},` +
	`"additionalProperties":false}`

func caseConcludeDescriptors() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{nativeDescriptor(
		toolspkg.ToolIDCaseConclude,
		"case_conclude",
		"Conclude Case Task",
		caseConcludeDescription,
		caseConcludeSchema,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDAuthoredContext},
		[]string{"case"},
		[]string{"state case result", "refuse task", "no action needed"},
	)}
}
