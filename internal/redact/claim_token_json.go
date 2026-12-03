package redact

import (
	"encoding/json"
	"strings"
)

// ClaimTokensJSON removes raw claim-token fields and values from a JSON payload.
// Invalid input is materialized as a JSON string so wire callers never emit malformed JSON.
func ClaimTokensJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}

	decoded, err := decodeJSONDocument(raw)
	if err != nil {
		return redactClaimTokensJSONFallback(raw)
	}

	redacted, changed := redactClaimTokensJSONValue(decoded)
	encoded, err := marshalRedactedDocument(raw, redacted, changed)
	if err != nil {
		return redactClaimTokensJSONFallback(raw)
	}
	return encoded
}

// RedactDisplayJSON removes claim tokens and applies display protection to the same decoded document.
func RedactDisplayJSON(raw json.RawMessage) (json.RawMessage, error) {
	value, err := decodeJSONDocument(raw)
	if err != nil {
		return nil, err
	}
	value, claimsChanged := redactClaimTokensJSONValue(value)
	value, displayChanged := processRedactor().redactJSONValue(value, nil, nil, true, nil, nil)
	return marshalRedactedDocument(raw, value, claimsChanged || displayChanged)
}

func redactClaimTokensJSONFallback(raw json.RawMessage) json.RawMessage {
	encoded, err := json.Marshal(ClaimTokens(string(raw)))
	if err != nil {
		return json.RawMessage(`""`)
	}
	return encoded
}

func redactClaimTokensJSONValue(value any) (any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		changed := false
		for key, nested := range typed {
			if strings.EqualFold(strings.TrimSpace(key), "claim_token") || ClaimTokens(key) != key {
				delete(typed, key)
				changed = true
				continue
			}
			next, nestedChanged := redactClaimTokensJSONValue(nested)
			if nestedChanged {
				typed[key], changed = next, true
			}
		}
		return typed, changed
	case []any:
		changed := false
		for index, nested := range typed {
			next, nestedChanged := redactClaimTokensJSONValue(nested)
			if nestedChanged {
				typed[index], changed = next, true
			}
		}
		return typed, changed
	case string:
		redacted := ClaimTokens(typed)
		return redacted, redacted != typed
	default:
		return value, false
	}
}
