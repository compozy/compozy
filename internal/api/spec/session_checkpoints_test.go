package spec

import (
	"slices"
	"strings"
	"testing"
)

// Checkpoint rewind preserves all original fences and adds optional stop and file inputs.
func addSessionRewindFields(t *testing.T, baseline map[string]any) {
	t.Helper()
	const path = "/api/workspaces/{workspace_id}/sessions/{session_id}/rewind"
	paths := baseline["paths"].(map[string]any)
	req := baselineOperationSchema(t, paths, path, "post", "requestBody")
	input := req["properties"].(map[string]any)
	input["expected_restore_plan_digest"] = map[string]any{"type": "string"}
	input["expected_turn_id"] = map[string]any{"type": "string"}
	input["restore_files"] = map[string]any{"type": "boolean"}
	input["stop_if_running"] = map[string]any{"type": "boolean"}

	res := baselineOperationSchema(t, paths, path, "post", "responses", "200")
	rewind := res["properties"].(map[string]any)["rewind"].(map[string]any)
	output := rewind["properties"].(map[string]any)
	output["discarded_messages"] = map[string]any{"type": "integer", "format": "int64"}
	output["discarded_turns"] = map[string]any{"type": "integer", "format": "int64"}
	output["files_restored"] = map[string]any{"type": "boolean"}
	output["stopped_active_turn"] = map[string]any{"type": "boolean"}
	output["restore_plan_digest"] = map[string]any{"type": "string"}
	output["restored_files"] = map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object", "required": []any{"action", "path"},
			"properties": map[string]any{
				"action": map[string]any{"type": "string"},
				"path":   map[string]any{"type": "string"},
			},
		},
	}
	required := append(
		rewind["required"].([]any),
		"discarded_messages",
		"discarded_turns",
		"files_restored",
		"stopped_active_turn",
	)
	slices.SortFunc(required, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	rewind["required"] = required
}
