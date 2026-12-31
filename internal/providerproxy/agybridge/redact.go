package agybridge

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

var redactedPlaceholder = []byte(redactedString)

// jsonUnicodeEscapeLen is the length of a JSON escape such as \u0026.
const jsonUnicodeEscapeLen = 6

type secretMatch int

const (
	secretMatchNone secretMatch = iota
	// secretMatchPartial means that the data ends before the match can be decided.
	secretMatchPartial
	secretMatchFull
)

// streamRedactedResponseBody streams src to w and replaces each occurrence of secret, also when it crosses a
// read boundary or uses JSON escapes. It holds only the bytes that can still become a match, so an SSE event
// is sent at once. It returns an error only when the read of src fails before EOF.
func streamRedactedResponseBody(w http.ResponseWriter, src io.Reader, secret string) error {
	secretBytes := []byte(secret)
	buf := make([]byte, streamCopyBufferSize)
	var pending []byte

	for {
		n, readErr := src.Read(buf)
		final := errors.Is(readErr, io.EOF)
		if n > 0 || final {
			var out []byte
			out, pending = redactSecret(append(pending, buf[:n]...), secretBytes, final)
			if !writeAndFlush(w, out) {
				return nil
			}
		}
		if final {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

// writeAndFlush reports false when the client is gone.
func writeAndFlush(w http.ResponseWriter, data []byte) bool {
	if len(data) == 0 {
		return true
	}
	if _, err := w.Write(data); err != nil {
		return false
	}
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	return true
}

// redactSecret returns the data that is safe to send and the tail that needs more data. With final set, no
// more data follows, and the tail is empty.
func redactSecret(data, secret []byte, final bool) (out, held []byte) {
	if len(secret) == 0 {
		return data, nil
	}
	out = make([]byte, 0, len(data))
	for pos := 0; pos < len(data); {
		if data[pos] != secret[0] && data[pos] != '\\' {
			out = append(out, data[pos])
			pos++
			continue
		}
		size, match := matchSecret(data[pos:], secret)
		switch {
		case match == secretMatchFull:
			out = append(out, redactedPlaceholder...)
			pos += size
		case match == secretMatchPartial && !final:
			return out, bytes.Clone(data[pos:])
		default:
			plain, undecided := unmatchedLen(data[pos:], secret)
			if undecided && !final {
				return out, bytes.Clone(data[pos:])
			}
			out = append(out, data[pos:pos+plain]...)
			pos += plain
		}
	}
	return out, nil
}

// unmatchedLen returns how many bytes to copy when no match starts at data. It copies a JSON escape as one
// unit, so a replacement never splits an escaped backslash. Plain text after a backslash can still be the
// secret, and then only the backslash is copied.
func unmatchedLen(data, secret []byte) (size int, undecided bool) {
	if data[0] != '\\' || len(data) == 1 {
		return 1, false
	}
	rest := data[1:]
	if bytes.HasPrefix(rest, secret) {
		return 1, false
	}
	return 2, bytes.HasPrefix(secret, rest)
}

// matchSecret compares the start of data with secret, first as plain bytes and then with JSON escapes.
func matchSecret(data, secret []byte) (int, secretMatch) {
	if bytes.HasPrefix(data, secret) {
		return len(secret), secretMatchFull
	}
	size, match := matchEscapedSecret(data, secret)
	if match == secretMatchNone && bytes.HasPrefix(secret, data) {
		return 0, secretMatchPartial
	}
	return size, match
}

func matchEscapedSecret(data, secret []byte) (int, secretMatch) {
	pos := 0
	for len(secret) > 0 {
		char, width := utf8.DecodeRune(secret)
		size, match := matchJSONChar(data[pos:], secret[:width], char)
		if match != secretMatchFull {
			return 0, match
		}
		pos += size
		secret = secret[width:]
	}
	return pos, secretMatchFull
}

// matchJSONChar matches one character of the secret as JSON text: its own bytes, a short escape or \uXXXX. A
// character above U+FFFF uses two \uXXXX escapes.
func matchJSONChar(data, plain []byte, char rune) (int, secretMatch) {
	if len(data) == 0 {
		return 0, secretMatchPartial
	}
	if data[0] != '\\' {
		if bytes.HasPrefix(data, plain) {
			return len(plain), secretMatchFull
		}
		if bytes.HasPrefix(plain, data) {
			return 0, secretMatchPartial
		}
		return 0, secretMatchNone
	}
	if len(data) == 1 {
		return 0, secretMatchPartial
	}
	if data[1] != 'u' {
		if rune(data[1]) == char && (char == '"' || char == '\\' || char == '/') {
			return 2, secretMatchFull
		}
		return 0, secretMatchNone
	}
	pos := 0
	for _, unit := range utf16.AppendRune(nil, char) {
		size, match := matchUnicodeEscape(data[pos:], unit)
		if match != secretMatchFull {
			return 0, match
		}
		pos += size
	}
	return pos, secretMatchFull
}

// matchUnicodeEscape matches one \uXXXX escape with the UTF-16 unit want.
func matchUnicodeEscape(data []byte, want uint16) (int, secretMatch) {
	head := data[:min(len(data), jsonUnicodeEscapeLen)]
	for i, b := range head {
		if i == 0 && b != '\\' || i == 1 && b != 'u' || i > 1 && !isHexDigit(b) {
			return 0, secretMatchNone
		}
	}
	if len(head) < jsonUnicodeEscapeLen {
		return 0, secretMatchPartial
	}
	value, err := strconv.ParseUint(string(head[2:]), 16, 16)
	if err != nil || value != uint64(want) {
		return 0, secretMatchNone
	}
	return jsonUnicodeEscapeLen, secretMatchFull
}

func isHexDigit(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F'
}
