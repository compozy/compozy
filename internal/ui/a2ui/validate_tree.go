package a2ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/santhosh-tekuri/jsonschema/v6"
	jsonschemakind "github.com/santhosh-tekuri/jsonschema/v6/kind"
)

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

// ValidateSurfaceState validates one folded surface against the tree, depth,
// root, and byte budgets. The live-surface count is a session budget that only
// admission knows; one surface can never exceed it on its own.
func (v *Validator) ValidateSurfaceState(surface *Surface) error {
	return v.validateSurfaceState(surface, 1)
}

func (v *Validator) checkTree(surface *Surface) error {
	visiting := make(map[string]struct{}, len(surface.Components))
	expanded := 0
	var walk func(id string, depth int, path string) error
	walk = func(id string, depth int, path string) error {
		expanded++
		if expanded > MaxExpandedNodes {
			return Errorf(
				ReasonBudgetExceeded,
				path,
				"expanded component tree exceeds %d occurrences",
				MaxExpandedNodes,
			)
		}
		if depth > MaxDepth {
			return Errorf(ReasonBudgetExceeded, path, "component tree exceeds %d levels", MaxDepth)
		}
		if _, cycle := visiting[id]; cycle {
			return Errorf(ReasonInvalidValue, path, "component graph has a cycle at %q", id)
		}
		component, ok := surface.Component(id)
		if !ok {
			return Errorf(ReasonInvalidValue, path, "component %q does not exist", id)
		}
		// Every occurrence counts, including a repeated child id and every item a
		// list template expands to, because the renderer instantiates each one.
		visiting[id] = struct{}{}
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
	if len(items) > MaxExpandedNodes {
		// The renderer would instantiate every item; stop at the admission budget
		// so a large data model cannot force an unbounded expansion.
		items = items[:MaxExpandedNodes+1]
	}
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
	items, ok := current.([]any)
	if !ok {
		return nil
	}
	return items
}

// classifySchemaError maps a JSON Schema failure to the closest named reason.
func classifySchemaError(err error) error {
	validation, ok := errors.AsType[*jsonschema.ValidationError](err)
	if !ok {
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
	if id == "" || len(id) > 64 {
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
