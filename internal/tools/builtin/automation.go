package builtin

import (
	"sync"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	automationJobsKey = "jobs"
)

const (
	automationAutomationKey  = "automation"
	historyTag               = "history"
	automationMutationKey    = "mutation"
	automationRunsKey        = "runs"
	automationSuggestionsKey = "suggestions"
	automationTriggersKey    = "triggers"
)

var automationTools = sync.OnceValue(func() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationJobsList,
			"automation_jobs_list",
			"Automation Jobs List",
			"List automation jobs (the Web UI shows them as scheduled automations) "+
				"through the live automation manager, including last_run.",
			automationJobsListInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			[]string{automationAutomationKey, automationJobsKey, descriptorKeywordCatalog},
			[]string{"automation jobs", "scheduled jobs"},
		), automationJobsListCompactOutputSchema, `{"type":"object"}`),
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationJobsGet,
			"automation_jobs_get",
			"Automation Jobs Get",
			"Read one automation job through the live automation manager.",
			automationJobIDInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			[]string{automationAutomationKey, automationJobsKey},
			[]string{"automation job details", "scheduled job"},
		), automationJobRecordCompactOutputSchema, `{"type":"object"}`),
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationJobsCreate,
			"automation_jobs_create",
			"Automation Jobs Create",
			"Create one schedule. For an agent_instance in chat, set delivery_mode to act "+
				"unless the person requests a check or report.",
			automationJobCreateInputSchema,
			toolspkg.RiskMutating,
			false,
			false,
			[]string{automationAutomationKey, automationJobsKey, automationMutationKey},
			[]string{"create automation job", "add scheduled job"},
		), automationJobRecordCompactOutputSchema, `{"type":"object"}`),
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationJobsUpdate,
			"automation_jobs_update",
			"Automation Jobs Update",
			"Update one automation job through the validated automation manager writer.",
			automationJobUpdateInputSchema,
			toolspkg.RiskMutating,
			false,
			false,
			[]string{automationAutomationKey, automationJobsKey, automationMutationKey},
			[]string{"update automation job", "edit scheduled job"},
		), automationJobRecordCompactOutputSchema, `{"type":"object"}`),
		nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationJobsDelete,
			"automation_jobs_delete",
			"Automation Jobs Delete",
			"Delete one dynamic automation job through the automation manager.",
			automationJobIDInputSchema,
			toolspkg.RiskDestructive,
			false,
			true,
			[]string{automationAutomationKey, automationJobsKey, automationMutationKey},
			[]string{"delete automation job", "remove scheduled job"},
		),
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationJobsEnable,
			"automation_jobs_enable",
			"Automation Jobs Enable",
			"Enable one automation job through the automation manager.",
			automationJobIDInputSchema,
			toolspkg.RiskMutating,
			false,
			false,
			[]string{automationAutomationKey, automationJobsKey, automationMutationKey},
			[]string{"enable automation job", "activate scheduled job"},
		), automationJobRecordCompactOutputSchema, `{"type":"object"}`),
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationJobsDisable,
			"automation_jobs_disable",
			"Automation Jobs Disable",
			"Disable one automation job through the automation manager.",
			automationJobIDInputSchema,
			toolspkg.RiskMutating,
			false,
			false,
			[]string{automationAutomationKey, automationJobsKey, automationMutationKey},
			[]string{"disable automation job", "pause scheduled job"},
		), automationJobRecordCompactOutputSchema, `{"type":"object"}`),
		nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationJobsTrigger,
			"automation_jobs_trigger",
			"Automation Jobs Trigger",
			"Start a manual job and return its run id at admission. "+
				"Set wait=true with an optional timeout (default 1m, maximum 24h) to await completion; "+
				"timeout returns the running receipt without canceling execution.",
			automationJobTriggerInputSchema,
			toolspkg.RiskMutating,
			false,
			false,
			[]string{automationAutomationKey, automationJobsKey, automationRunsKey, automationMutationKey},
			[]string{"trigger automation job", "manual automation run"},
		),
		nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationJobsHistory,
			"automation_jobs_history",
			"Automation Jobs History",
			"List persisted run history for one automation job.",
			automationJobHistoryInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			[]string{automationAutomationKey, automationJobsKey, automationRunsKey, historyTag},
			[]string{"automation job history", "job runs"},
		),
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationTriggersList,
			"automation_triggers_list",
			"Automation Triggers List",
			"List automation triggers (the Web UI shows them as automations on events) "+
				"through the live automation manager, including last_run.",
			automationTriggersListInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			[]string{automationAutomationKey, automationTriggersKey, descriptorKeywordCatalog},
			[]string{"automation triggers", "event triggers"},
		), automationTriggersListCompactOutputSchema, `{"type":"object"}`),
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationTriggersGet,
			"automation_triggers_get",
			"Automation Triggers Get",
			"Read one automation trigger through the live automation manager.",
			automationTriggerIDInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			[]string{automationAutomationKey, automationTriggersKey},
			[]string{"automation trigger details", "event trigger"},
		), automationTriggerRecordCompactOutputSchema, `{"type":"object"}`),
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationTriggersCreate,
			"automation_triggers_create",
			"Automation Triggers Create",
			"Create one dynamic automation trigger through the validated automation manager writer.",
			automationTriggerCreateInputSchema,
			toolspkg.RiskMutating,
			false,
			false,
			[]string{automationAutomationKey, automationTriggersKey, automationMutationKey},
			[]string{"create automation trigger", "add event trigger"},
		), automationTriggerRecordCompactOutputSchema, `{"type":"object"}`),
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationTriggersUpdate,
			"automation_triggers_update",
			"Automation Triggers Update",
			"Update one automation trigger through the validated automation manager writer.",
			automationTriggerUpdateInputSchema,
			toolspkg.RiskMutating,
			false,
			false,
			[]string{automationAutomationKey, automationTriggersKey, automationMutationKey},
			[]string{"update automation trigger", "edit event trigger"},
		), automationTriggerRecordCompactOutputSchema, `{"type":"object"}`),
		nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationTriggersDelete,
			"automation_triggers_delete",
			"Automation Triggers Delete",
			"Delete one dynamic automation trigger through the automation manager.",
			automationTriggerIDInputSchema,
			toolspkg.RiskDestructive,
			false,
			true,
			[]string{automationAutomationKey, automationTriggersKey, automationMutationKey},
			[]string{"delete automation trigger", "remove event trigger"},
		),
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationTriggersEnable,
			"automation_triggers_enable",
			"Automation Triggers Enable",
			"Enable one automation trigger through the automation manager.",
			automationTriggerIDInputSchema,
			toolspkg.RiskMutating,
			false,
			false,
			[]string{automationAutomationKey, automationTriggersKey, automationMutationKey},
			[]string{"enable automation trigger", "activate event trigger"},
		), automationTriggerRecordCompactOutputSchema, `{"type":"object"}`),
		withResultViews(nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationTriggersDisable,
			"automation_triggers_disable",
			"Automation Triggers Disable",
			"Disable one automation trigger through the automation manager.",
			automationTriggerIDInputSchema,
			toolspkg.RiskMutating,
			false,
			false,
			[]string{automationAutomationKey, automationTriggersKey, automationMutationKey},
			[]string{"disable automation trigger", "pause event trigger"},
		), automationTriggerRecordCompactOutputSchema, `{"type":"object"}`),
		nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationTriggersHistory,
			"automation_triggers_history",
			"Automation Triggers History",
			"List persisted run history for one automation trigger.",
			automationTriggerHistoryInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			[]string{automationAutomationKey, automationTriggersKey, automationRunsKey, historyTag},
			[]string{"automation trigger history", "trigger runs"},
		),
	}
})

