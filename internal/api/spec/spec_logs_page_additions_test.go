package spec

import (
	"slices"
	"testing"
)

// addLogsPageSchemas declares the approved additive contract of the bounded log list: a cursor to
// older rows, and a page that says whether more rows match and how to read them.
func addLogsPageSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	operation := nodeAt(t, baseline, "paths", "/api/logs", "get")
	parameters := operation["parameters"].([]any)
	limit := slices.IndexFunc(parameters, func(value any) bool { return value.(map[string]any)["name"] == "limit" })
	if limit < 0 {
		t.Fatal("approved log list cursor: the historical log list has no limit parameter")
	}
	operation["parameters"] = slices.Insert(parameters, limit, any(map[string]any{
		"in": "query", "name": "before_seq", "schema": map[string]any{"type": "integer", "format": "int32"},
	}))
	schema := nodeAt(t, operation, "responses", "200", "content", "application/json", "schema")
	properties := nodeAt(t, schema, "properties")
	properties["truncated"] = map[string]any{"type": "boolean"}
	properties["next_before_seq"] = map[string]any{"type": "integer", "format": "int64"}
	properties["next_after_seq"] = map[string]any{"type": "integer", "format": "int64"}
	schema["required"] = []any{"events", "truncated"}
}
