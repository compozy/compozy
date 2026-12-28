package swarm

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	sdk "github.com/compozy/compozy/sdk/go"
)

const (
	schemaObjectStart = `{"type":"object","additionalProperties":false,`
	operatorSwarmID   = `"swarm_id":{"type":"string","description":"Required when an operator calls ` +
		`without a selected participant session. The runtime infers it from a participant session."}`
	runtimeProps = `"properties":{` +
		`"provider":{"type":"string","description":"Provider name (for example claude, codex, or agy)."},` +
		`"model":{"type":"string","description":"Optional model identifier supported by the provider."},` +
		`"reasoning_effort":{"type":"string",` +
		`"description":"Optional reasoning effort level supported ` +
		`by the provider and model."}}`
)

func schemaMaxLength(limit int) string { return `,"maxLength":` + strconv.Itoa(limit) }

func schemaEnum(values []string) string {
	return `{"type":"string","enum":["` + strings.Join(values, `","`) + `"]`
}

func headlineSchema(description string) string {
	return `{"type":"string"` + schemaMaxLength(maxHeadline) + `,"description":"` + description +
		` Use one line of up to 120 characters."}`
}

func schemaBounds(minimum, maximum int) string {
	return `,"minimum":` + strconv.Itoa(minimum) + `,"maximum":` + strconv.Itoa(maximum)
}

func runtimeSchema(description string) string {
	return schemaObjectStart + `"required":["provider"],"description":"` + description + `",` + runtimeProps + `}`
}

func nullableRuntimeSchema(description string) string {
	return strings.Replace(runtimeSchema(description), `"type":"object"`, `"type":["object","null"]`, 1)
}

func registerTools(ext *sdk.Extension, p *provider) error {
	return errors.Join(
		registerCoreTools(ext, p),
		registerFeedTools(ext, p),
		registerInspectTools(ext, p),
		registerLifecycleTools(ext, p),
	)
}

func registerCoreTools(ext *sdk.Extension, p *provider) error {
	return errors.Join(
		register(ext, p, "start",
			"Start a swarm from your session, or return the open or paused swarm your session already leads.",
			json.RawMessage(schemaObjectStart+`"required":["objective","request_id"],"properties":{`+
				`"landing_worktree_id":{"type":"string","minLength":1,"description":"Managed integration checkout for direct members and merge checks. Defaults to the lead checkout."},`+
				`"objective":{"type":"string"`+schemaMaxLength(maxObjectiveBytes)+`,"description":"Operator objective for the swarm, up to `+
				`8,192 bytes. Preserve the operator's wording."},`+
				`"title":{"type":"string","description":"Optional short swarm title for the UI, up to `+
				`80 characters. Defaults to the first 60 characters of objective."},`+
				`"request_id":{"type":"string","description":"Unique idempotency key for this call. `+
				`Reuse the same value when you retry an interrupted call."}}}`),
			false, p.start),
		register(ext, p, "plan",
			"Set the title, objective line, or assignment groups of your open swarm.",
			json.RawMessage(schemaObjectStart+`"properties":{`+
				`"title":{"type":"string","description":"Optional short swarm title, up to 80 characters. `+
				`An empty string resets to the default title from objective."},`+
				`"objective_line":{"type":"string","description":"Optional one-line objective summary `+
				`shown in the Swarm panel, up to 160 characters."},`+
				`"groups":{"type":"array","maxItems":`+strconv.Itoa(maxGroups)+`,"description":"Optional replacement list of up to 8 assignment `+
				`groups. Omitting a prior group clears that group from its members.",`+
				`"items":{"type":"object","additionalProperties":false,"required":["name","title"],`+
				`"properties":{`+
				`"name":{"type":"string","description":"Group mention name (@name). Use 1 to 32 lowercase `+
				`letters, digits, or hyphens, starting with a letter. Reserved names (all, lead, `+
				`operator, everyone, system) and member names stay unavailable."},`+
				`"title":{"type":"string","description":"Human-readable group heading shown in the `+
				`Swarm panel."},`+
				`"kind":`+schemaEnum(groupKinds)+`,"description":"Optional kind of work in this group. `+
				`It selects the group icon in the Swarm panel."}}}}}}`),
			false, plan),
		register(ext, p, "add",
			"Add a member or helper with a public brief and working copy, then admit its first prompt.",
			json.RawMessage(schemaObjectStart+
				`"required":["name","assignment","brief","workspace","request_id"],"properties":{`+
				`"name":{"type":"string","description":"Unique roster name for @mentions. Use 1 to 32 `+
				`lowercase letters, digits, or hyphens, starting with a letter. Reserved names (all, `+
				`lead, operator, everyone, system) and prior names stay unavailable."},`+
				`"assignment":{"type":"string","description":"Short one-line label for the member's task `+
				`shown in status and the panel. Swarm shortens it to 120 characters."},`+
				`"brief":{"type":"string"`+schemaMaxLength(maxBrief)+`,"description":"Self-contained assignment instructions, up to `+
				`131,072 bytes. Swarm posts this brief publicly on the feed and sends it as the member's `+
				`first prompt."},`+
				`"group":{"type":"string","description":"Optional group name from ext__swarm__plan so `+
				`@group wakes this member and groups it in the panel."},`+
				`"workspace":{"type":"string","enum":["own","shared"],"description":"Working copy mode. `+
				`Choose own for a separate Git working copy from the landing commit, which `+
				`retire removes only after its HEAD merges into the landing checkout. Choose shared to `+
				`use the landing checkout directly. The caller checkout is the default."},`+
				`"runtime":`+nullableRuntimeSchema("Optional runtime override for this member. Omit it or pass null "+
				"to inherit the caller's effective runtime unless the operator asks for another or quota requires it. "+
				"Pass an object, not a JSON string.")+`,`+
				`"agent":{"type":"string","description":"Optional agent definition name for the child `+
				`session. Defaults to swarm-member."},`+
				`"request_id":{"type":"string","description":"Unique idempotency key for this member. `+
				`Reuse the same value when you retry an interrupted call."}}}`),
			false, p.add),
		register(ext, p, "restart",
			"Replace the session of a live member with a new one that has a fresh context. "+
				"The name, working copy, branch, commits and uncommitted files stay. The earlier session is stopped and archived.",
			json.RawMessage(schemaObjectStart+`"required":["name","brief","request_id"],"properties":{`+
				`"name":{"type":"string","description":"Roster name of a live member or your own helper."},`+
				`"brief":{"type":"string"`+schemaMaxLength(maxBrief)+`,"description":"Public instructions for the new `+
				`session. Use 1 to 131,072 bytes."},`+
				`"assignment":{"type":"string","description":"Optional title. Swarm shortens it to 120 characters."},`+
				`"runtime":`+nullableRuntimeSchema("Optional runtime. The default is the present runtime of the member.")+`,`+
				`"request_id":{"type":"string","description":"Unique request ID of up to 256 bytes. `+
				`Use the same ID for each retry."}}}`),
			false, p.restart),
	)
}

