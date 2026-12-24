package swarm

import (
	"strconv"
	"unicode/utf8"
)

// textChunk returns the part of the text at the cursor whose encoded JSON is at most limit bytes.
// The cursor is a byte offset. The last chunk has no next cursor.
func textChunk(text, cursor string, limit int) (chunk, next string, err error) {
	start := 0
	if cursor != "" {
		start, err = strconv.Atoi(cursor)
		if err != nil || start <= 0 || start >= len(text) || strconv.Itoa(start) != cursor ||
			!utf8.RuneStart(text[start]) {
			return "", "", wrongPartCursor()
		}
	}
	chunk = encodedPrefix(text[start:], limit)
	if end := start + len(chunk); end < len(text) {
		next = strconv.Itoa(end)
	}
	return chunk, next, nil
}

// encodedPrefix returns the start of the text whose encoded JSON is at most limit bytes. It does not cut a
// character, and it has at least one.
func encodedPrefix(text string, limit int) string {
	size := len(`""`)
	for i, r := range text {
		size += encodedRuneSize(r)
		if size > limit && i > 0 {
			return text[:i]
		}
	}
	return text
}

// encodedRuneSize is the largest JSON size of a character with HTML escaping.
func encodedRuneSize(r rune) int {
	switch {
	case r == '"' || r == '\\' || r == '\n' || r == '\r' || r == '\t':
		return len(`\n`)
	case r < ' ' || r == '<' || r == '>' || r == '&' || r == '\u2028' || r == '\u2029' || r == utf8.RuneError:
		return len(`\u0000`)
	default:
		return utf8.RuneLen(r)
	}
}

func wrongPartCursor() error {
	return invalid(fieldCursor, "use the next value of the answer before")
}
