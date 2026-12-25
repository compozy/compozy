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
	// Bound recursive and branching references from tool providers without fetching external documents.
	if v.refDepth >= 128 || v.refs.visits >= 65536 {
		return errors.New("schema reference limit exceeded")
	}
	v.refs.visits++
	v.refDepth++
	var ref string
	if json.Unmarshal(raw, &ref) != nil || !strings.HasPrefix(ref, "#") {
		return errors.New("expected a local schema reference")
	}
	node, ok := v.refs.cache[ref]
	if !ok {
		fragment, err := url.PathUnescape(ref[1:])
		if err != nil || !jsontext.Pointer(fragment).IsValid() {
			return errors.New("invalid local schema reference")
		}
		node, err = resolveSchemaPointer(v.refs.root, jsontext.Pointer(fragment))
		if err != nil {
			return err
		}
		if v.refs.cache == nil {
			v.refs.cache = make(map[string]map[string]json.RawMessage)
		}
		v.refs.cache[ref] = node
	}
	return v.validateSchemaNode(path, node, value)
}

func resolveSchemaPointer(raw json.RawMessage, pointer jsontext.Pointer) (map[string]json.RawMessage, error) {
	for token := range pointer.Tokens() {
		if jsontext.Value(raw).Kind() == '[' {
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
