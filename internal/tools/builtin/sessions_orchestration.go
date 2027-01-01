package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func sessionOrchestrationDescriptors() []toolspkg.Descriptor {
	descriptors := []toolspkg.Descriptor{
		orchestrationDescriptor(
			toolspkg.ToolIDSessionContinueInterrupted,
			"session_continue_interrupted",
			"Session Continue Interrupted",
			"Continue one interrupted turn. Use the interruption_id from session_status. "+
				"A repeated request starts no extra turn.",
			`{"type":"object","required":["session_id","interruption_id"],"properties":{"session_id":{"type":"string","minLength":1},"interruption_id":{"type":"string","minLength":1}},"additionalProperties":false}`,
			`{"type":"object","required":["session_id","status"],"properties":{"session_id":{"type":"string"},"status":{"type":"string","const":"continuing"}},"additionalProperties":false}`,
			toolspkg.RiskMutating,
			false,
			false,
		),
		orchestrationDescriptor(
			toolspkg.ToolIDSessionCompact,
			"session_compact",
			"Session Compact",
			"Request advertised native agent compaction on an idle session authorized by workspace access policy "+
				"(experimental).",
			sessionTargetInputSchema,
			sessionCompactOutputSchema,
			toolspkg.RiskMutating,
			false,
			false,
		),
		orchestrationDescriptor(
			toolspkg.ToolIDSessionWait,
			"session_wait",
			"Session Wait",
			"Wait for one bounded badge transition on a session authorized by workspace access policy. "+
				"To end your turn and be woken when one or more sessions settle, use compozy__monitor_create "+
				"with kind=session.",
			sessionWaitInputSchema,
			sessionWaitOutputSchema,
			toolspkg.RiskRead,
			true,
			false,
		),
		withResultViews(orchestrationDescriptor(
			toolspkg.ToolIDSessionSpawn,
			"session_spawn",
			"Session Spawn",
			"Create one governed child session with a required TTL, narrowed or inherited permissions, "+
				"an optional bound worktree, and an optional first prompt.",
			sessionSpawnInputSchema,
			sessionSpawnOutputSchema,
			toolspkg.RiskMutating,
			false,
			false,
		), sessionSpawnCompactOutputSchema, sessionSpawnOutputSchema),
		orchestrationDescriptor(
			toolspkg.ToolIDSessionStop,
			"session_stop",
			"Session Stop",
			"Stop another authorized session. Set include_children to stop all live descendants in its workspace and profile.",
			sessionStopInputSchema,
			sessionStopOutputSchema,
			toolspkg.RiskDestructive,
			false,
			true,
		),
	}
	return append(descriptors, sessionDecisionDescriptors()...)
}

func sessionDecisionDescriptors() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		orchestrationDescriptor(
			toolspkg.ToolIDApprovalList, "approval_list", "List pending approvals",
			"List held actions for your session and the sessions you started.",
			`{"type":"object","properties":{},"additionalProperties":false}`, approvalListOutputSchema,
			toolspkg.RiskRead, true, false,
		),
		orchestrationDescriptor(
			toolspkg.ToolIDApprovalCancel,
			"approval_cancel",
			"Cancel a pending approval",
			"Cancel one held action for your session or a session you started.",
			`{"type":"object","required":["approval_id"],"properties":{"approval_id":{"type":"string","minLength":1}},"additionalProperties":false}`,
			`{"type":"object","required":["approval_id","outcome"],"properties":{"approval_id":{"type":"string"},"outcome":{"const":"canceled"}},"additionalProperties":false}`,
			toolspkg.RiskMutating,
			false,
			false,
		),
		orchestrationDescriptor(
			toolspkg.ToolIDSessionApprove,
			"session_approve",
			"Session Approve",
			"Use approval_id and allow-once or reject-once for a held action of a direct child within your permissions. "+
				"Resolve one pending permission request on an authorized session. Use only the offered decisions. "+
				"For a reach question, allow-session covers one place. It approves the displayed action once. "+
				"Rejection blocks that place for the requesting session. A timeout stores no decision.",
			sessionApproveInputSchema,
			sessionApproveOutputSchema,
			toolspkg.RiskMutating,
			false,
			false,
		),
		orchestrationDescriptor(
			toolspkg.ToolIDSessionClarifyAnswer, "session_clarify_answer", "Session Clarify Answer",
			"Answer or cancel another authorized session's pending question. Use a one-based choice, text, "+
				"ordered answers with zero-based choice_index or text, or cancel alone.",
			sessionClarifyAnswerInputSchema, sessionClarifyAnswerOutputSchema, toolspkg.RiskMutating, false, false,
		),
		orchestrationDescriptor(
			toolspkg.ToolIDSessionPromptCancel, "session_prompt_cancel", "Session Prompt Cancel",
			"Cancel one in-flight prompt on another session without stopping it, subject to workspace access policy.",
			sessionTargetInputSchema, sessionPromptCancelOutputSchema, toolspkg.RiskMutating, false, false,
		),
	}
}

