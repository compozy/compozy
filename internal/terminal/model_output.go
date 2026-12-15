package terminal

import (
	"bytes"
	"strings"

	"github.com/compozy/compozy/internal/redact"
)

// Retained output is already immutable text. Both the one-byte and UTF-8
// forms of a C1 introducer contain the same trailing byte. Any candidate
// still goes through the rune-aware control parser and exact redaction.
func modelFacingText(text string) string {
	if !strings.Contains(text, "\x1b]") && !strings.Contains(text, "\x1bP") &&
		strings.IndexByte(text, 0x9d) < 0 && strings.IndexByte(text, 0x90) < 0 &&
		!redact.ContainsRegisteredSecret(text) {
		return text
	}
	return string(modelFacingOutput([]byte(text)))
}

func modelFacingOutput(input []byte) []byte {
	output := make([]byte, 0, len(input))
	for offset := 0; offset < len(input); {
		start, kind, prefix := controlStart(input[offset:])
		if start < 0 {
			output = append(output, input[offset:]...)
			break
		}
		output = append(output, input[offset:offset+start]...)
		offset += start
		end, terminator := controlEnd(input[offset+prefix:], kind)
		if end < 0 {
			if kind == 'o' && !blockedModelOSC(input[offset+prefix:]) {
				output = append(output, input[offset:]...)
			}
			break
		}
		wholeEnd := offset + prefix + end + terminator
		if kind == 'o' && !blockedModelOSC(input[offset+prefix:wholeEnd]) {
			output = append(output, input[offset:wholeEnd]...)
		}
		offset = wholeEnd
	}
	return redact.ExactBytes(output)
}

func blockedModelOSC(content []byte) bool {
	command, _, _ := bytes.Cut(content, []byte{';'})
	return bytes.Equal(command, []byte("7")) || bytes.Equal(command, []byte("8"))
}
