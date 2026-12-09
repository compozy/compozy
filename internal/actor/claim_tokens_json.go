package actor

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"strings"
)

type claimTokenJSONScan struct {
	valid              bool
	hasClaimTokenField bool
	needsRedaction     bool
}

// HasRawClaimTokenField reports whether a JSON document contains any object key named claim_token,
// including under shadowed duplicate object keys.
func HasRawClaimTokenField(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	scan := scanClaimTokenJSON(raw)
	return scan.valid && scan.hasClaimTokenField
}

// RedactClaimTokenJSON removes raw claim-token fields and values from a JSON payload.
// Token-stream inspection checks every object key and string value, including duplicate keys, so
// an earlier shadowed key can never leak a raw claim token through raw-byte reuse.
// Invalid input is materialized as a JSON string so wire callers never emit malformed JSON.
func RedactClaimTokenJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	scan := scanClaimTokenJSON(raw)
	if !scan.valid {
		return redactClaimTokenJSONFallback(raw)
	}
	if !scan.needsRedaction {
		return bytes.Clone(raw)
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

	redacted := redactClaimTokenJSONValue(decoded)
	encoded, err := json.Marshal(redacted)
	if err != nil {
		return redactClaimTokenJSONFallback(raw)
	}
	return encoded
}

type claimTokenJSONScanner struct {
	scan       claimTokenJSONScan
	stack      []bool // true for object, false for array
	expectName bool
	rootValues int
}

// scanClaimTokenJSON walks every token of a single JSON value without collapsing duplicate object
// keys, recording whether any claim_token field or raw claim token appears anywhere in the stream.
func scanClaimTokenJSON(raw json.RawMessage) claimTokenJSONScan {
	decoder := jsontext.NewDecoder(
		bytes.NewReader(raw),
		jsontext.AllowDuplicateNames(true),
		jsontext.AllowInvalidUTF8(true),
	)
	var s claimTokenJSONScanner
	for {
		token, err := decoder.ReadToken()
		if errors.Is(err, io.EOF) {
			s.scan.valid = s.rootValues == 1 && len(s.stack) == 0
			return s.scan
		}
		if err != nil || !s.step(token) {
			return claimTokenJSONScan{}
		}
	}
}

func (s *claimTokenJSONScanner) step(token jsontext.Token) bool {
	if len(s.stack) == 0 && s.rootValues > 0 {
		return false
	}
	switch token.Kind() {
	case jsontext.KindBeginObject:
		s.stack = append(s.stack, true)
		s.expectName = true
		return true
	case jsontext.KindEndObject:
		return s.popContainer(true)
	case jsontext.KindBeginArray:
		s.stack = append(s.stack, false)
		s.expectName = false
		return true
	case jsontext.KindEndArray:
		return s.popContainer(false)
	case jsontext.KindString:
		s.stepString(token.String())
		return true
	default:
		s.finishValue()
		return true
	}
}

func (s *claimTokenJSONScanner) popContainer(wantObject bool) bool {
	if len(s.stack) == 0 || s.stack[len(s.stack)-1] != wantObject {
		return false
	}
	s.stack = s.stack[:len(s.stack)-1]
	s.finishValue()
	return true
}

func (s *claimTokenJSONScanner) stepString(value string) {
	if s.expectName {
		if strings.EqualFold(strings.TrimSpace(value), "claim_token") {
			s.scan.hasClaimTokenField = true
			s.scan.needsRedaction = true
		} else if RedactClaimTokens(value) != value {
			s.scan.needsRedaction = true
		}
		s.expectName = false
		return
	}
	if RedactClaimTokens(value) != value {
		s.scan.needsRedaction = true
	}
	s.finishValue()
}

func (s *claimTokenJSONScanner) finishValue() {
	if len(s.stack) == 0 {
		s.rootValues++
		s.expectName = false
		return
	}
	s.expectName = s.stack[len(s.stack)-1]
}

func redactClaimTokenJSONFallback(raw json.RawMessage) json.RawMessage {
	encoded, err := json.Marshal(RedactClaimTokens(string(raw)))
	if err != nil {
		return json.RawMessage(`""`)
	}
	return encoded
}

func redactClaimTokenJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, nested := range typed {
			if strings.EqualFold(strings.TrimSpace(key), "claim_token") || RedactClaimTokens(key) != key {
				delete(typed, key)
				continue
			}
			typed[key] = redactClaimTokenJSONValue(nested)
		}
		return typed
	case []any:
		for index, nested := range typed {
			typed[index] = redactClaimTokenJSONValue(nested)
		}
		return typed
	case string:
		return RedactClaimTokens(typed)
	default:
		return value
	}
}
