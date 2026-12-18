package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func sessionCheckpointsDescriptor() toolspkg.Descriptor {
	d := nativeDescriptor(
		toolspkg.ToolIDSessionCheckpoints, "session_checkpoints", "Session Checkpoints",
		"List active session checkpoints from newest to oldest. Use q to search full prompts. "+
			"Pass next_cursor as cursor with the same query to read older checkpoints.",
		sessionCheckpointsInputSchema, toolspkg.RiskRead, true, false, false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, "checkpoints"}, []string{"list checkpoints", "search prompts"},
	)
	return withResultViews(d, sessionCheckpointsSchema, sessionCheckpointsSchema)
}

func sessionCheckpointsRecoverDescriptor() toolspkg.Descriptor {
	d := nativeDescriptor(
		toolspkg.ToolIDSessionCheckpointsRecover, "session_checkpoints_recover", "Acknowledge Checkout Recovery",
		"Only the operator can acknowledge an incomplete restore. Inspect the checkout and its safety refs first. "+
			"Pass the checkout root and recovery token from the preview. Set acknowledge to true. "+
			"Remote calls require files:write. Check pending_cleanup_refs for refs that still need cleanup.",
		sessionCheckpointsRecoverInputSchema, toolspkg.RiskDestructive, false, true, false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, "checkpoints"}, []string{"recover checkout", "acknowledge recovery"},
	)
	d.OutputSchema = json.RawMessage(sessionCheckpointsRecoverOutputSchema)
	return d
}

func sessionRewindPreviewDescriptor() toolspkg.Descriptor {
	d := nativeDescriptor(
		toolspkg.ToolIDSessionRewindPreview, "session_rewind_preview", "Session Rewind Preview",
		"Preview the conversation and files that a rewind affects. This call changes nothing. "+
			"Remote file paths, plan digests and recovery tokens require files:read. "+
			"Read all file pages before you confirm a restore.",
		sessionRewindPreviewInputSchema, toolspkg.RiskRead, true, false, false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, "rewind"}, []string{"preview rewind", "restore plan"},
	)
	return withResultViews(d, sessionRewindPreviewSchema, sessionRewindPreviewSchema)
}

const sessionCheckpointsInputSchema = `{
	"type":"object","required":["session_id"],
	"properties":{
		"workspace":{"type":"string"},"session_id":{"type":"string","minLength":1},
		"q":{"type":"string"},"cursor":{"type":"string"},
		"limit":{"type":"integer","minimum":1,"maximum":200,"default":50}
	},"additionalProperties":false
}`

const sessionRewindPreviewInputSchema = `{
	"type":"object","required":["session_id","message_id"],
	"properties":{
		"workspace":{"type":"string"},"session_id":{"type":"string","minLength":1},
		"message_id":{"type":"string","minLength":1},"files_cursor":{"type":"string"},
		"files_limit":{"type":"integer","minimum":1,"maximum":500,"default":200}
	},"additionalProperties":false
}`

const sessionRewindActionSchema = `{"type":"string","enum":["modified","created","deleted"]}`

const sessionCheckpointConflictsSchema = `{"type":"array","items":{
	"type":"object","required":["session_id","title","state"],
	"properties":{"session_id":{"type":"string"},"title":{"type":"string"},"state":{"type":"string"}},
	"additionalProperties":false
}}`

