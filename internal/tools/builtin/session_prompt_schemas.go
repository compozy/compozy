package builtin

const sessionPromptOutputSchema = promptOutputStart + promptOutputEnd
const sessionPromptRetryOutputSchema = promptOutputStart + `"retry":{
			"type":"object","required":["message_id","idempotency_key"],
			"description":"Reuse these original IDs for a remote retry. The IDs in prompt identify the message on the target.",
			"properties":{"message_id":{"type":"string"},"idempotency_key":{"type":"string"}},
			"additionalProperties":false
		},` + promptOutputEnd
const promptOutputStart = `{
	"type":"object",
	"required":["prompt"],
	"properties":{`
const promptOutputEnd = `
		"prompt":{
			"type":"object",
			"required":["status","delivery","message_id","idempotency_key","replayed"],
			"properties":{
				"status":{"type":"string"},
				"waiting_for_operator":{"type":"boolean"},
				"stop_reason":{"type":"string"},
				"disposition":{"type":"string","enum":["direct","steering","queued","interrupting","later"]},
				"steer_delivery":{"type":"string","enum":[
 "injected","pending_injection","pending_boundary","after_turn","interrupt_fallback"
 ]},
				"turn_id":{"type":"string"},
				"entry_id":{"type":"string"},
				"mode":{"type":"string","enum":["queue","interrupt","steer"]},
				"delivery":{"type":"string","enum":["held","queued","none","direct","after_turn","interrupt_then_prompt"]},
"held_reason":{"type":"string"},
"held_instance_id":{"type":"string"},
				"message_id":{"type":"string"},
				"idempotency_key":{"type":"string"},
				"replayed":{"type":"boolean"},
				"queue_entry_id":{"type":"string"},
				"queue_position":{"type":"integer"},
				"queue_generation":{"type":"integer"},
				"estimated_send_at":{"type":"string","format":"date-time"},
				"previous_turn_id":{"type":"string"},
				"new_turn_id":{"type":"string"},
				"canceled_queued_entries":{"type":"integer"},
 "target_session_id":{"type":"string"},
 "target_workspace_id":{"type":"string"},
 "target_computer_id":{"type":"string"},
 "target_computer_name":{"type":"string"},
 "reply_watch":{"type":"object","required":["id","state"],
 "properties":{"id":{"type":"string"},
 "state":{"type":"string","enum":["armed","fired","delivered","abandoned"]}},"additionalProperties":false},
				"side":{"type":"object","required":["session_id","seed","source_turn_in_progress"],
 "properties":{"session_id":{"type":"string"},"seed":{"type":"string","enum":["replay","native_fork"]},
 "source_turn_in_progress":{"type":"boolean"}},"additionalProperties":false},
				"tool_grant":{"type":"object","required":["applied"],"properties":{
					"applied":{"type":"boolean"},"grant_id":{"type":"string"},"reason":{"type":"string","enum":["session_policy"]}
				},"additionalProperties":false},
				"goal":{"type":"object"}
			},
			"additionalProperties":false
		}
	},
	"additionalProperties":false
}`
