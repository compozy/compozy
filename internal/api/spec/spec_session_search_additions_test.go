package spec

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

// addTranscriptSearchWords declares the approved additive contract of a transcript search by words:
// an optional match parameter after q, and the optional segments of each match. The document
// comparison reads only the schema of a parameter, so the helper also pins its name, its place in
// the request and its optional state.
func addTranscriptSearchWords(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	want := map[string]any{
		"name": "match", "in": "query",
		"schema": map[string]any{"type": "string", "default": "literal", "enum": []any{"literal", "words"}},
	}
	segments := map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object", "required": []any{"text"},
			"properties": map[string]any{
				"hit":  map[string]any{"type": "boolean"},
				"text": map[string]any{"type": "string"},
			},
		},
	}
	named := func(name string) func(any) bool {
		return func(parameter any) bool { return parameter.(map[string]any)["name"] == name }
	}
	for _, path := range []string{
		"/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/search",
		"/api/sessions/{session_id}/transcript/search",
	} {
		parameters, _ := nodeAt(t, current, "paths", path, "get")["parameters"].([]any)
		index := slices.IndexFunc(parameters, named("match"))
		if index < 0 {
			t.Fatalf("%s: match parameter is missing", path)
		}
		actual := maps.Clone(parameters[index].(map[string]any))
		delete(actual, "description")
		if !reflect.DeepEqual(actual, want) {
			t.Fatalf("%s: match parameter = %#v, want %#v", path, actual, want)
		}

		operation := nodeAt(t, baseline, "paths", path, "get")
		historical, _ := operation["parameters"].([]any)
		query := slices.IndexFunc(historical, named("q"))
		if query < 0 {
			t.Fatalf("%s: historical search parameters are missing q", path)
		}
		operation["parameters"] = slices.Insert(historical, query+1, any(want))

		match := nodeAt(t, operation, "responses", "200", "content", "application/json", "schema",
			"properties", "matches", "items", "properties")
		match["segments"] = segments
	}
}
