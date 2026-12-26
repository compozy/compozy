package tools

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

type schemaReferences struct {
	root   json.RawMessage
	cache  map[string]map[string]json.RawMessage
	visits int
}

func (v schemaValidator) validateReference(path string, raw json.RawMessage, value any) error {
	// External documents and named anchors remain the provider's responsibility. Never fetch a schema.
	var ref string
	if v.refs == nil || json.Unmarshal(raw, &ref) != nil || !strings.HasPrefix(ref, "#") {
		return nil
	}
	// Bound recursive and branching references from tool providers.
	if v.refDepth >= 128 || v.refs.visits >= 65536 {
		return errors.New("schema reference limit exceeded")
	}
	v.refs.visits++
	v.refDepth++
	node, ok := v.refs.cache[ref]
	if !ok {
		fragment, err := url.PathUnescape(ref[1:])
		if err != nil || !jsontext.Pointer(fragment).IsValid() {
			return nil
		}
		node, err = resolveSchemaPointer(v.refs.root, jsontext.Pointer(fragment))
		if err != nil {
			// Preserve legacy handling for unresolved references. Still validate sibling constraints.
			node = nil
		}
		if v.refs.cache == nil {
			v.refs.cache = make(map[string]map[string]json.RawMessage)
		}
		v.refs.cache[ref] = node
	}
	if node == nil {
		return nil
	}
	return v.validateSchemaNode(path, node, value)
}

func resolveSchemaPointer(raw json.RawMessage, pointer jsontext.Pointer) (map[string]json.RawMessage, error) {
	for token := range pointer.Tokens() {
		if raw.Kind() == '[' {
			var array []json.RawMessage
			index, err := strconv.Atoi(token)
			if err != nil || index < 0 || strconv.Itoa(index) != token || json.Unmarshal(raw, &array) != nil ||
				index >= len(array) {
				return nil, errors.New("invalid schema array reference")
			}
			raw = array[index]
		} else {
			var object map[string]json.RawMessage
			if json.Unmarshal(raw, &object) != nil || object[token] == nil {
				return nil, errors.New("unknown schema reference")
			}
			raw = object[token]
		}
	}
	return decodeSchemaNode(raw)
}
