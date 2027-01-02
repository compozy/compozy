package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

const followUpTarget = `"agent":{"type":"string"},"workspace":{"type":"string"},"instance_id":{"type":"string"}`

const followUpFields = `"expects":{"type":"string","enum":["reply","approval","item"]},` +
	`"due_at":{"type":"string","format":"date-time"},"due_date_only":{"type":"boolean"},"timezone":{"type":"string"}`

const followUpListSchema = `{"type":"object","properties":{` + followUpTarget + `,"state":{"type":"string","enum":["open","snoozed","done","dismissed"]}},"additionalProperties":false}`

const followUpAddSchema = `{"type":"object","required":["title"],"properties":{` + followUpTarget + `,` + followUpFields + `,
"request_id":{"type":"string","minLength":1,"description":"Reuse this ID to retry the same follow-up."},
"title":{"type":"string"},"kind":{"type":"string","enum":["commitment","reply"]},` +
	`"owner":{"type":"string","enum":["person","agent","third_party"]},
"person":{"type":"string"},"subject":{"type":"string"},"source_tool":{"type":"string"},` +
	`"source_account":{"type":"string"},"source_ref":{"type":"string"}
},"additionalProperties":false}`

const followUpUpdateSchema = `{"type":"object","required":["follow_up_id"],"properties":{` + followUpTarget + `,` + followUpFields + `,
"follow_up_id":{"type":"string"},"state":{"type":"string","enum":["open","snoozed","done","dismissed"]},
"snoozed_until":{"type":"string","format":"date-time"},"clear_due":{"type":"boolean"},"evidence":{"type":"string"}
},"additionalProperties":false}`

func followUpDescriptors() []toolspkg.Descriptor {
	var result []toolspkg.Descriptor
	for _, op := range []struct {
		id                               toolspkg.ToolID
		name, title, description, schema string
	}{
		{
			toolspkg.ToolIDFollowUpList, "follow_up_list", "List follow-ups",
			"List commitments and expected replies for an agent instance.",
			followUpListSchema,
		},
		{
			toolspkg.ToolIDFollowUpAdd, "follow_up_add", "Add a follow-up",
			"Record a commitment or an expected reply. Include the source if available.",
			followUpAddSchema,
		},
		{
			toolspkg.ToolIDFollowUpUpdate, "follow_up_update", "Update a follow-up",
			"Change the expected answer or due date, snooze, or complete with evidence. " +
				"Only the operator can dismiss a follow-up, close an approval, or change its type.",
			followUpUpdateSchema,
		},
	} {
		read := op.id == toolspkg.ToolIDFollowUpList
		risk := toolspkg.RiskMutating
		if read {
			risk = toolspkg.RiskRead
		}
		result = append(
			result,
			nativeDescriptor(
				op.id,
				op.name,
				op.title,
				op.description,
				op.schema,
				risk,
				read,
				false,
				false,
				[]toolspkg.ToolsetID{
					toolspkg.ToolsetIDAuthoredContext,
				},
				[]string{descriptorKeywordAgents, descriptorKeywordInstances},
				[]string{"follow-up", op.name},
			),
		)
	}
	return result
}
