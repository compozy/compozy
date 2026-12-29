package builtin

import (
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func sessionMarkSeenDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDSessionMarkSeen,
		"session_mark_seen",
		"Session Mark as Seen",
		"Mark the current occurrence as seen. Set acknowledge_blockers to silence pending requests without answering them. "+
			"Otherwise blockers return attention_requires_action. A newer occurrence returns tool_conflict.",
		`{"type":"object","required":["session_id"],"properties":{"workspace":{"type":"string"},"session_id":{"type":"string"},"acknowledge_blockers":{"type":"boolean"}},"additionalProperties":false}`,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, "attention"},
		[]string{"mark session as seen", "dismiss needs you", "clear needs attention", "acknowledge session"},
	)
	return withResultViews(descriptor, sessionRecordCompactOutputSchema, sessionStatusOutputSchema)
}

const scopedSessionInputSchema = `{
	"type":"object",
	"required":["session_id"],
	"properties":{
		"workspace":{"type":"string"},
		"session_id":{"type":"string"}
	},
	"additionalProperties":false
}`

func sessionMarkSeenBatchDescriptor() toolspkg.Descriptor {
	return nativeDescriptor(
		toolspkg.ToolIDSessionMarkSeenBatch,
		"session_mark_seen_batch",
		"Mark sessions as seen",
		"Choose session_ids, root_session_id or all_workspaces. "+
			"Otherwise the call covers one workspace, by default the caller's. "+
			"A root includes every descendant. "+
			"Set acknowledge_blockers to silence requests without answering them. Set dry_run to preview counts without writes.",
		`{"type":"object","properties":{
 "session_ids":{"type":"array","minItems":1,"maxItems":500,"items":{"type":"string","minLength":1}},
 "root_session_id":{"type":"string","minLength":1},
 "workspace":{"type":"string",
  "description":"Workspace id, name, or path; defaults to the caller's workspace. Ignored with another selector."},
 "all_workspaces":{"type":"boolean"},
 "acknowledge_blockers":{"type":"boolean"},
 "dry_run":{"type":"boolean"}
 },"additionalProperties":false}`,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, "attention"},
		[]string{"mark all sessions seen", "dismiss family attention"},
	)
}
