package spec

import "testing"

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
