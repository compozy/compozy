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
	b.Run("Lines", func(b *testing.B) {
		options := ReadOptions{FromLine: 100, ToLine: 110}
		want := strings.TrimSuffix(strings.Repeat(line, 10), "\n")
		b.ReportAllocs()
		b.SetBytes(capacity)
		for b.Loop() {
			read, err := s.readLines(b.Context(), options)
			if err != nil || read.Truncated || read.Seq != capacity || read.Content != want || !read.Untrusted {
				b.Fatalf("incorrect line range, error = %v", err)
			}
		}
	})
	b.Run("MalformedTail", func(b *testing.B) {
		const suffix = "error \uFFFD"
		input := []OutputSegment{{
			Kind: OutputSegmentBytes, Text: strings.Repeat("x", MaximumOutputTailBytes) + "\xff" + suffix,
		}}
		b.ReportAllocs()
		b.SetBytes(MaximumOutputTailBytes)
		for b.Loop() {
			tail := BoundedOutputTail(input)
			if len(tail) != 1 || tail[0].Text != suffix {
				b.Fatal("incorrect suffix after a malformed byte")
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
