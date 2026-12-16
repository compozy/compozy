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
// The predicates below tell the redactor that the registry is protocol
// structure, so the key-name heuristic never reaches it.
//
// The values inside the registry keep their own treatment. A schema keyword
// value is validation syntax and stays verbatim; a schema's free text (its
// `description`, its `title`) and its literal data (a `const`, an `enum`, a
// `default`) are model-authored and still go through the value redaction.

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
// syntax rather than data. A schema whose `type` is rewritten stops compiling
// against the draft 2020-12 meta-schema, and a schema whose `pattern` is
// rewritten silently stops validating the shape it declares.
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

// ProtectRegistryObject reports whether the value at path belongs to the
// surface action registry.
//
// A registry entry is protocol structure: its key is the action name the
// renderer sends back, and its value is the schema the host validates the
// action context against. The key-name secret heuristic must not reach it, or
// an action whose name reads like a credential loses its whole declaration and
// the surface stops working once the replay folds the stored event.
func ProtectRegistryObject(path []string, _ any) bool {
	return registryIndex(path) >= 0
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

// registryIndex returns the path index where the action registry starts, or -1
// when the path does not address one.
func registryIndex(path []string) int {
	if len(path) < len(registryPath) || !slices.Equal(path[:len(registryPath)], registryPath) {
		return -1
	}
	return len(registryPath) - 1
}

// registrySchemaKeyword returns the JSON Schema keyword whose value the path
// addresses, when the path addresses a keyword position inside the registry.
func registrySchemaKeyword(path []string) (string, bool) {
	index := registryIndex(path)
	if index < 0 {
		return "", false
	}
	// path[index] is the registry key, path[index+1] is the action name, and
	// the params key after it holds the schema.
	rest := path[index+1:]
	if len(rest) < 2 || rest[1] != registrySchemaParamsKey {
		return "", false
	}
	return schemaKeywordPosition(rest[2:])
}

// schemaKeywordPosition returns the keyword whose value the relative schema
// path addresses. It descends through the keywords that hold a schema document
// and skips the user names a schema declares.
func schemaKeywordPosition(relative []string) (string, bool) {
	for len(relative) > 1 {
		switch relative[0] {
		case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas":
			if len(relative) < 3 {
				return "", false
			}
			relative = relative[2:]
		case "additionalItems", "additionalProperties", "allOf", "anyOf", "contains",
			"else", "if", "items", "not", "oneOf", "prefixItems", "propertyNames",
			"then", "unevaluatedItems", "unevaluatedProperties":
			relative = relative[1:]
		default:
			return "", false
		}
	}
	if len(relative) == 0 {
		return "", false
	}
	return relative[0], true
}
