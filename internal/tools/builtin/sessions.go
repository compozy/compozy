package builtin

import (
	"encoding/json"
	"sync"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	sessionsSessionsKey = "sessions"
	sessionsCommandsKey = "commands"
)

const (
	sessionsEventsKey    = "events"
	sessionsHistoryKey   = "history"
	sessionsInputKey     = "input"
	inputsTagKey         = "inputs"
	sessionsInterruptKey = "interrupt"
	sessionsListKey      = "list"
	sessionsPromptKey    = "prompt"
	sessionsQueueKey     = "queue"
	sessionsRuntimeKey   = "runtime"
	sessionsStatusKey    = "status"
	sessionsSteerKey     = "steer"
)

var sessionTools = sync.OnceValue(func() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		sessionListDescriptor(),
		sessionMessagesDescriptor(),
		commandListDescriptor(),
		sessionChangesDescriptor(),
		sessionArchiveDescriptor(true),
		sessionArchiveDescriptor(false),
		sessionArchiveStoppedDescriptor(),
		sessionCleanupDescriptor(),
		sessionLaterDescriptor(),
		sessionResumeLaterDescriptor(),
		sessionMarkSeenDescriptor(),
		sessionMarkSeenBatchDescriptor(),
		sessionPinDescriptor(true),
		sessionPinDescriptor(false),
		sessionRenameDescriptor(),
		sessionWorkLinkDescriptor(false),
		sessionWorkLinkDescriptor(true),
		sessionReparentDescriptor(),
		sessionMoveToProfileDescriptor(),
		sessionLabelDescriptor(toolspkg.ToolIDSessionLabelCatalog),
		sessionLabelDescriptor(toolspkg.ToolIDSessionLabelManage),
		sessionLabelDescriptor(toolspkg.ToolIDSessionLabelsGet),
		sessionLabelDescriptor(toolspkg.ToolIDSessionLabelsUpdate),
		sessionFolderListDescriptor(),
		sessionFolderCreateDescriptor(),
		sessionFolderRenameDescriptor(),
		sessionFolderDeleteDescriptor(),
		sessionFolderReorderDescriptor(),
		sessionMoveDescriptor(),
		sessionReorderDescriptor(),
		sessionCreateDescriptor(),
		sessionPromptDescriptor(),
		sessionCheckpointsDescriptor(),
		sessionCheckpointsRecoverDescriptor(),
		sessionRewindPreviewDescriptor(),
		sessionRewindDescriptor(),
		sessionContinueDescriptor(),
		sessionForkDescriptor(),
		sessionSideOpenDescriptor(),
		sessionSideListDescriptor(),
		sessionSidePromoteDescriptor(), sessionSideDeleteDescriptor(),
		sessionRuntimeSetDescriptor(),
		sessionWorktreeBindingDescriptor(true),
		sessionWorktreeBindingDescriptor(false),
		sessionRuntimeClearDescriptor(),
		sessionInputsListDescriptor(),
		sessionInputsClearDescriptor(),
		sessionInputReplaceDescriptor(),
		sessionInputCancelDescriptor(),
		sessionInputPromoteDescriptor(),
		sessionStatusDescriptor(),
		sessionPendingInteractionsDescriptor(),
		nativeDescriptor(
			toolspkg.ToolIDSessionHistory,
			"session_history",
			"Session History",
			"Read the newest 10 turns by default. A byte limit can reduce the page size. "+
				"Read older turns with page.next_before_sequence or newer turns with after_sequence. "+
				"Use type=agent_message and limit=1 for the latest answer. Keep the same filters between pages. "+
				"Pass page.partial_turn fields to session_events to read the rest of a large turn.",
			sessionEventQueryInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
			[]string{sessionsSessionsKey, sessionsHistoryKey},
			[]string{"session history", "turn history"},
		),
		sessionEventsDescriptor(),
		sessionSearchDescriptor(),
		sessionSearchAllDescriptor(),
		sessionOutlineDescriptor(),
		sessionTraceDescriptor(),
		sessionDescribeDescriptor(),
	}
})

func sessionListDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDSessionList,
		"session_list",
		"Session List",
		"List one bounded, workspace-safe page of runtime sessions.",
		sessionListInputSchema,
		toolspkg.RiskRead,
		true,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, sessionsListKey},
		[]string{"session list", "runtime sessions"},
	)
	return withResultViews(descriptor, sessionListCompactOutputSchema(), sessionListOutputSchema)
}