func registerFeedTools(ext *sdk.Extension, p *provider) error {
	return errors.Join(
		register(ext, p, "post",
			"Post a numbered message to the feed and wake each addressed member or group.",
			json.RawMessage(`{"type":"object","additionalProperties":true,"required":["text"],"properties":{`+
				`"text":{"type":"string"`+schemaMaxLength(maxMessageBytes)+`,"description":"Message body, up to 32,768 bytes. Use @name, `+
				`@group, or @all (lead or operator only) to wake targets. Use @operator to flag the `+
				`message for the operator. It wakes no session. Use #seq to cite earlier messages."},`+
				`"kind":{"type":"string","enum":["note","blocked","error","question","decision","handoff"],`+
				`"description":"Message kind. Defaults to note. The kinds note, question, decision, and handoff `+
				`wake explicit @mentions only. Both blocked and error from a member or helper also wake the lead `+
				`automatically. Mention the member that you wait for in blocked. Mention @operator in a question `+
				`that only the operator can answer."},`+
				`"headline":`+headlineSchema("Optional closed line of this message in the Swarm panel, in plain words.")+`,`+
				`"reply_to":{"type":"integer","minimum":1,"description":"Optional number of the earlier message `+
				`that this one answers. It sets the thread and answers that question or wait."},`+
				`"via":{"type":"string","enum":["panel"],"description":"Operator only. The Swarm panel sets it `+
				`on messages from its composer."},`+
				`"as_member":{"type":"boolean","description":"Operator only. Set true to post as the member session `+
				`that you selected. The feed keeps reported_by: operator."},`+
				`"request_id":{"type":"string","description":"Unique idempotency key for this post. `+
				`Reuse the same value on retry. Omit only when an operator calls this tool on a session."},`+
				`"swarm_id":{"type":"string","description":"Required when an operator posts without a `+
				`selected participant session. Participants always post to their own swarm."},`+
				`"captures":`+captureSchema+`}}`),
			false, post),
		register(ext, p, "read",
			"Read feed messages oldest first. Call without arguments to read unread messages and "+
				"advance your participant cursor.",
			json.RawMessage(schemaObjectStart+`"properties":{`+
				`"after":{"type":"integer","minimum":0,"description":"Return messages with sequence `+
				`numbers strictly greater than this value. Defaults to your read cursor, or 0 for `+
				`nonparticipants."},`+
				`"limit":{"type":"integer","minimum":1,"description":"Maximum messages to return in one `+
				`page. Defaults to 20, caps at 100, and may return fewer to stay under 256 KiB."},`+
				`"author":{"type":"string","description":"Optional filter for one exact author roster `+
				`name, such as lead, operator, or a member name."},`+
				`"kind":{"type":"string","description":"Optional filter for one feed message kind: brief, `+
				`note, blocked, done, error, question, decision, handoff, or system."},`+
				`"highlights":{"type":"boolean","description":"Set true to return only questions, decisions, handoffs, `+
				`blocked, error, and done messages, and messages to or from the operator. Combine it with author, after, `+
				`and limit, but not with kind or seq. As a filter, it leaves your read cursor unchanged by default."},`+
				`"mentions_me":{"type":"boolean","description":"Set true to return only messages that `+
				`mention your roster name. Filtered reads leave your read cursor unchanged by default."},`+
				`"seq":{"type":"integer","minimum":1,"description":"Read one exact message by sequence `+
				`number, ignoring after, limit, and filters. Never moves your read cursor."},`+
				`"view":{"type":"string","enum":["full","focus"],"description":"Use focus to receive the full text of `+
				`messages that mention, name, or are cited to you, or come from the operator. Other messages are cut to `+
				`500 bytes with excerpt: true. Read one in full with seq. Defaults to full. Applies to participants."},`+
				`"advance":{"type":"boolean","description":"Override whether to move your read cursor to `+
				`the last returned message. Defaults to true for unfiltered reads and false for filtered `+
				`reads. Setting seq disables cursor updates."},`+
				`"swarm_id":{"type":"string","description":"Required when calling from outside a `+
				`participant session without a selected participant. The runtime infers it for `+
				`participants. Outside reads never move any cursor."}}}`),
			false, read),
		register(ext, p, "done",
			"Report a finished assignment with working copy branch stats and wake the lead. "+
				"If the result lists unread_mentions, read those messages first. Otherwise end your turn.",
			json.RawMessage(schemaObjectStart+`"required":["summary","request_id"],"properties":{`+
				`"summary":{"type":"string"`+schemaMaxLength(maxMessageBytes)+`,"description":"Concise completion report, up to 32,768 bytes, `+
				`with outcome, changed paths, key signatures, commits, and check results."},`+
				`"headline":`+headlineSchema("Optional result of your assignment in plain words, for a person who scans the panel.")+`,`+
				`"request_id":{"type":"string","description":"Unique idempotency key for this completion `+
				`report. Reuse the same value on retry."},`+
				`"captures":`+captureSchema+`}}`),
			false, done),
	)
}

