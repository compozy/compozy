package a2ui

import "slices"

// The durable surface event carries the surface protocol verbatim. Its action
// registry maps action names to JSON Schema documents, and the renderer sends
// those names back, so the registry is protocol structure and not model prose.
//
// The durable event redactor keys on field names: a field whose name reads like
// a credential loses its whole subtree. An action named `reset_password` and a
// schema property named `password` would therefore lose their declaration, and
// the replayed registry would no longer describe the action the renderer sends.
//
// The protection is path-scoped, not subtree-scoped:
//
//   - A registry entry's own key is the action name the renderer sends back, and
//     a schema's user property name is the name the schema declares. Both are
//     protocol structure, so the key-name heuristic must not reach them.
//   - A schema keyword value is validation syntax. A schema whose `type` is
//     rewritten stops compiling against the draft 2020-12 meta-schema, and a
//     schema whose `pattern` is rewritten silently stops validating the shape
//     it declares.
//   - Everything else in the registry is model-authored data: a `default`, a
//     `const`, an `enum`, an `examples` entry. Those keep the ordinary
//     redaction, so a secret a model writes into a schema default is still
//     removed before the event is stored.

// registryPath locates the action registry inside a durable surface event.
//
// The path is anchored at the document root, so only the registry a surface
// message declares is protected. The registry exists on a createSurface
// message only, and the anchor keeps a nested payload that carries the same
// shape out of the protection.
var registryPath = []string{"message", messageKindCreateSurface, "metadata", "extensions", actionRegistryExtension}

// registrySchemaParamsKey is the action-spec key that holds the params schema.
const registrySchemaParamsKey = "params"

// registrySchemaSyntax are the JSON Schema keywords whose value is validation
// syntax rather than data.
//
// The keywords that carry data (`const`, `enum`, `default`, `examples`,
// `description`, `title`) are not in this set: their values are model-authored
// and keep the ordinary value redaction.
var registrySchemaSyntax = map[string]struct{}{
	"$anchor":        {},
	"$dynamicAnchor": {},
	"$dynamicRef":    {},
	"$id":            {},
	"$ref":           {},
	"pattern":        {},
	"required":       {},
	"type":           {},
}

// The JSON Schema keywords that hold a map of named schemas. A user name
// inside one of them is a declared property name.
const (
	schemaDefs             = "$defs"
	schemaDefinitions      = "definitions"
	schemaDependentSchemas = "dependentSchemas"
	schemaPatternProps     = "patternProperties"
	schemaProperties       = "properties"
)

// schemaContainers are the JSON Schema keywords that hold a nested schema
// document. A user name inside one of them is a declared property name.
var schemaContainers = map[string]struct{}{
	schemaDefs:              {},
	"additionalItems":       {},
	"additionalProperties":  {},
	"allOf":                 {},
	"anyOf":                 {},
	"contains":              {},
	schemaDefinitions:       {},
	schemaDependentSchemas:  {},
	"else":                  {},
	"if":                    {},
	"items":                 {},
	"not":                   {},
	"oneOf":                 {},
	schemaPatternProps:      {},
	"prefixItems":           {},
	schemaProperties:        {},
	"propertyNames":         {},
	"then":                  {},
	"unevaluatedItems":      {},
	"unevaluatedProperties": {},
}

// ProtectRegistryObject reports whether the value at path belongs to the
// surface action registry.
//
// It exempts only the two protocol structures inside the registry: the action
// entry itself, whose key is the action name the renderer sends back, and a
// declared property name inside a schema, which the schema names rather than
// holds. A literal value the schema carries (a `default`, a `const`, an
// `enum`) is model-authored data and keeps the key rule, so a secret written
// into a schema default is still removed before the event is stored.
func ProtectRegistryObject(path []string, _ any) bool {
	_, entry, ok := registryEntry(path)
	if !ok {
		return false
	}
	if entry {
		return true
	}
	_, declared, ok := registrySchemaName(path)
	return ok && declared
}

// ProtectRegistryString reports whether the string at path is a JSON Schema
// keyword value the registry needs to keep verbatim.
//
// Only keyword positions describe validation syntax. A user property named
// like a keyword stays data, so a schema property called `pattern` keeps its
// own value while the `pattern` keyword keeps the regex it declares.
func ProtectRegistryString(path []string, _ string) bool {
	keyword, ok := registrySchemaKeyword(path)
	if !ok {
		return false
	}
	_, protected := registrySchemaSyntax[keyword]
	return protected
}

// registryEntry reports whether the path addresses a registry entry, and
// whether it addresses the entry itself (the action spec) rather than a
// position inside the entry.
func registryEntry(path []string) (index int, entry bool, ok bool) {
	index = registryIndex(path)
	if index < 0 {
		return 0, false, false
	}
	// path[index] is the registry key, path[index+1] is the action name, and
	// the params key after it holds the schema.
	rest := path[index+1:]
	if len(rest) == 0 {
		return index, false, false
	}
	if len(rest) == 1 {
		return index, true, true
	}
	return index, false, true
}

// registryIndex returns the path index where the action registry starts, or -1
// when the path does not address one.
func registryIndex(path []string) int {
	if len(path) < len(registryPath) || !slices.Equal(path[:len(registryPath)], registryPath) {
		return -1
	}
	return len(registryPath) - 1
}

// registrySchemaName reports whether the path addresses a declared property
// name inside a schema, and returns that name.
//
// A declared property name is the name the schema gives a field. It is
// structure: a schema that declares a `password` property describes a shape,
// and losing that name changes the shape the host validates against.
func registrySchemaName(path []string) (name string, declared bool, ok bool) {
	relative, ok := registrySchemaRelative(path)
	if !ok {
		return "", false, false
	}
	for len(relative) > 0 {
		container := relative[0]
		if _, isContainer := schemaContainers[container]; !isContainer {
			return "", false, false
		}
		switch container {
		case schemaProperties, schemaPatternProps, schemaDefs, schemaDefinitions, schemaDependentSchemas:
			if len(relative) < 2 {
				return "", false, false
			}
			if len(relative) == 2 {
				return relative[1], true, true
			}
			relative = relative[2:]
		default:
			if len(relative) < 2 {
				return "", false, false
			}
			relative = relative[1:]
		}
	}
	return "", false, false
}

// registrySchemaKeyword returns the JSON Schema keyword whose value the path
// addresses, when the path addresses a keyword position inside the registry.
func registrySchemaKeyword(path []string) (string, bool) {
	relative, ok := registrySchemaRelative(path)
	if !ok {
		return "", false
	}
	for len(relative) > 1 {
		container := relative[0]
		if _, isContainer := schemaContainers[container]; !isContainer {
			return "", false
		}
		switch container {
		case schemaProperties, schemaPatternProps, schemaDefs, schemaDefinitions, schemaDependentSchemas:
			if len(relative) < 3 {
				return "", false
			}
			relative = relative[2:]
		default:
			relative = relative[1:]
		}
	}
	if len(relative) == 0 {
		return "", false
	}
	return relative[0], true
}

// registrySchemaRelative returns the path inside the params schema of one
// registry entry, when the path addresses one.
func registrySchemaRelative(path []string) ([]string, bool) {
	index, entry, ok := registryEntry(path)
	if !ok || entry {
		return nil, false
	}
	rest := path[index+1:]
	if len(rest) < 2 || rest[1] != registrySchemaParamsKey {
		return nil, false
	}
	return rest[2:], true
}