func orchestrationDescriptor(
	id toolspkg.ToolID,
	nativeName string,
	title string,
	description string,
	inputSchema string,
	outputSchema string,
	risk toolspkg.RiskClass,
	readOnly bool,
	destructive bool,
) toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		id, nativeName, title, description, inputSchema, risk, readOnly, destructive, false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, "orchestration"},
		[]string{nativeName, title},
	)
	descriptor.OutputSchema = json.RawMessage(outputSchema)
	return descriptor
}

const sessionTargetInputSchema = `{
	"type":"object",
	"required":["session_id"],
	"properties":{"session_id":{"type":"string","minLength":1}},
	"additionalProperties":false
}`

const sessionWaitInputSchema = `{
	"type":"object",
	"required":["session_id"],
	"properties":{
		"session_id":{"type":"string","minLength":1},
		"until":{
			"type":"array",
			"items":{
				"type":"string",
				"enum":[
					"waiting-for-input","waiting-for-auth","needs-attention","idle","done","running",
					"stopped","failed","hung","unhealthy"
				]
			},
			"uniqueItems":true
		},
		"timeout_ms":{"type":"integer","minimum":1,"maximum":1800000}
	},
	"additionalProperties":false
}`

const sessionWaitOutputSchema = `{
	"type":"object",
	"required":["session_id","outcome","waited_ms"],
	"properties":{
		"session_id":{"type":"string"},
		"outcome":{"type":"string","enum":["state-reached","timeout","session-gone","canceled","overflow"]},
		"state":{"type":"string"},
		"waited_ms":{"type":"integer","minimum":0},
		"revision":{"type":"integer","minimum":0}
	},
	"additionalProperties":false
}`

const sessionSpawnInputSchema = `{
	"type":"object",
	"required":["agent_name","ttl_seconds"],
	"properties":{
		"agent_name":{"type":"string","minLength":1},
		"provider":{"type":"string"},"model":{"type":"string"},
		"reasoning_effort":{"type":"string"},"speed":{"type":"string","enum":["normal","fast"]},
		"acp_options":{"type":"array","items":` + acpOptionSelectionInputSchema + `},
		"name":{"type":"string"},"workspace":{"type":"string","minLength":1},
		"prompt_overlay":{"type":"string"},"spawn_role":{"type":"string"},
		"ttl_seconds":{"type":"integer","minimum":1},
		"auto_stop_on_parent":{
			"type":"boolean",
			"description":"Stop the child when its parent stops. Defaults to true, also for a child in ` +
	`another workspace; a stopped child stays resumable and the operator can take it over."
		},
		"notify_creator":{"type":"boolean"},
		"inherit_permissions":{"type":"boolean"},
		"tools":{"type":"array","items":{"type":"string"},"uniqueItems":true},
		"toolsets":{"type":"array","items":{"type":"string","minLength":1},"uniqueItems":true},
		"skills":{"type":"array","items":{"type":"string"},"uniqueItems":true},
		"mcp_servers":{"type":"array","items":{"type":"string"},"uniqueItems":true},
		"workspace_paths":{"type":"array","items":{"type":"string"},"uniqueItems":true},
		"worktree":{"type":"string","minLength":1},
		"new_worktree":` + spawnNewWorktreeInputSchema + `,
		"prompt":{"type":"string","minLength":1},
		"idempotency_key":{"type":"string"}
	},
	"not":{"required":["worktree","new_worktree"]},
	"additionalProperties":false
}`

const spawnNewWorktreeInputSchema = `{
	"type":"object",
	"properties":{
		"name":{"type":"string"},"base_ref":{"type":"string"},"branch":{"type":"string"}
	},
	"additionalProperties":false
}`

const sessionSpawnOutputSchema = `{
	"type":"object",
	"required":["session_id","spawn_role","spawn_depth","ttl_expires_at","permissions"],
	"properties":{
		"session_id":{"type":"string"},"spawn_role":{"type":"string"},
		"spawn_depth":{"type":"integer","minimum":1},"ttl_expires_at":{"type":"string","format":"date-time"},
		"permissions":{
			"type":"object",
			"required":["tools","skills","mcp_servers","workspace_paths"],
			"properties":{
				"tools":{"type":"array","items":{"type":"string"}},
				"skills":{"type":"array","items":{"type":"string"}},
				"mcp_servers":{"type":"array","items":{"type":"string"}},
				"workspace_paths":{"type":"array","items":{"type":"string"}}
			},
			"additionalProperties":false
		},
		"worktree":{
			"type":"object",
			"required":["id","name","branch","path","created"],
			"properties":{
				"id":{"type":"string"},"name":{"type":"string"},"branch":{"type":"string"},
				"path":{"type":"string"},"base_sha":{"type":"string"},"created":{"type":"boolean"}
			},
			"additionalProperties":false
		},
		"prompt":{
			"type":"object",
			"required":["message_id","status"],
			"properties":{
				"message_id":{"type":"string"},"status":{"type":"string"},
				"reply_watch_id":{"type":"string"},"reply_watch_state":{"type":"string"},
				"error":{"type":"string"}
			},
			"additionalProperties":false
		}
	},
	"additionalProperties":false
}`

