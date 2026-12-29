package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/tools/toolcatalog"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	hostedSchemaExamples    = "examples"
	hostedSchemaDefs        = "$defs"
	hostedSchemaDefinitions = "definitions"
	hostedSchemaObject      = "object"
)

const shortSchemaNotice = "Short schema: call compozy__tool_info for the full schema."

type shortSchemaKey struct {
	digest [sha256.Size]byte
	limit  int
}

type shortSchema struct {
	raw json.RawMessage
}

var shortSchemas toolcatalog.Interner[shortSchemaKey, shortSchema]

func currentSchemaLimit(limit func() int) int {
	if limit != nil {
		return limit()
	}
	return config.DefaultHostedMCPSchemaMaxBytes
}

// ListedSchema reports the form presented by tools/list. Tool info always returns the full descriptor.
func ListedSchema(descriptor tools.Descriptor, limit func() int) string {
	if schema := listedInputSchema(&descriptor, currentSchemaLimit(limit)); schema != nil && schema.raw != nil {
		return "short"
	}
	return "full"
}

// Retain only the latest projection of a bind. It keeps weakly interned schemas alive across lists.
type listedSchemaProjection struct {
	fullDigest string
	limit      int
	response   HostedProjectionResponse
}

func (s *HostedService) listedProjectionForBind(
	record *hostedBindRecord,
	response HostedProjectionResponse,
) HostedProjectionResponse {
	limit := currentSchemaLimit(s.schemaMaxBytes)
	memo := record.digestMemo
	if memo == nil || response.Digest == "" {
		return listedProjection(response, limit)
	}
	memo.mu.Lock()
	defer memo.mu.Unlock()
	if memo.listed.fullDigest != response.Digest || memo.listed.limit != limit {
		// The bind flight can supply a detached copy. Keep the immutable snapshot in the memo.
		input := response
		if memo.previous.Digest == response.Digest {
			input = memo.previous
		}
		listing := listedProjection(input, limit)
		memo.listed = listedSchemaProjection{fullDigest: response.Digest, limit: limit}
		if len(listing.shortSchemas) > 0 {
			memo.listed.response = listing
		}
	}
	if len(memo.listed.response.shortSchemas) == 0 {
		return response
	}
	return memo.listed.response
}

// Only the wire projection changes. Activation receipts still identify the full entitlement.
func listedProjection(response HostedProjectionResponse, limit int) HostedProjectionResponse {
	if limit == 0 {
		return response
	}
	copied := false
	for i := range response.Tools {
		schema := listedInputSchema(&response.Tools[i].Descriptor, limit)
		if schema == nil {
			continue
		}
		response.shortSchemas = append(response.shortSchemas, schema)
		if schema.raw == nil {
			continue
		}
		if !copied {
			response.Tools = slices.Clone(response.Tools)
			copied = true
		}
		descriptor := &response.Tools[i].Descriptor
		descriptor.InputSchema = schema.raw
		descriptor.Description = strings.TrimSpace(descriptor.Description + " " + shortSchemaNotice)
	}
	if copied {
		response.Digest = hostedProjectionDigest(response.Tools)
	}
	return response
}

func listedInputSchema(d *tools.Descriptor, limit int) *shortSchema {
	if limit <= 0 || len(d.InputSchema) <= limit ||
		(d.Source.Kind != tools.SourceMCP && d.Source.Kind != tools.SourceExtension) {
		return nil
	}
	key := shortSchemaKey{sha256.Sum256(d.InputSchema), limit}
	result, err := shortSchemas.Intern(key, func() (*shortSchema, error) {
		return compactSchema(d.InputSchema, limit), nil
	})
	if err != nil {
		return nil
	}
	return result
}

func compactSchema(raw json.RawMessage, limit int) *shortSchema {
	root, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return &shortSchema{}
	}
	var candidate []byte
	stages := []string{hostedSchemaExamples, "$comment", "title", "deep", "truncate", hostedSchemaObject}
	for _, stage := range stages {
		changed, _ := simplifySchema(root, 0, stage)
		if !changed {
			continue
		}
		candidate, err = json.Marshal(root)
		if err != nil {
			return &shortSchema{}
		}
		if len(candidate) <= limit {
			break
		}
	}
	if len(candidate) == 0 || len(candidate) >= len(raw) {
		return &shortSchema{}
	}
	// An offline compiler rejects dangling references without reading a provider URL or file.
	const resource = "https://compozy.invalid/listed-tool-schema.json"
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(jsonschema.SchemeURLLoader{})
	if err := compiler.AddResource(resource, root); err != nil {
		return &shortSchema{}
	}
	if _, err := compiler.Compile(resource); err != nil {
		return &shortSchema{}
	}
	if err := tools.ValidateJSONObject("input_schema", candidate, true); err != nil {
		return &shortSchema{}
	}
	return &shortSchema{raw: candidate}
}

// Traverse schema positions only. Property names and literal enum, const and default values are data.
func simplifySchema(value any, depth int, stage string) (changed, protected bool) {
	node, ok := value.(map[string]any)
	if !ok {
		return false, false
	}
	for _, key := range []string{
		"required", "enum", "const", "$ref", "$dynamicRef", "$anchor", "$id", hostedSchemaDefs, hostedSchemaDefinitions,
	} {
		if _, present := node[key]; present {
			protected = true
		}
	}
	visit := func(child any, level int) {
		edited, keep := simplifySchema(child, level, stage)
		changed = changed || edited
		protected = protected || keep
	}
	for key, child := range node {
		switch key {
		case "properties",
			"patternProperties",
			hostedSchemaDefs,
			hostedSchemaDefinitions,
			"dependentSchemas",
			"dependencies":
			if children, ok := child.(map[string]any); ok {
				for _, schema := range children {
					visit(schema, depth+1)
				}
			}
		case "anyOf", "oneOf", "allOf", "prefixItems", "items":
			if children, ok := child.([]any); ok {
				for _, schema := range children {
					visit(schema, depth)
				}
			} else {
				visit(child, depth)
			}
		case "not", "if", "then", "else", "additionalProperties", "propertyNames", "additionalItems", "contains",
			"unevaluatedItems", "unevaluatedProperties", "contentSchema":
			visit(child, depth)
		}
	}
	return simplifySchemaNode(node, depth, stage, protected) || changed, protected
}

func simplifySchemaNode(node map[string]any, depth int, stage string, protected bool) bool {
	switch stage {
	case hostedSchemaExamples, "$comment", "title":
		if _, exists := node[stage]; exists {
			delete(node, stage)
			return true
		}
	case "deep":
		if _, exists := node["description"]; depth > 3 && exists {
			delete(node, "description")
			return true
		}
	case "truncate":
		if desc, ok := node["description"].(string); ok && utf8.RuneCountInString(desc) > 200 {
			node["description"] = string([]rune(desc)[:200])
			return true
		}
	case hostedSchemaObject:
		// Preserve all three property levels. Only their optional descendants may disappear.
		if depth >= 3 && !protected && node["type"] == hostedSchemaObject && len(node) > 1 {
			clear(node)
			node["type"] = hostedSchemaObject
			return true
		}
	}
	return false
}
