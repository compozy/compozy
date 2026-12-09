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
// loop-substrate hard cutover: removing retired Task/Coordinator/Backlog routes, removing
// retired Task/Coordinator hook events, and syncing the explicitly updated surviving contracts.
func applyLoopSubstrateSpecCutover(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	removeRetiredTaskPaths(baseline)
	removeRetiredHookEventsFromBaseline(t, baseline)
	syncLoopSubstrateModifiedOperations(t, baseline, current)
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

func syncLoopSubstrateModifiedOperations(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	oldPaths := baseline["paths"].(map[string]any)
	newPaths := current["paths"].(map[string]any)
	newComponents := current["components"].(map[string]any)["schemas"].(map[string]any)

	modifiedPaths := []string{
		"/api/status",
		"/api/observe/overview",
		"/api/scheduler",
		"/api/scheduler/pause",
		"/api/scheduler/resume",
		"/api/scheduler/drain",
		"/api/agent/me",
		"/api/agent/context",
		"/api/hooks/catalog",
		"/api/settings/roles",
		"/api/profiles/{name}",
		"/api/profiles/{name}/delete-plan",
		"/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes",
		"/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/{node_id}/amend",
	}
	for _, path := range modifiedPaths {
		nextItem, ok := newPaths[path]
		if !ok {
			t.Fatalf("expected modified path %q in current OpenAPI document", path)
		}
		oldPaths[path] = inlineSchemaRefs(nextItem, newComponents)
	}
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
