package a2ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/santhosh-tekuri/jsonschema/v6"
	jsonschemakind "github.com/santhosh-tekuri/jsonschema/v6/kind"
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
	"version":               {},
	"createSurface":         {},
	"updateComponents":      {},
	"updateDataModel":       {},
	"deleteSurface":         {},
	"callRendererFunction":  {},
	"agentFunctionResponse": {},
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

// rejectUnsupported reports v1 exclusions before schema validation so the agent
// sees the product decision rather than a generic schema failure.
func rejectUnsupported(instance any) error {
	callRenderer := false
	agentFunction := false
	unsupported := ""
	var walk func(node any, path string)
	walk = func(node any, path string) {
		if unsupported != "" {
			return
		}
		switch typed := node.(type) {
		case map[string]any:
			for key, value := range typed {
				if _, isComponentType := value.(string); isComponentType && key == "component" {
					if _, media := mediaComponents[value.(string)]; media {
						unsupported = path + "/component"
						return
					}
				}
				switch key {
				case "@checks":
					unsupported = path + "/@checks"
					return
				case "@call":
					unsupported = path + "/@call"
					return
				case "functionCall":
					unsupported = path + "/functionCall"
					return
				case "theme":
					unsupported = path + "/theme"
					return
				case "callRendererFunction":
					callRenderer = true
				case "agentFunctionResponse":
					agentFunction = true
				}
				walk(value, path+"/"+escapePointer(key))
				if unsupported != "" {
					return
				}
			}
		case []any:
			for i, item := range typed {
				walk(item, fmt.Sprintf("%s/%d", path, i))
				if unsupported != "" {
					return
				}
			}
		}
	}
	walk(instance, "")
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
		if err := json.Unmarshal(object["component"], &name); err != nil || name == "" {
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
	case "id", "component", "@catalogId", "@accessibility", "@metadata":
		return true
	default:
		return false
	}
}

// checkComponentShape enforces the cross-property rules the catalog schema cannot express.
func (v *Validator) checkComponentShape(name string, object map[string]json.RawMessage, path string) error {
	switch name {
	case "Table":
		var columns []struct {
			Key string `json:"key"`
		}
		if err := json.Unmarshal(object["columns"], &columns); err != nil {
			return nil
		}
		var rows []struct {
			Cells []json.RawMessage `json:"cells"`
		}
		if err := json.Unmarshal(object["rows"], &rows); err != nil {
			return nil
		}
		for i, row := range rows {
			if len(row.Cells) != len(columns) {
				return Errorf(
					ReasonInvalidValue,
					fmt.Sprintf("%s/rows/%d/cells", path, i),
					"row has %d cells but the table declares %d columns",
					len(row.Cells),
					len(columns),
				)
			}
		}
	case "Chart":
		var series []struct {
			Values []float64 `json:"values"`
		}
		if err := json.Unmarshal(object["series"], &series); err != nil {
			return nil
		}
		length := -1
		for i, item := range series {
			if item.Values == nil {
				continue
			}
			if length == -1 {
				length = len(item.Values)
				continue
			}
			if len(item.Values) != length {
				return Errorf(
					ReasonInvalidValue,
					fmt.Sprintf("%s/series/%d/values", path, i),
					"series values must share one length",
				)
			}
		}
		if categories, ok := object["categories"]; ok && length > 0 {
			var labels []string
			if json.Unmarshal(categories, &labels) == nil && len(labels) != length {
				return Errorf(
					ReasonInvalidValue,
					path+"/categories",
					"categories has %d labels but series has %d values",
					len(labels),
					length,
				)
			}
		}
	}
	return nil
}