func automationDescriptors() []toolspkg.Descriptor {
	descriptors := append([]toolspkg.Descriptor(nil), automationTools()...)
	descriptors = append(descriptors, automationRunDescriptors()...)
	return append(descriptors, automationSuggestionDescriptors()...)
}

func nativeAutomationDescriptor(
	id toolspkg.ToolID,
	nativeName string,
	title string,
	description string,
	inputSchema string,
	risk toolspkg.RiskClass,
	readOnly bool,
	destructive bool,
	tags []string,
	searchHints []string,
) toolspkg.Descriptor {
	return nativeDescriptor(
		id,
		nativeName,
		title,
		description,
		inputSchema,
		risk,
		readOnly,
		destructive,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDAutomation},
		tags,
		searchHints,
	)
}

const automationJobsListInputSchema = `{
	"type":"object",
	"properties":{
		"scope":{
			"type":"string",
			"description":"global, user, or @user select User; workspace selects a project. Responses use global or workspace."
		},
		"workspace":{"type":"string"},
		"source":{"type":"string","enum":["config","package","dynamic"]},
		"enabled":{"type":"boolean"},
		"target":{"type":"string","enum":["agent","loop","task","agent_instance"]},
 "agent_name":{"type":"string","description":"Match the exact agent name before pagination."},
		"loop":{"type":"string"},
		"q":{"type":"string"},
		"cursor":{"type":"string"},
		"limit":{"type":"integer","minimum":0,"maximum":200}
	},
	"additionalProperties":false
}`