func sessionDescriptors() []toolspkg.Descriptor {
	descriptors := make([]toolspkg.Descriptor, len(sessionTools()))
	copy(descriptors, sessionTools())
	return descriptors
}

func sessionCreateDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDSessionCreate,
		"session_create",
		"Session Create",
		"Create an unbound logical user session in the effective profile: the caller session's "+
			"profile for agent calls, or the operator's resolved profile for operator calls. "+
			"Select its runtime on the first prompt.",
		sessionCreateInputSchema,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, descriptorKeywordCreate},
		[]string{"create session", "new session"},
	)
	return withResultViews(descriptor, sessionRecordCompactOutputSchema, sessionCreateOutputSchema)
}

func sessionPromptDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDSessionPrompt,
		"session_prompt",
		"Session Prompt",
		"Send a prompt to a session. Each message costs the receiver a full turn, so send at milestones "+
			"and batch updates instead of streaming status. While the target is busy, mode chooses queue "+
			"(after its current turn), steer (into the active turn), or interrupt; omitting mode uses "+
			"session.busy_input.default_mode (steer by default). An agent never cancels another session's "+
			"turn: its interrupt is delivered as steer, including attachments, and the result "+
			"reports the mode used. Queued messages from other sessions are answered together in one turn, "+
			"and are injected into a turn that runs past session.messaging.queue_promote_after when the "+
			"target supports steering. Set supersede to replace your own older queued message to the same "+
			"target. Agent calls carry an immutable sender origin; "+
			"self-targeting is rejected. Forwarding depth is limited to 8 hops, but answering the session "+
			"that started your current turn, or replying with in_reply_to, keeps the hop. Each sender→target "+
			"pair has a rate budget (message_rate_limited when exceeded). Set notify_on_complete to wake when "+
			"the turn that consumes your message settles. If the wake says it is interim, the reply watch "+
			"stays outstanding and a follow-up wakes you when the target settles. Use monitor_create with "+
			"kind=session as well when you need an independent lifecycle or timeout wake. To answer a message "+
			"you received, pass its message id as in_reply_to. notify_on_complete "+
			"and in_reply_to require an agent session; operator-scoped calls are refused with invalid_request. "+
			"Outside an instance lineage, a stopped session restarts only when mode is omitted; "+
			"explicit queue, steer, or interrupt returns session_not_promptable. "+
			"Check its stop reason before deliberately restarting it. "+
			"Instance messages may instead be queued or held; that disposition alone does not mean the runtime restarted. "+
			"During daemon boot, daemon_starting with retryable=true means retry after readiness. "+
			"A message to a session parked in Later is queued with disposition later and does not resume it.",
		sessionPromptInputSchema,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{
			sessionsSessionsKey,
			sessionsPromptKey,
			sessionsRuntimeKey,
			sessionsQueueKey,
			sessionsSteerKey,
			sessionsInterruptKey,
		},
		[]string{"session prompt", "queue input", "steer active turn", "interrupt session turn"},
	)
	descriptor.OutputSchema = json.RawMessage(sessionPromptRetryOutputSchema)
	return descriptor
}

func sessionInputsListDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDSessionInputsList,
		"session_inputs_list",
		"Session Inputs List",
		"List durable pending input for one session in dispatch order.",
		sessionIDInputSchema,
		toolspkg.RiskRead,
		true,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, inputsTagKey, sessionsListKey},
		[]string{"pending session input", "queued session input"},
	)
	descriptor.OutputSchema = json.RawMessage(sessionInputsListOutputSchema)
	return descriptor
}

func sessionInputReplaceDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDSessionInputReplace,
		"session_input_replace",
		"Session Input Replace",
		"Atomically replace one queued session input with new text and durable message identity.",
		sessionInputReplaceInputSchema,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, sessionsInputKey, descriptorKeywordReplace, sessionsQueueKey},
		[]string{"replace queued input", "update session input"},
	)
	descriptor.OutputSchema = json.RawMessage(sessionInputOutputSchema)
	return descriptor
}

func sessionInputCancelDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDSessionInputCancel,
		"session_input_cancel",
		"Session Input Cancel",
		"Cancel one queued session input so it will not be delivered.",
		sessionInputCancelInputSchema,
		toolspkg.RiskDestructive,
		false,
		true,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, sessionsInputKey, descriptorKeywordCancel, sessionsQueueKey},
		[]string{"cancel queued input", "drop session input"},
	)
	descriptor.OutputSchema = json.RawMessage(sessionPromptOutputSchema)
	return descriptor
}

func sessionInputPromoteDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDSessionInputPromote,
		"session_input_promote",
		"Session Input Promote",
		"Atomically replace queued input with steering for the expected active turn.",
		sessionInputPromoteInputSchema,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, sessionsInputKey, "promote", sessionsSteerKey, sessionsQueueKey},
		[]string{"promote queued input", "steer queued input"},
	)
	descriptor.OutputSchema = json.RawMessage(sessionPromptOutputSchema)
	return descriptor
}

const sessionListInputSchema = `{
 "type":"object",
 "not":{"required":["agent","agents"]},
 "properties":{
 "board_column":{"type":"array","items":{"type":"string","enum":["needs_you","working","waiting","in_review","done"]}},
 "children":{"type":"string","enum":["include","exclude"]},
		"workspace":{"type":"string"},
		"worktree":{"type":"string"},
		"state":{"type":"string","enum":["starting","active","stopping","stopped"]},
		"type":{"type":"string","enum":["user","system","coordinator","spawned"]},
		"agent":{"type":"string"},
		"kind":{"type":"array","items":{"type":"string","enum":["root","child","subagent","always_on"]}},
		"kind_match":{"type":"string","enum":["is","is_not"]},
		"agents":{
			"type":"array","items":{"type":"string","minLength":1},
			"description":"Exact agent names; cannot be combined with agent."
		},
		"agents_match":{"type":"string","enum":["is","is_not"]},
		"model":{
			"type":"array",
			"items":{"type":"string","pattern":"^[^/*]*[^/*\\s][^/*]*/(\\*|[^/*][^*]*[^*\\s]|[^/*\\s])\\s*$"},
			"description":"Effective provider/model selectors; provider/* matches any model of that provider."
		},
		"model_match":{"type":"string","enum":["is","is_not"]},
		"label":{"type":"array","items":{"type":"string","minLength":1}},
"exclude_label":{"type":"array","items":{"type":"string","minLength":1}},
"without_label_group":{"type":"array","items":{"type":"string","minLength":1}},
"label_sort_order":{"type":"array","items":{"type":"string","minLength":1}},
"label_group_by":{"type":"string","minLength":1},
"label_bucket":{"type":"string","minLength":1},
"label_view":{"type":"string","minLength":1},
"label_catalog_revision":{"type":"string","minLength":1},
"label_sort_group":{"type":"string","minLength":1},
"unlabeled":{"type":"boolean"},
"include_labels":{"type":"boolean"},
"include_ancestors":{"type":"boolean"},
		"ancestor_scope":{"type":"string","enum":["matching","thread"]},
		"parent":{"type":"string"},
		"root":{"type":"string"},
		"q":{"type":"string"},
		"resumable":{"type":"boolean"},
		"archive":{"type":"string","enum":["exclude","only","include"]},
		"later":{
			"type":"string",
			"enum":["exclude","only","include"],
			"description":"Visibility of sessions parked in Later; excluded by default."
		},
		"pinned":{
			"type":"string",
			"enum":["exclude","only","include"],
			"description":"Pinned sessions and their carried subtrees; included by default. Sort pinned requires only."
		},
		"include_health":{"type":"boolean"},
		"sort":{"type":"string","enum":["recent","created","name","last_activity",
 "attention","navigator","manual","pinned","label"]},
		"cursor":{"type":"string"},
		"limit":{"type":"integer","minimum":1,"maximum":100}
	},
	"additionalProperties":false
}`

