package redact

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"strings"
)

const (
	redactionMessageFieldKey   = "message"
	redactionSessionIDFieldKey = "session_id"
)

// RedactJSON applies exact protection throughout a JSON document and additive
// heuristics only within the named free-text fields.
func (e *Engine) RedactJSON(raw json.RawMessage, fields []string) json.RawMessage {
	return e.RedactJSONWithProtection(raw, fields, nil, nil)
}

// RedactJSONWithProtectedStrings applies RedactJSON while preserving scalar
// strings that the caller identifies as public structural handles. The
// predicate is evaluated only after key-based secret protection, so a
// sensitive field name can never opt out of redaction. Paths contain object
// keys; array elements inherit the enclosing field's path.
func (e *Engine) RedactJSONWithProtectedStrings(
	raw json.RawMessage,
	fields []string,
	protect func(path []string, value string) bool,
) json.RawMessage {
	return e.RedactJSONWithProtection(raw, fields, protect, nil)
}

// RedactJSONWithProtection extends RedactJSONWithProtectedStrings with a
// structural predicate. It is consulted only for a sensitive field name, with
// that field's path; an accepted value is traversed normally instead of being
// replaced wholesale, so its strings still get exact secret redaction.
func (e *Engine) RedactJSONWithProtection(
	raw json.RawMessage,
	fields []string,
	protectString func(path []string, value string) bool,
	protectObject func(path []string, value any) bool,
) json.RawMessage {
	return e.redactJSONDocument(raw, fields, false, protectString, protectObject)
}

// RedactJSONEverywhere applies exact protection and the additive heuristics to
// every string in a JSON document, keeping only structural identifier fields.
func (e *Engine) RedactJSONEverywhere(raw json.RawMessage) json.RawMessage {
	return e.redactJSONDocument(raw, nil, true, nil, nil)
}

func decodeJSONDocument(raw json.RawMessage) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("redact: expected one JSON value")
		}
		return nil, err
	}
	return value, nil
}

func marshalRedactedDocument(raw json.RawMessage, value any, changed bool) (json.RawMessage, error) {
	// A duplicate key can hide an earlier value from the decoded map.
	if !changed && raw.IsValid(jsontext.AllowInvalidUTF8(true)) {
		return bytes.Clone(raw), nil
	}
	return json.Marshal(value)
}

// JSONFieldSet is a pre-normalized set of JSON field names that receive additive heuristics.
type JSONFieldSet struct {
	names map[string]struct{}
}

// NewJSONFieldSet precomputes a reusable field set for RedactJSONStringWithFieldSet.
func NewJSONFieldSet(fields []string) *JSONFieldSet {
	if len(fields) == 0 {
		return nil
	}
	names := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		names[normalizeFieldName(field)] = struct{}{}
	}
	return &JSONFieldSet{names: names}
}

// RedactJSONStringWithFieldSet redacts a JSON string using a precomputed field set.
// It returns (result, true) when content was valid JSON, preserving the original string without
// re-encoding or copying when nothing changed and the JSON has no duplicate object keys.
func (e *Engine) RedactJSONStringWithFieldSet(
	content string,
	fields *JSONFieldSet,
	protectString func(path []string, value string) bool,
	protectObject func(path []string, value any) bool,
) (string, bool) {
	raw := json.RawMessage(content)
	value, err := decodeJSONDocument(raw)
	if err != nil {
		return "", false
	}
	var namedFields map[string]struct{}
	if fields != nil {
		namedFields = fields.names
	}
	secrets := dynamicSecrets.valuesSnapshot()
	redactedValue, changed := e.redactJSONValueWithSecrets(
		value, nil, namedFields, false, secrets, protectString, protectObject,
	)
	if !changed && raw.IsValid(jsontext.AllowInvalidUTF8(true)) {
		return content, true
	}
	encoded, err := json.Marshal(redactedValue)
	if err != nil {
		return content, true
	}
	return string(encoded), true
}

func (e *Engine) redactJSONDocument(
	raw json.RawMessage,
	fields []string,
	heuristic bool,
	protectString func(path []string, value string) bool,
	protectObject func(path []string, value any) bool,
) json.RawMessage {
	value, err := decodeJSONDocument(raw)
	if err != nil {
		return bytes.Clone(raw)
	}

	var namedFields map[string]struct{}
	if len(fields) > 0 {
		namedFields = make(map[string]struct{}, len(fields))
		for _, field := range fields {
			namedFields[normalizeFieldName(field)] = struct{}{}
		}
	}
	secrets := dynamicSecrets.valuesSnapshot()
	redactedValue, changed := e.redactJSONValueWithSecrets(
		value, nil, namedFields, heuristic, secrets, protectString, protectObject,
	)
	redacted, err := marshalRedactedDocument(raw, redactedValue, changed)
	if err != nil {
		return bytes.Clone(raw)
	}
	return redacted
}

