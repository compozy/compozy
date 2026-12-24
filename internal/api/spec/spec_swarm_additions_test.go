package spec

import (
	"maps"
	"slices"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func assertExtensionAssetDocument(t *testing.T, doc *openapi3.T) {
	t.Helper()
	const path = "/api/workspaces/{workspace_id}/extensions/{extension}/assets/{asset}"
	op := operationFor(t, doc, path, httpMethodGet)
	for _, name := range []string{"workspace_id", "extension", "asset"} {
		assertParameter(t, op, name, specParameterInPath, true)
	}
	assertParameter(t, op, specProfileKey, specParameterInQuery, false)
	for _, status := range []int{200, 206} {
		schema := responseSchema(t, op, status, specBinaryContentType)
		if schema.Type == nil || !schema.Type.Is("string") || schema.Format != "binary" {
			t.Fatalf("asset %d response schema = %+v, want binary", status, schema)
		}
	}
	assertResponseStatus(t, op, 416)
	for _, status := range []int{400, 403, 404, 415, 500} {
		schema := jsonResponseSchema(t, op, status)
		errorSchema := schema.Properties["error"]
		if errorSchema == nil || errorSchema.Ref != "#/components/schemas/PanelError" {
			t.Fatalf("asset %d response schema = %+v, want panel error", status, schema)
		}
	}
}

func addSwarmSessionSchemaFields(t *testing.T, baseline, components map[string]any) {
	t.Helper()
	if addSwarmSessionPayloadFields(baseline) == 0 {
		t.Fatal("approved Swarm fields: no historical session payloads found")
	}
	annotation := swarmObjectSchema(map[string]any{
		"fold":      map[string]any{"type": "boolean"},
		"key":       map[string]any{"type": "string"},
		"kind":      map[string]any{"type": "string"},
		"name":      map[string]any{"type": "string"},
		"namespace": map[string]any{"type": "string"},
	})
	// Only the lead of a finished group has these fields, so they are optional.
	optional := annotation["properties"].(map[string]any)
	optional["left"], optional["outcome"] = map[string]any{"type": "integer"}, map[string]any{"type": "string"}
	components["SessionAnnotationPayload"] = annotation
	components["SessionAnnotatedPayload"] = swarmObjectSchema(map[string]any{
		"needs_you": map[string]any{"type": "integer"},
		"total":     map[string]any{"type": "integer"},
		"waiting":   map[string]any{"type": "integer"},
		"working":   map[string]any{"type": "integer"},
	})
	addSessionToolGrantSchemas(t, baseline, components)
	addAnnotationQueryParameters(t, baseline)
}

// The shared view transport gained optional fields for session panels and resync-capable clients.
func addSwarmViewTransportSchemas(t *testing.T, baseline, oldComponents, newComponents map[string]any) {
	t.Helper()
	panel := map[string]any{"$ref": "#/components/schemas/Panel"}
	collection := nullableSwarmComponent("ViewCollection")
	if walkSchemaProperties(baseline, func(properties map[string]any) int {
		if properties["view"] == nil || properties["chrome"] == nil || properties["sections"] == nil {
			return 0
		}
		properties["panel"] = panel
		return 1
	}) == 0 {
		t.Fatal("approved panel transport: no historical view payloads found")
	}
	if walkSchemaProperties(baseline, func(properties map[string]any) int {
		if properties["view_session"] == nil || properties["handlers"] == nil || properties["generation"] == nil {
			return 0
		}
		properties["collection"] = collection
		properties["resync"] = map[string]any{"type": "boolean"}
		return 1
	}) == 0 {
		t.Fatal("approved panel transport: no historical view frames found")
	}
	request := baseline
	for _, key := range []string{
		"paths", "/api/cmd-palette/views/{id}/open", "post", "requestBody", "content", "application/json", "schema",
	} {
		request = request[key].(map[string]any)
	}
	request["properties"].(map[string]any)["capabilities"] = map[string]any{
		"type": "array", "items": map[string]any{"type": "string"},
	}
	if newComponents["Panel"] == nil || newComponents["ViewCollection"] == nil {
		t.Fatal("approved panel transport: missing Panel or ViewCollection component")
	}
	walker := approvedAdditionWalker{oldComponents: oldComponents, components: newComponents}
	walker.carryComponents(panel)
	walker.carryComponents(collection)
}

func addSessionToolGrantSchemas(t *testing.T, baseline, components map[string]any) {
	t.Helper()
	if touched := walkSchemaProperties(baseline, func(properties map[string]any) int {
		if properties["idempotency_key"] == nil || properties["queue_position"] == nil ||
			properties["steer_delivery"] == nil || properties["replayed"] == nil {
			return 0
		}
		properties["tool_grant"] = nullableSwarmComponent("SessionToolGrantResult")
		return 1
	}); touched == 0 {
		t.Fatal("approved session tool grant result: no historical prompt result schemas found")
	}
	components["SessionToolGrantResult"] = map[string]any{
		"type": "object", "required": []any{"applied"},
		"properties": map[string]any{
			"applied":  map[string]any{"type": "boolean"},
			"grant_id": map[string]any{"type": "string"},
			"reason":   map[string]any{"type": "string"},
		},
	}
	components["SessionToolGrant"] = swarmObjectSchema(map[string]any{
		"created_at": map[string]any{"type": "string", "format": "date-time"},
		"id":         map[string]any{"type": "string"},
		"pattern":    map[string]any{"type": "string"},
		"publisher":  map[string]any{"type": "string"},
		"revoked_at": map[string]any{"type": "string", "format": "date-time", "nullable": true},
		"source":     map[string]any{"type": "string"},
	})
	components["SessionToolGrantListResponse"] = swarmObjectSchema(map[string]any{
		"grants": map[string]any{
			"type": "array", "items": map[string]any{"$ref": "#/components/schemas/SessionToolGrant"},
		},
	})
	components["SessionToolGrantRevocation"] = swarmObjectSchema(map[string]any{
		"id":         map[string]any{"type": "string"},
		"revoked_at": map[string]any{"type": "string", "format": "date-time"},
	})
}

func swarmObjectSchema(properties map[string]any) map[string]any {
	required := make([]any, 0, len(properties))
	for _, key := range slices.Sorted(maps.Keys(properties)) {
		required = append(required, key)
	}
	return map[string]any{"type": "object", "properties": properties, "required": required}
}

func addSwarmSessionPayloadFields(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSwarmSessionPayloadFields(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSwarmSessionPayloadFields(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["badge"] == nil || properties["attachable"] == nil || properties["id"] == nil {
			return count
		}
		properties["annotation"] = nullableSwarmComponent("SessionAnnotationPayload")
		properties["annotated"] = nullableSwarmComponent("SessionAnnotatedPayload")
		properties["stopped_by"] = map[string]any{"type": "string"}
		properties["stop_seq"] = map[string]any{"type": "integer", "format": "int64", "nullable": true}
		count++
	}
	return count
}

func nullableSwarmComponent(name string) map[string]any {
	return map[string]any{"oneOf": []any{
		map[string]any{"$ref": "#/components/schemas/" + name},
		map[string]any{"enum": []any{nil}, "nullable": true},
	}}
}

func addAnnotationQueryParameters(t *testing.T, baseline map[string]any) {
	t.Helper()
	filters := []any{
		map[string]any{"in": "query", "name": "annotation_namespace", "schema": map[string]any{"type": "string"}},
		map[string]any{"in": "query", "name": "annotation_key", "schema": map[string]any{"type": "string"}},
	}
	paths := baseline["paths"].(map[string]any)
	for _, path := range []string{"/api/sessions", "/api/workspaces/{workspace_id}/sessions", "/api/sessions/facets"} {
		operation := paths[path].(map[string]any)["get"].(map[string]any)
		parameters := operation["parameters"].([]any)
		agent := slices.IndexFunc(parameters, func(parameter any) bool {
			return parameter.(map[string]any)["name"] == "agent"
		})
		if agent < 0 {
			t.Fatalf("approved annotation filters: missing agent parameter at %s", path)
		}
		operation["parameters"] = slices.Insert(parameters, agent+1, filters...)
	}
}
