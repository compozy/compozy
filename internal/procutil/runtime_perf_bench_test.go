//go:build darwin || linux

package procutil

import "testing"

// Measure one isolated group with an unrelated process in a separate group.
// Neither the command under test nor the benchmark signals a foreign PID.
func BenchmarkRuntimeProcessGroup(b *testing.B) {
	leader := startScannedGroupHelper(b, 0)
	member := startScannedGroupHelper(b, leader)
	startScannedGroupHelper(b, 0)
	b.ReportAllocs()
	for b.Loop() {
		rows, supported, err := ScanProcessGroup(b.Context(), leader)
		if err != nil || !supported || len(rows) != 2 {
			b.Fatalf("read %d group members, supported=%t, error=%v", len(rows), supported, err)
		}
		for i := range rows {
			row := &rows[i]
			if row.PGID != leader || (row.PID != leader && row.PID != member) || row.SessionID != "sess-group-fence" {
				b.Fatal("group identity or attribution mismatch")
			}
		}
	}
}
