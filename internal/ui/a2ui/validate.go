package a2ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	schemaAgentURL   = "https://a2ui.org/specification/v1_0/agent_to_renderer.json"
	schemaCommonURL  = "https://a2ui.org/specification/v1_0/common_types.json"
	schemaCatalogURL = "https://a2ui.org/specification/v1_0/catalog.json"

	// actionRegistryExtension is the surface metadata key that declares a strict action registry.
	actionRegistryExtension = "compozy_actions"
)

// mediaComponents are A2UI basic-catalog media components deliberately excluded in v1.
var mediaComponents = map[string]struct{}{
	"Image":       {},
	"Video":       {},
	"AudioPlayer": {},
}

// envelopeKeys are the only top-level keys an agent-to-renderer message may carry.
var envelopeKeys = map[string]struct{}{
	"version":                   {},
	messageKindCreateSurface:    {},
	messageKindUpdateComponents: {},
	messageKindUpdateDataModel:  {},
	messageKindDeleteSurface:    {},
	"callRendererFunction":      {},
	"agentFunctionResponse":     {},
}

// Validator validates A2UI 1.0 messages against the embedded catalog and the
// official A2UI schemas, then folds them into deterministic surface state.
type Validator struct {
	catalog *Catalog
	schema  *jsonschema.Schema
}

var (
	validatorOnce sync.Once
	validator     *Validator
	validatorErr  error
)

// NewValidator compiles the A2UI schemas once and returns the shared validator.
func NewValidator() (*Validator, error) {
	validatorOnce.Do(func() {
		validator, validatorErr = buildValidator()
	})
	if validatorErr != nil {
		return nil, validatorErr
	}
	return validator, nil
}

func buildValidator() (*Validator, error) {
	catalog, err := DefaultCatalog()
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	for _, resource := range []struct {
		url  string
		file string
	}{
		{schemaCommonURL, "schemas/common_types.json"},
		{schemaAgentURL, "schemas/agent_to_renderer.json"},
	} {
		doc, err := loadSchemaDocument(resource.file)
		if err != nil {
			return nil, err
		}
		if err := compiler.AddResource(resource.url, doc); err != nil {
			return nil, fmt.Errorf("a2ui: add schema resource %s: %w", resource.file, err)
		}
	}
	catalogDoc, err := loadCatalogSchemaDocument()
	if err != nil {
		return nil, err
	}
	if err := compiler.AddResource(schemaCatalogURL, catalogDoc); err != nil {
		return nil, fmt.Errorf("a2ui: add catalog schema resource: %w", err)
	}
	schema, err := compiler.Compile(schemaAgentURL)
	if err != nil {
		return nil, fmt.Errorf("a2ui: compile a2ui schema: %w", err)
	}
	return &Validator{catalog: catalog, schema: schema}, nil
}

func loadSchemaDocument(path string) (any, error) {
	raw, err := schemaFS.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("a2ui: read embedded schema %s: %w", path, err)
	}
	raw = normalizeSchemaPatterns(raw)
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("a2ui: decode embedded schema %s: %w", path, err)
	}
	return doc, nil
}

func loadCatalogSchemaDocument() (any, error) {
	raw := normalizeSchemaPatterns(append([]byte(nil), catalogJSON...))
	// The envelope schema resolves its component tree through the relative
	// reference "catalog.json". Register the Compozy catalog under that URL so
	// the official envelope validates the closed catalog, not the basic one.
	raw = bytes.ReplaceAll(
		raw,
		[]byte(`"https://compozy.dev/a2ui/catalogs/ui/v1/catalog.json"`),
		[]byte(`"`+schemaCatalogURL+`"`),
	)
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("a2ui: decode catalog schema: %w", err)
	}
	return doc, nil
}

// normalizeSchemaPatterns translates the two Unicode property escapes the
// official schemas use into the equivalent classes Go's regexp understands.
// Runtime identifier checks re-apply exact UAX #31 membership, so this only
// relaxes the JSON Schema dialect, never the accepted identifier set.
func normalizeSchemaPatterns(raw []byte) []byte {
	replacements := [][2]string{
		{`\\p{XID_Start}`, `\\p{L}\\p{Nl}`},
		{`\\p{XID_Continue}`, `\\p{L}\\p{Nl}\\p{Nd}\\p{Mn}\\p{Mc}\\p{Pc}`},
	}
	for _, replacement := range replacements {
		raw = bytes.ReplaceAll(raw, []byte(replacement[0]), []byte(replacement[1]))
	}
	return raw
}