const automationJobIDInputSchema = `{
	"type":"object",
	"required":["job_id"],
	"properties":{
		"job_id":{"type":"string"},
		"workspace":{"type":"string"}
	},
	"additionalProperties":false
}`

const automationJobHistoryInputSchema = `{
	"type":"object",
	"required":["job_id"],
	"properties":` + automationJobHistoryProperties + `,
	"additionalProperties":false
}`

var automationJobCreateInputSchema = `{
	"type":"object",
	"required":["scope","name","agent_name","schedule"],
	"properties":` + automationJobProperties + `,
	"additionalProperties":false
}`

const automationJobUpdateInputSchema = `{
	"type":"object",
	"required":["job_id"],
	"properties":` + automationJobPatchProperties + `,
	"additionalProperties":false
}`

const automationTriggersListInputSchema = `{
	"type":"object",
	"properties":{
		"scope":{
			"type":"string",
			"description":"global, user, or @user select User; workspace selects a project. Responses use global or workspace."
		},
		"workspace":{"type":"string"},
		"event":{"type":"string"},
		"source":{"type":"string","enum":["config","package","dynamic"]},
		"enabled":{"type":"boolean"},
		"target":{"type":"string","enum":["agent","loop","task","agent_instance"]},
		"loop":{"type":"string"},
		"q":{"type":"string"},
		"cursor":{"type":"string"},
		"limit":{"type":"integer","minimum":0,"maximum":200}
	},
	"additionalProperties":false
}`

const automationTriggerIDInputSchema = `{
	"type":"object",
	"required":["trigger_id"],
	"properties":{
		"trigger_id":{"type":"string"},
		"workspace":{"type":"string"}
	},
	"additionalProperties":false
}`

const automationTriggerHistoryInputSchema = `{
	"type":"object",
	"required":["trigger_id"],
	"properties":` + automationTriggerHistoryProperties + `,
	"additionalProperties":false
}`

var automationTriggerCreateInputSchema = `{
	"type":"object",
	"required":["scope","name","agent_name","event"],
	"properties":` + automationTriggerProperties + `,
	"additionalProperties":false
}`

const automationTriggerUpdateInputSchema = `{
	"type":"object",
	"required":["trigger_id"],
	"properties":` + automationTriggerPatchProperties + `,
	"additionalProperties":false
}`

const automationRunsListInputSchema = `{
	"type":"object",
	"properties":` + automationRunQueryProperties + `,
	"additionalProperties":false
}`

const automationRunIDInputSchema = `{
	"type":"object",
	"required":["run_id"],
	"properties":{
		"run_id":{"type":"string"},
		"workspace":{"type":"string"}
	},
	"additionalProperties":false
}`

