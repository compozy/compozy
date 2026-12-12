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
	var walk func(id string, depth int, path string, scope any) error
	walk = func(id string, depth int, path string, scope any) error {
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
		children, scopes, err := v.childIDs(component, surface, scope)
		if err != nil {
			return err
		}
		for i, child := range children {
			childScope := scope
			if i < len(scopes) {
				childScope = scopes[i]
			}
			if err := walk(child, depth+1, fmt.Sprintf("%s/children/%d", path, i), childScope); err != nil {
				return err
			}
		}
		delete(visiting, id)
		return nil
	}
	return walk("root", 1, "/components", nil)
}

// childIDs returns the child component ids of one occurrence and the data-model
// scope each child is rendered in.
//
// A list template expands once per item, and the renderer resolves a relative
// template path inside the item it is rendering, not against the root data
// model. The scope travels with the child so a nested template counts every
// occurrence it actually renders against the same budget.
func (v *Validator) childIDs(component Component, surface *Surface, scope any) ([]string, []any, error) {
	var object struct {
		Child    string          `json:"child"`
		Children json.RawMessage `json:"children"`
	}
	if err := json.Unmarshal(component.Raw, &object); err != nil {
		return nil, nil, Errorf(ReasonInvalidMessage, "", "component %q is not an object", component.ID)
	}
	if child := strings.TrimSpace(object.Child); child != "" {
		return []string{child}, []any{scope}, nil
	}
	if len(object.Children) == 0 {
		return nil, nil, nil
	}
	var ids []string
	if err := json.Unmarshal(object.Children, &ids); err == nil {
		scopes := make([]any, len(ids))
		for index := range scopes {
			scopes[index] = scope
		}
		return ids, scopes, nil
	}
	var template struct {
		ComponentID string `json:"componentId"`
		Path        string `json:"path"`
	}
	if err := json.Unmarshal(object.Children, &template); err != nil {
		return nil, nil, Errorf(
			ReasonInvalidValue,
			"/components",
			"component %q children must be an array of ids or a template",
			component.ID,
		)
	}
	if template.ComponentID == "" {
		return nil, nil, Errorf(
			ReasonInvalidValue,
			"/components",
			"component %q template has no componentId",
			component.ID,
		)
	}
	items := templateItems(surface.DataModel, scope, template.Path)
	if len(items) > MaxExpandedNodes {
		// The renderer would instantiate every item; stop at the admission budget
		// so a large data model cannot force an unbounded expansion.
		items = items[:MaxExpandedNodes+1]
	}
	ids = make([]string, 0, len(items))
	scopes := make([]any, 0, len(items))
	for _, item := range items {
		ids = append(ids, template.ComponentID)
		scopes = append(scopes, item)
	}
	if len(ids) == 0 {
		ids = append(ids, template.ComponentID)
		scopes = append(scopes, scope)
	}
	return ids, scopes, nil
}

// templateItems resolves the list a template expands to.
//
// An absolute pointer addresses the root data model. A relative pointer
// addresses the current item scope, matching the official core, which resolves
// a template path inside the item it renders. The scope is the value the
// renderer binds the repeated child in, so the traversal must follow it.
func templateItems(root any, scope any, pointer string) []any {
	trimmed := strings.TrimSpace(pointer)
	switch {
	case trimmed == "" || trimmed == ".":
		// The core resolves an empty path to the current scope, or to the root.
		if scope != nil {
			return listAt(scope)
		}
		return listAt(root)
	case strings.HasPrefix(trimmed, "/"):
		parts, ok := jsonPointerParts(trimmed)
		if !ok || len(parts) == 0 {
			return listAt(root)
		}
		return listAt(resolvePointer(root, parts))
	default:
		parts := relativePointerParts(trimmed)
		if len(parts) == 0 {
			return nil
		}
		return listAt(resolvePointer(scope, parts))
	}
}

// relativePointerParts splits a relative pointer into its unescaped tokens.
// A relative pointer addresses the current item scope, so it carries no
// leading separator; the root alias and the absolute form stay with
// jsonPointerParts.
func relativePointerParts(pointer string) []string {
	trimmed := strings.TrimSpace(pointer)
	if trimmed == "" || trimmed == "." || strings.HasPrefix(trimmed, "/") {
		return nil
	}
	raw := strings.Split(trimmed, "/")
	parts := make([]string, 0, len(raw))
	for _, token := range raw {
		if token == "" {
			continue
		}
		unescaped := strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		parts = append(parts, unescaped)
	}
	return parts
}

// resolvePointer walks the unescaped pointer tokens from a scope value.
func resolvePointer(scope any, parts []string) any {
	current := scope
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
	return current
}

// listAt returns the list value at a resolved scope, if it is one.
func listAt(value any) []any {
	items, ok := value.([]any)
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
