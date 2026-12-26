package spec

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

func addSessionSentReplySchema(t *testing.T, baseline map[string]any) {
	t.Helper()
	properties := map[string]any{"interim": map[string]any{"type": "boolean"}}
	for _, field := range []string{
		"answer_id", "message_id", "outcome", "sender_session_id", "sender_title", "sender_workspace_id", "turn_id", "watch_id",
	} {
		properties[field] = map[string]any{"type": "string"}
	}
	required := make([]any, 0, len(properties))
	for _, field := range schemaMapKeys(properties) {
		required = append(required, field)
	}
	item := map[string]any{"type": "object", "properties": properties, "required": required}
	source := map[string]any{"sent_replies": map[string]any{"type": "array", "items": item}}
	signature := []string{"id", "metadata", "parts", "role"}
	if addSchemaPropertiesBySignature(baseline, signature, len(signature), []string{"sent_replies"}, source, nil) == 0 {
		t.Fatal("no historical UI message schema found for sent_replies")
	}
}

func addExtensionTranscriptComponentSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	const field = "transcript_components"
	for _, target := range []struct {
		name      string
		signature []string
		listItem  bool
	}{
		{"ExtensionPayload", []string{"missing_env", "consecutive_failures", "restart_backoff_ms"}, false},
		{"ExtensionManifestSummary", []string{"min_compozy_version", "provides", "permissions", "version"}, true},
	} {
		source := map[string]any{field: transcriptComponentArraySchema(target.listItem)}
		if addSchemaPropertiesBySignature(baseline, target.signature, 0, []string{field}, source, nil) == 0 {
			t.Fatalf("approved %s.%s: no historical schemas found", target.name, field)
		}
	}
}

func transcriptComponentArraySchema(listItem bool) map[string]any {
	stringField := map[string]any{"type": "string"}
	stringList := map[string]any{"type": "array", "items": stringField}
	properties := map[string]any{
		"args":        stringList,
		"description": stringField,
		"id":          stringField,
		"live":        map[string]any{"type": "boolean"},
		"openui_name": stringField,
		"status": map[string]any{
			"type": "string",
			"enum": []any{"ok", "extension_inactive", "name_conflict"},
		},
		"title": stringField,
		"tools": stringList,
	}
	if listItem {
		properties["extension"] = stringField
	}
	required := make([]any, 0, len(properties))
	for _, name := range schemaMapKeys(properties) {
		required = append(required, name)
	}
	return map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object", "properties": properties, "required": required,
		},
	}
}

func addTranscriptPartPatches(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	integer := map[string]any{"type": "integer"}
	patch := map[string]any{
		"type": "object", "nullable": true,
		"required": []any{"base_count", "base_sequence", "indexes", "part_count"},
		"properties": map[string]any{
			"base_sequence": map[string]any{"type": "integer", "format": "int64"},
			"base_count":    integer,
			"indexes":       map[string]any{"type": "array", "items": integer},
			"part_count":    integer,
		},
	}
	// Each historical session API has three inline entry schemas, the read and two stream frames.
	for _, root := range []string{"/api/sessions/{session_id}", "/api/workspaces/{workspace_id}/sessions/{session_id}"} {
		addOptionalQueryFlag(t, baseline, current, root+"/stream", "get", "limit", "parts_patch")
		for suffix, count := range map[string]int{"/transcript": 1, "/stream": 2} {
			op := nodeAt(t, baseline, "paths", root+suffix, "get")
			got := addSchemaPropertiesBySignature(op, []string{"message", "sequence", "start_sequence"}, 3,
				[]string{"parts_patch"}, map[string]any{"parts_patch": patch}, nil)
			if got != count {
				t.Fatalf("%s%s: found %d historical entry schemas, want %d", root, suffix, got, count)
			}
		}
	}
}

