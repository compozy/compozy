package spec

// Add the component branch to historical session origin schemas. Keep the historical properties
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
		properties["kind"].(map[string]any)["pattern"] = "^session$"
		hop := properties["hop"].(map[string]any)
		hop["minimum"], hop["maximum"] = float64(1), float64(8)
		session := map[string]any{
			"type": node["type"], "required": node["required"], "properties": properties, "additionalProperties": false,
		}
		delete(node, "type")
		delete(node, "required")
		delete(node, "properties")
		node["oneOf"] = []any{session, map[string]any{
			"type": "object", "required": []any{"kind", "provenance"}, "additionalProperties": false,
			"properties": map[string]any{
				"kind":          map[string]any{"type": "string", "enum": []any{"component"}},
				"provenance":    map[string]any{"type": "string", "pattern": `^component:ext[.].+$`},
				"title_at_send": map[string]any{"type": "string"},
			},
		}}
		count++
	}
	return count
}
