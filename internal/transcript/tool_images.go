package transcript

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

const (
	imageMIMEPrefix    = "image/"
	imageDataField     = "data"
	imageBase64Field   = "base64"
	imageBlobField     = "blob"
	imageDataURIPrefix = "data:image/"
	// maxImageDataURIHeader bounds the media type and the parameters of a data URI.
	maxImageDataURIHeader = 128
	// minUndeclaredImageBytes keeps a short token that only looks like the start of an image.
	minUndeclaredImageBytes = 64
	// maxNestedToolJSON bounds how often JSON text inside a JSON string is decoded.
	maxNestedToolJSON = 4
)

// imageSignatures are the encoded signatures of PNG, JPEG, GIF, and WebP.
var imageSignatures = []string{"iVBORw0KGgo", "/9j/", "R0lGOD", "UklGR"}

// OmitToolImages returns the entries without the bytes of inline images in tool output. Each
// image block keeps its fields and its media type. The input stays unchanged, because a caller
// can share it with other readers.
func OmitToolImages(entries []Entry) []Entry {
	return mapEntryParts(entries, toolImageWalk{}.omitPart)
}

// OmitEventToolImages returns the stored content of one event without the bytes of inline images
// in tool output. Messages and component blocks hold no tool output, so they stay unchanged.
func OmitEventToolImages(eventType, content string) string {
	switch eventType {
	case acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry, acp.EventTypeAgentMessage,
		acp.EventTypeThought, store.ComponentBlockEvent:
		return content
	}
	content, _ = toolImageWalk{}.omitText(content, maxNestedToolJSON)
	return content
}

// toolImageWalk removes the bytes of the images in tool output. found, when set, receives each
// image before its bytes go: the declared media type, which can be empty, and the base64 text.
type toolImageWalk struct {
	found func(mediaType, encoded string)
}

// imageBlock is the image that an object declares for the bytes inside it.
type imageBlock struct {
	mediaType string
	declared  bool
}

func mapEntryParts(entries []Entry, edit func(UIMessagePart) (UIMessagePart, bool)) []Entry {
	result := slices.Clone(entries)
	for i := range result {
		result[i].Message.Parts = mapParts(result[i].Message.Parts, edit)
	}
	return result
}

