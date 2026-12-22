package transcript

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

const (
	imageMIMEPrefix    = "image/"
	imageDataURIPrefix = "data:image/"
	// maxImageDataURIHeader bounds the media type and the parameters of a data URI.
	maxImageDataURIHeader = 128
	// minUndeclaredImageBytes keeps a short token that only looks like the start of an image.
	minUndeclaredImageBytes = 64
	// maxBase64Line is the longest line of base64 that MIME allows.
	maxBase64Line = 76
	// maxNestedToolJSON bounds how often JSON text inside a JSON string is decoded.
	maxNestedToolJSON = 4
)

// imageSignatures are the encoded signatures of PNG, JPEG, GIF, and WebP.
var imageSignatures = []string{"iVBORw0KGgo", "/9j/", "R0lGOD", "UklGR"}

// OmitToolImages returns the entries without the bytes of inline images in tool output. Each
// image block keeps its fields and its media type. The input stays unchanged, because a caller
// can share it with other readers.
func OmitToolImages(entries []Entry) []Entry {
	result := slices.Clone(entries)
	for i := range result {
		result[i].Message.Parts = omitPartImages(result[i].Message.Parts)
	}
	return result
}

// OmitEventToolImages returns the stored content of one event without the bytes of inline images
// in tool output. Messages and component blocks hold no tool output, so they stay unchanged.
func OmitEventToolImages(eventType, content string) string {
	switch eventType {
	case acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry, acp.EventTypeAgentMessage,
		acp.EventTypeThought, store.ComponentBlockEvent:
		return content
	}
	content, _ = omitTextImages(content, maxNestedToolJSON)
	return content
}

func omitPartImages(parts []UIMessagePart) []UIMessagePart {
	result := parts
	for i := range parts {
		next, changed := omitPartImage(parts[i])
		if !changed {
			continue
		}
		if &result[0] == &parts[0] {
			result = slices.Clone(parts)
		}
		result[i] = next
	}
	return result
}

func omitPartImage(part UIMessagePart) (UIMessagePart, bool) {
	var output, data, failure bool
	part.Output, output = omitRawImages(part.Output)
	part.ErrorText, failure = omitTextImages(part.ErrorText, maxNestedToolJSON)
	// An event part can repeat the provider update of a tool call.
	if part.Type == uiPartDataEvent || part.Type == uiPartDataPermission {
		part.Data, data = omitRawImages(part.Data)
	}
	return part, output || data || failure
}

func omitRawImages(raw json.RawMessage) (json.RawMessage, bool) {
	if !mayHoldToolImage(string(raw)) {
		return raw, false
	}
	if next, changed, ok := omitDocumentImages(raw, maxNestedToolJSON); ok && changed {
		return next, true
	}
	return raw, false
}

// omitDocumentImages reports ok only when raw is exactly one JSON value.
func omitDocumentImages(raw []byte, nested int) (result []byte, changed, ok bool) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, false, false
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, false, false
	}
	value, changed = omitValueImages(value, false, nested)
	if !changed {
		return raw, false, true
	}
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, false, false
	}
	return bytes.TrimSuffix(encoded.Bytes(), []byte("\n")), true, true
}

// omitValueImages edits a decoded JSON value that only the caller owns. image reports that an
// enclosing object declares an image.
func omitValueImages(value any, image bool, nested int) (any, bool) {
	changed := false
	switch typed := value.(type) {
	case string:
		return omitTextImages(typed, nested)
	case []any:
		for i, item := range typed {
			next, itemChanged := omitValueImages(item, image, nested)
			if itemChanged {
				typed[i], changed = next, true
			}
		}
	case map[string]any:
		image = declaresImage(typed, image)
		for key, item := range typed {
			if isToolInputField(key) {
				continue
			}
			text, isText := item.(string)
			if isText && image && isImageBytesField(key) && text != "" && isBase64(text) {
				typed[key], changed = "", true
				continue
			}
			next, itemChanged := omitValueImages(item, image, nested)
			if itemChanged {
				typed[key], changed = next, true
			}
		}
	}
	return value, changed
}

// declaresImage reads the block shapes of the providers:
//   - Claude: {type: image, source: {type: base64, media_type, data}} and {file: {type: image/png, base64}}
//   - ACP and MCP: {type: image, mimeType, data} and {resource: {mimeType, blob}}
//   - Gemini: {inlineData: {mimeType, data}}
//
// OpenAI shapes hold a data URI or an image signature, which omitTextImages finds without a block.
func declaresImage(block map[string]any, enclosing bool) bool {
	kind, isText := block["type"].(string)
	if strings.Contains(strings.ToLower(kind), "image") {
		return true
	}
	for _, key := range []string{"media_type", "mediaType", "mime_type", "mimeType"} {
		if mime, ok := block[key].(string); ok && mime != "" {
			return strings.HasPrefix(strings.ToLower(strings.TrimSpace(mime)), imageMIMEPrefix)
		}
	}
	return enclosing && (!isText || kind == "" || kind == "base64")
}

