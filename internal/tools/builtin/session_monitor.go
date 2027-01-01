package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	monitorKeyword = "monitor"
	wakeKeyword    = "wake"
)

func sessionMonitorDescriptors() []toolspkg.Descriptor {
	create := monitorCreateDescriptor()
	create.OutputSchema = json.RawMessage(monitorOutputSchema)

	list := nativeDescriptor(
		toolspkg.ToolIDMonitorList,
		"monitor_list",
		"Monitor List",
		"List this session's monitors: active ones first, then delivering (wake retrying a full wake entry), "+
			"fired, canceled, undelivered, or interrupted (a daemon restart ended the watch and its owner could not "+
			"be resumed) ones from the last hour.",
		emptyInputSchema,
		toolspkg.RiskRead,
		true,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, monitorKeyword},
		[]string{"list monitors", "pending wakeups"},
	)
	list.OutputSchema = json.RawMessage(monitorListOutputSchema)
	list.ConcurrencySafe = true

	cancel := nativeDescriptor(
		toolspkg.ToolIDMonitorCancel,
		"monitor_cancel",
		"Monitor Cancel",
		"Cancel one active monitor owned by this session so it never wakes the session again. "+
			"It does not stop the watched terminal process.",
		monitorCancelInputSchema,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, monitorKeyword},
		[]string{"cancel monitor", "cancel wakeup"},
	)
	cancel.OutputSchema = json.RawMessage(monitorOutputSchema)
	return []toolspkg.Descriptor{create, list, cancel}
}

func monitorCreateDescriptor() toolspkg.Descriptor {
	return nativeDescriptor(
		toolspkg.ToolIDMonitorCreate,
		"monitor_create",
		"Monitor Create",
		"Register a daemon-owned monitor that wakes this session with a new turn when the condition fires. Use it "+
			"only from a CompozyOS session execution. Claude provider-native subagents cannot receive monitor wakes; "+
			"their registrations are refused by the provider hook. Return pending work and any terminal_id to the parent "+
			"so it can register and resume the subagent, or use a separate CompozyOS child session. Use it "+
			"for every wait on external work, inside or outside your turn: pull request checks and reviews, deploys, "+
			"builds, polling remote state, or a delay. kind=pull_request is the wait for a pull request: the daemon "+
			"reads its forge about once a minute and wakes you when merge conflicts appear, checks fail, "+
			"all checks finish, a new review or "+
			"unresolved thread arrives, or the pull request merges or closes. It selects branch, by default this "+
			"session's branch, refuses a default branch, and stays armed across wakes until a pull request it saw "+
			"open ends, timeout_seconds expires, or you cancel it; you decide when delivery is done. kind=terminal watches a "+
			"terminal_id from compozy__terminal_exec (still_running) or compozy__terminal_open until it exits or its "+
			"output matches a pattern; kind=timer fires once after "+
			"delay_seconds. Use kind=browser to watch a tab in this workspace and profile. Set tab_id and until. "+
			"kind=session watches other sessions authorized by workspace access policy in "+
			"target_session_ids until any or all of them reach states (one wake with each session's state; failed, "+
			"stopped, or deleted sessions always count). Sessions with queued input are still working. A target is "+
			"read as it is now, and a condition that already holds fires at once. "+
			"Use next-idle instead of idle to wait for the next turn to settle. Access is checked again before wakes. "+
			"revoked targets are reported as unknown with access_denied. Foreign names are secret-redacted. "+
			"Pull-request and terminal monitors stay in the caller workspace and profile. Use it instead of shell watches such "+
			"as gh pr checks --watch, sleep loops, polling, or provider-internal background tasks, Monitor, and "+
			"ScheduleWakeup — those cannot wake a CompozyOS session. After registering, keep working on steps that do "+
			"not depend on it; end your turn only when every remaining step waits on a registered monitor or subagent. "+
			"The wake arrives as a [COMPOZY MONITOR - NOT USER INPUT] message. If the session is busy the wake queues "+
			"behind the current turn. Other remote state has no polling kind: run its bounded watch command with "+
			"compozy__terminal_exec, monitor that terminal, and set timeout_seconds past the expected wait. Registering "+
			"the same terminal request (including timeout and description), or the same branch for kind=pull_request, "+
			"again returns the existing monitor instead of adding a second wake.",
		monitorCreateInputSchema,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{sessionsSessionsKey, monitorKeyword, wakeKeyword},
		[]string{
			"monitor background command",
			"wait for CI",
			"watch pr checks",
			"watch pull request reviews",
			"wait for deploy",
			"wake me when done",
			"watch terminal",
			"watch browser tab",
			"schedule wakeup",
			"notify on exit",
			"wait for sessions",
			"wake when all sessions finish",
		},
	)
}

