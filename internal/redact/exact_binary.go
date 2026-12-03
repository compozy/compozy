package redact

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"net/url"
	"slices"
	"strings"
)

// ExactBytes removes registered secrets from an opaque byte payload.
func ExactBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	redacted := replaceRegisteredSecrets(string(value), dynamicSecrets.valuesSnapshot())
	if redacted == string(value) {
		return bytes.Clone(value)
	}
	return []byte(redacted)
}

// ExactBinaryJSON removes literal secrets and whole JSON strings whose decoded bytes contain a registered secret.
func ExactBinaryJSON(raw json.RawMessage) (json.RawMessage, error) {
	return RegisteredSecretSnapshot().ExactBinaryJSON(raw)
}

// ExactBinaryString removes literal and reversibly encoded registered secrets from text.
func ExactBinaryString(value string) string {
	return RegisteredSecretSnapshot().ExactBinaryString(value)
}

// ExactBinaryJSON redacts keys and string values against this fixed secret set.
func (s *SecretSnapshot) ExactBinaryJSON(raw json.RawMessage) (json.RawMessage, error) {
	return exactJSON(raw, s.ExactBinaryString)
}

// NeedsBinaryJSONRedaction reports whether any JSON string requires redaction under this snapshot.
func (s *SecretSnapshot) NeedsBinaryJSONRedaction(raw json.RawMessage) (bool, error) {
	// Inspect every member, including shadowed names, with the original UTF-8 replacement rules.
	decoder := jsontext.NewDecoder(
		bytes.NewBuffer(raw),
		jsontext.AllowDuplicateNames(true),
		jsontext.AllowInvalidUTF8(true),
	)
	for {
		token, err := decoder.ReadToken()
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if token.Kind() == jsontext.KindString {
			value := token.String()
			if s.ExactBinaryString(value) != value {
				return true, nil
			}
		}
	}
}

// ExactBinaryString redacts text against this fixed secret set.
func (s *SecretSnapshot) ExactBinaryString(value string) string {
	// Decoding never increases the byte length. Short schema keys still need the
	// literal and canonical checks below, including short required secrets.
	minLength := len(Marker)
	if len(s.values) != 0 {
		minLength = min(minLength, len(s.values[len(s.values)-1]))
	}
	if len(value) >= minLength {
		hasMarker := false
		matches := func(decoded []byte) bool {
			hasMarker = hasMarker || bytes.Contains(decoded, []byte(Marker))
			text := string(decoded)
			return replaceRegisteredSecrets(text, s.values) != text
		}
		if exactDataURIMatches(value, matches) || exactURLEncodedMatches(value, matches) ||
			exactEncodedBytesMatch(value, matches) {
			return Marker
		}
		if hasMarker {
			return value
		}
	}
	redacted := replaceRegisteredSecrets(value, s.encodings)
	return exactRedactStringWithSecrets(redacted, s.values)
}

func secretEncodings(secrets []string) []string {
	unique := make(map[string]struct{})
	for _, secret := range secrets {
		secretBytes := []byte(secret)
		for _, encoding := range []*base64.Encoding{
			base64.StdEncoding,
			base64.RawStdEncoding,
			base64.URLEncoding,
			base64.RawURLEncoding,
		} {
			unique[encoding.EncodeToString(secretBytes)] = struct{}{}
		}
		hexSecret := hex.EncodeToString(secretBytes)
		unique[hexSecret] = struct{}{}
		unique[strings.ToUpper(hexSecret)] = struct{}{}
	}
	encoded := make([]string, 0, len(unique))
	for value := range unique {
		if value != "" {
			encoded = append(encoded, value)
		}
	}
	slices.SortFunc(encoded, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b))
	})
	return encoded
}

func exactDataURIMatches(value string, match func([]byte) bool) bool {
	const prefix = "data:"
	if len(value) < len(prefix) || !strings.EqualFold(value[:len(prefix)], prefix) {
		return false
	}
	header, payload, found := strings.Cut(value, ",")
	if !found {
		return false
	}
	if strings.Contains(strings.ToLower(header), ";base64") {
		return exactEncodedBytesMatch(payload, match)
	}
	decoded, err := url.PathUnescape(payload)
	return err == nil && match([]byte(decoded))
}

func exactURLEncodedMatches(value string, match func([]byte) bool) bool {
	if strings.Contains(value, "%") {
		if decoded, changed := decodeURLEncodedBytes(value, false); changed && match(decoded) {
			return true
		}
	}
	if strings.Contains(value, "+") {
		decoded, _ := decodeURLEncodedBytes(value, true)
		return match(decoded)
	}
	return false
}

func decodeURLEncodedBytes(value string, plusAsSpace bool) ([]byte, bool) {
	decoded := make([]byte, 0, len(value))
	changed := false
	for index := 0; index < len(value); {
		if value[index] == '%' && index+2 < len(value) {
			high, highOK := hexNibble(value[index+1])
			low, lowOK := hexNibble(value[index+2])
			if highOK && lowOK {
				decoded = append(decoded, high<<4|low)
				index += 3
				changed = true
				continue
			}
		}
		if plusAsSpace && value[index] == '+' {
			decoded = append(decoded, ' ')
			index++
			changed = true
			continue
		}
		decoded = append(decoded, value[index])
		index++
	}
	return decoded, changed
}

func hexNibble(value byte) (byte, bool) {
	switch {
	case value >= '0' && value <= '9':
		return value - '0', true
	case value >= 'a' && value <= 'f':
		return value - 'a' + 10, true
	case value >= 'A' && value <= 'F':
		return value - 'A' + 10, true
	default:
		return 0, false
	}
}

func exactEncodedBytesMatch(value string, match func([]byte) bool) bool {
	// The two base64 alphabets decode shared characters identically.
	encoding := base64.RawStdEncoding
	if strings.ContainsAny(value, "-_") {
		encoding = base64.RawURLEncoding
	}
	if strings.Contains(value, "=") {
		encoding = encoding.WithPadding(base64.StdPadding)
	}
	if decoded, err := encoding.DecodeString(value); err == nil && match(decoded) {
		return true
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && match(decoded)
}
