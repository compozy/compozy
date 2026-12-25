package terminal

// Suite: terminal replay ring.
// Invariant: bounded retention preserves absolute byte positions and never replays an escape suffix as plain text.
// Boundary IN: filtered terminal output. Boundary OUT: attachment replay payloads.

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	terminalvt "github.com/compozy/compozy/internal/terminal/vt"
)

func TestRingReplayContract(t *testing.T) {
	t.Parallel()

	t.Run("Should trim only at an escape-safe boundary [UT-011]", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(12)
		ring.Append([]byte("old line\n\x1b[31mred\x1b[0m"))
		got, _ := ring.Snapshot()
		if len(got) > 12 {
			t.Fatalf("ring bytes = %d, want <= 12", len(got))
		}
		if len(got) > 0 && got[0] != 0x1b && !bytes.HasPrefix(got, []byte("red")) {
			t.Fatalf("ring head = %q, want ESC or text after a complete escape", got)
		}

		for _, payload := range []string{
			"\x1b]9;foo\nbar\x07ok", "\x1bPfoo\nbar\x1b\\ok",
			"\x1b[31mok", "\x9b31mok", "\u009b31mok",
			"\u009d9;foo\nbar\u009cok", "\x9d9;foo\nbar\x9cok",
			"\u0090foo\a\nbar\u009cok", "\x90foo\nbar\x1b\\ok",
			"\x1b]9;✜\nbar\u009cok", "\u009d9;foo\nbar\aok",
		} {
			ring := NewRing(len(payload))
			ring.Append([]byte("x" + payload))
			got, _ := ring.Snapshot()
			if string(got) != payload {
				t.Fatalf("trim split a control sequence: got %q, want %q", got, payload)
			}
			// A cut inside the introducer or body must skip to the real terminator.
			for cut := 1; cut < len(payload)-2; cut++ {
				short := NewRing(len(payload) - cut)
				short.Append([]byte(payload))
				suffix, _ := short.Snapshot()
				if string(suffix) != "ok" {
					t.Fatalf("cut %d of %q retained %q, want only ok", cut, payload, suffix)
				}
			}
		}
		for _, text := range []string{"Ý", "А", "Û", "✜", "🔐"} {
			ring := NewRing(len(text) + len("\nok"))
			ring.Append([]byte("x" + text + "\nok"))
			if got, _ := ring.Snapshot(); string(got) != "ok" {
				t.Fatalf("mistook a continuation byte in %q for a control: %q", text, got)
			}
		}

		for _, prefix := range []string{"\x1b]", "\x1bP", "\u009d", "\u0090"} {
			incomplete := NewRing(4)
			incomplete.Append([]byte(prefix + "unterminated"))
			if got, _ := incomplete.Snapshot(); len(got) != 0 {
				t.Fatalf("incomplete control %x retained as %q", prefix, got)
			}
		}
	})

	t.Run("Should preserve exact cuts around split units after colored ASCII output", func(t *testing.T) {
		t.Parallel()
		const prefix = "\x1b[32mPASS\x1b[0m tests/runtime/terminal "
		// Keep the first write below capacity so the cut occurs only after the unit is complete.
		tail := strings.Repeat(" visible output", 8)
		for _, unit := range []string{
			"🐛", "”", "\x1b7", "\x1b[38;5;2m", "\x9b31m", "\u009b31m",
			"\x1b]9;a\nb\a", "\x90a\nb\x1b\\", "\u009da\nb\u009c",
		} {
			input := prefix + unit + tail
			end := len(prefix) + len(unit)
			for cut := len(prefix) - 1; cut <= end+1; cut++ {
				ring := NewRing(len(input) - cut)
				ring.Append([]byte(input[:cut]))
				ring.Append([]byte(input[cut:]))
				want := cut
				if cut > len(prefix) && cut < end {
					want = end
				}
				oldest, next := ring.Bounds()
				replay := ring.ReplayFrom(oldest)
				if oldest != uint64(want) || next != uint64(len(input)) || replay.Truncated ||
					replay.Seq != next || string(replay.Bytes()) != input[want:] {
					t.Fatalf("unit %x cut %d retained %d..%d, want %d..%d, replay = %#v",
						unit, cut, oldest, next, want, len(input), replay)
				}
			}
		}
	})

	t.Run("Should retain visible lines and offsets after orphaned raw C1 bytes", func(t *testing.T) {
		t.Parallel()
		const visible = "visible ✜\nnext line\n"
		const tail = "old line\n" + visible
		for _, raw := range []string{"\x90", "\x9d"} {
			ring := NewRing(len(tail))
			input := strings.Repeat(raw, 512) + tail
			ring.Append([]byte(input))
			got, seq := ring.Snapshot()
			oldest, next := ring.Bounds()
			if string(got) != visible || seq != uint64(len(input)) || next != seq ||
				oldest != seq-uint64(len(visible)) {
				t.Fatalf("raw %x retained %q at %d..%d, snapshot seq %d", raw, got, oldest, next, seq)
			}
			if replay := ring.ReplayFrom(0); !replay.Truncated || string(replay.Bytes()) != resetSequence+visible {
				t.Fatalf("raw %x replay = %#v, want reset and visible lines", raw, replay)
			}
		}

		// BEL terminates the OSC even after a failed search for a DCS terminator.
		ring := NewRing(len("inside\aok"))
		ring.Append([]byte("\x90\x9dinside\aok"))
		if got, _ := ring.Snapshot(); string(got) != "ok" {
			t.Fatalf("orphaned DCS followed by a complete OSC retained %q, want ok", got)
		}
	})

	t.Run("Should keep long terminated raw controls intact across the line search window", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{"\x90", "\x9d"} {
			payload := raw + "inside\n" + strings.Repeat("x", 1<<16) + "\x1b\\ok"
			ring := NewRing(len(payload))
			ring.Append([]byte("x" + payload))
			if got, _ := ring.Snapshot(); string(got) != payload {
				t.Fatalf("raw %x kept %d bytes, want the entire %d-byte payload", raw, len(got), len(payload))
			}
			ring.Append([]byte("!"))
			if got, _ := ring.Snapshot(); string(got) != "ok!" {
				t.Fatalf("raw %x cut inside a terminated control, retained %d bytes", raw, len(got))
			}
		}
	})

	t.Run("Should recognize split terminators after evicting a stray raw C1 byte", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{"\x90", "\x9d"} {
			for _, split := range []struct{ first, last string }{
				{"\x1b", "\\ok"},
				{"\xc2", "\x9cok"},
				{"\xe2\x9c", "\x9cinside\x9cok"}, // Complete ✜ before the actual ST.
			} {
				pending := raw + "inside\npayload" + split.first
				ring := NewRing(len(pending))
				ring.Append([]byte(raw + pending))
				if got, _ := ring.Snapshot(); string(got) != pending {
					t.Fatalf("raw %x lost the pending sequence before %x, retained %q", raw, split.last, got)
				}
				ring.Append([]byte(split.last))
				if got, _ := ring.Snapshot(); string(got) != "ok" {
					t.Fatalf("raw %x split at %x retained %q, want ok", raw, split.first, got)
				}
			}
		}
	})

	t.Run("Should retain exact absolute byte offsets [UT-012]", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(64)
		start, end := ring.Append([]byte("hello"))
		if start != 0 || end != 5 {
			t.Fatalf("Append(hello) = %d..%d, want 0..5", start, end)
		}
		start, end = ring.Append([]byte(" world"))
		if start != 5 || end != 11 {
			t.Fatalf("Append(world) = %d..%d, want 5..11", start, end)
		}
		replay := ring.ReplayFrom(6)
		if got, want := string(replay.Bytes()), "world"; got != want || replay.Seq != 11 || replay.Truncated {
			t.Fatalf("ReplayFrom(6) = %#v %q, want seq 11 world", replay, got)
		}
	})

	t.Run(
		"Should prepend reset and mode state after truncation without mouse tracking [UT-013][UT-014]",
		func(t *testing.T) {
			t.Parallel()
			ring := NewRing(8)
			preamble := []byte("\x1b[?1h\x1b[?2004h\x1b[?1049h")
			ring.SetModePreamble(preamble)
			ring.Append([]byte("discarded\nframe"))
			replay := ring.ReplayFrom(0)
			payload := replay.Bytes()
			if !replay.Truncated || !bytes.HasPrefix(payload, []byte(resetSequence)) {
				t.Fatalf("ReplayFrom(0) = %#v, want reset + mode preamble resync", replay)
			}
			for _, sequence := range [][]byte{[]byte("\x1b[?1h"), []byte("\x1b[?1049h"), []byte("\x1b[?2004h")} {
				if !bytes.Contains(payload, sequence) {
					t.Fatalf("replay = %q, want canonical mode %q", payload, sequence)
				}
			}
			if bytes.Contains(payload, []byte("?1000")) || bytes.Contains(payload, []byte("?1006")) {
				t.Fatalf("replay contains mouse tracking: %q", payload)
			}
		},
	)

	t.Run("Should derive the safe mode preamble from split production output", func(t *testing.T) {
		t.Parallel()
		tracker := newModePreambleTracker()
		tracker.Observe([]byte("\x1b[?1;20"))
		preamble := tracker.Observe([]byte("04h\x1b=\x1b[?1000;1006h\x1b[?25l"))
		for _, sequence := range [][]byte{[]byte("\x1b[?1h"), []byte("\x1b[?2004h"), []byte("\x1b[?25l"), []byte("\x1b=")} {
			if !bytes.Contains(preamble, sequence) {
				t.Fatalf("preamble = %q, want %q", preamble, sequence)
			}
		}
		if bytes.Contains(preamble, []byte("?1000")) || bytes.Contains(preamble, []byte("?1006")) {
			t.Fatalf("preamble contains mouse tracking: %q", preamble)
		}
	})

	t.Run("Should restore mouse modes only on request at the exact screen sequence", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(8)
		appendFrame := func(text string) uint64 {
			ring.SetModePreamble([]byte(text))
			_, seq := ring.Append([]byte(text))
			return seq
		}
		part := appendFrame("\x1b[?100")
		screen := appendFrame("3;1006;1004;1049;2004h\x1b=")
		latest := appendFrame("\x1b[?1003;1006;1049l\x1b>\x1b[6n")
		if got := ring.screenModesAt(part); got != "" {
			t.Fatalf("incomplete frame applied a future mode: %q", got)
		}
		if got, want := ring.screenModesAt(
			screen,
		), "\x1b[?1049h\x1b[?1004h\x1b[?2004h\x1b=\x1b[?1003h\x1b[?1006h"; got != want {
			t.Fatalf("screen modes = %q, want %q", got, want)
		}
		if got, want := ring.screenModesAt(latest), "\x1b[?1049l\x1b[?1004h\x1b[?2004h\x1b>"; got != want {
			t.Fatalf("latest modes = %q, want %q", got, want)
		}
		if got := ring.screenModesAt(appendFrame("\x1bc")); got != "" {
			t.Fatalf("reset retained modes: %q", got)
		}
	})

	t.Run("Should retain the applied screen mode behind a full VT write queue", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(8192)
		frame := []byte("\x1b[?1006h")
		ring.SetModePreamble(frame)
		_, applied := ring.Append(frame)
		for i := range terminalvt.WriteQueueCapacity {
			next := []byte("\x1b[?1016h")
			if i%2 != 0 {
				next = frame
			}
			ring.SetModePreamble(next)
			ring.Append(next)
		}
		if got := ring.screenModesAt(applied); got != string(frame) {
			t.Fatalf("applied mode after queued transitions = %q, want %q", got, frame)
		}
	})

	t.Run("Should restore only xterm mouse modes and reset each family independently", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ input, want string }{
			{"\x1b[?1006h\x1b[?1005h", "\x1b[?1006h"},
			{"\x1b[?1006h\x1b[?1015h\x1b[?1005l", "\x1b[?1006h"},
			{"\x1b[?1003;1006h\x1b[?1000l", "\x1b[?1006h"},
			{"\x1b[?1000;1016h\x1b[?1006l", "\x1b[?1000h"},
			{"\x1b[?1002;1006h\x1b[?1003;1016l", ""},
		} {
			ring := NewRing(64)
			ring.SetModePreamble([]byte(tc.input))
			_, seq := ring.Append([]byte(tc.input))
			if got := ring.screenModesAt(seq); got != tc.want {
				t.Errorf("modes after %q = %q, want %q", tc.input, got, tc.want)
			}
		}
	})

	t.Run("Should preserve alternate-screen transitions in replay [UT-015]", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(40)
		ring.SetModePreamble([]byte("\x1b[?1049h"))
		ring.Append([]byte("discarded discarded discarded discarded\n\x1b[2J\x1b[Halternate\x1b[?1049lprimary"))
		replay := ring.ReplayFrom(0)
		payload := replay.Bytes()
		if !bytes.Contains(payload, []byte("\x1b[?1049h")) ||
			!bytes.Contains(payload, []byte("\x1b[?1049l")) {
			t.Fatalf("replay = %q, want enter and leave alternate screen", payload)
		}
	})

	t.Run("Should start a cut replay on the screen that its first switch leaves", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct{ discarded, retained, want string }{
			"after a closed full-screen program": {
				discarded: "\x1b[?1049h", retained: "frame\x1b[?25;1049l$ ", want: "\x1b[?1049h",
			},
			"before an open full-screen program": {
				discarded: "\x1b[?1049l", retained: "history\n\x1b[?1049hframe", want: "\x1b[?1049l",
			},
			"inside a full-screen program": {
				discarded: "\x1b[?1049h", retained: "frame\x1b[?25l", want: "\x1b[?1049h",
			},
		} {
			ring := NewRing(len(tc.retained))
			for _, output := range []string{tc.discarded, tc.retained} {
				ring.SetModePreamble([]byte(output))
				ring.Append([]byte(output))
			}
			replay := ring.ReplayFrom(0)
			got := string(replay.Preamble)
			last := max(strings.LastIndex(got, "\x1b[?1049h"), strings.LastIndex(got, "\x1b[?1049l"))
			if !replay.Truncated || last < 0 || !strings.HasPrefix(got[last:], tc.want) {
				t.Errorf("%s: preamble = %q, want the last screen switch %q", name, got, tc.want)
			}
		}
	})

	t.Run("Should preserve trusted redacted markers as typed replay segments [UT-073]", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(256)
		ring.Append([]byte("before"))
		start, end := ring.AppendRedactedInput(6)
		ring.Append([]byte("hidden input · 6 characters"))
		if start != 6 || end != 7 {
			t.Fatalf("AppendRedactedInput() = %d..%d, want 6..7", start, end)
		}
		replay := ring.ReplayFrom(6)
		if len(replay.Segments) != 2 || replay.Segments[0].Segment.Kind != OutputSegmentRedactedInput ||
			replay.Segments[0].Segment.Characters != 6 || replay.Segments[1].Segment.Kind != OutputSegmentBytes {
			t.Fatalf("typed replay = %#v", replay.Segments)
		}
		continued := ring.ReplayFrom(7)
		if len(continued.Segments) != 1 || continued.Segments[0].Segment.Kind != OutputSegmentBytes {
			t.Fatalf("continued replay = %#v, want only shell output", continued.Segments)
		}
	})

	t.Run("Should enforce the byte cap with oldest-first eviction [UT-016]", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(5)
		ring.Append([]byte("12345"))
		ring.Append([]byte("67890"))
		got, seq := ring.Snapshot()
		oldest, next := ring.Bounds()
		if string(got) != "67890" || seq != 10 || next != 10 || oldest != 5 {
			t.Fatalf("ring = %q bounds=%d..%d seq=%d, want exact newest suffix 67890 at 5..10", got, oldest, next, seq)
		}
	})

	t.Run("Should replay the exact retained suffix across varied chunk sizes", func(t *testing.T) {
		t.Parallel()
		const capacity = 257
		ring := NewRing(capacity)
		sizes := [...]int{1, 9, 32, 3, 61, 17, 0, 5}
		var stream []byte
		for step := range 256 {
			size := sizes[step%len(sizes)]
			if step == 127 {
				size = 3 * capacity
			}
			chunk := bytes.Repeat([]byte{byte('a' + step%26)}, size)
			before := uint64(len(stream))
			stream = append(stream, chunk...)
			next := uint64(len(stream))
			if start, end := ring.Append(chunk); start != before || end != next {
				t.Fatalf("step %d: append = %d..%d, want %d..%d", step, start, end, before, next)
			}
			clear(chunk)
			want := stream[max(0, len(stream)-capacity):]
			oldest := next - uint64(len(want))
			if lo, hi := ring.Bounds(); lo != oldest || hi != next {
				t.Fatalf("step %d: bounds = %d..%d, want %d..%d", step, lo, hi, oldest, next)
			}
			if got, seq := ring.Snapshot(); seq != next || !bytes.Equal(got, want) {
				t.Fatalf("step %d: snapshot = %q at %d, want %q at %d", step, got, seq, want, next)
			}
			from := oldest + uint64(len(want)/2)
			replay := ring.ReplayFrom(from)
			expected := []SequencedOutputSegment{{
				Seq: from, End: next, Segment: OutputSegment{Kind: OutputSegmentBytes, Text: string(stream[from:])},
			}}
			if replay.Truncated || replay.Seq != next || !slices.Equal(replay.Segments, expected) {
				t.Fatalf("step %d: replay from %d = %#v, want %v", step, from, replay, expected)
			}
		}
	})

	t.Run("Should charge rendered marker bytes while preserving one sequence position after trim", func(t *testing.T) {
		t.Parallel()
		marker := RedactedInputMarker(9)
		rendered := RenderOutputSegment(marker)
		ring := NewRing(len(rendered) + 6)
		ring.Append([]byte("discard\x1b[31mred"))
		ring.AppendRedactedInput(9)
		ring.Append([]byte("end"))

		replay := ring.ReplayFrom(0)
		want := []SequencedOutputSegment{
			{Seq: 12, End: 15, Segment: OutputSegment{Kind: OutputSegmentBytes, Text: "red"}},
			{Seq: 15, End: 16, Segment: marker},
			{Seq: 16, End: 19, Segment: OutputSegment{Kind: OutputSegmentBytes, Text: "end"}},
		}
		if !replay.Truncated || replay.Seq != 19 || !slices.Equal(replay.Segments, want) {
			t.Fatalf("truncated replay = %#v, want %v", replay, want)
		}
		if got := string(replay.Bytes()); got != resetSequence+"red"+rendered+"end" {
			t.Fatalf("truncated replay rendered as %q", got)
		}
	})

	t.Run("Should keep returned snapshots independent of later appends and caller mutation", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(32)
		input := []byte("first output")
		ring.Append(input)
		input[0] = 'X'
		replay := ring.ReplayFrom(0)
		segments, seq, truncated := ring.SnapshotSegments()
		if seq != replay.Seq || truncated {
			t.Fatalf("initial segment cursor = %d, truncated = %v", seq, truncated)
		}
		snapshot, _ := ring.Snapshot()
		snapshot[0] = 'Y'
		for range 32 {
			ring.Append([]byte("new output "))
		}
		oldest, latest := ring.Bounds()
		if _, next, trimmed := ring.SnapshotSegments(); oldest == 0 || !trimmed || next != latest {
			t.Fatalf("trimmed segment cursor = %d, truncated = %v", next, trimmed)
		}
		if got := string(replay.Bytes()); got != "first output" {
			t.Fatalf("saved replay = %q, want first output", got)
		}
		if got := RenderOutputSegments(segments); got != "first output" {
			t.Fatalf("saved segments = %q, want first output", got)
		}
		current, _ := ring.Snapshot()
		if bytes.ContainsAny(current, "XY") {
			t.Fatalf("ring retained caller mutation: %q", current)
		}
	})

	t.Run("Should preserve UTF-8 and split escapes while trimming across repeated writes", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(32)
		for range 64 {
			ring.Append([]byte("before\x1b[3"))
			ring.Append([]byte("1mPortuguês 日本語\x1b[0m\n"))
		}
		content, seq := ring.Snapshot()
		if len(content) > 32 || !utf8.Valid(content) {
			t.Fatalf("retained content = %q (%d bytes), want bounded UTF-8", content, len(content))
		}
		oldest, next := ring.Bounds()
		if next != seq || uint64(len(content)) != next-oldest {
			t.Fatalf("retained offsets = %d..%d (%d bytes), seq=%d", oldest, next, len(content), seq)
		}
		if !bytes.Equal(ring.ReplayFrom(oldest).Bytes(), content) {
			t.Fatal("replay differs from retained snapshot")
		}
	})

	t.Run("Should retain readable immutable replay during concurrent appends", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(1024)
		var workers sync.WaitGroup
		workers.Go(func() {
			for range 1000 {
				ring.Append([]byte("concurrent output\n"))
			}
		})
		for range 1000 {
			content, _ := ring.Snapshot()
			if len(content) > 1024 {
				t.Errorf("snapshot length = %d, want <= 1024", len(content))
			}
			replay := ring.ReplayFrom(0)
			if len(replay.Bytes()) > 1024+len(resetSequence) {
				t.Errorf("replay exceeds retention cap")
			}
		}
		workers.Wait()
	})
}

