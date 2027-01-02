package builtin

import (
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func agentInstanceDescriptors() []toolspkg.Descriptor {
	result := append(followUpDescriptors(), operationDescriptors()...)
	for _, operation := range []struct {
		id   toolspkg.ToolID
		name string
		read bool
	}{
		{toolspkg.ToolIDAgentInstanceCheck, "check", false},
		{toolspkg.ToolIDAgentInstanceChecks, "checks", false},
		{toolspkg.ToolIDAgentInstanceSkillAutoApprove, "skill_auto_approve", false},
		{toolspkg.ToolIDAgentInstanceOccurrence, "occurrence", true},
		{toolspkg.ToolIDAgentInstanceCreate, descriptorKeywordCreate, false},
		{toolspkg.ToolIDAgentInstanceList, "list", true},
		{toolspkg.ToolIDAgentInstancePause, descriptorKeywordPause, false},
		{toolspkg.ToolIDAgentInstanceResume, descriptorKeywordResume, false},
		{toolspkg.ToolIDAgentInstanceArchive, descriptorKeywordArchive, false},
		{toolspkg.ToolIDAgentInstanceUnarchive, "unarchive", false},
		{toolspkg.ToolIDAgentInstanceEnsureMain, "ensure_main", false},
		{toolspkg.ToolIDAgentInstanceClearMain, agentInstanceClearMainOperation, false},
		{toolspkg.ToolIDAgentInstanceProposalDismiss, "proposal_dismiss", false},
		{toolspkg.ToolIDAgentInstanceDecisions, "decisions", true},
		{toolspkg.ToolIDAgentInstanceAlwaysAsk, "always_ask", true},
		{toolspkg.ToolIDAgentInstanceProposalKinds, "proposal_kinds", true},
		{toolspkg.ToolIDAgentInstanceProposalPick, "proposal_pick", false},
		{toolspkg.ToolIDAgentInstanceProposalSnooze, "proposal_snooze", false},
		{toolspkg.ToolIDAgentInstanceProposalUnsnooze, "proposal_unsnooze", false},
		{toolspkg.ToolIDAgentInstanceMovePropose, "move_propose", true},
		{toolspkg.ToolIDAgentInstanceMoveStatus, "move_status", true},
		{toolspkg.ToolIDAgentInstanceDayCards, "day_cards", true},
		{toolspkg.ToolIDAgentInstanceGoals, "goals", true},
		{toolspkg.ToolIDAgentInstanceReports, "reports", true},
		{toolspkg.ToolIDAgentInstanceGet, "get", true},
		{toolspkg.ToolIDAgentInstanceAway, "away", true},
		{toolspkg.ToolIDAgentInstanceSeen, "mark_seen", false},
		{toolspkg.ToolIDAgentInstanceCheckIns, "check_ins", true},
	} {
		risk := toolspkg.RiskMutating
		if operation.read {
			risk = toolspkg.RiskRead
		}
		schema := instanceOperationSchema(operation.id)
		toolsets := []toolspkg.ToolsetID{toolspkg.ToolsetIDAuthoredContext}
		if operation.id == toolspkg.ToolIDAgentInstanceUnarchive {
			toolsets = append(toolsets, toolspkg.ToolsetIDAgents)
		}
		description := agentInstanceDescription(operation.name)
		result = append(result, withAgentInstanceResultViews(nativeDescriptor(
			operation.id,
			"agent_instance_"+operation.name,
			"Agent Instance "+operation.name,
			description,
			schema,
			risk,
			operation.read,
			operation.name == descriptorKeywordArchive || operation.name == agentInstanceClearMainOperation,
			false,
			toolsets,
			[]string{descriptorKeywordAgents, descriptorKeywordInstances},
			[]string{"always-on instance", operation.name},
		)))
	}
	result = append(
		result,
		agentDeliveriesDescriptor(),
		nativeDescriptor(
			toolspkg.ToolIDAgentActivity,
			"agent_activity",
			"Agent Activity",
			"Read agent activity in an authorized workspace",
			agentInstanceInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDAuthoredContext},
			[]string{descriptorKeywordAgents, "activity"},
			[]string{"agent activity"},
		),
	)
	return result
}

