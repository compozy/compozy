package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

func automationCheckDescriptors() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationPrecheckTest, "automation_precheck_test", "Automation Precheck Test",
			"Test a saved precheck. The test reads the source without advancing its position or starting the job.",
			automationJobIDInputSchema, toolspkg.RiskRead, true, false,
			[]string{automationAutomationKey, automationJobsKey}, []string{"test precheck", "check source"}),
		nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationTriggerTemplates,
			"automation_trigger_templates",
			"Automation Trigger Templates",
			"List trigger templates with requirements, filter fields, operators and samples.",
			`{"type":"object","properties":{"workspace":{"type":"string"}},"additionalProperties":false}`,
			toolspkg.RiskRead,
			true,
			false,
			[]string{
				automationAutomationKey,
				automationTriggersKey,
			},
			[]string{"trigger templates", "file changed", "new issue"},
		),
		nativeAutomationDescriptor(
			toolspkg.ToolIDAutomationDiscardedEvents,
			"automation_discarded_events",
			"Automation Discarded Events",
			"List discarded events and failed rules. Specify either job_id or trigger_id. Only the operator can run an event.",
			automationDiscardedInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			[]string{
				automationAutomationKey,
				automationTriggersKey,
				automationJobsKey,
			},
			[]string{"discarded events", "failed filters"},
		),
	}
}

const automationDiscardedInputSchema = `{
 "type":"object","additionalProperties":false,
 "properties":{"workspace":{"type":"string"},"job_id":{"type":"string"},"trigger_id":{"type":"string"}}
}`

const automationFilterRulesSchema = `{
 "type":"array","items":{
 "type":"object","required":["field","op"],"additionalProperties":false,
 "properties":{
 "field":{"type":"string"},
 "op":{"type":"string","enum":["equals","not_equals","contains","not_contains","starts_with","in","exists","gt","lt"]},
 "value":{"type":"array","items":{"type":"string"}}
 }
 }
}`

const automationPrecheckSchema = `{
 "type":"object","required":["kind"],"additionalProperties":false,
 "description":"Only the operator can save a script, an MCP read or an HTTP request with a Vault reference.",
 "properties":{
 "kind":{"type":"string","description":"Use file, http, script, mcp or <extension>/<kind>."},
 "with":{"type":"object","additionalProperties":true,"x-compozy-free-form":true},
 "filter":` + automationFilterRulesSchema + `,"run_on_first":{"type":"boolean"}
 }
}`

var automationJobProperties = `{
	"target_kind":{"type":"string","enum":["agent","agent_instance"]},
	"target_instance_scope":{"type":"string"},
	"expires_at":{"type":"string","format":"date-time"},
	"action_id":{"type":"string","description":"Action ID for Check mode. An empty string removes the link."},
 "delivery_mode":{"type":"string","enum":["check","report_always","act"]},
	"respect_quiet_window":{"type":"boolean"},
	"precheck":` + automationPrecheckSchema + `,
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
	"clear_precheck":{"type":"boolean"},
 "clear_expires_at":{"type":"boolean"},
	"target_instance_scope":{"type":"string"},
	"expires_at":{"type":"string","format":"date-time"},
	"action_id":{"type":"string","description":"Action ID for Check mode. An empty string removes the link."},
 "delivery_mode":{"type":"string","enum":["check","report_always","act"]},
	"respect_quiet_window":{"type":"boolean"},
	"precheck":` + automationPrecheckSchema + `,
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
 "action_id":{"type":"string"},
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
 "filter_rules":` + automationFilterRulesSchema + `,
 "template_id":{"type":"string","description":"A template supplies the source.changed event."},
 "template_config":{"type":"object"},
	"enabled":{"type":"boolean"},
	"retry":{"type":"object"},
	"fire_limit":{"type":"object"},
	"webhook_id":{"type":"string"},
	"endpoint_slug":{"type":"string"},
	"webhook_secret_value":{"type":"string"}
}`

const automationTriggerPatchProperties = `{
 "action_id":{"type":"string"},
 "target_instance_scope":{"type":"string",
 "description":"Existing instance scope; target changes require a new trigger."},
	"trigger_id":{"type":"string"},
	"workspace":{"type":"string"},
	"name":{"type":"string"},
	"prompt":{"type":"string"},
	"event":{"type":"string"},
	"filter":{"type":"object"},
 "filter_rules":` + automationFilterRulesSchema + `,
 "template_id":{"type":"string","description":"A template supplies the source.changed event."},
 "template_config":{"type":"object"},
	"enabled":{"type":"boolean"},
	"retry":{"type":"object"},
	"fire_limit":{"type":"object"},
	"webhook_id":{"type":"string"},
	"endpoint_slug":{"type":"string"},
	"webhook_secret_value":{"type":"string"}
}`
