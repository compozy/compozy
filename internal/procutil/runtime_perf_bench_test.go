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
		// An unrelated PID can exit mid-scan. We need both known members,
		// not a host-wide proof that no other process exists.
		rows, _, err := ScanProcessGroup(b.Context(), leader)
		if err != nil || len(rows) != 2 {
			b.Fatalf("read %d group members, error=%v", len(rows), err)
		}
		if rows[0].PID == rows[1].PID {
			b.Fatalf("duplicate member %d, want leader %d and child %d", rows[0].PID, leader, member)
		}
		for i := range rows {
			row := &rows[i]
			if row.PGID != leader || (row.PID != leader && row.PID != member) || row.SessionID != "sess-group-fence" {
				b.Fatal("group identity or attribution mismatch")
			}
		}
	}
}