// Validate checks one message and returns the decoded envelope plus the action
// registry it declares, if any. Rules that need prior surface state are
// enforced by ApplyBatch.
func (v *Validator) Validate(raw json.RawMessage) (*Message, ActionRegistry, error) {
	if v == nil || v.schema == nil {
		return nil, nil, errors.New("a2ui: validator is required")
	}
	if len(raw) == 0 {
		return nil, nil, Errorf(ReasonInvalidMessage, "", "message is empty")
	}
	if len(raw) > MaxMessageBytes {
		return nil, nil, Errorf(
			ReasonBudgetExceeded,
			"",
			"message is %d bytes, limit is %d",
			len(raw),
			MaxMessageBytes,
		)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, Errorf(ReasonInvalidMessage, "", "message is not valid JSON: %s", err)
	}
	var message Message
	if err := json.Unmarshal(raw, &message); err != nil {
		return nil, nil, Errorf(ReasonInvalidMessage, "", "message envelope is invalid: %s", err)
	}
	if err := checkEnvelopeKeys(instance); err != nil {
		return nil, nil, err
	}
	if err := rejectUnsupported(instance); err != nil {
		return nil, nil, err
	}
	if kind := message.Kind(); kind == "" {
		return nil, nil, Errorf(
			ReasonInvalidMessage,
			"",
			"message must carry exactly one of createSurface, updateComponents, updateDataModel, deleteSurface",
		)
	}
	registry, err := v.checkMessage(&message)
	if err != nil {
		return nil, nil, err
	}
	if err := v.schema.Validate(instance); err != nil {
		return nil, nil, classifySchemaError(err)
	}
	return &message, registry, nil
}

func checkEnvelopeKeys(instance any) error {
	object, ok := instance.(map[string]any)
	if !ok {
		return Errorf(ReasonInvalidMessage, "", "message must be a JSON object")
	}
	for key := range object {
		if _, allowed := envelopeKeys[key]; !allowed {
			return Errorf(ReasonInvalidMessage, "/"+escapePointer(key), "unknown envelope key %q", key)
		}
	}
	return nil
}

// protocolExclusion reports the v1 exclusion a protocol key carries, and the two keys
// whose presence the message reports separately. An empty name means the key is allowed.
func protocolExclusion(key string) (excluded string, callRenderer bool, agentFunction bool) {
	switch key {
	case "@checks":
		return "@checks", false, false
	case "@call":
		return "@call", false, false
	case "functionCall":
		return "functionCall", false, false
	case "theme":
		return "theme", false, false
	case "callRendererFunction":
		return "", true, false
	case "agentFunctionResponse":
		return "", false, true
	default:
		return "", false, false
	}
}

// isProtocolKey reports whether the key names a protocol position, where the v1
// exclusions apply. A data model, a schema property or a model value is ordinary
// content: a name such as "theme" stays valid there.
//
// The component envelope is the protocol position: its props describe the surface
// and bind the data model. The content positions are the data model itself and the
// schemas an action declares.
func isProtocolKey(key string) bool {
	switch key {
	case "dataModel", "properties", "items", "params", "context", "required":
		return false
	default:
		return true
	}
}

// rejectUnsupported reports v1 exclusions before schema validation so the agent
// sees the product decision rather than a generic schema failure.
func rejectUnsupported(instance any) error {
	callRenderer := false
	agentFunction := false
	unsupported := ""
	var walk func(node any, path string, protocolPosition bool)
	walk = func(node any, path string, protocolPosition bool) {
		if unsupported != "" {
			return
		}
		switch typed := node.(type) {
		case map[string]any:
			for key, value := range typed {
				if key == jsonKeyComponent {
					if text, ok := value.(string); ok {
						if _, media := mediaComponents[text]; media {
							unsupported = path + "/component"
							return
						}
					}
				}
				// The exclusions belong to the protocol positions only. A data model or a
				// schema property named "theme" is ordinary content and stays valid.
				if protocolPosition {
					excluded, renderer, agent := protocolExclusion(key)
					if excluded != "" {
						unsupported = path + "/" + excluded
						return
					}
					callRenderer = callRenderer || renderer
					agentFunction = agentFunction || agent
				}
				walk(value, path+"/"+escapePointer(key), protocolPosition && isProtocolKey(key))
			}
		case []any:
			for i, item := range typed {
				walk(item, fmt.Sprintf("%s/%d", path, i), protocolPosition)
				if unsupported != "" {
					return
				}
			}
		}
	}
	walk(instance, "", true)
	switch {
	case unsupported != "":
		return Errorf(
			ReasonUnsupportedFeature,
			unsupported,
			"A2UI v1 surfaces support neither @checks, @call, function actions, media, nor theme",
		)
	case callRenderer:
		return Errorf(
			ReasonUnsupportedFeature,
			"/callRendererFunction",
			"renderer function calls are out of scope for v1",
		)
	case agentFunction:
		return Errorf(
			ReasonUnsupportedFeature,
			"/agentFunctionResponse",
			"agent function responses are out of scope for v1",
		)
	default:
		return nil
	}
}