func registerInspectTools(ext *sdk.Extension, p *provider) error {
	return errors.Join(
		register(ext, p, "status",
			"Read the swarm roster, assignment progress, wake counts, token usage, kept working copies, limits, and "+
				"the result of a finished swarm. "+
				"Each member reports its activity, last turn, last message, unread messages, and provider error.",
			json.RawMessage(schemaObjectStart+`"properties":{`+
				`"compact":{"type":"boolean","description":"Set true to omit the objective text and members in state `+
				`retired or add_failed. Omit previous session IDs. The counts still include them."},`+
				`"swarm_id":{"type":"string","description":"Required when calling from outside a `+
				`participant session without a selected participant. The runtime infers it for `+
				`participants."}}}`),
			true, status),
		register(ext, p, "list",
			"List open, paused, then finished swarms in this workspace and profile. Each group lists the newest first.",
			json.RawMessage(schemaObjectStart+`"properties":{`+
				`"state":{"type":"string","enum":["open","paused","finished"],"description":"Optional `+
				`filter for one swarm state: open, paused, or finished."},`+
				`"swarm_id":{"type":"string","description":"Optional swarm ID to return one specific swarm."},`+
				`"limit":{"type":"integer"`+schemaBounds(1, maxSwarmListLimit)+`,"description":"Number of swarms per page. Defaults to 50."},`+
				`"cursor":{"type":"string","description":"Pass next_cursor from the previous page."}}}`),
			true, list),
		register(ext, p, "settings",
			"Operator only. Read or change defaults for future swarms in this workspace and profile.",
			json.RawMessage(schemaObjectStart+`"properties":{`+
				`"get":{"type":"boolean","description":"Set true to read current defaults without `+
				`changing them. Do not combine get with set."},`+
				`"set":{"type":"object","additionalProperties":false,"description":"New default values `+
				`for future swarms. Existing swarms keep their current limits.","properties":{`+
				`"default_live_members":{"type":"integer"`+schemaBounds(1, maxLiveMembers)+`,"description":"Default maximum live and adding `+
				`members per swarm, from 1 to 64."},`+
				`"default_spend_tokens":{"type":["integer","null"],"minimum":1,"description":"Optional default `+
				`token cap per swarm. Unset by default. Pass null to clear the cap."},`+
				`"helpers":{"type":"boolean","description":"Set true to let members in future swarms add `+
				`helpers by default."},`+
				`"stall_minutes":{"type":"integer"`+schemaBounds(1, maxStallMinutes)+`,"description":"Quiet minutes before the lead receives `+
				`a stall notice and a second interval marks status stalled, from 1 to 60."},`+
				`"finished_retention_days":{"type":"integer"`+schemaBounds(0, maxRetentionDays)+`,"description":"Days to keep finished swarms. Retention is off by default (0). Set a positive limit to enable expiry."}}}}}`),
			false, configure),
		register(ext, p, "panel_read",
			"Read the Swarm panel data tree for a lead or member session.",
			json.RawMessage(schemaObjectStart+`"required":["session_id"],"properties":{`+
				`"session_id":{"type":"string","description":"Lead or member session ID belonging to the `+
				`swarm whose Swarm panel to read."},`+
				`"tab":{"type":"string","description":"Optional panel tab to read or page, such as `+
				`overview, activity, messages, or members. The value progress still works, and v0.10.0 removes it."},`+
				`"after":{"type":"integer","minimum":0,"description":"Optional nonnegative message `+
				`sequence cursor for paging the messages tab."},`+
				`"limit":{"type":"integer"`+schemaBounds(1, panelFeedLimit)+`,"description":"Optional page size `+
				`for the messages tab, from 1 to 200 (defaults to 50)."},`+
				`"swarm_id":{"type":"string","description":"Optional for the operator or the lead reading `+
				`its own session to select an earlier swarm of session_id. Required for other callers `+
				`outside the swarm."},`+
				`"part":{"type":"string","minLength":1,"description":"A part value from an earlier read: the rest `+
				`of a cut text, one member, or an older page. The value has its swarm. Do not combine it with tab, `+
				`after or limit."},`+
				`"cursor":{"type":"string","minLength":1,"description":"The next value of the part read before. `+
				`Use it only with part."}}}`),
			true, panelRead),
	)
}