func actionRegistryFromMetadata(metadata *SurfaceMetadata) (ActionRegistry, error) {
	if metadata == nil || len(metadata.Extensions) == 0 {
		return nil, nil
	}
	raw, ok := metadata.Extensions[actionRegistryExtension]
	if !ok || len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var registry ActionRegistry
	if err := json.Unmarshal(raw, &registry); err != nil {
		return nil, Errorf(
			ReasonInvalidValue,
			"/createSurface/metadata/extensions/"+actionRegistryExtension,
			"action registry must map action names to {params: <json schema>}",
		)
	}
	if len(registry) > MaxActions {
		return nil, Errorf(
			ReasonBudgetExceeded,
			"/createSurface/metadata/extensions/"+actionRegistryExtension,
			"%d actions exceed the %d limit",
			len(registry),
			MaxActions,
		)
	}
	for name, spec := range registry {
		path := "/createSurface/metadata/extensions/" + actionRegistryExtension + "/" + escapePointer(name)
		if !validComponentID(name) {
			return nil, Errorf(ReasonInvalidValue, path, "action name %q must follow UAX #31", name)
		}
		if len(spec.Params) > 0 {
			if _, err := jsonschema.UnmarshalJSON(bytes.NewReader(spec.Params)); err != nil {
				return nil, Errorf(ReasonInvalidValue, path+"/params", "params must be a JSON Schema")
			}
		}
	}
	return registry, nil
}

// ValidateAction checks a renderer action against the live surface and revision.
func (v *Validator) ValidateAction(surface *Surface, raw json.RawMessage, expectedRevision int) error {
	if len(raw) > MaxMessageBytes {
		return Errorf(ReasonBudgetExceeded, "", "action is %d bytes, limit is %d", len(raw), MaxMessageBytes)
	}
	var action Action
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&action); err != nil {
		return Errorf(ReasonInvalidMessage, "", "action envelope is invalid: %s", err)
	}
	if action.Version != ProtocolVersion {
		return Errorf(ReasonInvalidMessage, "/version", "version must be %q", ProtocolVersion)
	}
	if surface == nil || surface.Deleted {
		return Errorf(ReasonIntegrityError, "/action/surfaceId", "surface %q is not live", action.Action.SurfaceID)
	}
	if action.Action.SurfaceID != surface.ID {
		return Errorf(
			ReasonIntegrityError,
			"/action/surfaceId",
			"action surface %q does not match %q",
			action.Action.SurfaceID,
			surface.ID,
		)
	}
	if expectedRevision > 0 && expectedRevision != surface.Revision {
		return Errorf(
			ReasonStaleRevision,
			"/expected_revision",
			"action expected revision %d but the surface is at %d",
			expectedRevision,
			surface.Revision,
		)
	}
	if strings.TrimSpace(action.Action.Name) == "" {
		return Errorf(ReasonInvalidMessage, "/action/name", "action name is required")
	}
	component, ok := surface.Component(action.Action.SourceComponentID)
	if !ok {
		return Errorf(
			ReasonInvalidValue,
			"/action/sourceComponentId",
			"component %q is not in the surface",
			action.Action.SourceComponentID,
		)
	}
	if component.Kind != "Button" {
		return Errorf(
			ReasonInvalidValue,
			"/action/sourceComponentId",
			"component %q is a %s, not a Button",
			action.Action.SourceComponentID,
			component.Kind,
		)
	}
	if len(action.Action.Context) > MaxActionContextBytes {
		return Errorf(
			ReasonBudgetExceeded,
			"/action/context",
			"context is %d bytes, limit is %d",
			len(action.Action.Context),
			MaxActionContextBytes,
		)
	}
	if len(surface.Actions) > 0 {
		spec, ok := surface.Actions[action.Action.Name]
		if !ok {
			return Errorf(
				ReasonUnknownAction,
				"/action/name",
				"action %q is not declared by surface %q",
				action.Action.Name,
				surface.ID,
			)
		}
		if len(spec.Params) > 0 {
			if err := validateSchemaBytes(spec.Params, action.Action.Context); err != nil {
				return Errorf(
					ReasonInvalidValue,
					"/action/context",
					"context does not match the action params schema: %s",
					err,
				)
			}
		}
	}
	return nil
}

// validateSchemaBytes validates raw JSON against a raw JSON Schema document.
func validateSchemaBytes(schemaRaw, valueRaw json.RawMessage) error {
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	schemaDoc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaRaw))
	if err != nil {
		return err
	}
	if err := compiler.AddResource("action_params.json", schemaDoc); err != nil {
		return err
	}
	schema, err := compiler.Compile("action_params.json")
	if err != nil {
		return err
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(valueRaw))
	if err != nil {
		return err
	}
	return schema.Validate(value)
}

