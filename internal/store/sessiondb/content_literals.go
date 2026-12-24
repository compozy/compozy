package sessiondb

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// The content_encoding column states how a row stores its JSON.
const (
	contentInline = 0
	// contentReferenced rows hold markers in place of their long tool literals.
	contentReferenced = 1
)

const (
	// contentBlobMinBytes is the smallest literal that moves to content_blobs.
	contentBlobMinBytes = 1 << 10

	// Content that already holds this prefix stays inline, so each marker in a
	// referenced row was written by this package.
	contentMarkerPrefix = "compozy-blob:v"
	contentMarkerV1     = contentMarkerPrefix + "1:"

	// A reader shows these texts around the hash of a blob that it cannot read.
	unreadableContentStart = "[CompozyOS cannot read this tool content. The stored content blob "
	unreadableContentEnd   = " is missing or damaged.]"
)

var errContentMarker = errors.New("store: invalid content blob reference")

type contentHash [sha256.Size]byte

// contentLiteral locates the bytes between the quotes of one JSON string.
type contentLiteral struct {
	start, end int
	hash       contentHash
}

// longContentLiterals finds the selected string values that are long enough to
// share. Offsets and hashes cover the encoded bytes, so escapes, key order and
// spaces survive a round trip. Blank values stay inline, so code that reads a
// marker gets the same answer to "is this empty".
func longContentLiterals(content string, selects func(jsontext.Pointer) bool) []contentLiteral {
	if len(content) < contentBlobMinBytes || strings.Contains(content, contentMarkerPrefix) {
		return nil
	}
	return scanContentLiterals(content, contentBlobMinBytes, selects, func(value []byte) (contentHash, bool) {
		if blankContentLiteral(value) {
			return contentHash{}, false
		}
		return sha256.Sum256(value[1 : len(value)-1]), true
	})
}

func blankContentLiteral(value []byte) bool {
	// Most output starts with a visible ASCII character, which needs no copy of the text.
	if first := value[1]; first > ' ' && first < utf8.RuneSelf && first != '\\' {
		return false
	}
	text, err := jsontext.AppendUnquote(nil, value)
	return err == nil && len(bytes.TrimSpace(text)) == 0
}

// unreadableContentLiterals finds the notices that hydration put in place of selected values.
func unreadableContentLiterals(content string, selects func(jsontext.Pointer) bool) []contentLiteral {
	if !strings.Contains(content, unreadableContentStart) || strings.Contains(content, contentMarkerPrefix) {
		return nil
	}
	return scanContentLiterals(content, len(unreadableContentStart), selects, func(value []byte) (contentHash, bool) {
		id, started := strings.CutPrefix(string(value[1:len(value)-1]), unreadableContentStart)
		id, ended := strings.CutSuffix(id, unreadableContentEnd)
		hash, err := hex.DecodeString(id)
		if !started || !ended || err != nil || len(hash) != sha256.Size {
			return contentHash{}, false
		}
		return contentHash(hash), true
	})
}

// scanContentLiterals returns the selected string values of at least minBytes that identify
// accepts. The value has its quotes. Content that is not valid JSON has no literals.
func scanContentLiterals(
	content string, minBytes int, selects func(jsontext.Pointer) bool, identify func(value []byte) (contentHash, bool),
) []contentLiteral {
	decoder := jsontext.NewDecoder(
		bytes.NewBufferString(content),
		jsontext.AllowDuplicateNames(true),
		jsontext.AllowInvalidUTF8(true),
	)
	var literals []contentLiteral
	for {
		if decoder.PeekKind() != jsontext.KindString {
			if _, err := decoder.ReadToken(); err != nil {
				if errors.Is(err, io.EOF) {
					return literals
				}
				return nil
			}
			continue
		}
		parent, length := decoder.StackIndex(decoder.StackDepth())
		isName := parent == jsontext.KindBeginObject && length%2 == 0
		value, err := decoder.ReadValue()
		if err != nil {
			return nil
		}
		if isName || len(value)-2 < minBytes || !selects(decoder.StackPointer()) {
			continue
		}
		if hash, ok := identify(value); ok {
			end := int(decoder.InputOffset()) - 1
			literals = append(literals, contentLiteral{start: end - len(value) + 2, end: end, hash: hash})
		}
	}
}

// eventToolLiteral selects tool payloads. All other top-level strings are the text, title, error
// and identity of the event. They stay inline, and SQL reads some of them in any letter case.
func eventToolLiteral(pointer jsontext.Pointer) bool {
	switch pointer {
	case "/tool_input", "/rawInput", "/rawOutput":
		return true
	default:
		return strings.Count(string(pointer), "/") > 1
	}
}

// messageToolLiteral selects tool payloads of a projected message. Text stays
// inline because search, outline and conversation queries read it with SQL.
func messageToolLiteral(pointer jsontext.Pointer) bool {
	fields := strings.SplitN(string(pointer), "/", 5)
	if len(fields) < 4 || fields[1] != "parts" {
		return false
	}
	switch fields[3] {
	case "input", "rawInput", sessionEventPayloadOutputKey, "data":
		return true
	default:
		return false
	}
}

func anyLiteral(jsontext.Pointer) bool { return true }

// replaceContentLiterals writes each literal through write, in content order.
func replaceContentLiterals(
	content string, literals []contentLiteral, size int, write func(*strings.Builder, contentHash),
) string {
	var result strings.Builder
	result.Grow(size)
	last := 0
	for _, literal := range literals {
		result.WriteString(content[last:literal.start])
		write(&result, literal.hash)
		last = literal.end
	}
	result.WriteString(content[last:])
	return result.String()
}

func referenceContentLiterals(content string, literals []contentLiteral) string {
	size := len(content)
	for _, literal := range literals {
		size += len(contentMarkerV1) + hex.EncodedLen(sha256.Size) - (literal.end - literal.start)
	}
	return replaceContentLiterals(content, literals, size, func(result *strings.Builder, hash contentHash) {
		result.WriteString(contentMarkerV1)
		result.WriteString(hex.EncodeToString(hash[:]))
	})
}

// contentReferences locates the markers of a referenced row.
func contentReferences(content string) ([]contentLiteral, error) {
	const markerSize = len(contentMarkerV1) + 2*sha256.Size
	var references []contentLiteral
	for offset := 0; ; {
		found := strings.Index(content[offset:], contentMarkerPrefix)
		if found < 0 {
			return references, nil
		}
		start := offset + found
		end := start + markerSize
		if start == 0 || content[start-1] != '"' || end >= len(content) || content[end] != '"' ||
			!strings.HasPrefix(content[start:], contentMarkerV1) {
			return nil, fmt.Errorf("%w at byte %d", errContentMarker, start)
		}
		reference := contentLiteral{start: start, end: end}
		if _, err := hex.Decode(reference.hash[:], []byte(content[start+len(contentMarkerV1):end])); err != nil {
			return nil, fmt.Errorf("%w at byte %d: %w", errContentMarker, start, err)
		}
		references = append(references, reference)
		offset = end
	}
}