func (e *Engine) redactJSONValue(
	value any,
	path []string,
	namedFields map[string]struct{},
	heuristic bool,
	protectString func(path []string, value string) bool,
	protectObject func(path []string, value any) bool,
) (any, bool) {
	return e.redactJSONValueWithSecrets(
		value, path, namedFields, heuristic, dynamicSecrets.valuesSnapshot(), protectString, protectObject,
	)
}

func (e *Engine) redactJSONValueWithSecrets(
	value any,
	path []string,
	namedFields map[string]struct{},
	heuristic bool,
	secrets []string,
	protectString func(path []string, value string) bool,
	protectObject func(path []string, value any) bool,
) (any, bool) {
	key := ""
	if len(path) > 0 {
		key = path[len(path)-1]
	}
	normalizedKey := normalizeFieldName(key)
	protected := isProtectedEnvelopeKey(normalizedKey)
	if !protected {
		if key != "" && IsSensitiveKey(key) && (protectObject == nil || !protectObject(path, value)) {
			return redactSensitiveJSONValue(value)
		}
		if len(namedFields) > 0 {
			if _, ok := namedFields[normalizedKey]; ok {
				heuristic = true
			}
		}
	}

	changed := false
	switch typed := value.(type) {
	case string:
		return e.redactJSONStringValue(typed, path, protected, heuristic, secrets, protectString)
	case []any:
		if protected {
			path = append(path, "")
		}
		for i, item := range typed {
			next, modified := e.redactJSONValueWithSecrets(
				item, path, namedFields, heuristic, secrets, protectString, protectObject,
			)
			if modified {
				typed[i], changed = next, true
			}
		}
	case map[string]any:
		for childKey, item := range typed {
			next, modified := e.redactJSONValueWithSecrets(
				item, append(path, childKey), namedFields, heuristic, secrets, protectString, protectObject,
			)
			if modified {
				typed[childKey], changed = next, true
			}
		}
	}
	return value, changed
}

func (e *Engine) redactJSONStringValue(
	typed string,
	path []string,
	protected bool,
	heuristic bool,
	secrets []string,
	protectString func(path []string, value string) bool,
) (string, bool) {
	if protected || (protectString != nil && protectString(path, typed)) {
		return typed, false
	}
	if heuristic {
		next := e.redactStringWithSecrets(typed, secrets)
		return next, next != typed
	}
	next := exactRedactStringWithSecrets(typed, secrets)
	return next, next != typed
}

func redactSensitiveJSONValue(value any) (any, bool) {
	changed := false
	switch typed := value.(type) {
	case string:
		if alreadyRedacted(typed) {
			return typed, false
		}
		return Marker, true
	case json.Number:
		// A numeric PIN or password under a sensitive key is as secret as a string one.
		return Marker, true
	case []any:
		for i, item := range typed {
			next, modified := redactSensitiveJSONValue(item)
			if modified {
				typed[i], changed = next, true
			}
		}
	case map[string]any:
		for key, item := range typed {
			next, modified := redactSensitiveJSONValue(item)
			if modified {
				typed[key], changed = next, true
			}
		}
	}
	return value, changed
}

func normalizeFieldName(key string) string {
	if key == "" {
		return ""
	}
	// Fast path for already-trimmed lowercase ASCII JSON keys.
	if key[0] > ' ' && key[len(key)-1] > ' ' {
		clean := true
		for i := 0; i < len(key); i++ {
			c := key[i]
			if c >= 'A' && c <= 'Z' || c >= 0x80 {
				clean = false
				break
			}
		}
		if clean {
			return key
		}
	}
	return strings.ToLower(strings.TrimSpace(key))
}

func isProtectedEnvelopeKey(key string) bool {
	if strings.HasSuffix(key, "_id") || strings.HasSuffix(key, "_hash") ||
		strings.HasSuffix(key, "_digest") || strings.HasSuffix(key, "_fingerprint") ||
		strings.HasSuffix(key, "_cursor") {
		return true
	}
	switch key {
	case "claim_token_hash", redactionSessionIDFieldKey, "run_id", "workspace_id", "agent_id",
		"task_id", "goal_id", "loop_id", "fingerprint", "idempotency_key",
		"digest", "schema_digest", "descriptor_digest", "correlation_id", "request_id", "cursor":
		return true
	default:
		return false
	}
}
