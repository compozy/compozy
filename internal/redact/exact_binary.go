package redact

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"net/url"
	"strings"
)

var markerBytes = []byte(Marker)

// BinaryCorpus indexes immutable JSON string tokens and their reversibly decoded byte payloads
// so secret-snapshot rotations can skip full JSON marshaling and decoding when unaffected.
type BinaryCorpus struct {
	plain              string
	decoded            []byte
	anyCanonicalUnsafe bool
}

// BinaryCorpusBuilder accumulates JSON documents into an immutable BinaryCorpus.
type BinaryCorpusBuilder struct {
	plain              strings.Builder
	decoded            []byte
	anyCanonicalUnsafe bool
}

// AddJSON indexes every string token and reversibly decoded binary payload in raw.
func (b *BinaryCorpusBuilder) AddJSON(raw json.RawMessage) error {
	decoder := jsontext.NewDecoder(
		bytes.NewBuffer(raw),
		jsontext.AllowDuplicateNames(true),
		jsontext.AllowInvalidUTF8(true),
	)
	for {
		token, err := decoder.ReadToken()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if token.Kind() != jsontext.KindString {
			continue
		}
		value := token.String()
		b.plain.WriteString(value)
		b.plain.WriteByte(0)

		hasMarker := false
		collect := func(decoded []byte) bool {
			if bytes.Contains(decoded, markerBytes) {
				hasMarker = true
			}
			if len(decoded) > 0 {
				b.decoded = append(b.decoded, decoded...)
				b.decoded = append(b.decoded, 0)
			}
			return false
		}
		exactDataURIMatches(value, collect)
		exactURLEncodedMatches(value, collect)
		exactEncodedBytesMatch(value, collect)
		if !hasMarker && !b.anyCanonicalUnsafe && exactRedactStringWithSecrets(value, nil) != value {
			b.anyCanonicalUnsafe = true
		}
	}
}

// Build finalizes the accumulated corpus.
func (b *BinaryCorpusBuilder) Build() *BinaryCorpus {
	return &BinaryCorpus{
		plain:              b.plain.String(),
		decoded:            b.decoded,
		anyCanonicalUnsafe: b.anyCanonicalUnsafe,
	}
}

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
			containsMarker := bytes.Contains(decoded, markerBytes)
			if containsMarker {
				hasMarker = true
			}
			matchedSecret := false
			for _, secBytes := range s.valueBytes {
				if bytes.Contains(decoded, secBytes) {
					matchedSecret = true
					break
				}
			}
			if !matchedSecret {
				return false
			}
			if !containsMarker {
				return true
			}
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
	if value == "" {
		return false
	}
	// Pre-validate base64 and hex alphabets before decoding to avoid allocating on normal text.
	var srcStack [256]byte
	var dstStack [256]byte
	if encoding, ok := base64EncodingForCandidate(value); ok {
		var decoded []byte
		var err error
		if len(value) <= len(srcStack) {
			copy(srcStack[:], value)
			var n int
			n, err = encoding.Decode(dstStack[:], srcStack[:len(value)])
			decoded = dstStack[:n]
		} else {
			decoded, err = encoding.DecodeString(value)
		}
		if err == nil && match(decoded) {
			return true
		}
	}
	if isLikelyHex(value) {
		var decoded []byte
		var err error
		if len(value) <= len(srcStack) {
			copy(srcStack[:], value)
			var n int
			n, err = hex.Decode(dstStack[:], srcStack[:len(value)])
			decoded = dstStack[:n]
		} else {
			decoded, err = hex.DecodeString(value)
		}
		if err == nil && match(decoded) {
			return true
		}
	}
	return false
}

func base64EncodingForCandidate(value string) (*base64.Encoding, bool) {
	urlMode, padded, nonNewline, ok := scanBase64Candidate(value)
	if !ok || nonNewline%4 == 1 || (padded && nonNewline%4 != 0) {
		return nil, false
	}
	// The two base64 alphabets decode shared characters identically.
	encoding := base64.RawStdEncoding
	if urlMode {
		encoding = base64.RawURLEncoding
	}
	if padded {
		encoding = encoding.WithPadding(base64.StdPadding)
	}
	return encoding, true
}

func scanBase64Candidate(value string) (urlMode, padded bool, nonNewline int, ok bool) {
	stdOnly := false
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case isASCIIAlphaNum(c):
			nonNewline++
		case c == '+' || c == '/':
			stdOnly = true
			nonNewline++
		case c == '-' || c == '_':
			urlMode = true
			nonNewline++
		case c == '=':
			padded = true
			nonNewline++
		case c == '\r' || c == '\n':
			continue
		default:
			return false, false, 0, false
		}
	}
	return urlMode, padded, nonNewline, !(urlMode && stdOnly)
}

func isASCIIAlphaNum(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

func isLikelyHex(value string) bool {
	if value == "" || len(value)%2 != 0 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}
