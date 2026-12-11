package terminal

import (
	"regexp"
	"strings"
	"testing"
)

// Exercise readers of the retained buffer, including rendering and the
// model-facing output policy. Reuse the same bytes across both revisions.
func BenchmarkRuntimeTerminalReaders(b *testing.B) {
	const capacity = 1 << 20
	const line = "\x1b[32mbuild complete\x1b[0m\r\n"
	const finish = "ready-8765"
	text := strings.Repeat(line, capacity/len(line)+1)[:capacity-len(finish)] + finish
	ring := NewRing(capacity)
	ring.Append([]byte(text))
	s := &session{ring: ring}
	b.Run("WaitMatch", func(b *testing.B) {
		expr := regexp.MustCompile("ready-[0-9]+$")
		b.ReportAllocs()
		b.SetBytes(capacity)
		for b.Loop() {
			if !newMatchScanner(expr).matches(ring) {
				b.Fatal("wait missed the final line")
			}
		}
	})
	b.Run("Tail", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(capacity)
		for b.Loop() {
			read, err := s.readTail(ReadOptions{MaxBytes: 16384})
			if err != nil || !read.Truncated || read.Seq != capacity || read.Content != text[capacity-16384:] ||
				len(read.Segments) != 1 || read.Segments[0].Text != text {
				b.Fatalf("incorrect retained tail, error = %v", err)
			}
		}
	})
}