// validateSurfaceState enforces tree integrity, depth, size, and live-surface budgets.
func (v *Validator) validateSurfaceState(surface *Surface, live int) error {
	if surface == nil {
		return nil
	}
	if len(surface.Components) > MaxComponents {
		return Errorf(
			ReasonBudgetExceeded,
			"/components",
			"surface has %d components, limit is %d",
			len(surface.Components),
			MaxComponents,
		)
	}
	if !surface.Deleted {
		if _, ok := surface.Component("root"); !ok {
			return Errorf(ReasonInvalidValue, "/components", "surface %q has no root component", surface.ID)
		}
		if live > MaxLiveSurfaces {
			return Errorf(
				ReasonBudgetExceeded,
				"",
				"session has %d live surfaces, limit is %d",
				live,
				MaxLiveSurfaces,
			)
		}
	}
	payload := surface.Payload()
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("a2ui: encode surface %q: %w", surface.ID, err)
	}
	if len(encoded) > MaxSurfaceBytes {
		return Errorf(
			ReasonBudgetExceeded,
			"",
			"surface %q is %d bytes, limit is %d",
			surface.ID,
			len(encoded),
			MaxSurfaceBytes,
		)
	}
	if surface.Deleted {
		return nil
	}
	return v.checkTree(surface)
}

func (v *Validator) checkTree(surface *Surface) error {
	seen := make(map[string]int, len(surface.Components))
	visiting := make(map[string]struct{}, len(surface.Components))
	var walk func(id string, depth int, path string) error
	walk = func(id string, depth int, path string) error {
		if depth > MaxDepth {
			return Errorf(ReasonBudgetExceeded, path, "component tree exceeds %d levels", MaxDepth)
		}
		if _, cycle := visiting[id]; cycle {
			return Errorf(ReasonInvalidValue, path, "component graph has a cycle at %q", id)
		}
		if seen[id] > 0 {
			return nil
		}
		component, ok := surface.Component(id)
		if !ok {
			return Errorf(ReasonInvalidValue, path, "component %q does not exist", id)
		}
		visiting[id] = struct{}{}
		seen[id]++
		children, err := v.childIDs(component, surface)
		if err != nil {
			return err
		}
		for i, child := range children {
			if err := walk(child, depth+1, fmt.Sprintf("%s/children/%d", path, i)); err != nil {
				return err
			}
		}
		delete(visiting, id)
		return nil
	}
	return walk("root", 1, "/components")
}

func (v *Validator) childIDs(component Component, surface *Surface) ([]string, error) {
	var object struct {
		Child    string          `json:"child"`
		Children json.RawMessage `json:"children"`
	}
	if err := json.Unmarshal(component.Raw, &object); err != nil {
		return nil, Errorf(ReasonInvalidMessage, "", "component %q is not an object", component.ID)
	}
	if child := strings.TrimSpace(object.Child); child != "" {
		return []string{child}, nil
	}
	if len(object.Children) == 0 {
		return nil, nil
	}
	var ids []string
	if err := json.Unmarshal(object.Children, &ids); err == nil {
		return ids, nil
	}
	var template struct {
		ComponentID string `json:"componentId"`
		Path        string `json:"path"`
	}
	if err := json.Unmarshal(object.Children, &template); err != nil {
		return nil, Errorf(
			ReasonInvalidValue,
			"/components",
			"component %q children must be an array of ids or a template",
			component.ID,
		)
	}
	if template.ComponentID == "" {
		return nil, Errorf(ReasonInvalidValue, "/components", "component %q template has no componentId", component.ID)
	}
	items := templateItems(surface.DataModel, template.Path)
	ids = make([]string, 0, len(items))
	for range items {
		ids = append(ids, template.ComponentID)
	}
	if len(ids) == 0 {
		ids = append(ids, template.ComponentID)
	}
	return ids, nil
}

