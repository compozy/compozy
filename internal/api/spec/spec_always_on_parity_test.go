package spec

import (
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/getkin/kin-openapi/openapi3"
)

// Job prechecks emit an observation between the two existing job hooks.
// The baseline stores three inline declarations and two query filters.
func addAutomationPrecheckHook(t *testing.T, baseline map[string]any) {
	t.Helper()
	insert := func(path string, schema map[string]any) {
		t.Helper()
		events, _ := schema["enum"].([]any)
		i := slices.Index(events, any(string(hooks.HookAutomationJobPreFire)))
		if i < 0 || i+1 >= len(events) || events[i+1] != string(hooks.HookAutomationJobPostFire) {
			t.Fatalf("The historical job hooks are missing or out of order at %s.", path)
		}
		schema["enum"] = slices.Insert(events, i+1, any(string(hooks.HookAutomationJobPrechecked)))
	}
	paths := nodeAt(t, baseline, "paths")
	for _, path := range []string{"/api/settings/hooks", specAPISettingsHooksExtensionsPath} {
		response := baselineOperationSchema(t, paths, path, "get", "responses", "200")
		insert(
			path,
			nodeAt(t, response, "properties", "hooks", "items", "properties", "declaration", "properties", "event"),
		)
	}
	request := baselineOperationSchema(t, paths, specAPISettingsHooksNamePath, "put", "requestBody")
	insert(specAPISettingsHooksNamePath, nodeAt(t, request, "properties", "declaration", "properties", "event"))
	for _, path := range []string{"/api/hooks/catalog", "/api/workspaces/{workspace_id}/hooks/runs"} {
		params, _ := nodeAt(t, paths, path, "get")["parameters"].([]any)
		i := slices.IndexFunc(params, func(value any) bool {
			param, _ := value.(map[string]any)
			return param["name"] == "event" && param["in"] == "query"
		})
		if i < 0 {
			t.Fatalf("The historical event filter is missing at %s.", path)
		}
		insert(path, nodeAt(t, params[i].(map[string]any), "schema"))
	}
}

// Job writes can refuse a precheck that needs operator approval. Both errors use ErrorPayload.
func addAutomationPrecheckErrors(t *testing.T, baseline map[string]any) {
	t.Helper()
	for path, method := range map[string]string{
		specAutomationJobsPath:           "post",
		specAutomationJobsPath + "/{id}": "patch",
	} {
		responses := nodeAt(t, baseline, "paths", path, method, "responses")
		if _, exists := responses["403"]; exists {
			t.Fatalf("The historical %s operation at %s already has a 403 response.", method, path)
		}
		responses["403"] = map[string]any{"content": nodeAt(t, responses, "400", "content")}
	}
}

var generalSettingsInputs = []string{
	"native_apps_enabled",
	"provider_fallback_on_limit",
	"provider_fallback_min_wait",
	"native_apps_operator_quiet",
	"native_apps_action_timeout",
}

var automationSettingsInputs = []string{
	"prechecks_enabled",
	"prechecks_timeout",
	"prechecks_max_concurrent",
	"prechecks_min_interval",
	"prechecks_failure_threshold",
}

// The approved field walker copies required membership. Existing clients can omit all new inputs.
func assertAlwaysOnParityRequests(t *testing.T, doc *openapi3.T) {
	t.Helper()
	report := componentSchema(t, doc, "AgentInstanceReportPayload")
	assertNotRequired(t, report, "day_card", "day_card_ref", "items")
	propertySchema(t, componentSchema(t, doc, "AgentInstanceDayCardsResponse"), "day_cards")
	for name, fields := range map[string][]string{
		"AddFollowUpRequest":        {"expects"},
		"UpdateFollowUpRequest":     {"expects"},
		"CreateJobRequest":          {"action_id", "precheck"},
		"UpdateJobRequest":          {"action_id", "precheck", "clear_precheck"},
		"CreateTriggerRequest":      {"action_id", "event", "template_id", "template_config", "filter_rules"},
		"UpdateTriggerRequest":      {"action_id", "template_id", "template_config", "filter_rules"},
		"SessionGoalCommandRequest": {"request_id"},
		"SettingsAlwaysOnPatch": {
			"swarm_enabled", "swarm_max_live_members", "memory_tidy", "notices", "notices_per_day",
			"move_max_payload_bytes", "move_phase_timeout",
		},
		"SettingsGeneralConfigPayload":    generalSettingsInputs,
		"SettingsAutomationConfigPayload": automationSettingsInputs,
	} {
		schema := componentSchema(t, doc, name)
		for _, field := range fields {
			propertySchema(t, schema, field)
		}
		assertNotRequired(t, schema, fields...)
	}
}