const sessionCheckpointsSchema = `{
	"type":"object","additionalProperties":false,
	"required":["session_id","transcript_epoch","generation","max_sequence","rewind_eligible",
		"rewind_ineligible_reason","file_restore_supported","file_restore_eligible","file_restore_ineligible_reason",
		"has_hidden_conflicts","conflicting_sessions","checkpoints","next_cursor"],
	"properties":{
		"session_id":{"type":"string"},"transcript_epoch":{"type":"integer"},
		"generation":{"type":"integer"},"max_sequence":{"type":"integer"},
		"rewind_eligible":{"type":"boolean"},"rewind_ineligible_reason":{"type":"string"},
		"file_restore_supported":{"type":"boolean"},"file_restore_eligible":{"type":"boolean"},
		"file_restore_ineligible_reason":{"type":"string"},"has_hidden_conflicts":{"type":"boolean"},
		"conflicting_sessions":` + sessionCheckpointConflictsSchema + `,
		"checkpoints":{"type":"array","items":{
			"type":"object","additionalProperties":false,
			"required":["message_id","turn_id","checkpoint_index","sequence","created_at","prompt_preview",
				"attachment_count","file_state","unavailable_reason","files_changed","insertions","deletions"],
			"properties":{
				"message_id":{"type":"string"},"turn_id":{"type":"string"},"checkpoint_index":{"type":"integer"},
				"sequence":{"type":"integer"},"created_at":{"type":"string","format":"date-time"},
				"prompt_preview":{"type":"string"},"attachment_count":{"type":"integer"},
				"file_state":{"type":"string"},"unavailable_reason":{"type":"string"},
				"files_changed":{"type":"integer"},"insertions":{"type":"integer"},"deletions":{"type":"integer"},
				"checkout_root":{"type":"string"},"head_sha":{"type":"string"}
			}
		}},"next_cursor":{"type":"string"}
	}
}`

const sessionRewindPreviewSchema = `{
	"type":"object","additionalProperties":false,
	"required":["target_message_id","target_prompt_preview","target_attachment_count","transcript_epoch",
		"generation","max_sequence","discarded_turns","discarded_messages","active_turn_running","active_turn_id",
		"has_open_decision","pending_inputs","file_restore_eligible","file_restore_ineligible_reason",
		"has_hidden_conflicts","conflicting_sessions","head_moved","files_next_cursor",
		"files_truncated","total_files_to_restore"],
	"properties":{
		"target_message_id":{"type":"string"},"target_prompt_preview":{"type":"string"},
		"target_attachment_count":{"type":"integer"},"transcript_epoch":{"type":"integer"},
		"generation":{"type":"integer"},"max_sequence":{"type":"integer"},
		"discarded_turns":{"type":"integer"},"discarded_messages":{"type":"integer"},
		"active_turn_running":{"type":"boolean"},"active_turn_id":{"type":"string"},
		"has_open_decision":{"type":"boolean"},"pending_inputs":{"type":"integer"},
		"file_restore_eligible":{"type":"boolean"},"file_restore_ineligible_reason":{"type":"string"},
		"has_hidden_conflicts":{"type":"boolean"},"conflicting_sessions":` + sessionCheckpointConflictsSchema + `,
		"recovery_checkout_root":{"type":"string"},"recovery_token":{"type":"string"},
		"head_moved":{"type":"boolean"},"checkpoint_head_sha":{"type":"string"},
		"current_head_sha":{"type":"string"},"restore_plan_digest":{"type":"string"},
		"files_to_restore":{"type":"array","items":{
			"type":"object","required":["path","action","insertions","deletions"],"additionalProperties":false,
			"properties":{"path":{"type":"string"},"action":` + sessionRewindActionSchema + `,
				"insertions":{"type":"integer"},"deletions":{"type":"integer"}}
		}},
		"files_next_cursor":{"type":"string"},"files_truncated":{"type":"boolean"},"total_files_to_restore":{"type":"integer"}
	}
}`

const sessionCheckpointsRecoverInputSchema = `{
	"type":"object","additionalProperties":false,
	"required":["checkout_root","recovery_token","acknowledge"],
	"properties":{
		"workspace":{"type":"string"},
		"checkout_root":{"type":"string","minLength":1},
		"recovery_token":{"type":"string","minLength":1},
		"acknowledge":{"type":"boolean","const":true}
	}
}`

const sessionCheckpointsRecoverOutputSchema = `{
	"type":"object","additionalProperties":false,
	"required":["checkout_root","recovered","acknowledged_records","unpinned_refs","pending_cleanup_refs"],
	"properties":{
		"checkout_root":{"type":"string"},"recovered":{"type":"boolean"},
		"acknowledged_records":{"type":"integer"},
		"acknowledged_recovery_ids":{"type":"array","items":{"type":"string"}},
		"unpinned_refs":{"type":"integer"},"pending_cleanup_refs":{"type":"integer"}
	}
}`
