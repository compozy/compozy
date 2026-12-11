package spec

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/retired"
)

// applyLoopSubstrateSpecCutover reconciles the historical OpenAPI baseline with the approved
// v0.9.0 loop-substrate hard cutover using explicit, field-level authorized deltas only.
// Surviving routes keep independent comparison against the historical baseline for all
// unmodified fields so accidental removals or shape drift fail immediately.
func applyLoopSubstrateSpecCutover(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	removeRetiredTaskPaths(baseline)
	removeRetiredHookEventsFromBaseline(t, baseline)
	applyLoopSubstrateTargetedDeltas(t, baseline, current)
	updateLoopSubstrateEmbeddedSchemas(baseline)
}

func removeRetiredTaskPaths(baseline map[string]any) {
	paths := baseline["paths"].(map[string]any)
	maps.DeleteFunc(paths, func(path string, _ any) bool {
		return path == "/api/tasks" ||
			strings.HasPrefix(path, "/api/tasks/") ||
			strings.HasPrefix(path, "/api/task-runs/") ||
			strings.HasPrefix(path, "/api/task-reviews/") ||
			strings.HasPrefix(path, "/api/runs/") ||
			strings.HasPrefix(path, "/api/observe/tasks/") ||
			strings.HasPrefix(path, "/api/agent/tasks/") ||
			path == "/api/agent/coordinator/config" ||
			path == "/api/scheduler/backlog"
	})
}

func removeRetiredHookEventsFromBaseline(t *testing.T, baseline map[string]any) {
	t.Helper()
	retiredNames := retired.Names(retired.HookEvent)
	retiredEvents := make(map[string]struct{}, len(retiredNames))
	for _, ev := range retiredNames {
		retiredEvents[ev] = struct{}{}
	}
	watchKindValues := make([]any, 0, len(contract.LoopWatchEventKindValues()))
	for _, kind := range contract.LoopWatchEventKindValues() {
		watchKindValues = append(watchKindValues, kind)
	}
	hookChanges := 0
	watchChanges := 0
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case map[string]any:
			if values, ok := node["enum"].([]any); ok {
				if slices.Contains(values, any(string(hooks.HookLoopExecutionEnqueued))) {
					filtered := make([]any, 0, len(values))
					for _, item := range values {
						if name, isStr := item.(string); isStr {
							if _, drop := retiredEvents[name]; drop {
								continue
							}
						}
						filtered = append(filtered, item)
					}
					node["enum"] = filtered
					hookChanges++
				} else if slices.Contains(values, any("task.status_changed")) &&
					slices.Contains(values, any("loop.terminal")) {
					node["enum"] = slices.Clone(watchKindValues)
					watchChanges++
				}
			}
			for _, child := range node {
				walk(child)
			}
		case []any:
			for _, child := range node {
				walk(child)
			}
		}
	}
	walk(baseline)
	if hookChanges != 5 {
		t.Fatalf("retired task/coordinator hook events: updated %d historical enums, want 5", hookChanges)
	}
	if watchChanges == 0 {
		t.Fatal("retired task/coordinator watch events: updated 0 historical enums, want > 0")
	}
}

func applyLoopSubstrateTargetedDeltas(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	oldPaths := baseline["paths"].(map[string]any)
	newComponents := current["components"].(map[string]any)["schemas"].(map[string]any)

	applyLoopSubstrateStatusDelta(t, oldPaths, newComponents)
	applyLoopSubstrateOverviewDelta(t, oldPaths, newComponents)
	applyLoopSubstrateSchedulerDelta(t, oldPaths)
	applyLoopSubstrateAgentDeltas(t, oldPaths, newComponents)
	applyLoopSubstrateHooksCatalogDelta(t, oldPaths)
	applyLoopSubstrateSettingsRolesDelta(t, oldPaths)
	applyLoopSubstrateProfileRemovalDeltas(t, oldPaths)
	applyLoopSubstrateLoopNodeDeltas(t, oldPaths, newComponents)
	applyLoopSubstrateRunEventsAndRecapDeltas(t, oldPaths)
}

func applyLoopSubstrateStatusDelta(t *testing.T, oldPaths, newComponents map[string]any) {
	t.Helper()
	schema := mustSchemaMap(
		t,
		oldPaths,
		"/api/status", "get", "responses", "200", "content", "application/json", "schema",
	)
	props := mustSchemaMap(t, schema, "properties")
	deleteBaselineProperty(t, props, "tasks")
	props["loop_executions"] = componentPropertySchema(t, newComponents, "StatusPayload", "loop_executions")
	props["scheduler_pause"] = componentPropertySchema(t, newComponents, "StatusPayload", "scheduler_pause")
	updateRequiredFields(t, schema, []string{"tasks"}, []string{"loop_executions", "scheduler_pause"})
}

