package redact

import (
	"bytes"
	"encoding/json"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
)

var (
	emptyJSONObjectBytes = []byte("{}")
	emptyJSONArrayBytes  = []byte("[]")
	nullJSONBytes        = []byte("null")
)

// ClaimTokensJSON removes raw claim-token fields and values from a JSON payload.
// Invalid input is materialized as a JSON string so wire callers never emit malformed JSON.
func ClaimTokensJSON(raw json.RawMessage) json.RawMessage {
	return actorpkg.RedactClaimTokenJSON(raw)
}

// DisplayJSON removes claim tokens and applies display protection to the same decoded document.
func DisplayJSON(raw json.RawMessage) (json.RawMessage, error) {
	return DisplayJSONWithImages(raw, nil)
}

// DisplayJSONWithImages preserves verified tool images that match only the entropy rule.
func DisplayJSONWithImages(raw json.RawMessage, decodeImage ImageDecoder) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, emptyJSONObjectBytes) ||
		bytes.Equal(trimmed, emptyJSONArrayBytes) ||
		bytes.Equal(trimmed, nullJSONBytes) {
		return bytes.Clone(raw), nil
	}
	value, err := decodeJSONDocument(raw)
	if err != nil {
		return nil, err
	}
	value, claimsChanged := redactClaimTokensJSONValue(value)
	value, displayChanged := processRedactor().walkJSON(value, nil, true, false, jsonRedaction{
		snapshot: dynamicSecrets.snapshot.Load(), decodeImage: decodeImage,
	})
	return marshalRedactedDocument(raw, value, claimsChanged || displayChanged)
}

func redactClaimTokensJSONValue(value any) (any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		changed := false
		for key, nested := range typed {
			if strings.EqualFold(strings.TrimSpace(key), "claim_token") || actorpkg.RedactClaimTokens(key) != key {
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
		redacted := actorpkg.RedactClaimTokens(typed)
		return redacted, redacted != typed
	default:
		return value, false
	}
}