func instanceOperationSchema(id toolspkg.ToolID) string {
	schema := agentInstanceInputSchema
	required := ""
	switch id {
	case toolspkg.ToolIDAgentInstanceGoals:
		return instanceInputStart + `"agent":{"type":"string"},"workspace":{"type":"string"},"id":{"type":"string"},` +
			`"limit":{"type":"integer","minimum":1,"maximum":100,"default":50},` +
			`"offset":{"type":"integer","minimum":0,"default":0}},"additionalProperties":false}`
	case toolspkg.ToolIDAgentInstanceMovePropose:
		return instanceInputStart + `"id":{"type":"string","minLength":1},` +
			`"target_computer_id":{"type":"string","minLength":1},` +
			`"target_profile_id":{"type":"string"},"target_workspace_id":{"type":"string"}},` +
			`"required":["id","target_computer_id"],"additionalProperties":false}`
	case toolspkg.ToolIDAgentInstanceMoveStatus:
		return instanceInputStart + `"move_id":{"type":"string","minLength":1}},` +
			`"required":["move_id"],"additionalProperties":false}`
	case toolspkg.ToolIDAgentInstanceDayCards:
		return instanceInputStart + `"agent":{"type":"string"},"workspace":{"type":"string"},"id":{"type":"string"},` +
			`"limit":{"type":"integer","minimum":1,"maximum":90,"default":14}},"additionalProperties":false}`
	case toolspkg.ToolIDAgentInstanceDecisions:
		return instanceInputStart + `"agent":{"type":"string"},"workspace":{"type":"string"},"id":{"type":"string"},"since":{"type":"string"},"limit":{"type":"integer","minimum":1,"maximum":100},"cursor":{"type":"string"}},"additionalProperties":false}`
	case toolspkg.ToolIDAgentInstanceAlwaysAsk, toolspkg.ToolIDAgentInstanceProposalKinds:
		return instanceInputStart + `"agent":{"type":"string"},"workspace":{"type":"string"},"id":{"type":"string"}},"additionalProperties":false}`
	case toolspkg.ToolIDAgentInstanceProposalDismiss,
		toolspkg.ToolIDAgentInstanceProposalPick,
		toolspkg.ToolIDAgentInstanceProposalUnsnooze:
		schema = proposalInputSchema
	case toolspkg.ToolIDAgentInstanceProposalSnooze:
		schema = proposalSnoozeInputSchema
	case toolspkg.ToolIDAgentInstanceChecks, toolspkg.ToolIDAgentInstanceSkillAutoApprove:
		required = "enabled"
	case toolspkg.ToolIDAgentInstanceCheck:
		return instanceCheckInputSchema
	case toolspkg.ToolIDAgentInstanceCheckIns:
		return instanceInputStart + `"quiet_reason":{"type":"string","enum":["source_failed","outside_active_window","not_run","nothing_changed","nothing_found"]},"raw_reason":{"type":"string"},"evidence":{"type":"string","enum":["recorded","unknown"]},"failed_source":{"type":"string"},"since":{"type":"string"},"until":{"type":"string"},` + instanceInputFields
	case toolspkg.ToolIDAgentInstanceOccurrence:
		required = "occurrence_id"
	}
	if required != "" {
		schema = strings.TrimSuffix(schema, "}") + `,"required":["` + required + `"]}`
	}
	return schema
}

// agentInstanceDescription is the model-facing description of one instance operation.
func agentInstanceDescription(name string) string {
	description := "Manage the caller's always-on agent instance: " + name
	switch name {
	case "check":
		return "Run an instance check. Use dry_run to inspect gates. " +
			"Use read_preview with instruction and required_reads to verify reads without writes."
	case "occurrence":
		return "Read a check or preview by occurrence_id. " +
			"Inspect read_status, read_evidence, unsatisfied_reads, preview_proposals, preview_summary and tool_calls."
	case "goals":
		return "List Goals from the main chat of an agent instance. Use next_offset as offset for the next page."
	case "move_propose":
		return "Prepare a move proposal for an always-on agent. Only the operator can start the move."
	case "move_status":
		return "Read the state and recovery options of an agent move by move_id."
	case "day_cards":
		return "Read daily briefings for this instance. The newest day comes first. Use limit to request 1 to 90 days."
	case "decisions":
		return "Read redacted action decisions for this instance. " +
			"Use an RFC3339 timestamp for since and next_cursor for the next page."
	case "always_ask":
		return "List tools and commands that require an operator decision for this instance."
	case "proposal_kinds":
		return "Read the pick rate and hold dates for each proposal kind in this instance."
	case "proposal_pick":
		return "Queue one action proposal in the main session. Only the operator can pick. The proposal index starts at zero."
	case "proposal_dismiss":
		return "Permanently dismiss one action proposal. Only the operator can dismiss. The proposal index starts at zero."
	case "proposal_snooze":
		return "Snooze one action proposal until a future RFC3339 time within 90 days. " +
			"Only the operator can snooze. The proposal index starts at zero."
	case "proposal_unsnooze":
		return "Clear a proposal snooze. Only the operator can clear it. The proposal index starts at zero."
	case "list":
		description += ". Defaults to the caller agent and workspace; only authorized instances are returned. " +
			"Ordinary active_count spans all workspaces in selected profiles, ignoring filters and pagination; " +
			"max_active_instances is per profile. Use peers for reachable agents: both capacity fields are zero (unavailable)."
	case "skill_auto_approve":
		description = "Turn skill auto-approve on or off for an always-on agent instance. When on, the " +
			"instance's high-confidence skill lessons that run nothing automatically (no hooks, MCP servers, " +
			"or scripts in the resulting tree) and only change skills it installed itself are approved " +
			"without review, at most 3 per UTC day; each is listed with decided_via auto_approve and " +
			"revertible. Only an operator can turn it on; an agent may only send enabled: false."
	case "unarchive":
		description = "Restore an archived always-on instance and its main session. " +
			"Use the instance ID if the agent has multiple archives."
	case "ensure_main":
		description += ". Requires an existing instance; dry_run is not supported. Use agent_instance_get to inspect it."
	case agentInstanceClearMainOperation:
		description = "Clear an always-on agent instance's main session: discard its conversation and start a " +
			"fresh provider thread under the same session id. Queued inputs, agent memory and the instance " +
			"are kept. Operator only; refused while the main is running a turn; dry_run is not supported. " +
			"Use it when the main cannot resume, for example after a provider or account change."
	}
	return description
}