func isImageBytesField(key string) bool {
	return key == "data" || key == "blob" || key == "base64"
}

// isToolInputField names the fields of a stored event that hold tool input, not tool output.
func isToolInputField(key string) bool {
	return key == "tool_input" || key == "raw_input" || key == "rawInput"
}

func omitTextImages(text string, nested int) (string, bool) {
	if !mayHoldToolImage(text) {
		return text, false
	}
	if size := encodedImageLength(text); size > 0 {
		rest, _ := omitImageDataURIs(text[size:])
		return rest, true
	}
	trimmed := strings.TrimSpace(text)
	if nested > 0 && (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) {
		if next, changed, ok := omitDocumentImages([]byte(trimmed), nested-1); ok {
			if !changed {
				return text, false
			}
			return string(next), true
		}
	}
	return omitImageDataURIs(text)
}

// omitImageDataURIs keeps the media type of each data URI and drops the base64 text after it.
func omitImageDataURIs(text string) (string, bool) {
	var kept strings.Builder
	rest, changed := text, false
	for {
		start := foldedIndex(rest, imageDataURIPrefix)
		if start < 0 {
			break
		}
		end := start + len(imageDataURIPrefix)
		window := rest[start:min(len(rest), start+maxImageDataURIHeader)]
		size := 0
		if header, _, ok := strings.Cut(window, ","); ok && strings.HasSuffix(strings.ToLower(header), ";base64") {
			end = start + len(header) + 1
			size = base64Length(rest[end:])
		}
		kept.WriteString(rest[:end])
		rest = rest[end+size:]
		changed = changed || size > 0
	}
	if !changed {
		return text, false
	}
	kept.WriteString(rest)
	return kept.String(), true
}

// encodedImageLength returns the length of the base64 image at the start of text, or zero. It finds
// bytes that no block declares, such as a b64_json field.
func encodedImageLength(text string) int {
	size := wrappedBase64Length(text)
	if size < minUndeclaredImageBytes {
		return 0
	}
	// The longest signature, WebP, needs 14 decoded bytes.
	head, err := base64.StdEncoding.DecodeString(text[:24])
	if err != nil {
		return 0
	}
	switch http.DetectContentType(head) {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return size
	default:
		return 0
	}
}

// wrappedBase64Length also counts the next lines of a value that an encoder wrapped. Such lines
// have one length, and only the last one can be shorter. Each one is a full line of 4-character
// groups, so a line of other text after the value stays.
func wrappedBase64Length(text string) int {
	first := base64Length(text)
	end := first
	for first <= maxBase64Line && end > 0 && text[end-1] != '=' {
		start := len(text) - len(strings.TrimLeft(text[end:], "\r\n"))
		size := base64Length(text[start:])
		next := start + size
		fullLine := next == len(text) || text[next] == '\r' || text[next] == '\n'
		if start == end || size == 0 || size > first || size%4 != 0 || !fullLine {
			break
		}
		end = next
		if size < first {
			break
		}
	}
	return end
}

// isBase64 reports that a declared bytes field is base64. Its lines can have any length.
func isBase64(text string) bool {
	for text != "" {
		rest := strings.TrimLeft(text[base64Length(text):], "\r\n")
		if len(rest) == len(text) {
			return false
		}
		text = rest
	}
	return true
}

// base64Length returns the length of the base64 text at the start of text, in the standard or the
// URL alphabet. The value ends at a line break or after its padding, so the text after it stays.
func base64Length(text string) int {
	for i := range len(text) {
		switch char := text[i]; {
		case 'a' <= char && char <= 'z', 'A' <= char && char <= 'Z', '0' <= char && char <= '9':
		case strings.IndexByte("+/-_", char) >= 0:
		default:
			return len(text) - len(strings.TrimLeft(text[i:], "="))
		}
	}
	return len(text)
}

// mayHoldToolImage is the cheap check before a decode. Every supported image shape contains an
// image signature or the word "image", and a media type can have any letter case.
func mayHoldToolImage(text string) bool {
	return foldedIndex(text, "image") >= 0 || slices.ContainsFunc(imageSignatures, func(signature string) bool {
		return strings.Contains(text, signature)
	})
}

// foldedIndex is strings.Index for a lowercase ASCII word in any letter case.
func foldedIndex(text, word string) int {
	for i := range len(text) - len(word) + 1 {
		if text[i]|0x20 == word[0] && strings.EqualFold(text[i:i+len(word)], word) {
			return i
		}
	}
	return -1
}
