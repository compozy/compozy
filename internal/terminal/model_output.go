package terminal

import (
	"bytes"
	"strings"
	"unicode"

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
	return filterOutputControls(input, false)
}

func filterOutputControls(input []byte, stripAllOSC bool) []byte {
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
			if !stripAllOSC && kind == 'o' && !blockedModelOSC(input[offset+prefix:]) {
				output = append(output, input[offset:]...)
			}
			break
		}
		wholeEnd := offset + prefix + end + terminator
		if !stripAllOSC && kind == 'o' && !blockedModelOSC(input[offset+prefix:wholeEnd]) {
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

// JournalOutputFilter strips OSC and DCS before the journal trims the retained
// suffix. An unfinished control keeps only its parser state across writes.
type JournalOutputFilter struct {
	parser oscParser
}

func (f *JournalOutputFilter) Filter(input []byte) []byte {
	f.parser.stripAll = true
	plain, _ := f.parser.filter(input, "", nil, false, false)
	return plain
}

func stripCSI(input []byte) []byte {
	out := make([]byte, 0, len(input))
	for i := 0; i < len(input); {
		step := 0
		if input[i] == 0x1b && i+1 < len(input) && input[i+1] == '[' {
			step = 2
		} else if input[i] == 0xc2 && i+1 < len(input) && input[i+1] == 0x9b {
			step = 2
		}
		if step > 0 {
			j := i + step
			for j < len(input) && input[j] >= 0x30 && input[j] <= 0x3f {
				j++
			}
			for j < len(input) && input[j] >= 0x20 && input[j] <= 0x2f {
				j++
			}
			if j < len(input) && input[j] >= 0x40 && input[j] <= 0x7e {
				i = j + 1
				continue
			}
		}
		out = append(out, input[i])
		i++
	}
	return out
}

// JournalOutputText returns plain, untrusted text for an explicit preview. Never
// project a private marker, its length, or adjacent bytes into a session quote.
func JournalOutputText(segments []OutputSegment) string {
	for _, segment := range segments {
		if segment.Kind != OutputSegmentBytes {
			return ""
		}
	}
	raw := RenderOutputSegments(segments)
	plain := string(stripCSI(filterOutputControls([]byte(raw), true)))
	plain = strings.ReplaceAll(plain, "\r\n", "\n")
	plain = strings.Map(func(r rune) rune {
		switch {
		case r == '\r':
			return '\n'
		case r != '\n' && r != '\t' && unicode.Is(unicode.C, r):
			return -1
		default:
			return r
		}
	}, plain)
	clean := redact.String(string(redact.ExactBytes([]byte(plain))))
	return validOutputTailSuffix(clean, MaximumOutputTailBytes)
}
