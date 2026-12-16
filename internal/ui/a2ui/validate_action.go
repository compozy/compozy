package a2ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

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
			if err := validateParamsSchema(spec.Params); err != nil {
				return nil, Errorf(ReasonInvalidValue, path+"/params", "%s", err.Error())
			}
		}
	}
	return registry, nil
}

// validateParamsSchema compiles a declared params schema the way the action
// admission compiles it.
//
// A schema that only parses is not a schema the host can use: the compiler
// rejects a `type` outside the seven simple type names, so a button whose
// params declare one would fail on every click instead of at publication. The
// agent can fix a compilation failure, so the refusal belongs here.
func validateParamsSchema(params json.RawMessage) error {
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(embeddedSchemaLoader{})
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(params))
	if err != nil {
		return errors.New("params must be a JSON Schema")
	}
	if err := compiler.AddResource("action_params.json", doc); err != nil {
		return fmt.Errorf("params must be a valid JSON Schema: %w", err)
	}
	if _, err := compiler.Compile("action_params.json"); err != nil {
		return fmt.Errorf("params must be a valid JSON Schema: %w", err)
	}
	return nil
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
	return validateActionContext(surface, action)
}

func validateActionContext(surface *Surface, action Action) error {
	if len(action.Action.Context) > MaxActionContextBytes {
		return Errorf(
			ReasonBudgetExceeded,
			"/action/context",
			"context is %d bytes, limit is %d",
			len(action.Action.Context),
			MaxActionContextBytes,
		)
	}
	if len(surface.Actions) == 0 {
		return nil
	}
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
	if len(spec.Params) == 0 {
		return nil
	}
	if err := validateSchemaBytes(spec.Params, action.Action.Context); err != nil {
		return Errorf(
			ReasonInvalidValue,
			"/action/context",
			"context does not match the action params schema: %s",
			err,
		)
	}
	return nil
}

// validateSchemaBytes validates raw JSON against a raw JSON Schema document.
// The action registry is model-authored, so the compiler must never resolve a
// reference against the host filesystem or network; only references that stay
// inside the submitted document are allowed.
func validateSchemaBytes(schemaRaw, valueRaw json.RawMessage) error {
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(embeddedSchemaLoader{})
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

// embeddedSchemaLoader rejects every external schema resource. Action params
// schemas are in-memory data, so a $ref outside the submitted document is a
// host-access request, not a schema lookup.
type embeddedSchemaLoader struct{}

func (embeddedSchemaLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("a2ui: external schema resource %q is not allowed", url)
}
