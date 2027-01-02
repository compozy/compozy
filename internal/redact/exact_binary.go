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
	"sync"
)

type pooledJSONTextDecoder struct {
	reader bytes.Reader
	dec    *jsontext.Decoder
}

var jsontextStrictPool = sync.Pool{
	New: func() any {
		p := &pooledJSONTextDecoder{}
		p.dec = jsontext.NewDecoder(&p.reader)
		return p
	},
}

var jsontextPermissivePool = sync.Pool{
	New: func() any {
		p := &pooledJSONTextDecoder{}
		p.dec = jsontext.NewDecoder(
			&p.reader,
			jsontext.AllowDuplicateNames(true),
			jsontext.AllowInvalidUTF8(true),
		)
		return p
	},
}

func acquireJSONTextDecoder(raw []byte) *pooledJSONTextDecoder {
	p, ok := jsontextStrictPool.Get().(*pooledJSONTextDecoder)
	if !ok || p == nil {
		p = &pooledJSONTextDecoder{}
		p.dec = jsontext.NewDecoder(&p.reader)
	}
	p.reader.Reset(raw)
	p.dec.Reset(&p.reader)
	return p
}

func releaseJSONTextDecoder(p *pooledJSONTextDecoder) {
	p.reader.Reset(nil)
	jsontextStrictPool.Put(p)
}

func acquirePermissiveJSONTextDecoder(raw []byte) *pooledJSONTextDecoder {
	p, ok := jsontextPermissivePool.Get().(*pooledJSONTextDecoder)
	if !ok || p == nil {
		p = &pooledJSONTextDecoder{}
		p.dec = jsontext.NewDecoder(
			&p.reader,
			jsontext.AllowDuplicateNames(true),
			jsontext.AllowInvalidUTF8(true),
		)
	}
	p.reader.Reset(raw)
	p.dec.Reset(
		&p.reader,
		jsontext.AllowDuplicateNames(true),
		jsontext.AllowInvalidUTF8(true),
	)
	return p
}

func releasePermissiveJSONTextDecoder(p *pooledJSONTextDecoder) {
	p.reader.Reset(nil)
	jsontextPermissivePool.Put(p)
}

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
	mcpMetadata        bool
	plain              strings.Builder
	decoded            []byte
	anyCanonicalUnsafe bool
}

// AddString indexes one string value and any reversibly decoded binary payloads it carries.
func (b *BinaryCorpusBuilder) AddString(value string) {
	if value == "" {
		return
	}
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
	exactEncodedBytesMatchMin(value, 1, collect)
	if !b.anyCanonicalUnsafe {
		if b.mcpMetadata {
			b.anyCanonicalUnsafe = emptySecretSnapshot.MCPMetadataString(value) != value
		} else {
			b.anyCanonicalUnsafe = !hasMarker && exactRedactStringCanonical(value) != value
		}
	}
}

// AddJSON indexes every string token and reversibly decoded binary payload in raw.
func (b *BinaryCorpusBuilder) AddJSON(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	pooled := acquirePermissiveJSONTextDecoder(raw)
	defer releasePermissiveJSONTextDecoder(pooled)
	for {
		token, err := pooled.dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if token.Kind() != jsontext.KindString {
			continue
		}
		b.AddString(token.String())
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
	snapshot := dynamicSecrets.snapshot.Load()
	if !snapshot.containsValueBytes(value) {
		return bytes.Clone(value)
	}
	redacted := replaceRegisteredSecrets(string(value), snapshot.values)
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
	return exactJSON(raw, s.ExactBinaryString, nil)
}

// NeedsBinaryJSONRedaction reports whether any JSON string requires redaction under this snapshot.
func (s *SecretSnapshot) NeedsBinaryJSONRedaction(raw json.RawMessage) (bool, error) {
	return scanBinaryJSON(raw, func(value string) bool {
		return s.ExactBinaryString(value) != value
	})
}

// NeedsPayloadRedaction checks opaque text and the decoded keys and values of a JSON body.
func (s *SecretSnapshot) NeedsPayloadRedaction(value string) bool {
	if s.ExactBinaryString(value) != value {
		return true
	}
	if !strings.Contains(value, `"`) {
		return false
	}
	body := []byte(value)
	if !jsontext.Value(body).IsValid(jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)) {
		return false
	}
	unsafe, err := s.NeedsBinaryJSONRedaction(body)
	return err != nil || unsafe
}

// NeedsNestedJSONRedaction also checks JSON documents stored as strings in the envelope.
func (s *SecretSnapshot) NeedsNestedJSONRedaction(raw json.RawMessage) (bool, error) {
	return scanBinaryJSON(raw, s.NeedsPayloadRedaction)
}