func BenchmarkRingAppendRetention(b *testing.B) {
	for _, size := range []int{256, 8192} {
		b.Run(fmt.Sprintf("chunk_%d", size), func(b *testing.B) {
			const capacity = 1 << 20
			ring := NewRing(capacity)
			chunk := bytes.Repeat([]byte("x"), size)
			for range capacity / size {
				ring.Append(chunk)
			}
			b.ReportAllocs()
			b.SetBytes(int64(size))
			for b.Loop() {
				ring.Append(chunk)
			}
		})
	}
}

func BenchmarkRingReadRetention(b *testing.B) {
	const capacity = 1 << 20
	for _, read := range []string{"snapshot", "replay_tail", "replay_full"} {
		b.Run(read, func(b *testing.B) {
			ring := NewRing(capacity)
			ring.Append(bytes.Repeat([]byte("x"), capacity))
			b.ReportAllocs()
			for b.Loop() {
				switch read {
				case "snapshot":
					data, _ := ring.Snapshot()
					if len(data) != capacity {
						b.Fatal("incomplete snapshot")
					}
				case "replay_tail":
					if len(ring.ReplayFrom(capacity-256).Bytes()) != 256 {
						b.Fatal("incomplete tail replay")
					}
				case "replay_full":
					if len(ring.ReplayFrom(0).Bytes()) != capacity {
						b.Fatal("incomplete full replay")
					}
				}
			}
		})
	}
}