func applyLoopSubstrateOverviewDelta(t *testing.T, oldPaths, newComponents map[string]any) {
	t.Helper()
	overview := mustSchemaMap(
		t,
		oldPaths,
		"/api/observe/overview", "get", "responses", "200", "content", "application/json", "schema",
		"properties", "overview",
	)
	overviewProps := mustSchemaMap(t, overview, "properties")
	overviewProps["scheduler_pause"] = componentPropertySchema(
		t, newComponents, "ObserveOverviewPayload", "scheduler_pause",
	)
	updateRequiredFields(t, overview, nil, []string{"scheduler_pause"})

	attentionItemProps := mustSchemaMap(t, overviewProps, "attention", "properties", "items", "items", "properties")
	deleteBaselineProperty(t, attentionItemProps, "run_id")
	deleteBaselineProperty(t, attentionItemProps, "task_id")
	attentionItemProps["execution_id"] = map[string]any{"type": "string"}
	attentionItemProps["loop_run_id"] = map[string]any{"type": "string"}

	today := mustSchemaMap(t, overviewProps, "today")
	todayProps := mustSchemaMap(t, today, "properties")
	deleteBaselineProperty(t, todayProps, "tasks_closed")
	todayProps["sessions_finished"] = map[string]any{"type": "integer"}
	updateRequiredFields(t, today, []string{"tasks_closed"}, []string{"sessions_finished"})
}

func applyLoopSubstrateSchedulerDelta(t *testing.T, oldPaths map[string]any) {
	t.Helper()
	routes := []struct {
		path   string
		method string
	}{
		{path: "/api/scheduler", method: "get"},
		{path: "/api/scheduler/pause", method: "post"},
		{path: "/api/scheduler/resume", method: "post"},
		{path: "/api/scheduler/drain", method: "post"},
	}
	for _, route := range routes {
		scheduler := mustSchemaMap(
			t,
			oldPaths,
			route.path, route.method, "responses", "200", "content", "application/json", "schema",
			"properties", "scheduler",
		)
		props := mustSchemaMap(t, scheduler, "properties")
		deleteBaselineProperty(t, props, "paused_task_count")
		deleteBaselineProperty(t, props, "starved_run_count")
		updateRequiredFields(t, scheduler, []string{"paused_task_count", "starved_run_count"}, nil)
	}
}

func applyLoopSubstrateAgentDeltas(t *testing.T, oldPaths, newComponents map[string]any) {
	t.Helper()
	me := mustSchemaMap(
		t,
		oldPaths,
		"/api/agent/me", "get", "responses", "200", "content", "application/json", "schema",
		"properties", "me",
	)
	meProps := mustSchemaMap(t, me, "properties")
	deleteBaselineProperty(t, meProps, "active_task_leases")
	deleteBaselineProperty(t, meProps, "coordinator")
	meProps["active_execution_leases"] = componentPropertySchema(
		t, newComponents, "AgentMePayload", "active_execution_leases",
	)
	updateRequiredFields(t, me, []string{"active_task_leases", "coordinator"}, []string{"active_execution_leases"})
	replaceMaxActiveTaskLeasesLimit(t, mustSchemaMap(t, meProps, "limits"))

	ctxSchema := mustSchemaMap(
		t,
		oldPaths,
		"/api/agent/context", "get", "responses", "200", "content", "application/json", "schema",
		"properties", "context",
	)
	ctxProps := mustSchemaMap(t, ctxSchema, "properties")
	deleteBaselineProperty(t, ctxProps, "task")
	ctxProps["loop_execution"] = componentPropertySchema(
		t, newComponents, "AgentContextPayload", "loop_execution",
	)
	ctxProps["active_execution_leases"] = componentPropertySchema(
		t, newComponents, "AgentContextPayload", "active_execution_leases",
	)
	updateRequiredFields(t, ctxSchema, []string{"task"}, []string{"loop_execution"})
	replaceMaxActiveTaskLeasesLimit(t, mustSchemaMap(t, ctxProps, "limits"))
}

func replaceMaxActiveTaskLeasesLimit(t *testing.T, limits map[string]any) {
	t.Helper()
	props := mustSchemaMap(t, limits, "properties")
	deleteBaselineProperty(t, props, "max_active_task_leases")
	props["max_active_execution_leases"] = map[string]any{"type": "integer"}
	updateRequiredFields(t, limits, []string{"max_active_task_leases"}, []string{"max_active_execution_leases"})
}