// addTranscriptToolImages declares the optional tool_images parameter of the transcript reads. The
// document comparison reads only the schema of a parameter, so the helper also pins its name, its
// place in the request and its optional state.
func addTranscriptToolImages(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	want := map[string]any{
		"name": "tool_images", "in": "query",
		"schema": map[string]any{"type": "string", "default": "inline", "enum": []any{"inline", "reference"}},
	}
	for _, path := range []string{
		"/api/workspaces/{workspace_id}/sessions/{session_id}/transcript",
		"/api/workspaces/{workspace_id}/sessions/{session_id}/stream",
		"/api/sessions/{session_id}/transcript",
		"/api/sessions/{session_id}/stream",
	} {
		parameters, _ := nodeAt(t, current, "paths", path, "get")["parameters"].([]any)
		index := slices.IndexFunc(parameters, func(parameter any) bool {
			return parameter.(map[string]any)["name"] == "tool_images"
		})
		if index < 0 {
			t.Fatalf("%s: tool_images parameter is missing", path)
		}
		actual := maps.Clone(parameters[index].(map[string]any))
		delete(actual, "description")
		if !reflect.DeepEqual(actual, want) {
			t.Fatalf("%s: tool_images parameter = %#v, want %#v", path, actual, want)
		}
		operation := nodeAt(t, baseline, "paths", path, "get")
		historical, _ := operation["parameters"].([]any)
		if len(historical) < index {
			t.Fatalf("%s: historical parameters = %d, want at least %d", path, len(historical), index)
		}
		operation["parameters"] = slices.Insert(historical, index, any(want))
	}
}

// Keep the original HTTP response on each route that also accepts a WebSocket upgrade.
func addOptionalStreamUpgrades(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	for _, path := range []string{
		"/api/cmd-palette/stream",
		"/api/cmd-palette/view-sessions/{session}/stream",
		"/api/cmd-palette/views/{id}/stream",
		"/api/extensions/{name}/logs",
		"/api/sessions/{session_id}/components/{block_id}/live/{view_session}/stream",
		"/api/sessions/{session_id}/stream",
		"/api/settings/observability/log-tail",
		"/api/workspaces/{workspace_id}/loop-runs/{run_id}/events",
		"/api/workspaces/{workspace_id}/sessions/{session_id}/stream",
		"/api/workspaces/{workspace_id}/worktrees/{worktree_id}/stream",
	} {
		responses := nodeAt(t, current, "paths", path, "get", "responses")
		if upgrade := nodeAt(t, responses, "101"); !reflect.DeepEqual(upgrade, map[string]any{
			"description": "WebSocket upgrade; each text message contains one complete SSE frame",
		}) {
			t.Fatalf("%s: unexpected stream upgrade contract %#v", path, upgrade)
		}
		content := "text/event-stream"
		if path == "/api/extensions/{name}/logs" {
			content = "application/json"
		}
		nodeAt(t, responses, "200", "content", content)
	}

	// Insert only the optional cursor immediately before the historical resume header.
	for _, path := range []string{
		"/api/sessions/{session_id}/stream",
		"/api/workspaces/{workspace_id}/loop-runs/{run_id}/events",
		"/api/workspaces/{workspace_id}/sessions/{session_id}/stream",
		"/api/workspaces/{workspace_id}/worktrees/{worktree_id}/stream",
	} {
		operation := nodeAt(t, baseline, "paths", path, "get")
		old := operation["parameters"].([]any)
		index := slices.IndexFunc(old, func(value any) bool {
			header := value.(map[string]any)
			return header["name"] == "Last-Event-ID" && header["in"] == "header"
		})
		params := nodeAt(t, current, "paths", path, "get")["parameters"].([]any)
		if index < 0 || index+1 >= len(params) || !reflect.DeepEqual(params[index+1], old[index]) {
			t.Fatalf("%s: the original Last-Event-ID header must follow last_event_id", path)
		}
		want := map[string]any{
			"name": "last_event_id", "in": "query", "schema": map[string]any{"type": "string"},
			"description": "Resume cursor when Last-Event-ID cannot be set; the header takes precedence",
		}
		if !reflect.DeepEqual(params[index], want) {
			t.Fatalf("%s: expected an optional last_event_id string, got %#v", path, params[index])
		}
		operation["parameters"] = slices.Insert(old, index, any(want))
	}
}
