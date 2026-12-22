package spec

import (
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/hooks"
)

// addMobileAppSchemas declares the approved additive contract of the mobile app: an error names
// the refused field, an answer names who gave it and when, an interaction says whether it accepts
// more than one choice, and hooks can observe a push.
func addMobileAppSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	errorPayloads := walkSchemaProperties(baseline, func(properties map[string]any) int {
		if properties["error"] == nil || properties["current_turn_id"] == nil {
			return 0
		}
		properties["field"] = map[string]any{"type": "string"}
		return 1
	})
	if errorPayloads == 0 {
		t.Fatal("approved error field: no historical error schemas found")
	}
	interactions := walkSchemaProperties(baseline, func(properties map[string]any) int {
		if properties["provider_request_id"] == nil || properties["interaction_id"] == nil {
			return 0
		}
		properties["multiple"] = map[string]any{"type": "boolean"}
		return 1
	})
	if interactions == 0 {
		t.Fatal("approved interaction multiple: no historical interaction schemas found")
	}
	const session = "/api/workspaces/{workspace_id}/sessions/{session_id}"
	for _, path := range []string{session + "/approve", session + "/clarifications/{request_id}/answer"} {
		properties := nodeAt(t, baseline, "paths", path, "post", "responses", "200",
			"content", "application/json", "schema", "properties")
		properties["resolved_by"] = map[string]any{"type": "string"}
		properties["resolved_at"] = map[string]any{"type": "string", "format": "date-time", "nullable": true}
	}
	if enums := addRemotePushHookEvents(baseline); enums == 0 {
		t.Fatal("approved push hook events: no historical hook event enums found")
	}
}

func addRemotePushHookEvents(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addRemotePushHookEvents(child)
		}
	case map[string]any:
		values, _ := node["enum"].([]any)
		index := slices.Index(values, any(string(hooks.HookAgentInstanceProposalPicked)))
		if index >= 0 && !slices.Contains(values, any(string(hooks.HookRemotePushSent))) {
			added := []any{string(hooks.HookRemotePushSent), string(hooks.HookRemotePushFailed)}
			node["enum"] = slices.Insert(slices.Clone(values), index, added...)
			count++
		}
		for _, child := range node {
			count += addRemotePushHookEvents(child)
		}
	}
	return count
}
