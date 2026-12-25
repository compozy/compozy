package daemon

import (
	"cmp"
	"encoding/base64"
	"fmt"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/loop/execution"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	nativePageEncodingBase64 = "base64"
	nativePageEncodingText   = "text"
)

// nativeToolArtifactTextPage is a tool-artifact page that has text in place of base64 data.
type nativeToolArtifactTextPage struct {
	Artifact   toolspkg.ArtifactRef `json:"artifact"`
	Offset     int64                `json:"offset"`
	Bytes      int64                `json:"bytes"`
	TotalBytes int64                `json:"total_bytes"`
	Text       string               `json:"text"`
	NextOffset int64                `json:"next_offset"`
	EOF        bool                 `json:"eof"`
}

// nativeLoopExecutionTextPage is a Loop execution result page that has text in place of base64 data.
type nativeLoopExecutionTextPage struct {
	Text       string `json:"text"`
	Offset     int64  `json:"offset"`
	NextOffset int64  `json:"next_offset"`
	EOF        bool   `json:"eof"`
	TotalBytes int64  `json:"total_bytes"`
}

// nativeTextPageRequested reports if the caller asked for text. An absent encoding keeps base64.
func nativeTextPageRequested(id toolspkg.ToolID, encoding string) (bool, error) {
	switch encoding {
	case "", nativePageEncodingBase64:
		return false, nil
	case nativePageEncodingText:
		return true, nil
	default:
		return false, nativeCommandInvalidInputError(id, fmt.Sprintf(
			"encoding must be %q or %q", nativePageEncodingText, nativePageEncodingBase64,
		))
	}
}

// nativeTextPageLimit returns the byte limit of a text page. The page has space for one UTF-8 character,
// so each read makes progress.
func nativeTextPageLimit(limit int64, defaultLimit int64) int64 {
	return max(cmp.Or(limit, defaultLimit), utf8.UTFMax)
}

func nativeToolArtifactTextResult(
	id toolspkg.ToolID, page toolspkg.ToolArtifactPage, limit int64,
) (toolspkg.ToolResult, error) {
	text, err := nativePageText(id, page.DataBase64, page.Offset, limit)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	size := int64(len(text))
	next := page.Offset + size
	return structuredResult(nativeToolArtifactTextPage{
		Artifact:   page.Artifact,
		Offset:     page.Offset,
		Bytes:      size,
		TotalBytes: page.TotalBytes,
		Text:       text,
		NextOffset: next,
		EOF:        next == page.TotalBytes,
	}, nativeToolArtifactPreview(size, page.TotalBytes))
}

func nativeLoopExecutionTextResult(
	id toolspkg.ToolID, page execution.ResultPage, limit int64,
) (toolspkg.ToolResult, error) {
	text, err := nativePageText(id, page.DataBase64, page.Offset, limit)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	next := page.Offset + int64(len(text))
	return structuredResult(nativeLoopExecutionTextPage{
		Text:       text,
		Offset:     page.Offset,
		NextOffset: next,
		EOF:        next == page.TotalBytes,
		TotalBytes: page.TotalBytes,
	}, nativeLoopExecutionResultPreview(page.Offset, next, page.TotalBytes))
}

// nativePageText returns the longest start of a byte page that is complete UTF-8 text.
// The JSON form of the text is not larger than the base64 form of a full page. Thus, a text page
// stays in each result limit that a base64 page of the same byte limit obeys.
func nativePageText(id toolspkg.ToolID, dataBase64 string, offset int64, limit int64) (string, error) {
	data, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		return "", fmt.Errorf("daemon: decode result page: %w", err)
	}
	budget := base64.StdEncoding.EncodedLen(int(limit))
	end, encoded := 0, 0
	for end < len(data) {
		char, size := utf8.DecodeRune(data[end:])
		if char == utf8.RuneError && size == 1 {
			break
		}
		encoded += jsonCharacterBytes(char, size)
		if encoded > budget {
			break
		}
		end += size
	}
	if end == 0 && len(data) > 0 {
		return "", nativeCommandInvalidInputError(id, fmt.Sprintf(
			"no UTF-8 text starts at offset %d: continue from the next_offset of a text page, or use encoding %q",
			offset, nativePageEncodingBase64,
		))
	}
	return string(data[:end]), nil
}

// jsonCharacterBytes returns the size of one character in a string that encoding/json writes.
func jsonCharacterBytes(char rune, size int) int {
	switch char {
	case '"', '\\', '\b', '\f', '\n', '\r', '\t':
		return 2
	case '<', '>', '&', '\u2028', '\u2029':
		return 6
	}
	if char < ' ' {
		return 6
	}
	return size
}