var automationJobProperties = `{
	"target_kind":{"type":"string","enum":["agent","agent_instance"]},
	"target_instance_scope":{"type":"string"},
	"expires_at":{"type":"string","format":"date-time"},
	"delivery_mode":{"type":"string","enum":["check","report_always","act"]},
	"respect_quiet_window":{"type":"boolean"},
	"required_reads":` + requiredReadsSchema + `,
	"scope":{
		"type":"string",
		"description":"global, user, or @user select User; workspace selects a project. Responses use global or workspace."
	},
	"name":{"type":"string"},
	"agent_name":` + optionalAgentNameInputSchema + `,
	"workspace":{"type":"string"},
	"prompt":{"type":"string"},
	"schedule":` + automationScheduleInputSchema + `,
	"task":{"type":"object"},
	"enabled":{"type":"boolean"},
	"retry":{"type":"object"},
	"failure_limit":` + failureLimitInputSchema + `,
	"fire_limit":{"type":"object"}
}`

const automationJobPatchProperties = `{
	"clear_expires_at":{"type":"boolean"},
	"target_instance_scope":{"type":"string"},
	"expires_at":{"type":"string","format":"date-time"},
	"delivery_mode":{"type":"string","enum":["check","report_always","act"]},
	"respect_quiet_window":{"type":"boolean"},
	"required_reads":` + requiredReadsSchema + `,
	"job_id":{"type":"string"},
	"workspace":{"type":"string"},
	"name":{"type":"string"},
	"prompt":{"type":"string"},
	"schedule":` + automationScheduleInputSchema + `,
	"task":{"type":"object"},
	"enabled":{"type":"boolean"},
	"retry":{"type":"object"},
	"failure_limit":` + failureLimitInputSchema + `,
	"fire_limit":{"type":"object"}
}`

var automationTriggerProperties = `{
 "target_kind":{"type":"string","enum":["agent","agent_instance"]},
 "target_instance_scope":{"type":"string","description":"Owning workspace ID or global; defaults to trigger scope."},
	"scope":{
		"type":"string",
		"description":"global, user, or @user select User; workspace selects a project. Responses use global or workspace."
	},
	"name":{"type":"string"},
	"agent_name":` + optionalAgentNameInputSchema + `,
	"workspace":{"type":"string"},
	"prompt":{"type":"string"},
	"event":{"type":"string"},
	"filter":{"type":"object"},
	"enabled":{"type":"boolean"},
	"retry":{"type":"object"},
	"fire_limit":{"type":"object"},
	"webhook_id":{"type":"string"},
	"endpoint_slug":{"type":"string"},
	"webhook_secret_value":{"type":"string"}
}`

const automationTriggerPatchProperties = `{
 "target_instance_scope":{"type":"string",
 "description":"Existing instance scope; target changes require a new trigger."},
	"trigger_id":{"type":"string"},
	"workspace":{"type":"string"},
	"name":{"type":"string"},
	"prompt":{"type":"string"},
	"event":{"type":"string"},
	"filter":{"type":"object"},
	"enabled":{"type":"boolean"},
	"retry":{"type":"object"},
	"fire_limit":{"type":"object"},
	"webhook_id":{"type":"string"},
	"endpoint_slug":{"type":"string"},
	"webhook_secret_value":{"type":"string"}
}`

const automationJobHistoryProperties = `{
	"job_id":{"type":"string"},
	"workspace":{"type":"string"},
	"status":{"type":"string"},
	"since":{"type":"string"},
	"until":{"type":"string"},
	"cursor":{"type":"string"},
	"limit":{"type":"integer","minimum":0,"maximum":200,"description":"Page size; omitted or zero uses 50."}
}`

const automationTriggerHistoryProperties = `{
	"trigger_id":{"type":"string"},
	"workspace":{"type":"string"},
	"status":{"type":"string"},
	"since":{"type":"string"},
	"until":{"type":"string"},
	"cursor":{"type":"string"},
	"limit":{"type":"integer","minimum":0,"maximum":200,"description":"Page size; omitted or zero uses 50."}
}`

const automationRunQueryProperties = `{
	"job_id":{"type":"string"},
	"trigger_id":{"type":"string"},
	"workspace":{"type":"string"},
	"status":{"type":"string"},
	"since":{"type":"string"},
	"until":{"type":"string"},
	"cursor":{"type":"string"},
	"limit":{"type":"integer","minimum":0,"maximum":200,"description":"Page size; omitted or zero uses 50."}
}`
