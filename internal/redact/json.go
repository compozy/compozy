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

// ImageDecoder returns the verified bytes of a declared tool image or nil for other fields.
type ImageDecoder func(path []string, block map[string]any, key, encoded string) []byte

type jsonRedaction struct {
	decodeImage         ImageDecoder
	fields              *JSONFieldSet
	snapshot            *SecretSnapshot
	secrets             []string
	textSnapshot        *SecretSnapshot
	protectString       func(path []string, value string) bool
	protectObject       func(path []string, value any) bool
	clearSensitiveArray func(path []string) bool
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
	return e.RedactJSONStringWithImages(content, fields, protectString, protectObject, nil)
}

// RedactJSONStringWithImages uses the same field policy and checks declared tool images for secrets.
func (e *Engine) RedactJSONStringWithImages(
	content string,
	fields *JSONFieldSet,
	protectString func(path []string, value string) bool,
	protectObject func(path []string, value any) bool,
	decodeImage ImageDecoder,
) (string, bool) {
	return e.redactJSONString(content, jsonRedaction{
		fields: fields, snapshot: dynamicSecrets.snapshot.Load(), decodeImage: decodeImage,
		protectString: protectString, protectObject: protectObject,
	})
}

// RedactJSONText preserves keys, protocol strings, and ordinary numbers while redacting secret text and numbers.
func (e *Engine) RedactJSONText(
	content string,
	fields *JSONFieldSet,
	secrets *SecretSnapshot,
	protectString func(path []string, value string) bool,
	clearSensitiveArray func(path []string) bool,
) (string, bool) {
	return e.redactJSONString(content, jsonRedaction{
		fields: fields, snapshot: secrets, textSnapshot: secrets, protectString: protectString,
		clearSensitiveArray: clearSensitiveArray,
	})
}

func (e *Engine) redactJSONString(content string, policy jsonRedaction) (string, bool) {
	raw := json.RawMessage(content)
	value, err := decodeJSONDocument(raw)
	if err != nil {
		return "", false
	}
	redactedValue, changed := e.walkJSON(value, nil, false, false, policy)
	if !changed && raw.IsValid(jsontext.AllowInvalidUTF8(true)) {
		return content, true
	}
	encoded, err := json.Marshal(redactedValue)
	if err != nil {
		return "", false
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

	redactedValue, changed := e.walkJSON(value, nil, heuristic, false, jsonRedaction{
		fields: NewJSONFieldSet(fields), snapshot: dynamicSecrets.snapshot.Load(),
		protectString: protectString, protectObject: protectObject,
	})
	redacted, err := marshalRedactedDocument(raw, redactedValue, changed)
	if err != nil {
		return bytes.Clone(raw)
	}
	return redacted
}

func (e *Engine) redactJSONValue(
	value any,
	path []string,
	fields *JSONFieldSet,
	heuristic bool,
	protectString func(path []string, value string) bool,
	protectObject func(path []string, value any) bool,
) (any, bool) {
	return e.walkJSON(value, path, heuristic, false, jsonRedaction{
		fields:        fields,
		snapshot:      dynamicSecrets.snapshot.Load(),
		protectString: protectString,
		protectObject: protectObject,
	})
}

func (e *Engine) walkJSON(
	value any,
	path []string,
	heuristic bool,
	sensitive bool,
	policy jsonRedaction,
) (any, bool) {
	var key string
	if len(path) > 0 {
		key = path[len(path)-1]
	}
	normalizedKey := normalizeFieldName(key)
	protected := policy.textSnapshot == nil && isProtectedEnvelopeKey(normalizedKey)
	if !protected && !sensitive {
		sensitive = policy.isSensitiveField(key, path, value)
		if policy.fields != nil {
			_, named := policy.fields.names[normalizedKey]
			heuristic = heuristic || named
		}
	}

	changed := false
	switch typed := value.(type) {
	case string:
		return e.redactJSONStringValue(typed, path, protected, heuristic, sensitive, policy)
	case json.Number:
		// A numeric PIN or password under a sensitive key is as secret as a string one.
		if sensitive {
			return Marker, true
		}
	case []any:
		if sensitive && policy.shouldClearArray(path, typed) {
			return typed[:0], true
		}
		if protected {
			path = append(path, "")
		}
		for i, item := range typed {
			next, modified := e.walkJSON(item, path, heuristic, sensitive, policy)
			if modified {
				typed[i], changed = next, true
			}
		}
	case map[string]any:
		return typed, e.redactJSONObject(typed, path, heuristic, sensitive, policy)
	}
	return value, changed
}

func (e *Engine) redactJSONObject(
	object map[string]any, path []string, heuristic, sensitive bool, policy jsonRedaction,
) bool {
	changed := false
	for key, item := range object {
		next, modified := e.walkJSON(item, append(path, key), heuristic, sensitive, policy)
		if !modified {
			continue
		}
		// Decode only a candidate that the text rules would mask.
		if policy.decodeImage != nil && next == Marker && !sensitive && policy.safeImage(path, object, key, item) {
			continue
		}
		object[key], changed = next, true
	}
	return changed
}

// Check both representations with the same secret snapshot. A valid header cannot exempt credentials.
func (p jsonRedaction) safeImage(path []string, block map[string]any, key string, value any) bool {
	encoded, ok := value.(string)
	if !ok || len(encoded) < minimumEntropyTokenLength || IsSensitiveKey(key) {
		return false
	}
	decoded := p.decodeImage(path, block, key, encoded)
	if len(decoded) == 0 {
		return false
	}
	for _, text := range []string{encoded, string(decoded)} {
		if exactRedactStringWithSnapshot(text, p.snapshot) != text || redactProviderCredentials(text) != text {
			return false
		}
	}
	return true
}

func (p jsonRedaction) isSensitiveField(key string, path []string, value any) bool {
	return IsSensitiveKey(key) && (p.protectObject == nil || !p.protectObject(path, value))
}

func (p jsonRedaction) shouldClearArray(path []string, value []any) bool {
	return len(value) > 0 && p.clearSensitiveArray != nil && p.clearSensitiveArray(path)
}

func (e *Engine) redactJSONStringValue(
	typed string,
	path []string,
	protected bool,
	heuristic bool,
	sensitive bool,
	policy jsonRedaction,
) (string, bool) {
	if (!sensitive || policy.textSnapshot != nil) &&
		(protected || (policy.protectString != nil && policy.protectString(path, typed))) {
		return typed, false
	}
	if sensitive {
		if alreadyRedacted(typed) {
			return typed, false
		}
		return Marker, true
	}
	var next string
	switch {
	case policy.snapshot != nil && heuristic:
		next = e.redactStringWithSnapshot(typed, policy.snapshot)
	case policy.snapshot != nil:
		next = exactRedactStringWithSnapshot(typed, policy.snapshot)
	case heuristic:
		next = e.redactStringWithSecrets(typed, policy.secrets)
	default:
		next = exactRedactStringWithSecrets(typed, policy.secrets)
	}
	if policy.textSnapshot != nil {
		next = policy.textSnapshot.ExactBinaryString(next)
	}
	return next, next != typed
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