func mapParts(parts []UIMessagePart, edit func(UIMessagePart) (UIMessagePart, bool)) []UIMessagePart {
	result := parts
	for i := range parts {
		next, changed := edit(parts[i])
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

func (w toolImageWalk) omitPart(part UIMessagePart) (UIMessagePart, bool) {
	var output, data, failure bool
	part.Output, output = w.omitRaw(part.Output)
	part.ErrorText, failure = w.omitText(part.ErrorText, maxNestedToolJSON)
	// An event part can repeat the provider update of a tool call.
	if part.Type == uiPartDataEvent || part.Type == uiPartDataPermission {
		part.Data, data = w.omitRaw(part.Data)
	}
	return part, output || data || failure
}

func (w toolImageWalk) omitRaw(raw json.RawMessage) (json.RawMessage, bool) {
	if !mayHoldToolImage(string(raw)) {
		return raw, false
	}
	if next, changed, ok := w.omitDocument(raw, maxNestedToolJSON); ok && changed {
		return next, true
	}
	return raw, false
}

// omitDocument reports ok only when raw is exactly one JSON value.
func (w toolImageWalk) omitDocument(raw []byte, nested int) (result []byte, changed, ok bool) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, false, false
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, false, false
	}
	value, changed = w.omitValue(value, imageBlock{}, nested)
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

// omitValue edits a decoded JSON value that only the caller owns. enclosing is the image that the
// object around value declares. The sorted keys give found one order for one value.
func (w toolImageWalk) omitValue(value any, enclosing imageBlock, nested int) (any, bool) {
	changed := false
	switch typed := value.(type) {
	case string:
		return w.omitText(typed, nested)
	case []any:
		for i, item := range typed {
			next, itemChanged := w.omitValue(item, enclosing, nested)
			if itemChanged {
				typed[i], changed = next, true
			}
		}
	case map[string]any:
		image := declaredImage(typed, enclosing)
		for _, key := range slices.Sorted(maps.Keys(typed)) {
			if isToolInputField(key) {
				continue
			}
			item := typed[key]
			text, isText := item.(string)
			if isText && image.declared && isImageBytesField(key) && text != "" && isBase64(text) {
				w.report(image.mediaType, text)
				typed[key], changed = "", true
				continue
			}
			next, itemChanged := w.omitValue(item, image, nested)
			if itemChanged {
				typed[key], changed = next, true
			}
		}
	}
	return value, changed
}

func (w toolImageWalk) report(mediaType, encoded string) {
	if w.found != nil {
		w.found(mediaType, encoded)
	}
}

// declaredImage reads the block shapes of the providers:
//   - Claude: {type: image, source: {type: base64, media_type, data}} and {file: {type: image/png, base64}}
//   - ACP and MCP: {type: image, mimeType, data} and {resource: {mimeType, blob}}
//   - Gemini: {inlineData: {mimeType, data}}
//
// OpenAI shapes hold a data URI or an image signature, which omitText finds without a block.
func declaredImage(block map[string]any, enclosing imageBlock) imageBlock {
	mediaType := declaredMediaType(block)
	isImage := strings.HasPrefix(mediaType, imageMIMEPrefix)
	kind, isText := block["type"].(string)
	kind = strings.ToLower(kind)
	switch {
	case strings.Contains(kind, "image"):
		if !isImage {
			mediaType = ""
			if strings.HasPrefix(kind, imageMIMEPrefix) {
				mediaType = kind
			}
		}
		return imageBlock{mediaType: mediaType, declared: true}
	case mediaType != "":
		return imageBlock{mediaType: mediaType, declared: isImage}
	case !isText || kind == "" || kind == imageBase64Field:
		return enclosing
	default:
		return imageBlock{}
	}
}

func declaredMediaType(block map[string]any) string {
	for _, key := range []string{"media_type", "mediaType", "mime_type", "mimeType"} {
		if mime, ok := block[key].(string); ok && mime != "" {
			return strings.ToLower(strings.TrimSpace(mime))
		}
	}
	return ""
}

func isImageBytesField(key string) bool {
	return key == imageDataField || key == imageBlobField || key == imageBase64Field
}

// isToolInputField names the fields of a stored event that hold tool input, not tool output.
func isToolInputField(key string) bool {
	return key == "tool_input" || key == "raw_input" || key == "rawInput"
}

func (w toolImageWalk) omitText(text string, nested int) (string, bool) {
	if !mayHoldToolImage(text) {
		return text, false
	}
	if size := encodedImageLength(text); size > 0 {
		w.report("", text[:size])
		rest, _ := w.omitDataURIs(text[size:])
		return rest, true
	}
	trimmed := strings.TrimSpace(text)
	if nested > 0 && (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) {
		if next, changed, ok := w.omitDocument([]byte(trimmed), nested-1); ok {
			if !changed {
				return text, false
			}
			return string(next), true
		}
	}
	return w.omitDataURIs(text)
}

// omitDataURIs keeps the media type of each data URI and drops the base64 text after it.
func (w toolImageWalk) omitDataURIs(text string) (string, bool) {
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
			if size > 0 {
				mediaType, _, _ := strings.Cut(strings.ToLower(header[len("data:"):]), ";")
				w.report(mediaType, rest[end:end+size])
			}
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
// have one length. A shorter last line counts only when it has padding: without padding it looks
// like a status word, so it stays.
func wrappedBase64Length(text string) int {
	first := base64Length(text)
	end := first
	for end > 0 && text[end-1] != '=' {
		start := len(text) - len(strings.TrimLeft(text[end:], "\r\n"))
		next := start + base64Length(text[start:])
		if start == end || next == start || next < len(text) && text[next] != '\r' && text[next] != '\n' {
			break
		}
		if size := next - start; size > first || size < first && text[next-1] != '=' {
			break
		}
		end = next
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
