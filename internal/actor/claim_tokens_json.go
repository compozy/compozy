package actor

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
)

// HasRawClaimTokenField reports whether a JSON document contains any object key named claim_token.
func HasRawClaimTokenField(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return false
	}
	return hasRawClaimTokenFieldValue(decoded)
}

func hasRawClaimTokenFieldValue(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		for key, nested := range typed {
			if strings.EqualFold(strings.TrimSpace(key), "claim_token") || hasRawClaimTokenFieldValue(nested) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(typed, hasRawClaimTokenFieldValue)
	}
	return false
}

// RedactClaimTokenJSON removes raw claim-token fields and values from a JSON payload.
// Invalid input is materialized as a JSON string so wire callers never emit malformed JSON.
func RedactClaimTokenJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}

	var decoded any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return redactClaimTokenJSONFallback(raw)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return redactClaimTokenJSONFallback(raw)
	}

	redacted, changed := redactClaimTokenJSONValue(decoded)
	if !changed {
		return bytes.Clone(raw)
	}
	encoded, err := json.Marshal(redacted)
	if err != nil {
		return redactClaimTokenJSONFallback(raw)
	}
	return encoded
}

func redactClaimTokenJSONFallback(raw json.RawMessage) json.RawMessage {
	encoded, err := json.Marshal(RedactClaimTokens(string(raw)))
	if err != nil {
		return json.RawMessage(`""`)
	}
	return encoded
}

func redactClaimTokenJSONValue(value any) (any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		changed := false
		for key, nested := range typed {
			if strings.EqualFold(strings.TrimSpace(key), "claim_token") || RedactClaimTokens(key) != key {
				delete(typed, key)
				changed = true
				continue
			}
			next, nestedChanged := redactClaimTokenJSONValue(nested)
			if nestedChanged {
				typed[key], changed = next, true
			}
		}
		return typed, changed
	case []any:
		changed := false
		for index, nested := range typed {
			next, nestedChanged := redactClaimTokenJSONValue(nested)
			if nestedChanged {
				typed[index], changed = next, true
			}
		}
		return typed, changed
	case string:
		redacted := RedactClaimTokens(typed)
		return redacted, redacted != typed
	default:
		return value, false
	}
}
