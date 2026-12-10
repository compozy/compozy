package a2ui

import (
	"encoding/json"
	"fmt"
)

// RedactSurfacePayload applies redact to every string in a marshaled surface
// payload, including component text, table cells, chart labels, data-model
// values, and action context. Surface content is model-authored data, so no
// string is trusted to be free of secret material.
func RedactSurfacePayload(raw []byte, redact func(string) string) ([]byte, error) {
	if len(raw) == 0 {
		return raw, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("a2ui: decode surface payload for redaction: %w", err)
	}
	redacted := redactValue(value, redact)
	encoded, err := json.Marshal(redacted)
	if err != nil {
		return nil, fmt.Errorf("a2ui: encode redacted surface payload: %w", err)
	}
	return encoded, nil
}

func redactValue(value any, redact func(string) string) any {
	switch typed := value.(type) {
	case string:
		return redact(typed)
	case map[string]any:
		for key, item := range typed {
			typed[key] = redactValue(item, redact)
		}
		return typed
	case []any:
		for index, item := range typed {
			typed[index] = redactValue(item, redact)
		}
		return typed
	default:
		return value
	}
}