func applyLoopSubstrateHooksCatalogDelta(t *testing.T, oldPaths map[string]any) {
	t.Helper()
	itemProps := mustSchemaMap(
		t,
		oldPaths,
		"/api/hooks/catalog", "get", "responses", "200", "content", "application/json", "schema",
		"properties", "hooks", "items", "properties",
	)
	itemProps["retired"] = map[string]any{"type": "boolean"}
	itemProps["retirement_replacement"] = map[string]any{"type": "string"}
}

func applyLoopSubstrateSettingsRolesDelta(t *testing.T, oldPaths map[string]any) {
	t.Helper()
	getConfig := mustSchemaMap(
		t,
		oldPaths,
		"/api/settings/roles", "get", "responses", "200", "content", "application/json", "schema",
		"properties", "config",
	)
	deleteBaselineProperty(t, mustSchemaMap(t, getConfig, "properties"), "coordinator")
	updateRequiredFields(t, getConfig, []string{"coordinator"}, nil)

	patchConfig := mustSchemaMap(
		t,
		oldPaths,
		"/api/settings/roles", "patch", "requestBody", "content", "application/json", "schema",
		"properties", "config",
	)
	deleteBaselineProperty(t, mustSchemaMap(t, patchConfig, "properties"), "coordinator")
	updateRequiredFields(t, patchConfig, []string{"coordinator"}, nil)
}

func applyLoopSubstrateProfileRemovalDeltas(t *testing.T, oldPaths map[string]any) {
	t.Helper()
	routes := []struct {
		path   string
		method string
	}{
		{path: "/api/profiles/{name}", method: "delete"},
		{path: "/api/profiles/{name}/delete-plan", method: "get"},
	}
	for _, route := range routes {
		removed := mustSchemaMap(
			t,
			oldPaths,
			route.path, route.method, "responses", "200", "content", "application/json", "schema",
			"properties", "removed",
		)
		props := mustSchemaMap(t, removed, "properties")
		props["archived_task_records"] = map[string]any{"type": "integer"}
		updateRequiredFields(t, removed, nil, []string{"archived_task_records"})
	}
}

func applyLoopSubstrateLoopNodeDeltas(t *testing.T, oldPaths, newComponents map[string]any) {
	t.Helper()
	// GET /api/workspaces/{workspace_id}/loop-nodes gains the optional attention query filter.
	loopNodesGet := mustSchemaMap(t, oldPaths, "/api/workspaces/{workspace_id}/loop-nodes", "get")
	params, ok := loopNodesGet["parameters"].([]any)
	if !ok || len(params) == 0 {
		t.Fatalf("expected parameters slice on /api/workspaces/{workspace_id}/loop-nodes")
	}
	loopNodesGet["parameters"] = slices.Insert(params, 1, any(map[string]any{
		"description": "Filter to nodes requiring operator action, including quarantined nodes",
		"in":          "query",
		"name":        "attention",
		"schema":      map[string]any{"type": "boolean"},
	}))

	// GET .../loop-runs/{run_id}/nodes replaces cell_task_id with latest_execution_id.
	rosterItemProps := mustSchemaMap(
		t,
		oldPaths,
		"/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes", "get", "responses", "200",
		"content", "application/json", "schema", "properties", "nodes", "items", "properties",
	)
	deleteBaselineProperty(t, rosterItemProps, "cell_task_id")
	rosterItemProps["latest_execution_id"] = map[string]any{"type": "string"}

	// POST .../nodes/{node_id}/amend accepts events (making payload optional) and returns control.
	amendReq := mustSchemaMap(
		t,
		oldPaths,
		"/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/{node_id}/amend",
		"post", "requestBody", "content", "application/json", "schema",
	)
	delete(amendReq, "required")
	amendReqProps := mustSchemaMap(t, amendReq, "properties")
	amendReqProps["events"] = componentPropertySchema(t, newComponents, "LoopNodeAmendRequest", "events")

	amendRespProps := mustSchemaMap(
		t,
		oldPaths,
		"/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/{node_id}/amend",
		"post", "responses", "200", "content", "application/json", "schema", "properties",
	)
	amendRespProps["control"] = componentPropertySchema(t, newComponents, "LoopNodeAmendResponse", "control")
}

