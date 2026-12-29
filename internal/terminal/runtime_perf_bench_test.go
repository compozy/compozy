package terminal

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

// Match the 8 KiB writes in BenchmarkRingAppendRetention with prefixes that
// require scanning complete terminal controls or multibyte runes during eviction.
func BenchmarkRuntimeTerminalAppendRetention(b *testing.B) {
	const capacity = 1 << 20
	const chunkBytes = 8192
	const lineBytes = 64
	for _, tc := range []struct{ name, line string }{
		{"SGR", "\x1b[32mPASS\x1b[0m tests/runtime/terminal.test.ts (12 tests) 123 ms\r\n"},
		// The bug emoji contains 0x90 and 0x9b, and the closing quote contains 0x9d.
		{"UTF8", "🐛 DEBUG “terminal” output from worker build-7 in 123 ms\r\n"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			if len(tc.line) != lineBytes {
				b.Fatalf("line length = %d bytes, want %d", len(tc.line), lineBytes)
			}
			chunk := bytes.Repeat([]byte(tc.line), chunkBytes/lineBytes)
			ring := NewRing(capacity)
			for range capacity / chunkBytes {
				ring.Append(chunk)
			}
			// The first eviction trims through the next newline, leaving one
			// line of slack. Each subsequent append evicts exactly one chunk.
			ring.Append(chunk)
			b.ReportAllocs()
			b.SetBytes(chunkBytes)
			for b.Loop() {
				ring.Append(chunk)
			}
			data, seq := ring.Snapshot()
			if want := capacity + (uint64(b.N)+1)*chunkBytes; seq != want {
				b.Fatalf("sequence = %d, want %d", seq, want)
			}
			if !bytes.Equal(data, bytes.Repeat([]byte(tc.line), capacity/lineBytes-1)) {
				b.Fatalf("incorrect retained output (%d bytes)", len(data))
			}
		})
	}
}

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

// Exercise the production tracker under sustained output and frequent TUI transitions.
func BenchmarkRuntimeTerminalScreenModes(b *testing.B) {
	for _, test := range []struct{ name, input string }{
		{"Echo", "x"},
		{"Build", strings.Repeat("ok  internal/terminal\r\n", 512)},
		{"TUI", "\x1b[?1049;1003;1006;2004h\x1b[Hscreen\x1b[?1003;1006l"},
	} {
		b.Run(test.name, func(b *testing.B) {
			ring := NewRing(1 << 20)
			input := []byte(test.input)
			b.ReportAllocs()
			b.SetBytes(int64(len(input)))
			for b.Loop() {
				ring.SetModePreamble(input)
				ring.Append(input)
			}
		})
	}
}

// Exercise a command that prints far more than the capture limit.
func BenchmarkRuntimeTerminalExecCapture(b *testing.B) {
	item := &session{captureOutput: true}
	item.appendCaptureLocked(make([]byte, execCaptureLimit+1))
	chunk := bytes.Repeat([]byte("x"), outputCoalesceBytes)
	b.ReportAllocs()
	b.SetBytes(int64(len(chunk)))
	for b.Loop() {
		item.appendCaptureLocked(chunk)
	}
}

// Measure the transition to bounded output, including a final large write.
func BenchmarkRuntimeTerminalCaptureOverflow(b *testing.B) {
	initial := bytes.Repeat([]byte("a"), execCaptureLimit-1)
	chunk := bytes.Repeat([]byte("b"), outputCoalesceBytes)
	b.ReportAllocs()
	for b.Loop() {
		item := &session{}
		item.appendCaptureLocked(initial)
		item.appendCaptureLocked(chunk)
		if !item.captureTruncated || len(item.capture) != execCaptureLimit ||
			item.captureBytes != int64(len(initial)+len(chunk)) {
			b.Fatal("incorrect capture at first overflow")
		}
	}
}