func templateItems(dataModel any, pointer string) []any {
	parts, ok := jsonPointerParts(pointer)
	if !ok || len(parts) == 0 {
		return nil
	}
	current := dataModel
	for _, part := range parts {
		switch typed := current.(type) {
		case map[string]any:
			current = typed[part]
		case []any:
			index := 0
			if _, err := fmt.Sscanf(part, "%d", &index); err != nil || index < 0 || index >= len(typed) {
				return nil
			}
			current = typed[index]
		default:
			return nil
		}
	}
	items, _ := current.([]any)
	return items
}

// classifySchemaError maps a JSON Schema failure to the closest named reason.
func classifySchemaError(err error) error {
	var validation *jsonschema.ValidationError
	if !errors.As(err, &validation) {
		return Errorf(ReasonInvalidMessage, "", "message does not match the A2UI schema: %s", err)
	}
	leaf := deepestValidationError(validation)
	path := pointerFromLocation(leaf.InstanceLocation)
	switch kind := leaf.ErrorKind.(type) {
	case *jsonschemakind.Required:
		if len(kind.Missing) > 0 {
			if len(leaf.InstanceLocation) == 0 {
				for _, missing := range kind.Missing {
					if missing == "version" || isEnvelopeKey(missing) {
						return Errorf(ReasonInvalidMessage, "/"+escapePointer(missing), "%s is required", missing)
					}
				}
			}
			return Errorf(
				ReasonInvalidValue,
				path+"/"+escapePointer(kind.Missing[0]),
				"%s is required",
				kind.Missing[0],
			)
		}
		return Errorf(ReasonInvalidMessage, path, "%s", leaf.Error())
	case *jsonschemakind.AdditionalProperties:
		return Errorf(ReasonInvalidMessage, path, "%s", leaf.Error())
	default:
		return Errorf(ReasonInvalidValue, path, "%s", leaf.Error())
	}
}

func deepestValidationError(validation *jsonschema.ValidationError) *jsonschema.ValidationError {
	leaf := validation
	for len(leaf.Causes) > 0 {
		next := leaf.Causes[0]
		for _, cause := range leaf.Causes[1:] {
			if len(cause.InstanceLocation) > len(next.InstanceLocation) {
				next = cause
			}
		}
		if len(next.InstanceLocation) < len(leaf.InstanceLocation) {
			break
		}
		leaf = next
	}
	return leaf
}

func pointerFromLocation(location []string) string {
	if len(location) == 0 {
		return ""
	}
	var builder strings.Builder
	for _, part := range location {
		builder.WriteString("/")
		builder.WriteString(escapePointer(part))
	}
	return builder.String()
}

func escapePointer(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}

func isEnvelopeKey(key string) bool {
	_, ok := envelopeKeys[key]
	return ok
}

func validJSONPointer(pointer string) bool {
	pointer = strings.TrimSpace(pointer)
	if pointer == "" || pointer == "/" {
		return true
	}
	if !strings.HasPrefix(pointer, "/") {
		return false
	}
	return true
}

func validSurfaceID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for _, char := range id {
		switch {
		case char >= 'a' && char <= 'z':
		case char >= 'A' && char <= 'Z':
		case char >= '0' && char <= '9':
		case char == '_' || char == '-':
		default:
			return false
		}
	}
	return true
}

// validComponentID applies UAX #31. Go does not expose the XID_Start and
// XID_Continue tables, so this uses their documented letter/digit/mark
// composition; ASCII ids are the recommended form either way.
func validComponentID(id string) bool {
	if id == "" {
		return false
	}
	for index, char := range id {
		if index == 0 {
			if char != '_' && !unicode.IsLetter(char) {
				return false
			}
			continue
		}
		if !unicode.IsLetter(char) && !unicode.IsDigit(char) &&
			!unicode.In(char, unicode.Mn, unicode.Mc, unicode.Pc) {
			return false
		}
	}
	return true
}

// SortedActionNames returns registry names in stable order (audit and tests).
func (r ActionRegistry) SortedActionNames() []string {
	names := make([]string, 0, len(r))
	for name := range r {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
