package spec

import "testing"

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
