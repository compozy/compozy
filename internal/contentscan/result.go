package contentscan

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"net/url"
	"regexp"
	"strings"
)

// Result contains no source text. URL paths and queries must match exactly.
type Result struct {
	FillerRemoved bool
	Rule          string
	Digests       []string
	seen          map[string]bool
}

var webURL = regexp.MustCompile("(?i)https?://[^\\s<>\\\"'\u0060]+")

func URLDigest(value string) string {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" || parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func (r *Result) Text(data string) string {
	text := StripFiller(data)
	r.FillerRemoved = r.FillerRemoved || text != data
	if r.Rule == "" {
		if matches := ScanExternal(text); len(matches) > 0 {
			r.Rule = matches[0]
		}
	}
	for _, value := range webURL.FindAllString(text, -1) {
		digest := URLDigest(trimURLToken(value))
		if digest == "" || r.seen[digest] {
			continue
		}
		if r.seen == nil {
			r.seen = make(map[string]bool)
		}
		r.seen[digest] = true
		r.Digests = append(r.Digests, digest)
	}
	return text
}

func trimURLToken(value string) string {
	value = strings.TrimRight(value, ".,!;:")
	extra := strings.Count(value, ")") - strings.Count(value, "(")
	for ; extra > 0 && strings.HasSuffix(value, ")"); extra-- {
		value = strings.TrimSuffix(value, ")")
	}
	return value
}

// LiteralURL keeps the case of paths and queries in operator messages.
func LiteralURL(target string, words []string) bool {
	if URLDigest(target) == "" {
		return false
	}
	for _, word := range words {
		for _, value := range webURL.FindAllString(word, -1) {
			if target == value || target == trimURLToken(value) {
				return true
			}
		}
	}
	return false
}

// JSON scans string values and preserves object keys, numeric literals and binary data.
func (r *Result) JSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	decoder := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true))
	var out []byte
	copied := 0
	for {
		if decoder.PeekKind() != jsontext.KindString {
			if _, err := decoder.ReadToken(); err != nil {
				break
			}
			continue
		}
		parent, n := decoder.StackIndex(decoder.StackDepth())
		literal, err := decoder.ReadValue()
		if err != nil {
			return raw
		}
		if parent == jsontext.KindBeginObject && n%2 == 0 {
			continue
		}
		var text string
		if json.Unmarshal(literal, &text) != nil {
			continue
		}
		clean := r.Text(text)
		if text == clean {
			continue
		}
		end := int(decoder.InputOffset())
		out = append(out, raw[copied:end-len(literal)]...)
		encoded, err := jsonv2.Marshal(clean)
		if err != nil {
			return raw
		}
		out = append(out, encoded...)
		copied = end
	}
	if copied == 0 {
		return raw
	}
	return append(out, raw[copied:]...)
}
