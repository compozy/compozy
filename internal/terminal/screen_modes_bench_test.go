package terminal

import "testing"

// The base comparison copies runtime_perf_bench_test.go onto older revisions.
// Sequence-specific lookup is a head-only operation.
func BenchmarkScreenModesAt(b *testing.B) {
	ring := NewRing(1 << 20)
	var first, last uint64
	for index := range screenModeHistoryLimit {
		frame := []byte("\x1b[?1006h")
		if index%2 != 0 {
			frame = []byte("\x1b[?1016h")
		}
		ring.SetModePreamble(frame)
		_, last = ring.Append(frame)
		if index == 0 {
			first = last
		}
	}
	for _, tc := range []struct {
		name string
		seq  uint64
	}{{"Latest", last}, {"Oldest", first}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if ring.screenModesAt(tc.seq) == "" {
					b.Fatal("missing encoding at the requested sequence")
				}
			}
		})
	}
}
