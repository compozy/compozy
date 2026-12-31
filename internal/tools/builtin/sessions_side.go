package builtin

import (
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const sessionsSideKey = "side"

func sessionSideOpenDescriptor() toolspkg.Descriptor {
	d := nativeDescriptor(
		toolspkg.ToolIDSessionSideOpen,
		"session_side_open",
		"Session Side Open",
		"Open a side chat with the source conversation as frozen background, including work in progress. "+
			"Supply a message or attachments. Use source attachment IDs or workspace file paths. "+
			"Choose an agent and optional runtime settings. Retry the same request with the same idempotency_key. "+
			"Read its answer with session_history or session_wait.",
		`{"type":"object","required":["session_id","idempotency_key"],"properties":{"workspace":{"type":"string"},"session_id":{"type":"string","minLength":1},"message":{"type":"string"},"name":{"type":"string"},"idempotency_key":{"type":"string","minLength":1},"agent_name":{"type":"string"},"attachments":{"type":"array","items":{"type":"string","minLength":1}},"runtime":{"type":"object","properties":{"provider":{"type":"string"},"model":{"type":"string"},"reasoning_effort":{"type":"string"},"speed":{"type":"string","enum":["normal","fast"]},"acp_options":{"type":"array","items":{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"value_id":{"type":"string"},"bool_value":{"type":"boolean"}},"additionalProperties":false}}},"additionalProperties":false}},"additionalProperties":false}`,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, sessionsSideKey},
		[]string{"ask side question", "open side chat"},
	)
	d.ToolExecutionMetadata = d.WithApprovalFields(
		[]toolspkg.EditableField{{Path: "/message", Label: "Message", Kind: "multiline"}}, "/idempotency_key",
	)
	d.OutputSchema = []byte(
		`{"type":"object","required":["side_session_id","source_session_id","seed","source_turn_in_progress","replayed"],"properties":{"side_session_id":{"type":"string"},"source_session_id":{"type":"string"},"seed":{"type":"string","enum":["replay","native_fork"]},"source_turn_in_progress":{"type":"boolean"},"replayed":{"type":"boolean"}},"additionalProperties":false}`,
	)
	return d
}

func sessionSideListDescriptor() toolspkg.Descriptor {
	d := nativeDescriptor(
		toolspkg.ToolIDSessionSideList,
		"session_side_list",
		"Session Side List",
		"List side chats with agent, status, and last completed reply revision, most recent first. "+
			"Include closed side chats with include_archived. An archived source can still be read.",
		`{"type":"object","required":["session_id"],"properties":{"workspace":{"type":"string"},"session_id":{"type":"string","minLength":1},"include_archived":{"type":"boolean"}},"additionalProperties":false}`,
		toolspkg.RiskRead,
		true,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, sessionsSideKey},
		[]string{"list side chats", "side questions"},
	)
	d.OutputSchema = []byte(
		`{"type":"object","required":["sides"],"properties":{"sides":{"type":"array","items":{"type":"object","required":["id","name","state","prompting","pending_permission_count","pending_clarify_count","archived_at","created_at","updated_at","agent_name","badge","has_failure","last_reply_revision","owned_subagent_count","delete_family_revision"],"properties":{"id":{"type":"string"},"name":{"type":"string"},"state":{"type":"string"},"prompting":{"type":"boolean"},"pending_permission_count":{"type":"integer"},"pending_clarify_count":{"type":"integer"},"archived_at":{"type":["string","null"],"format":"date-time"},"created_at":{"type":"string","format":"date-time"},"updated_at":{"type":"string","format":"date-time"},"agent_name":{"type":"string"},"badge":{"type":"string"},"has_failure":{"type":"boolean"},"last_reply_revision":{"type":"integer"},"owned_subagent_count":{"type":"integer"},"delete_family_revision":{"type":"string"},"subagent_summary":{"type":"object","properties":{"live":{"type":"integer"},"total":{"type":"integer"},"failed":{"type":"integer"},"attention":{"type":"integer"},"unseen":{"type":"integer"},"most_urgent":{"type":"string"}}}},"additionalProperties":false}}},"additionalProperties":false}`,
	)
	return d
}

const sessionSideTargetSchema = `{"type":"object","required":["session_id"],"properties":{"workspace":{"type":"string"},"session_id":{"type":"string","minLength":1}},"additionalProperties":false}`

func sessionSidePromoteDescriptor() toolspkg.Descriptor {
	d := nativeDescriptor(
		toolspkg.ToolIDSessionSidePromote,
		"session_side_promote",
		"Session Side Promote",
		"Promote an open side chat to an independent session. Keep its history, ID and delegated subagents.",
		sessionSideTargetSchema,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, sessionsSideKey},
		[]string{"promote side chat"},
	)
	d.OutputSchema = []byte(
		`{"type":"object","required":["session","former_parent_session_id"],"properties":{"session":{"type":"object"},"former_parent_session_id":{"type":"string"}},"additionalProperties":false}`,
	)
	return d
}

func sessionSideDeleteDescriptor() toolspkg.Descriptor {
	d := nativeDescriptor(
		toolspkg.ToolIDSessionSideDelete,
		"session_side_delete",
		"Session Side Delete",
		"Permanently delete another side chat, its replaced predecessors and their delegated subagents. "+
			"This operation requires approval.",
		`{"type":"object","required":["session_id","expected_family_revision"],"properties":{"workspace":{"type":"string"},"session_id":{"type":"string","minLength":1},"expected_family_revision":{"type":"string","minLength":1}},"additionalProperties":false}`,
		toolspkg.RiskDestructive,
		false,
		true,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, sessionsSideKey},
		[]string{"delete side chat"},
	)
	d.OutputSchema = []byte(
		`{"type":"object","required":["deleted_session_id","deleted_subagent_ids","deleted_predecessor_ids"],"properties":{"deleted_session_id":{"type":"string"},"deleted_subagent_ids":{"type":"array","items":{"type":"string"}},"deleted_predecessor_ids":{"type":"array","items":{"type":"string"}}},"additionalProperties":false}`,
	)
	return d
}
