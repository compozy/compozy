package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

const moveToolVerb = "move"

func sessionComputerMoveDescriptors() []toolspkg.Descriptor {
	descriptor := func(
		id toolspkg.ToolID, name, title, description, schema string, risk toolspkg.RiskClass,
	) toolspkg.Descriptor {
		return nativeDescriptor(id, name, title, description, schema, risk, risk == toolspkg.RiskRead,
			risk == toolspkg.RiskDestructive, false, []toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
			[]string{descriptorKeywordSession, "computer", moveToolVerb}, nil)
	}
	return []toolspkg.Descriptor{
		descriptor(
			toolspkg.ToolIDSessionComputerMoveReleaseCheckout,
			"session_computer_move_release_checkout",
			"Release Moved Session Worktree",
			"Preview the worktree retained by a moved session. Provide the preview digest to remove it after review. "+
				"Only an operator can use this tool.",
			`{"type":"object","required":["session_id"],"properties":{"session_id":{"type":"string","minLength":1},"preview_digest":{"type":"string","minLength":1}},"additionalProperties":false}`,
			toolspkg.RiskDestructive,
		),
		descriptor(
			toolspkg.ToolIDSessionComputerMoveStart,
			"session_computer_move_start",
			"Move Session To Computer",
			"Start moving a session to another computer. The local operator must confirm the writers listed in preflight. "+
				"Set wait to return after the move settles.",
			moveComputerStartSchema,
			toolspkg.RiskDestructive,
		),
		descriptor(
			toolspkg.ToolIDSessionComputerMoveStatus,
			"session_computer_move_status",
			"Read Computer Move Status",
			"Read a move by move_id or list open moves with state open. Status never starts or adopts a move.",
			`{"type":"object","properties":{"move_id":{"type":"string","minLength":1},"state":{"type":"string","enum":["open"]}},"additionalProperties":false}`,
			toolspkg.RiskRead,
		),
		descriptor(
			toolspkg.ToolIDSessionComputerMovePropose,
			"session_computer_move_propose",
			"Propose a Computer Move",
			"Ask the operator to move your session to another computer. End your turn after proposing.",
			`{"type":"object","properties":{"computer":{"type":"string"},"continuation_prompt":{"type":"string","maxLength":16384},"reason":{"type":"string","maxLength":1024}},"additionalProperties":false}`,
			toolspkg.RiskMutating,
		),
		descriptor(
			toolspkg.ToolIDSessionComputerMoveConfirm,
			"session_computer_move_confirm",
			"Confirm Computer Move Writers",
			"Confirm the revised writer list for a pending session move. Only the local operator can confirm.",
			`{"type":"object","required":["move_id","writers_revision","confirmed_writers"],"properties":{"move_id":{"type":"string","minLength":1},"writers_revision":{"type":"integer","minimum":1},"confirmed_writers":{"type":"array","items":{"type":"string"}}},"additionalProperties":false}`,
			toolspkg.RiskDestructive,
		),
		descriptor(
			toolspkg.ToolIDSessionComputerMoveCancel,
			"session_computer_move_cancel",
			"Cancel Computer Move",
			"Cancel a session move by move_id or dismiss a pending proposal by request_id. "+
				"Set exactly one ID. Only the local operator can cancel.",
			`{"type":"object","properties":{"move_id":{"type":"string","minLength":1},"request_id":{"type":"string","minLength":1}},"additionalProperties":false}`,
			toolspkg.RiskMutating,
		),
	}
}

const moveComputerStartSchema = `{
	"type":"object",
	"required":["source","target"],
	"properties":{
		"source":{
			"type":"object","required":["session_id"],"additionalProperties":false,
			"properties":{"computer":{"type":"string"},"session_id":{"type":"string","minLength":1}}
		},
		"target":{
			"type":"object","required":["computer"],"additionalProperties":false,
			"properties":{"computer":{"type":"string","minLength":1},"profile":{"type":"string"}}
		},
		"message":{"type":"string"},
		"add_project":{"type":"boolean","description":"Clone the source project on the target when it is missing."},
		"release_retained":{
			"type":["object","null"],"required":["worktree_id","preview_digest"],"additionalProperties":false,
			"properties":{"worktree_id":{"type":"string"},"preview_digest":{"type":"string"}}
		},
		"confirmed_writers":{"type":"array","items":{"type":"string"}},
		"request_id":{"type":"string"},
		"idempotency_key":{"type":"string"},
		"wait":{"type":"boolean","default":false}
	},
	"additionalProperties":false
}`
