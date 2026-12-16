package a2ui

import (
	"encoding/json"
	"fmt"
	"slices"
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
		// Keys are model-authored too: a secret can hide in a data-model key.
		// Build a new object and disambiguate collisions so no value is lost.
		// The keys are sorted first, so two keys that redact to the same text
		// always keep the same value across rebuilds of the same surface.
		redacted := make(map[string]any, len(typed))
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			item := typed[key]
			redactedKey := redact(key)
			if _, exists := redacted[redactedKey]; exists {
				for suffix := 2; ; suffix++ {
					candidate := fmt.Sprintf("%s#%d", redactedKey, suffix)
					if _, collision := redacted[candidate]; !collision {
						redactedKey = candidate
						break
					}
				}
			}
			redacted[redactedKey] = redactValue(item, redact)
		}
		return redacted
	case []any:
		for index, item := range typed {
			typed[index] = redactValue(item, redact)
		}
		return typed
	default:
		return value
	}
}