const monitorCreateInputSchema = `{
	"type":"object",
	"required":["kind","description"],
	"properties":{
		"kind":{"type":"string","enum":["terminal","timer","pull_request","session","browser"]},
		"description":{"type":"string","minLength":1,"maxLength":200,
			"description":"What this monitor waits for; echoed back in the wake."},
		` + terminalRunProperty + `,
 "terminal_id":` + terminalIDPropertySchema + `,
		"tab_id":{"type":"string","pattern":"^brw_[0-9a-z]+$",
			"description":"For browser monitors, specify the tab ID from this workspace and profile."},
		"until":{"type":"string","enum":["exit","match","any","all","console_error","http_error","url_match","text_match"],
			"description":"Terminal monitors use exit (default) or match. Session monitors use all (default) or any. ` +
	`Browser monitors require console_error, http_error, url_match or text_match."},
		"status_min":{"type":"integer","minimum":400,"maximum":599,
			"description":"Minimum HTTP status for http_error only. The default is 400."},
		"pattern":{"type":"string","minLength":1,"maxLength":512,
			"description":"Specify a Go regular expression for match, url_match or text_match."},
		"branch":{"type":"string","minLength":1,"maxLength":255,
			"description":"pull_request monitors only; defaults to this session's branch. Use owner:branch for a GitHub fork."},
		"timeout_seconds":{"type":"integer","minimum":1,"maximum":86400,
			"description":"Defaults: terminal and browser 1800 (max 21600), session 7200 (max 21600), ` +
	`pull_request 21600 (max 86400). A timeout still wakes you."},
		"delay_seconds":{"type":"integer","minimum":5,"maximum":86400,"description":"Timer monitors only."},
		"target_session_ids":{"type":"array","minItems":1,"maxItems":32,
			"items":{"type":"string","minLength":1},
			"description":"Session monitors only: other session IDs to read under workspace access policy."},
		"states":{"type":"array","minItems":1,"uniqueItems":true,
			"items":{"type":"string","enum":["idle","next-idle","waiting-for-input","waiting-for-auth","needs-attention",
				"hung","stopped","failed"]},
			"description":"Session monitors only: use next-idle for a new settlement. Omit for the default states."}
	},
	"additionalProperties":false
}`

const monitorCancelInputSchema = `{
	"type":"object",
	"required":["monitor_id"],
	"properties":{"monitor_id":{"type":"string","pattern":"^mon-[0-9a-f]{12}$"}},
	"additionalProperties":false
}`

const monitorItemSchema = `{
	"type":"object",
	"required":["monitor_id","session_id","kind","description","status","created_at","deadline_at"],
	"properties":{
		"monitor_id":{"type":"string"},
		"computer_id":{"type":"string"},
		"session_id":{"type":"string"},
		"kind":{"type":"string","enum":["terminal","timer","pull_request","session","browser"]},
		"description":{"type":"string"},
		` + terminalRunProperty + `,
 "terminal_id":{"type":"string"},
		"tab_id":{"type":"string"},
		"status_min":{"type":"integer"},
		"until":{"type":"string"},
		"pattern":{"type":"string"},
		"branch":{"type":"string"},
		"status":{"type":"string","enum":["active","delivering","fired","canceled","undelivered","interrupted"]},
		"created_at":{"type":"string","format":"date-time"},
		"deadline_at":{"type":"string","format":"date-time"},
		"fired_at":{"type":"string","format":"date-time"},
		"reason":{"type":"string"},
		"exit_code":{"type":"integer"},
		"fire_count":{"type":"integer"},
		"last_fired_at":{"type":"string","format":"date-time"},
		"target_session_ids":{"type":"array","items":{"type":"string"}},
		"states":{"type":"array","items":{"type":"string"}},
		"targets":{"type":"array","items":{
			"type":"object",
			"required":["session_id","state","matched"],
			"properties":{
				"session_id":{"type":"string"},
				"name":{"type":"string"},
				"state":{"type":"string"},
				"matched":{"type":"boolean"}
			}
		}}
	}
}`

const monitorOutputSchema = `{
	"type":"object",
	"required":["monitor"],
	"properties":{"monitor":` + monitorItemSchema + `}
}`

const monitorListOutputSchema = `{
	"type":"object",
	"required":["monitors"],
	"properties":{"monitors":{"type":"array","items":` + monitorItemSchema + `}}
}`
