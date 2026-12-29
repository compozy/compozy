package transcript

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image/gif"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/attachments"
)

// DecodeDeclaredToolImage identifies binary fields in provider output for the display redactor.
// It requires a matching image header, positive dimensions and the end of the file.
func DecodeDeclaredToolImage(path []string, block map[string]any, key, encoded string) []byte {
	if !isImageBytesField(key) || slices.ContainsFunc(path, isToolInputField) {
		return nil
	}
	mediaType := toolImageFieldType(path, block, key)
	if !strings.HasPrefix(mediaType, imageMIMEPrefix) {
		return nil
	}
	encoding := base64.StdEncoding
	if strings.ContainsAny(encoded, "-_") {
		encoding = base64.URLEncoding
	}
	if !strings.Contains(encoded, "=") {
		encoding = encoding.WithPadding(base64.NoPadding)
	}
	data, err := encoding.Strict().DecodeString(encoded)
	if err != nil || !validToolImageFile(data, mediaType) {
		return nil
	}
	return data
}

func toolImageFieldType(path []string, block map[string]any, key string) string {
	var parent string
	if len(path) > 0 {
		parent = path[len(path)-1]
	}
	kind := nestedString(block, "type")
	switch key {
	case imageDataField:
		// ACP and MCP use image blocks. Claude and Gemini use nested fields.
		if kind == attachments.KindImage || (parent == "source" && kind == imageBase64Field) || parent == "inlineData" {
			return declaredMediaType(block)
		}
	case imageBase64Field:
		if parent == attachments.KindFile {
			return kind
		}
	case imageBlobField:
		if parent == "resource" {
			return declaredMediaType(block)
		}
	}
	return ""
}

func validToolImageFile(data []byte, mediaType string) bool {
	if mediaType == "image/gif" {
		cfg, err := gif.DecodeConfig(bytes.NewReader(data))
		return err == nil && cfg.Width > 0 && cfg.Height > 0 && data[len(data)-1] == 0x3b
	}
	detected, kind, width, height, err := attachments.SniffMIME(data, "")
	if err != nil || kind != attachments.KindImage || detected != mediaType || width <= 0 || height <= 0 {
		return false
	}
	switch mediaType {
	case attachments.MIMEImagePNG:
		return bytes.HasSuffix(data, []byte("\x00\x00\x00\x00IEND\xaeB\x60\x82"))
	case attachments.MIMEImageJPEG:
		return bytes.HasSuffix(data, []byte{0xff, 0xd9})
	case attachments.MIMEImageWebP:
		return len(data) >= 12 && uint64(binary.LittleEndian.Uint32(data[4:8])) == uint64(len(data)-8)
	default:
		return false
	}
}