func registerLifecycleTools(ext *sdk.Extension, p *provider) error {
	control := json.RawMessage(schemaObjectStart + `"properties":{` + operatorSwarmID + `}}`)
	member := func(nameDesc, extra string) json.RawMessage {
		return json.RawMessage(schemaObjectStart + `"required":["name"],"properties":{` +
			operatorSwarmID + `,"name":{"type":"string","description":"` + nameDesc + `"}` + extra + `}}`)
	}
	return errors.Join(
		register(ext, p, "retire",
			"Permanently stop and archive a member and its helpers. "+
				"Remove its own working copy only when clean and merged into the landing checkout.",
			member(
				"Roster name of the member or helper to retire. Cannot target lead "+
					"(use ext__swarm__finish to close the swarm).",
				`,"reason":{"type":"string"`+schemaMaxLength(
					maxMessageBytes,
				)+`,"description":"Optional short retirement reason recorded `+
					`as a system message in the feed, up to 32,768 bytes."}`+
					`,"request_id":{"type":"string","description":"Accepted and ignored. A repeated call for the same `+
					`name returns the recorded result."}`,
			),
			false, retire),
		register(ext, p, "stop_member",
			"Stop one live member's current turn while keeping it in the swarm.",
			member("Roster name of the live member or helper whose running turn to stop.", ""),
			false, stopMember),
		register(ext, p, "set_runtime",
			"Save a new runtime for a live member's next turn without retiring it.",
			json.RawMessage(schemaObjectStart+`"required":["name","runtime"],"properties":{`+
				operatorSwarmID+`,"name":{"type":"string","description":"Roster name of the live member `+
				`or helper whose next-turn runtime to change."},`+
				`"runtime":`+runtimeSchema("Runtime selection for the member's next turn. "+
				"Pass a valid provider name.")+`}}`),
			false, setRuntime),
		register(ext, p, "pause",
			"Pause the swarm, hold new and queued swarm wakes, and let running turns finish.",
			control, false, pause),
		register(ext, p, "resume",
			"Reopen a paused swarm and deliver its held wakes.",
			control, false, resume),
		register(ext, p, "stop",
			"Pause the swarm, hold wakes, and stop all running member turns.",
			control, false, stop),
		registerResultTools(ext, p),
		register(ext, p, "limits",
			"Read or change live-member, token-spend, or helper limits for this open or paused swarm.",
			json.RawMessage(schemaObjectStart+`"properties":{`+operatorSwarmID+`,`+
				`"live_members":{"type":"integer"`+schemaBounds(1, maxLiveMembers)+`,"description":"New maximum live and adding members `+
				`for this swarm, from 1 to 64 and at least the current occupied count."},`+
				`"spend_tokens":{"type":["integer","null"],"minimum":1,"description":"New token cap for this `+
				`swarm as a positive integer, or null to clear the cap. Swarm pauses when known usage `+
				`reaches this cap."},`+
				`"helpers":{"type":"boolean","description":"Set true to let live members in this swarm `+
				`add helpers, or false to disable helpers."}}}`),
			false, changeLimits),
	)
}

