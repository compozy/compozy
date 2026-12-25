package transcript

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"mime"
	"net/http"
	"slices"
	"strings"
)

// toolImagesField is the field of a tool output that holds the references to its images.
const toolImagesField = `"tool_images":`

// ToolImageRef names one image of a tool output. It takes the place of the bytes in a page.
type ToolImageRef struct {
	MIME string `json:"mime"`
	// Digest is the hexadecimal SHA-256 of the image bytes.
	Digest string `json:"digest"`
	Bytes  int    `json:"bytes"`
}

// ToolImage is one image of a tool output with its bytes.
type ToolImage struct {
	ToolImageRef
	Data []byte
}

// ReferenceToolImages returns the entries of OmitToolImages with one more field in the output of
// each tool call that has images: tool_images lists one reference for each different image. The
// input stays unchanged.
func ReferenceToolImages(entries []Entry) []Entry {
	return mapEntryParts(entries, referencePartImages)
}

// ToolPartIndex finds a tool call among the parts of a message. It returns -1 when there is none.
func ToolPartIndex(parts []UIMessagePart, toolCallID string) int {
	return slices.IndexFunc(parts, func(part UIMessagePart) bool {
		return part.ToolCallID != "" && part.ToolCallID == toolCallID
	})
}

// ToolPartImage returns the image of a tool call that the digest of a reference names.
func ToolPartImage(part UIMessagePart, digest string) (ToolImage, bool) {
	images := partImages{}
	images.collect(part)
	index := slices.IndexFunc(images, func(image ToolImage) bool { return image.Digest == digest })
	if index < 0 {
		return ToolImage{}, false
	}
	return images[index], true
}

func referencePartImages(part UIMessagePart) (UIMessagePart, bool) {
	// Only a tool call has an address for its images.
	if part.ToolCallID == "" || len(part.Output) == 0 {
		return toolImageWalk{}.omitPart(part)
	}
	images := partImages{}
	next, changed := images.collect(part)
	if len(images) == 0 {
		return next, changed
	}
	output, ok := images.referencedOutput(next.Output)
	if !ok {
		// An output without a place for the references keeps its bytes, so no image is lost.
		return part, false
	}
	next.Output = output
	return next, true
}

// partImages holds the different images of one tool call in the order of its output.
type partImages []ToolImage

// collect returns the part without its image bytes.
func (p *partImages) collect(part UIMessagePart) (UIMessagePart, bool) {
	return toolImageWalk{found: p.add}.omitPart(part)
}

// add skips a copy, because a provider can repeat one image as a block and as JSON text.
func (p *partImages) add(mediaType, encoded string) {
	image, ok := decodeToolImage(mediaType, encoded)
	if ok && !slices.ContainsFunc(*p, func(known ToolImage) bool { return known.Digest == image.Digest }) {
		*p = append(*p, image)
	}
}

func (p *partImages) referencedOutput(output json.RawMessage) (json.RawMessage, bool) {
	fields, ok := bytes.CutSuffix(bytes.TrimSpace(output), []byte("}"))
	if !ok || !bytes.HasPrefix(fields, []byte("{")) {
		return nil, false
	}
	refs := make([]ToolImageRef, 0, len(*p))
	for i := range *p {
		refs = append(refs, (*p)[i].ToolImageRef)
	}
	encoded, err := json.Marshal(refs)
	if err != nil {
		return nil, false
	}
	separator := ","
	if len(bytes.TrimSpace(fields)) == 1 {
		separator = ""
	}
	return slices.Concat(fields, []byte(separator+toolImagesField), encoded, []byte("}")), true
}

// decodeToolImage accepts the standard and the URL alphabet, line breaks, and missing padding.
func decodeToolImage(declared, encoded string) (ToolImage, bool) {
	encoding := base64.RawStdEncoding
	if strings.ContainsAny(encoded, "-_") {
		encoding = base64.RawURLEncoding
	}
	// A damaged text still gives the bytes before the fault. The client tells what it cannot draw.
	data, err := encoding.DecodeString(strings.TrimRight(encoded, "=\r\n"))
	if err != nil && len(data) == 0 {
		return ToolImage{}, false
	}
	digest := sha256.Sum256(data)
	return ToolImage{
		ToolImageRef: ToolImageRef{
			MIME:   toolImageType(declared, data),
			Digest: hex.EncodeToString(digest[:]),
			Bytes:  len(data),
		},
		Data: data,
	}, true
}

// toolImageType trusts the bytes first, because a provider can declare a wrong type.
func toolImageType(declared string, data []byte) string {
	if found := http.DetectContentType(data); strings.HasPrefix(found, imageMIMEPrefix) {
		return found
	}
	if mediaType, _, err := mime.ParseMediaType(declared); err == nil &&
		strings.HasPrefix(mediaType, imageMIMEPrefix) {
		return mediaType
	}
	return "application/octet-stream"
}
