package builtin

import (
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func sessionRewindDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDSessionRewind,
		"session_rewind",
		"Session Rewind",
		"Rewind a user session to before a durable user message. "+
			"Use session_rewind_preview first. Pass expected_turn_id with stop_if_running to stop the observed turn. "+
			"Set restore_files and pass expected_restore_plan_digest to restore the confirmed files. "+
			"Remote file restoration requires files:write.",
		sessionRewindInputSchema,
		toolspkg.RiskDestructive,
		false,
		true,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, "rewind"},
		[]string{"rewind session", "rollback conversation"},
	)
	return withResultViews(descriptor, sessionRewindCompactOutputSchema, sessionRewindOutputSchema)
}

const sessionRewindInputSchema = `{
	"type":"object",
	"required":[
		"session_id","message_id","idempotency_key",
		"expected_epoch","expected_generation","expected_max_sequence"
	],
	"properties":{
		"workspace":{"type":"string"},
		"session_id":{"type":"string","minLength":1},
		"message_id":{"type":"string","minLength":1},
		"idempotency_key":{"type":"string","minLength":1},
		"expected_epoch":{"type":"integer","minimum":0},
		"expected_generation":{"type":"integer","minimum":0},
		"expected_max_sequence":{"type":"integer","minimum":0},
		"restore_files":{"type":"boolean"},
		"stop_if_running":{"type":"boolean"},
		"expected_restore_plan_digest":{"type":"string"},
		"expected_turn_id":{"type":"string"}
	},
	"additionalProperties":false
}`

const sessionRewindOutputSchema = `{"type":"object","required":["session","rewind"],"properties":{"session":{"type":"object"},"rewind":` + sessionRewindReceiptSchema + `},"additionalProperties":false}`

const sessionRewindReceiptSchema = `{
	"type":"object",
	"required":["transcript_epoch","target_message_id","draft_text","generation","max_sequence",
		"discarded_turns","discarded_messages","stopped_active_turn","files_restored"],
	"properties":{
		"transcript_epoch":{"type":"integer"},
		"target_message_id":{"type":"string"},
		"archived_from_sequence":{"type":"integer"},
		"archived_through_sequence":{"type":"integer"},
		"archived_event_count":{"type":"integer"},
		"generation":{"type":"integer"},
		"max_sequence":{"type":"integer"},
		"draft_text":{"type":"string"},
		"replayed":{"type":"boolean"},
		"discarded_turns":{"type":"integer"},
		"discarded_messages":{"type":"integer"},
		"stopped_active_turn":{"type":"boolean"},
		"files_restored":{"type":"boolean"},
		"restore_plan_digest":{"type":"string"},
		"restored_files":{"type":"array","items":{"type":"object","required":["path","action"],
			"properties":{"path":{"type":"string"},"action":` + sessionRewindActionSchema + `},"additionalProperties":false}}
	},
	"additionalProperties":false
}`
