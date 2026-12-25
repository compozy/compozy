package cdp

import (
	"bufio"
	"bytes"
	"errors"
	"unicode/utf8"
)

// readFrame reads one message and reports whether it is a shorter copy. All tabs of a browser profile share the
// pipe, so one message above the limit must not end them. Its copy has no command result, and each long text
// loses its end.
func readFrame(reader *bufio.Reader, limit int) ([]byte, bool, error) {
	var frame []byte
	var short *frameCutter
	for {
		part, err := reader.ReadSlice(0)
		if err == nil {
			part = part[:len(part)-1]
		}
		if short == nil && len(part) > limit-len(frame) {
			// Chromium accepts addresses of up to 2 MiB. A guard must receive them complete.
			short = &frameCutter{limit: limit, text: max(limit/16, 256)}
			if !short.write(frame) {
				return nil, false, ErrFrameTooLarge
			}
			frame = nil
		}
		if short == nil {
			frame = append(frame, part...)
		} else if !short.write(part) {
			return nil, false, ErrFrameTooLarge
		}
		if err == nil {
			if short != nil {
				return short.out, true, nil
			}
			return frame, false, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, false, err
		}
	}
}

// frameCutter copies a JSON message and keeps it valid.
type frameCutter struct {
	out         []byte
	limit, text int
	depth       int
	dropping    bool

	quoted, escaped bool
	hex             int // The hexadecimal digits that remain of a \u escape.
	copied          int // The bytes of the current text that are in out.
	full            bool
}

func (f *frameCutter) write(data []byte) bool {
	for _, b := range data {
		if f.quoted {
			f.writeText(b)
		} else {
			f.writeToken(b)
		}
	}
	return len(f.out) <= f.limit
}

func (f *frameCutter) writeToken(b byte) {
	switch b {
	case '"':
		f.quoted, f.copied, f.full = true, 0, false
	case '{', '[':
		f.depth++
	case '}', ']':
		f.depth--
		if f.depth == 0 {
			f.dropping = false
		}
	case ',':
		if f.depth == 1 {
			f.dropping = false
		}
	case ':':
		if f.depth == 1 && bytes.HasSuffix(f.out, []byte(`"result"`)) {
			f.out = append(f.out, ":null"...)
			f.dropping = true
			return
		}
	}
	if !f.dropping {
		f.out = append(f.out, b)
	}
}

func (f *frameCutter) writeText(b byte) {
	// An escape or a character of many bytes stays complete or goes away.
	if f.hex == 0 && !f.escaped && utf8.RuneStart(b) {
		if b == '"' {
			f.quoted = false
			if !f.dropping {
				f.out = append(f.out, b)
			}
			return
		}
		f.full = f.copied >= f.text
	}
	switch {
	case f.hex > 0:
		f.hex--
	case f.escaped:
		f.escaped = false
		if b == 'u' {
			f.hex = 4
		}
	case b == '\\':
		f.escaped = true
	}
	if !f.dropping && !f.full {
		f.out = append(f.out, b)
		f.copied++
	}
}