// Inspect every member, including shadowed names, with the original UTF-8 replacement rules.
func scanBinaryJSON(raw json.RawMessage, match func(string) bool) (bool, error) {
	pooled := acquirePermissiveJSONTextDecoder(raw)
	defer releasePermissiveJSONTextDecoder(pooled)
	for {
		token, err := pooled.dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if token.Kind() == jsontext.KindString && match(token.String()) {
			return true, nil
		}
	}
}

// ExactBinaryString redacts text against this fixed secret set.
func (s *SecretSnapshot) ExactBinaryString(value string) string {
	if value == "" {
		return ""
	}
	// Fast path when no registered secret can match literal or decoded forms of value.
	if s == nil || len(s.values) == 0 || len(value) < s.minValueLen {
		redacted := exactRedactStringCanonical(value)
		if redacted == value {
			return value
		}
		if len(value) >= len(Marker) && hasEncodedMarker(value) {
			return value
		}
		return redacted
	}
	if s.matchesDecodedSecret(value) {
		return Marker
	}
	redacted := value
	if s.containsEncodingString(redacted) {
		redacted = replaceRegisteredSecrets(redacted, s.getEncodings())
	}
	redacted = exactRedactStringWithSnapshot(redacted, s)
	if redacted == value {
		return value
	}
	if len(value) >= len(Marker) && hasEncodedMarker(value) {
		return value
	}
	return redacted
}

func (s *SecretSnapshot) matchesDecodedSecret(value string) bool {
	matchesSecret := func(decoded []byte) bool {
		if len(decoded) < s.minValueLen || !s.containsValueBytes(decoded) {
			return false
		}
		if !bytes.Contains(decoded, markerBytes) {
			return true
		}
		text := string(decoded)
		return replaceRegisteredSecrets(text, s.values) != text
	}
	return exactDataURIMatches(value, matchesSecret) ||
		exactURLEncodedMatches(value, matchesSecret) ||
		exactEncodedBytesMatchMin(value, s.minValueLen, matchesSecret)
}

func hasEncodedMarker(value string) bool {
	containsMarker := func(decoded []byte) bool {
		return len(decoded) >= len(Marker) && bytes.Contains(decoded, markerBytes)
	}
	return exactDataURIMatches(value, containsMarker) ||
		exactURLEncodedMatches(value, containsMarker) ||
		exactEncodedBytesMatchMin(value, len(Marker), containsMarker)
}

func exactDataURIMatches(value string, match func([]byte) bool) bool {
	const prefix = "data:"
	if len(value) <= len(prefix) || (value[0] != 'd' && value[0] != 'D') ||
		!strings.EqualFold(value[:len(prefix)], prefix) {
		return false
	}
	header, payload, found := strings.Cut(value, ",")
	if !found {
		return false
	}
	if containsASCIIFold(header, ";base64") {
		return exactEncodedBytesMatchMin(payload, 1, match)
	}
	decoded, err := url.PathUnescape(payload)
	return err == nil && match([]byte(decoded))
}

func exactURLEncodedMatches(value string, match func([]byte) bool) bool {
	if strings.IndexByte(value, '%') >= 0 {
		if decoded, changed := decodeURLEncodedBytes(value, false); changed && match(decoded) {
			return true
		}
	}
	if strings.IndexByte(value, '+') >= 0 {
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

func exactEncodedBytesMatchMin(value string, minDecodedLen int, match func([]byte) bool) bool {
	if value == "" {
		return false
	}
	minBase64Chars := (minDecodedLen*4 + 2) / 3
	if len(value) < minBase64Chars {
		return false
	}
	// Pre-validate base64 and hex alphabets before decoding to avoid allocating on normal text.
	var srcStack [256]byte
	var dstStack [256]byte
	if encoding, ok := base64EncodingForCandidate(value, minBase64Chars); ok {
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
		if err == nil && len(decoded) >= minDecodedLen && match(decoded) {
			return true
		}
	}
	if len(value) >= 2*minDecodedLen && isLikelyHex(value) {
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
		if err == nil && len(decoded) >= minDecodedLen && match(decoded) {
			return true
		}
	}
	return false
}

func base64EncodingForCandidate(value string, minNonNewline int) (*base64.Encoding, bool) {
	urlMode, padded, nonNewline, ok := scanBase64Candidate(value)
	if !ok || nonNewline < minNonNewline || nonNewline%4 == 1 || (padded && nonNewline%4 != 0) {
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
	return urlMode, padded, nonNewline, !urlMode || !stdOnly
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
