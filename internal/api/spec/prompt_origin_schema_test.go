package spec

import "testing"

// Add the component, extension and operator branches to historical session origin schemas. Keep the historical properties
// and required list in the session branch so the baseline still checks the established wire.
func addComponentPromptOriginSchema(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addComponentPromptOriginSchema(child)
		}
	case map[string]any:
		for _, child := range node {
			count += addComponentPromptOriginSchema(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["kind"] == nil || properties["session_id"] == nil || properties["workspace_id"] == nil ||
			properties["hop"] == nil || properties["title_at_send"] == nil {
			return count
		}
		for _, field := range []string{"computer_id", "computer_name", "profile_id"} {
			properties[field] = map[string]any{"type": "string"}
		}
		properties["kind"].(map[string]any)["pattern"] = "^session$"
		hop := properties["hop"].(map[string]any)
		hop["minimum"], hop["maximum"] = float64(1), float64(64)
		session := map[string]any{
			"type": node["type"], "required": node["required"], "properties": properties, "additionalProperties": false,
		}
		delete(node, "type")
		delete(node, "required")
		delete(node, "properties")
		node["oneOf"] = []any{
			session,
			map[string]any{
				"type": "object", "required": []any{"kind", "provenance"}, "additionalProperties": false,
				"properties": map[string]any{
					"kind":          map[string]any{"type": "string", "enum": []any{"component"}},
					"provenance":    map[string]any{"type": "string", "pattern": `^component:ext[.].+$`},
					"title_at_send": map[string]any{"type": "string"},
				},
			},
			map[string]any{
				"type": "object", "required": []any{"kind", "provenance"}, "additionalProperties": false,
				"properties": map[string]any{
					"kind": map[string]any{"type": "string", "enum": []any{"extension"}},
					"provenance": map[string]any{
						"type":    "string",
						"pattern": `^extension:([A-Za-z0-9][A-Za-z0-9._-]{0,127}|sha256:[a-f0-9]{64})$`,
					},
				},
			},
			map[string]any{
				"type":                 "object",
				"required":             []any{"hop", "kind", "session_id", "workspace_id"},
				"additionalProperties": false,
				"properties": map[string]any{
					"kind":         map[string]any{"type": "string", "enum": []any{"operator"}},
					"session_id":   map[string]any{"type": "string", "enum": []any{""}},
					"workspace_id": map[string]any{"type": "string", "enum": []any{""}},
					"hop":          map[string]any{"type": "integer", "minimum": float64(0), "maximum": float64(0)},
				},
			},
		}
		count++
	}
	return count
}

// Search matches and outline entries keep every historical field and required set.
func addNavigationOriginSchema(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	for _, route := range []struct{ path, field string }{
		{"/api/sessions/{session_id}/transcript/outline", "entries"},
		{"/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/outline", "entries"},
		{"/api/sessions/{session_id}/transcript/search", "matches"},
		{"/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/search", "matches"},
	} {
		response := baselineOperationSchema(t, paths, route.path, "get", "responses", "200")
		entries := response["properties"].(map[string]any)[route.field].(map[string]any)
		item := entries["items"].(map[string]any)
		item["properties"].(map[string]any)["origin"] = map[string]any{
			"type": "object", "nullable": true, "required": []any{"kind"},
			"properties": map[string]any{
				"kind":          map[string]any{"type": "string"},
				"session_id":    map[string]any{"type": "string"},
				"agent_name":    map[string]any{"type": "string"},
				"title_at_send": map[string]any{"type": "string"},
				"provenance":    map[string]any{"type": "string"},
			},
		}
	}
}