const sessionStopInputSchema = `{
 "type":"object","required":["session_id","wait"],
 "properties":{"session_id":{"type":"string","minLength":1},"wait":{"type":"boolean"},"include_children":{"type":"boolean"},"processes":` + sessionProcessPolicySchema + `},
 "additionalProperties":false
}`

const sessionStopOutputSchema = `{
 "type":"object","required":["session_id","state"],
 "properties":{
  "session_id":{"type":"string"},"state":{"enum":["stopping","stopped"]},
  "status":{"type":"string"},
  "verified":{"type":"boolean"},"escalated":{"type":"boolean"},
  "stop_cause":{"type":"string"},"phase":{"enum":["cooperative","forced","killed"]},
  "stopped_after":{"type":"string"},"attention":{"const":"stop_verification_failed"}
 },
 "additionalProperties":false
}`

const approvalListOutputSchema = `{
	"type":"object","required":["approvals"],"additionalProperties":false,
	"properties":{
		"approvals":{"type":"array","items":{
			"type":"object","additionalProperties":false,
			"required":["approval_id","session_id","tool_id","expires_at"],
			"properties":{
				"approval_id":{"type":"string"},"session_id":{"type":"string"},
				"tool_id":{"type":"string"},"expires_at":{"type":"string"},
				"title":{"type":"string"},"reason":{"type":"string"},
				"subject":{"type":"string"},"requested_at":{"type":"string"}
			}
		}}
	}
}`

const sessionApproveInputSchema = `{
	"type":"object",
	"required":["decision"],
	"if":{"required":["approval_id"]},
	"then":{
		"not":{"required":["request_id"]},
		"properties":{"decision":{"enum":["allow-once","reject-once"]}}
	},
	"else":{"required":["session_id","request_id"]},
	"properties":{
		"session_id":{"type":"string","minLength":1},"request_id":{"type":"string","minLength":1},
		"approval_id":{"type":"string","minLength":1},
		"decision":{"type":"string","enum":["allow-once","allow-session","allow-always","reject-once","reject-always"]}
	},
	"additionalProperties":false
}`

const sessionApproveOutputSchema = `{
	"type":"object",
	"required":["outcome"],
	"oneOf":[{"required":["request_id"]},{"required":["approval_id"]}],
	"properties":{
		"outcome":{"type":"string","enum":["applied","already-resolved","resolved-after-restart","queue-full"]},
		"approval_id":{"type":"string"},"request_id":{"type":"string"},` +
	`"decision":{"type":"string"},"resolved_decision":{"type":"string"}
	},
	"additionalProperties":false
}`

const sessionClarifyAnswerInputSchema = `{
"type":"object","required":["session_id","request_id"],
"properties":{
"session_id":{"type":"string","minLength":1},"request_id":{"type":"string","minLength":1},
"choice":{"type":"integer","minimum":1},"text":{"type":"string","minLength":1,"maxLength":4000},
"cancel":{"type":"boolean","const":true},
"answers":{"type":"array","minItems":1,"maxItems":20,
 "items":{"type":"object","properties":{
  "choice_index":{"type":"integer","minimum":0},"text":{"type":"string","minLength":1,"maxLength":4000}
 },"oneOf":[{"required":["choice_index"]},{"required":["text"]}],"additionalProperties":false}}
},
"not":{"anyOf":[
 {"not":{"anyOf":[{"required":["choice"]},{"required":["text"]},{"required":["cancel"]},{"required":["answers"]}]}},
 {"required":["choice","text"]},{"required":["choice","cancel"]},{"required":["choice","answers"]},
 {"required":["text","cancel"]},{"required":["text","answers"]},{"required":["cancel","answers"]}
]},
"additionalProperties":false
}`

const sessionClarifyAnswerOutputSchema = `{
	"type":"object",
	"required":["outcome","request_id"],
	"properties":{
		"outcome":{"type":"string","enum":["answered","canceled","already-resolved","resolved-after-restart","queue-full"]},
		"request_id":{"type":"string"},"resolved_answer":{"type":"string"}
	},
	"additionalProperties":false
}`

const sessionPromptCancelOutputSchema = `{
	"type":"object",
	"required":["session_id","outcome"],
	"properties":{
		"session_id":{"type":"string"},"outcome":{"type":"string","enum":["canceled","nothing-in-flight"]},
		"turn_id":{"type":"string"}
	},
	"additionalProperties":false
}`

const sessionCompactOutputSchema = `{"type":"object","required":["session_id","prompt_id","command","status"],"properties":{"session_id":{"type":"string"},"prompt_id":{"type":"string"},"command":{"type":"string","enum":["compact","compress"]},"status":{"type":"string","const":"accepted"}},"additionalProperties":false}`
