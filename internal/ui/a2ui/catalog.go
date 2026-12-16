package a2ui

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
)

//go:embed catalog.json
var catalogJSON []byte

//go:embed schemas/*.json
var schemaFS embed.FS

// Catalog is the parsed compozy/ui/v1 catalog.
type Catalog struct {
	CatalogID       string                     `json:"catalogId"`
	ProtocolVersion string                     `json:"protocolVersion"`
	Instructions    string                     `json:"instructions"`
	Components      map[string]json.RawMessage `json:"components"`
	Functions       map[string]json.RawMessage `json:"functions"`
	Defs            map[string]json.RawMessage `json:"$defs"`
}

var (
	defaultCatalogOnce sync.Once
	defaultCatalog     *Catalog
	defaultCatalogErr  error
)

// DefaultCatalog returns the embedded compozy/ui/v1 catalog.
func DefaultCatalog() (*Catalog, error) {
	defaultCatalogOnce.Do(func() {
		var catalog Catalog
		if err := json.Unmarshal(catalogJSON, &catalog); err != nil {
			defaultCatalogErr = fmt.Errorf("a2ui: decode embedded catalog: %w", err)
			return
		}
		if catalog.CatalogID != CatalogID {
			defaultCatalogErr = fmt.Errorf("a2ui: embedded catalog id %q is not %q", catalog.CatalogID, CatalogID)
			return
		}
		if catalog.ProtocolVersion != ProtocolVersion {
			defaultCatalogErr = fmt.Errorf(
				"a2ui: embedded catalog protocol %q is not %q",
				catalog.ProtocolVersion,
				ProtocolVersion,
			)
			return
		}
		defaultCatalog = &catalog
	})
	if defaultCatalogErr != nil {
		return nil, defaultCatalogErr
	}
	return defaultCatalog, nil
}

// HasComponent reports whether name belongs to the closed catalog.
func (c *Catalog) HasComponent(name string) bool {
	if c == nil {
		return false
	}
	_, ok := c.Components[name]
	return ok
}

// ComponentNames returns the catalog component names in stable order.
func (c *Catalog) ComponentNames() []string {
	if c == nil {
		return nil
	}
	names := make([]string, 0, len(c.Components))
	for name := range c.Components {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Compact renders the model-facing catalog summary returned by compozy__ui_catalog.
func (c *Catalog) Compact() (json.RawMessage, error) {
	if c == nil {
		return nil, fmt.Errorf("a2ui: catalog is required")
	}
	components := make(map[string]any, len(c.Components))
	for _, name := range c.ComponentNames() {
		components[name] = summarizeComponent(c.Components[name])
	}
	summary := map[string]any{
		"catalog_id":        c.CatalogID,
		"protocol_version":  c.ProtocolVersion,
		"surface_id_rule":   `^[A-Za-z0-9_-]{1,64}$`,
		"component_id_rule": `^[\p{XID_Start}_][\p{XID_Continue}]*$ (use plain ASCII ids)`,
		"limits": map[string]any{
			"message_bytes":        MaxMessageBytes,
			"components":           MaxComponents,
			"depth":                MaxDepth,
			"expanded_nodes":       MaxExpandedNodes,
			"live_surfaces":        MaxLiveSurfaces,
			"surface_bytes":        MaxSurfaceBytes,
			"action_context_bytes": MaxActionContextBytes,
			"messages_per_call":    MaxMessages,
		},
		"components": components,
		"rules": []string{
			"exactly one component has id \"root\"",
			"Card takes one child; Row, Column and List take an array of ids or {componentId, path}",
			"props live at the top level; bind data with {\"@path\": \"/json/pointer\"}",
			"Button is the only interactive element and needs action.event.name",
			"declare an action once with createSurface metadata.extensions[\"compozy_actions\"] " +
				"mapping each name to {params: <json schema>} to make the surface strict",
			"no HTML, JavaScript, media, URL, @checks or @call",
			"use updateComponents and updateDataModel to change a live surface, deleteSurface to remove it",
		},
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		return nil, fmt.Errorf("a2ui: encode compact catalog: %w", err)
	}
	return raw, nil
}

type rawComponentSchema struct {
	Type        string                     `json:"type"`
	Description string                     `json:"description"`
	Properties  map[string]json.RawMessage `json:"properties"`
	Required    []string                   `json:"required"`
	Enum        []string                   `json:"enum"`
	Ref         string                     `json:"$ref"`
	Pattern     string                     `json:"pattern"`
	Items       json.RawMessage            `json:"items"`
}

func summarizeComponent(raw json.RawMessage) map[string]any {
	var schema rawComponentSchema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return map[string]any{}
	}
	props := make(map[string]string, len(schema.Properties))
	for name, prop := range schema.Properties {
		if name == jsonKeyComponent {
			continue
		}
		props[name] = describeProperty(prop)
	}
	summary := map[string]any{
		"props": props,
	}
	if len(schema.Required) > 0 {
		required := make([]string, 0, len(schema.Required))
		for _, name := range schema.Required {
			if name == jsonKeyComponent {
				continue
			}
			required = append(required, name)
		}
		summary["required"] = required
	}
	if schema.Description != "" {
		summary["about"] = schema.Description
	}
	return summary
}

func describeProperty(raw json.RawMessage) string {
	var schema rawComponentSchema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return "unknown"
	}
	if len(schema.Enum) > 0 {
		return strings.Join(schema.Enum, "|")
	}
	if ref := strings.TrimSpace(schema.Ref); ref != "" {
		return describeRef(ref)
	}
	if len(schema.Items) > 0 {
		var item rawComponentSchema
		if err := json.Unmarshal(schema.Items, &item); err != nil {
			return "unknown"
		}
		switch {
		case strings.TrimSpace(item.Ref) != "":
			return "array<" + strings.TrimPrefix(describeRef(item.Ref), "@") + ">"
		case item.Type != "":
			return "array<" + item.Type + ">"
		default:
			return jsonTypeArray
		}
	}
	switch schema.Type {
	case "string", "number", "integer", "boolean":
		return schema.Type
	case "object":
		return "object"
	case jsonTypeArray:
		return jsonTypeArray
	default:
		return "any"
	}
}

func describeRef(ref string) string {
	name := ref
	if _, tail, ok := strings.CutLast(ref, "/"); ok {
		name = tail
	}
	switch name {
	case "DynamicString":
		return "string|@path"
	case "DynamicNumber":
		return "number|@path"
	case "DynamicBoolean":
		return "boolean|@path"
	case "DynamicStringList":
		return "string[]|@path"
	case "DynamicValue":
		return "any|@path"
	case "Child":
		return "@component-id"
	case "ChildList":
		return "@component-id[]|{componentId,path}"
	case "Action":
		return "{event:{name,context,userMessage}}"
	case "Weight":
		return "number"
	default:
		if strings.Contains(ref, "#/$defs/") {
			return strings.TrimPrefix(name, "")
		}
		return name
	}
}

// CatalogJSON returns a copy of the embedded catalog source.
func CatalogJSON() []byte {
	return bytes.Clone(catalogJSON)
}
