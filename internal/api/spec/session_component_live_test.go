package spec

import "testing"

func addTranscriptViewBlockField(t *testing.T, baseline, schemas map[string]any) {
	t.Helper()
	schemaProps := func(node map[string]any, keys ...string) map[string]any {
		for _, key := range keys {
			next, ok := node[key].(map[string]any)
			if !ok {
				t.Fatalf("transcript frame baseline schema is missing %q in %v", key, keys)
			}
			node = next
		}
		return node
	}
	const frameName = "ViewFrame"
	oldSchemas := schemaProps(baseline, "components", "schemas")
	for _, name := range []string{"Block", "TranscriptblockNode"} {
		if oldSchemas[name] == nil {
			oldSchemas[name] = schemas[name]
		}
	}
	block := schemaProps(schemas, frameName, "properties")["block"]
	if block == nil {
		t.Fatal("approved transcript block addition: generated ViewFrame.block is missing")
	}
	paths := schemaProps(baseline, "paths")
	stream := schemaProps(paths, "/api/cmd-palette/view-sessions/{session}/stream", "get",
		"responses", "200", "content", specContentTypeEventStream, "schema", "properties")
	open := schemaProps(paths, "/api/cmd-palette/views/{id}/open", "post",
		"responses", "200", "content", "application/json", "schema", "properties", "first_frame", "properties")
	stream["block"] = block
	open["block"] = block
	if oldSchemas[frameName] != nil {
		schemaProps(oldSchemas, frameName, "properties")["block"] = block
	}
}
