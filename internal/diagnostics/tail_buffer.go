package diagnostics

import (
	"bytes"
	"sync"
)

// TailBuffer keeps only the last bytes written to it. It bounds the output that a child process
// leaves for an error message.
type TailBuffer struct {
	mu      sync.Mutex
	buf     []byte
	limit   int
	partial bool
}

// NewTailBuffer returns a buffer that keeps the last limit bytes.
func NewTailBuffer(limit int) *TailBuffer {
	return &TailBuffer{limit: limit}
}

// Write keeps the end of the stream and never fails.
func (b *TailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if overflow := len(b.buf) - b.limit; overflow > 0 {
		b.partial = b.buf[overflow-1] != '\n'
		b.buf = append(b.buf[:0], b.buf[overflow:]...)
	}
	return len(p), nil
}

// String returns the kept tail. When the cut landed mid-line, the first line
// may start mid-credential, too short for redaction to recognize, so only
// whole lines are returned.
func (b *TailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.partial {
		return string(b.buf)
	}
	_, rest, found := bytes.Cut(b.buf, []byte{'\n'})
	if !found {
		return ""
	}
	return string(rest)
}