func applyLoopSubstrateRunEventsAndRecapDeltas(t *testing.T, oldPaths map[string]any) {
	t.Helper()
	// Loop run SSE events and timeline append execution.completed and execution.failed.
	eventsSchema := mustSchemaMap(
		t,
		oldPaths,
		"/api/workspaces/{workspace_id}/loop-runs/{run_id}/events",
		"get", "responses", "200", "content", "text/event-stream", "schema",
	)
	oneOf, ok := eventsSchema["oneOf"].([]any)
	if !ok || len(oneOf) < 3 {
		t.Fatalf("expected 3 oneOf variants on loop run events SSE schema, got %d", len(oneOf))
	}
	eventKind := mustSchemaMap(t, oneOf[2].(map[string]any), "properties", "kind")
	appendLoopExecutionEventKinds(t, eventKind)

	timelineKind := mustSchemaMap(
		t,
		oldPaths,
		"/api/workspaces/{workspace_id}/loop-runs/{run_id}/timeline",
		"get", "responses", "200", "content", "application/json", "schema",
		"properties", "entries", "items", "properties", "kind",
	)
	appendLoopExecutionEventKinds(t, timelineKind)

	// Session recap removes retired active_run (Task run active-lease field).
	recapProps := mustSchemaMap(
		t,
		oldPaths,
		"/api/workspaces/{workspace_id}/sessions/{session_id}/recap",
		"get", "responses", "200", "content", "application/json", "schema",
		"properties", "recap", "properties",
	)
	deleteBaselineProperty(t, recapProps, "active_run")
}

func appendLoopExecutionEventKinds(t *testing.T, kindSchema map[string]any) {
	t.Helper()
	values, ok := kindSchema["enum"].([]any)
	if !ok || !slices.Contains(values, any("run_forked")) {
		t.Fatalf("expected historical loop event kind enum containing run_forked, got %v", kindSchema["enum"])
	}
	kindSchema["enum"] = append(values, "execution.completed", "execution.failed")
}

func mustSchemaMap(t *testing.T, root map[string]any, keys ...string) map[string]any {
	t.Helper()
	cur := root
	for _, key := range keys {
		next, ok := cur[key].(map[string]any)
		if !ok {
			t.Fatalf("baseline schema path %s: missing map key %q (got %T)", strings.Join(keys, "/"), key, cur[key])
		}
		cur = next
	}
	return cur
}

func deleteBaselineProperty(t *testing.T, props map[string]any, name string) {
	t.Helper()
	if _, exists := props[name]; !exists {
		t.Fatalf("baseline property %q not found for authorized deletion", name)
	}
	delete(props, name)
}

func componentPropertySchema(t *testing.T, components map[string]any, component, field string) any {
	t.Helper()
	comp := mustSchemaMap(t, components, component, "properties")
	prop, ok := comp[field]
	if !ok {
		t.Fatalf("current component %s missing authorized property %q", component, field)
	}
	return inlineSchemaRefs(prop, components)
}

func updateRequiredFields(t *testing.T, schemaObj map[string]any, remove, add []string) {
	t.Helper()
	raw, ok := schemaObj["required"].([]any)
	if !ok {
		t.Fatalf("expected required slice on schema object, got %T", schemaObj["required"])
	}
	removed := make(map[string]struct{}, len(remove))
	for _, name := range remove {
		removed[name] = struct{}{}
	}
	next := make([]any, 0, len(raw)+len(add))
	seen := make(map[string]struct{}, len(raw)+len(add))
	for _, item := range raw {
		name, isStr := item.(string)
		if !isStr {
			continue
		}
		if _, drop := removed[name]; drop {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		next = append(next, name)
	}
	for _, name := range add {
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		next = append(next, name)
	}
	slices.SortFunc(next, func(a, b any) int {
		return strings.Compare(a.(string), b.(string))
	})
	schemaObj["required"] = next
}

func updateLoopSubstrateEmbeddedSchemas(baseline map[string]any) {
	legacyOwnerKinds := []any{"human", "agent_session", "automation", "extension", "pool"}
	var visit func(any)
	visit = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				visit(child)
			}
		case map[string]any:
			for child := range maps.Values(node) {
				visit(child)
			}
			properties, ok := node["properties"].(map[string]any)
			if !ok {
				return
			}
			if properties["pause_requested"] != nil &&
				properties["loop_name"] != nil &&
				properties["reattempt_strategy"] != nil {
				properties["pause_reason"] = map[string]any{"type": "string"}
			}
			if properties["output_ref"] != nil &&
				properties["child_loop_run_id"] != nil &&
				properties["task_run_id"] != nil {
				properties["execution_id"] = properties["task_run_id"]
				delete(properties, "task_run_id")
			}
			if kind, ok := properties["kind"].(map[string]any); ok &&
				properties["ref"] != nil &&
				reflect.DeepEqual(kind["enum"], legacyOwnerKinds) {
				delete(kind, "enum")
				delete(node, "required")
			}
		}
	}
	visit(baseline)
}