const sessionPromptInputSchema = `{
	"type":"object",
	"required":["message_id","idempotency_key"],
	"properties":{
		"workspace":{"type":"string","description":"Use the target project name or ID. ` +
	`With session_id, omit workspace to use the session's project."},
		"session_id":{"type":"string","minLength":1},
 "agent":{"type":"string","minLength":1,
 "description":"Always-on agent name in the selected workspace, resolved to its current main when admitted. ` +
	`Use instead of session_id."},
		"message":{"type":"string"},
		"attachments":{"type":"array","items":{"type":"string","minLength":1}},
		"message_id":{"type":"string","minLength":1},
		"idempotency_key":{"type":"string","minLength":1},
		"mode":{"type":"string","enum":["queue","interrupt","steer"],
 "description":"How to deliver while the target is busy: queue waits for its current turn to end, ` +
	`steer joins the active turn, interrupt cancels it. An agent session's interrupt never cancels the ` +
	`target's turn: it is delivered as steer, including attachments. Without live injection it waits for the turn to end. ` +
	`Omitted means session.busy_input.default_mode (steer by default)."},
		"expected_turn_id":{"type":"string","minLength":1},
		"notify_on_complete":{"type":"boolean","default":false,
 "description":"Set true to receive the answer when the target finishes its turn. ` +
	`Only an agent session can request this. ` +
	`Keep the returned message_id for remote messages. A computer_offline error means the message did not enter the queue. ` +
	`After acceptance, a pending answer can wait for reconnection until the watch expires. ` +
	`The answer is interim if the target still awaits other work. ` +
	`This includes monitors, delegations, scheduled waits and replies from other sessions except yours. ` +
	`Queued wakes and wakes in progress also count. The next wake carries the latest top-level answer after that work ends. ` +
	`Intermediate turns do not wake you. A pull_request monitor can delay the answer until merge, timeout or watch expiry. ` +
	`Use an interim answer immediately if sufficient. End your turn to wait only if you need the final answer. ` +
	`A newer accepted watched message to the same session replaces the pending follow-up. ` +
	`Use compozy__monitor_create with kind=session for an independent lifecycle or timeout wake."},
		"in_reply_to":{"type":"string","minLength":1,"maxLength":200,"pattern":"^\\S+$",
 "description":"Message id this message answers (shown on the received message). ` +
	`A reply keeps the hop instead of adding one. It never releases the sender's reply watch: ` +
	`any automatic reply and follow-up still use the reply watch. Requires an agent session."},
		"supersede":{"type":"boolean","default":false,
 "description":"Cancel your own older messages still queued for the same target, in the same step ` +
	`that queues this one, so the target receives only the latest. Never touches operator input or other ` +
	`senders' messages. The result's canceled_queued_entries counts the replaced messages. Requires an agent session."},
 "wait":{"type":"boolean","default":false,
 "description":"Wait for completion when a turn starts directly. ` +
	`Queued or held lineage messages return immediately."},
		"runtime":{
			"type":"object",
			"required":["provider"],
			"properties":{
				"provider":{"type":"string","minLength":1},
				"model":{"type":"string"},
				"reasoning_effort":{"type":"string","enum":["none","minimal","low","medium","high","xhigh","max","ultra"]},
				"speed":{"type":"string","enum":["normal","fast"]}
			},
			"additionalProperties":false
		}
	},
	"not":{
		"allOf":[
			{"not":{"required":["message"],"properties":{"message":{"type":"string","minLength":1}}}},
			{"not":{"required":["attachments"],"properties":{"attachments":{"type":"array","minItems":1}}}}
		]
	},
	"additionalProperties":false
}`

const sessionListOutputSchema = `{
	"type":"object",
	"required":["sessions","page"],
	"properties":{
		"label_buckets":{"type":"array","items":{"type":"object"}},"label_catalog_revision":{"type":"string"},
"sessions":{"type":"array","items":{"type":"object","properties":{
"label_root_id":{"type":"string"},"label_revision":{"type":"string"},
"label_sort_key":{"type":"object"},"session_labels":{"type":"array","items":{"type":"object"}},
 "branch":{"type":"string"},
 "pull_request":{"type":["object","null"]},
 "pull_request_lookup":{"type":["object","null"]},
 "board_column":{"type":"string","enum":["needs_you","working","waiting","in_review","done"]},
 "parent_title":{"type":"string"},
 "tree_parent_session_id":{"type":"string"},
 "waiting_on":{"type":"string","enum":["sessions","monitor"]},
 "children":{"type":"object"}}}},
		"ancestors":{"type":"array","items":{"type":"object"}},
		"page":{
			"type":"object",
			"required":["has_more","total","limit"],
			"properties":{
"unit":{"type":"string"},"working":{"type":"integer"},"needs_you":{"type":"integer"},
				"next_cursor":{"type":"string"},
				"has_more":{"type":"boolean"},
				"total":{"type":"integer","minimum":0},
				"limit":{"type":"integer","minimum":1,"maximum":100}
			},
			"additionalProperties":false
		}
	},
	"additionalProperties":false
}`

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

const sessionIDInputSchema = `{
	"type":"object",
	"required":["session_id"],
	"properties":{
		"workspace":{"type":"string"},
		"session_id":{"type":"string"}
	},
	"additionalProperties":false
}`
