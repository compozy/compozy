package mcp

import (
	"encoding/json"
	"strings"
)

// hostedDeclaredSchemaPointer locates the declared schema inside the widened advertised schema.
const hostedDeclaredSchemaPointer = "#/anyOf/0"

// hostedResultEnvelopeSchema covers truncated results and results without an object payload.
const hostedResultEnvelopeSchema = `{
	"type":"object",
	"description":"When truncated is true, call read_tool with an artifacts[].uri to read the complete result.",
	"required":["truncated"],
	"properties":{
		"truncated":{"type":"boolean"},
		"truncated_from_bytes":{"type":"integer","minimum":0},
		"preview":{"type":"string"},
		"structured":{"description":"The original structured result if it fits without the media."},
		"artifacts":{
			"type":"array",
			"items":{
				"type":"object",
				"required":["uri"],
				"properties":{
					"uri":{"type":"string"},
					"name":{"type":"string"},
					"mime_type":{"type":"string"},
					"bytes":{"type":"integer","minimum":0},
					"sha256":{"type":"string"}
				}
			}
		},
		"read_tool":{"type":"string"}
	},
	"additionalProperties":false
}`

// hostedErrorEnvelopeSchema accepts the typed `{"error":{...}}` payload carried by hosted tool errors.
const hostedErrorEnvelopeSchema = `{
	"type":"object",
	"required":["error"],
	"properties":{
		"error":{
			"type":"object",
			"required":["code","message"],
			"properties":{"code":{"type":"string"},"message":{"type":"string"}}
		}
	}
}`

// hostedOutputSchema widens a descriptor output schema so every hosted result shape validates:
// the declared payload, the structured result continuation, or a typed tool error. MCP clients
// validate structuredContent against the advertised schema, including on error results.
func hostedOutputSchema(schema json.RawMessage) any {
	if len(schema) == 0 {
		return nil
	}
	decoded, err := decodeHostedJSON(schema)
	if err != nil {
		return cloneRaw(schema)
	}
	declared, ok := decoded.(map[string]any)
	if !ok {
		return cloneRaw(schema)
	}
	wrapped := map[string]any{"type": hostedSchemaObject}
	if dialect, present := declared["$schema"]; present {
		wrapped["$schema"] = dialect
		delete(declared, "$schema")
	}
	if _, embedded := declared["$id"]; !embedded {
		// Without its own $id the declared schema shares the advertised document, so every local
		// JSON pointer it uses must now start at its new location.
		rebaseHostedSchemaRefs(declared)
	}
	wrapped["anyOf"] = []any{
		declared,
		json.RawMessage(hostedResultEnvelopeSchema),
		json.RawMessage(hostedErrorEnvelopeSchema),
	}
	// The proxy keeps every schema for its whole life, and encoded JSON is far smaller than decoded maps.
	encoded, err := json.Marshal(wrapped)
	if err != nil {
		return wrapped
	}
	return json.RawMessage(encoded)
}

// rebaseHostedSchemaRefs rewrites local "#" and "#/..." references of one schema object in place.
// Plain-name anchors ("#name") are location-independent and stay unchanged.
func rebaseHostedSchemaRefs(schema map[string]any) {
	if _, embedded := schema["$id"]; embedded {
		return
	}
	for keyword, value := range schema {
		switch keyword {
		case "$ref", "$dynamicRef":
			if ref, ok := value.(string); ok && (ref == "#" || strings.HasPrefix(ref, "#/")) {
				schema[keyword] = hostedDeclaredSchemaPointer + strings.TrimPrefix(ref, "#")
			}
		case "const", "enum", "default", hostedSchemaExamples:
			// Instance values, not subschemas.
		case "properties", "patternProperties", hostedSchemaDefs, hostedSchemaDefinitions, "dependentSchemas":
			if children, ok := value.(map[string]any); ok {
				for _, child := range children {
					rebaseHostedSchemaValue(child)
				}
			}
		default:
			rebaseHostedSchemaValue(value)
		}
	}
}

func rebaseHostedSchemaValue(value any) {
	switch typed := value.(type) {
	case map[string]any:
		rebaseHostedSchemaRefs(typed)
	case []any:
		for _, item := range typed {
			rebaseHostedSchemaValue(item)
		}
	}
}