// registerResultTools declares how a swarm ends and what the operator does with the end.
func registerResultTools(ext *sdk.Extension, p *provider) error {
	return errors.Join(
		register(ext, p, "finish",
			"Close the swarm, retire remaining members, record the result, and leave the feed read-only. "+
				"Give outcome, result, links, proof and left, so the operator sees what the swarm delivered. "+
				"The original lead can cancel an interrupted start with a landing worktree. "+
				"Use outcome "+string(outcomeCancelled)+".",
			json.RawMessage(schemaObjectStart+`"properties":{`+
				operatorSwarmID+`,"summary":{"type":"string"`+schemaMaxLength(maxMessageBytes)+`,"description":"Final summary recorded in `+
				`the feed and panel, up to 32,768 bytes. Required, unless the operator sets derive_outcome."},`+
				`"outcome":{"type":"string","description":"End state: delivered, partly or `+string(outcomeCancelled)+`. Omit it when `+
				`none of them is correct."},`+
				`"result":{"type":"string","description":"One sentence for a person without technical knowledge: what `+
				`the swarm achieved. One line, up to 200 characters."},`+
				`"links":{"type":"array","description":"Where the result is, up to 8 links. Put the most important `+
				`link first.","items":{"type":"object","additionalProperties":false,"required":["label","url"],`+
				`"properties":{"label":{"type":"string","description":"Button text, up to 80 characters."},`+
				`"url":{"type":"string","description":"An http or https URL, up to 2,048 characters."}}}},`+
				`"proof":{"type":"string","description":"What proves the result, such as the checks that passed. One `+
				`line, up to 160 characters."},`+
				`"left":{"type":"array","description":"Work that only the operator can do, up to 12 items.",`+
				`"items":{"type":"object","additionalProperties":false,"required":["title"],"properties":{`+
				`"title":{"type":"string","description":"The action for the operator, up to 160 characters."},`+
				`"detail":{"type":"string","description":"Optional detail, up to 600 characters."}}}},`+
				`"derive_outcome":{"type":"boolean","description":"Operator only. Write a standard summary and derive `+
				`the outcome from the final task states. Do not combine it with outcome."}}}`),
			false, p.finishOrCancelStart),
		register(ext, p, "dismiss_need",
			"Operator only. Dismiss one alert in an open or paused swarm. The request stays open.",
			json.RawMessage(schemaObjectStart+`"required":["key","occurrence"],"properties":{`+
				operatorSwarmID+`,"key":{"type":"string","description":"Need key from the panel action."},`+
				`"occurrence":{"type":"string","description":"Occurrence ID from the same panel action."}}}`),
			false, dismissNeed),
		register(ext, p, "mark_handled",
			"Operator only. Mark an item that a finished swarm left for the operator as handled, or open it again.",
			json.RawMessage(schemaObjectStart+`"required":["item","handled"],"properties":{`+
				operatorSwarmID+`,"item":{"type":"integer","minimum":1,"description":"ID of the item in result.left of `+
				`ext__swarm__status."},`+
				`"handled":{"type":"boolean","description":"Set true to mark the item as handled, or false to open it `+
				`again."}}}`),
			false, markHandled),
	)
}