// checkMessage applies catalog and shape rules the JSON Schema cannot express.
func (v *Validator) checkMessage(message *Message) (ActionRegistry, error) {
	surfaceID := message.SurfaceID()
	if surfaceID == "" {
		return nil, Errorf(ReasonInvalidMessage, "/"+message.Kind(), "surfaceId is required")
	}
	if !validSurfaceID(surfaceID) {
		return nil, Errorf(
			ReasonInvalidMessage,
			"/"+message.Kind()+"/surfaceId",
			"surfaceId must match [A-Za-z0-9_-]{1,64}",
		)
	}
	switch message.Kind() {
	case "createSurface":
		if catalogID := strings.TrimSpace(message.CreateSurface.CatalogID); catalogID != "" && catalogID != CatalogID {
			return nil, Errorf(
				ReasonUnknownCatalog,
				"/createSurface/catalogId",
				"catalogId %q is not %q",
				catalogID,
				CatalogID,
			)
		}
		registry, err := actionRegistryFromMetadata(message.CreateSurface.Metadata)
		if err != nil {
			return nil, err
		}
		if len(message.CreateSurface.Components) > MaxComponents {
			return nil, Errorf(
				ReasonBudgetExceeded,
				"/createSurface/components",
				"%d components exceed the %d limit",
				len(message.CreateSurface.Components),
				MaxComponents,
			)
		}
		if err := v.checkComponents(message.CreateSurface.Components, "/createSurface/components"); err != nil {
			return nil, err
		}
		return registry, nil
	case "updateComponents":
		if len(message.UpdateComponents.Components) > MaxComponents {
			return nil, Errorf(
				ReasonBudgetExceeded,
				"/updateComponents/components",
				"%d components exceed the %d limit",
				len(message.UpdateComponents.Components),
				MaxComponents,
			)
		}
		return nil, v.checkComponents(message.UpdateComponents.Components, "/updateComponents/components")
	case "updateDataModel":
		if !validJSONPointer(message.UpdateDataModel.Path) {
			return nil, Errorf(
				ReasonInvalidValue,
				"/updateDataModel/path",
				"path must be a JSON Pointer",
			)
		}
		return nil, nil
	default:
		return nil, nil
	}
}

func (v *Validator) checkComponents(components []json.RawMessage, path string) error {
	seen := make(map[string]struct{}, len(components))
	for i, raw := range components {
		componentPath := fmt.Sprintf("%s/%d", path, i)
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil {
			return Errorf(ReasonInvalidMessage, componentPath, "component must be a JSON object")
		}
		var id string
		if err := json.Unmarshal(object["id"], &id); err != nil || strings.TrimSpace(id) == "" {
			return Errorf(ReasonInvalidMessage, componentPath+"/id", "component id is required")
		}
		if !validComponentID(id) {
			return Errorf(
				ReasonInvalidValue,
				componentPath+"/id",
				"component id %q must follow UAX #31",
				id,
			)
		}
		if _, duplicate := seen[id]; duplicate {
			return Errorf(ReasonInvalidValue, componentPath+"/id", "component id %q is repeated", id)
		}
		seen[id] = struct{}{}
		name := ""
		if err := json.Unmarshal(object[jsonKeyComponent], &name); err != nil || name == "" {
			return Errorf(ReasonInvalidMessage, componentPath+"/component", "component type is required")
		}
		if !v.catalog.HasComponent(name) {
			if _, media := mediaComponents[name]; media {
				return Errorf(
					ReasonUnsupportedFeature,
					componentPath+"/component",
					"component %q is out of scope for v1",
					name,
				)
			}
			return Errorf(
				ReasonUnknownComponent,
				componentPath+"/component",
				"component %q is not in %s",
				name,
				CatalogID,
			)
		}
		for key := range object {
			if isEnvelopeProperty(key) {
				continue
			}
			if !v.catalogComponentHasProperty(name, key) {
				return Errorf(
					ReasonUnknownProperty,
					componentPath+"/"+escapePointer(key),
					"component %q has no property %q",
					name,
					key,
				)
			}
		}
		if err := v.checkComponentShape(name, object, componentPath); err != nil {
			return err
		}
	}
	return nil
}

func (v *Validator) catalogComponentHasProperty(component, property string) bool {
	raw, ok := v.catalog.Components[component]
	if !ok {
		return false
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		return false
	}
	_, ok = schema.Properties[property]
	return ok
}

func isEnvelopeProperty(key string) bool {
	switch key {
	case "id", jsonKeyComponent, "@catalogId", "@accessibility", "@metadata":
		return true
	default:
		return false
	}
}

// SortedActionNames returns registry names in stable order (audit and tests).
func (r ActionRegistry) SortedActionNames() []string {
	names := make([]string, 0, len(r))
	for name := range r {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