// agentInstanceClearMainOperation names the operator-only main-session clear.
const agentInstanceClearMainOperation = "clear_main"

const proposalInputFields = `{"type":"object","additionalProperties":false,"properties":{
 "id":{"type":"string","minLength":1},"report_id":{"type":"string","minLength":1},"proposal":{"type":"integer"}`
const proposalInputSchema = proposalInputFields + `},"required":["id","report_id","proposal"]}`

const proposalSnoozeInputSchema = proposalInputFields + `,"until":{"type":"string"}},"required":["id","report_id","proposal","until"]}`

const instanceInputStart = `{"type":"object","properties":{`
const agentInstanceInputSchema = instanceInputStart + instanceInputFields
const instanceCheckInputSchema = instanceInputStart + `
"mode":{"type":"string","enum":["run","dry_run","read_preview"]},
"instruction":{"type":"string"},"required_reads":` + requiredReadsSchema + "," + instanceInputFields

const instanceInputFields = `
"enabled":{"type":"boolean"},"dry_run":{"type":"boolean"},"occurrence_id":{"type":"string"},
"agent":{"type":"string"},"workspace":{"type":"string"},"id":{"type":"string"},
"peers":{"type":"boolean"},"all_workspaces":{"type":"boolean"},"state":{"type":"string"},"cursor":{"type":"string"},
"days":{"type":"integer","minimum":1,"maximum":365},
"limit":{"type":"integer","minimum":1,"maximum":100}},"additionalProperties":false}`

func withAgentInstanceResultViews(descriptor toolspkg.Descriptor) toolspkg.Descriptor {
	switch descriptor.ID {
	case toolspkg.ToolIDAgentInstanceList:
		descriptor = withResultViews(
			descriptor,
			agentInstanceListCompactOutputSchema,
			string(descriptor.OutputSchema),
		)
	case toolspkg.ToolIDAgentInstanceChecks, toolspkg.ToolIDAgentInstanceSkillAutoApprove,
		toolspkg.ToolIDAgentInstanceCreate,
		toolspkg.ToolIDAgentInstancePause, toolspkg.ToolIDAgentInstanceResume,
		toolspkg.ToolIDAgentInstanceArchive, toolspkg.ToolIDAgentInstanceUnarchive, toolspkg.ToolIDAgentInstanceEnsureMain,
		toolspkg.ToolIDAgentInstanceClearMain, toolspkg.ToolIDAgentInstanceGet:
		descriptor = withResultViews(
			descriptor,
			agentInstanceRecordCompactOutputSchema,
			string(descriptor.OutputSchema),
		)
	}
	return descriptor
}

const requiredReadsSchema = `{"type":"array","maxItems":64,"items":{
 "type":"object","required":["id","tool"],"additionalProperties":false,"properties":{
 "id":{"type":"string","minLength":1},"tool":{"type":"string","minLength":1},
 "expected_args":{"type":"object","x-compozy-free-form":true,"additionalProperties":{"type":"string"}},
 "require_complete":{"type":"boolean"}}}}`

func agentDeliveriesDescriptor() toolspkg.Descriptor {
	return nativeDescriptor(
		toolspkg.ToolIDAgentDeliveries,
		"agent_deliveries",
		"Agent Deliveries",
		"List the files and pull requests of an agent in an authorized project.",
		instanceInputStart+`"agent":{"type":"string"},"workspace":{"type":"string"},`+
			`"kind":{"type":"string","enum":["file","report","pull_request"]},`+
			`"proof":{"type":"string","enum":["proven","declared"]},`+
			`"since":{"type":"string"},"until":{"type":"string"},`+
			`"limit":{"type":"integer","minimum":1,"maximum":100},`+
			`"cursor":{"type":"string"}},"additionalProperties":false}`,
		toolspkg.RiskRead,
		true,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDAuthoredContext},
		[]string{descriptorKeywordAgents, "deliveries"},
		[]string{"agent deliveries"},
	)
}
