package procutil

import (
	"os"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// A setuid process can retain the daemon user's real or saved UID.
func TestDarwinProcessUser(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                      string
		effective, realUID, saved uint32
		other                     bool
	}{
		{name: "Should identify an unrelated system service", other: true},
		{name: "Should retain a matching effective UID", effective: 501},
		{name: "Should retain a matching real UID", realUID: 501},
		{name: "Should retain a matching saved UID", saved: 501},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var row unix.KinfoProc
			row.Eproc.Ucred.Uid = tc.effective
			row.Eproc.Pcred.P_ruid = tc.realUID
			row.Eproc.Pcred.P_svuid = tc.saved
			if got := darwinOtherProcessUser(&row, 501); got != tc.other {
				t.Fatalf("other process user = %t, want %t", got, tc.other)
			}
		})
	}
}

// Invariant: negative procargs2 cache skips unchanged long-lived unrelated processes,
// invalidates immediately when PID start time, executable name, or UID changes,
// and prunes exited PIDs without retaining stale entries.
// Owning layer: procutil darwin scanner.
func TestDarwinNegativeArgsCache(t *testing.T) {
	t.Parallel()

	makeRow := func(pid int32, sec int64, usec int32, comm string, uid uint32) unix.KinfoProc {
		var row unix.KinfoProc
		row.Proc.P_pid = pid
		row.Proc.P_starttime.Sec = sec
		row.Proc.P_starttime.Usec = usec
		row.Eproc.Ucred.Uid = uid
		copy(row.Proc.P_comm[:], comm)
		return row
	}

	t.Run("Should hit for identical identity and miss on start time, comm, or uid changes", func(t *testing.T) {
		t.Parallel()

		var cache darwinProcArgsCache
		uid := uint32(501)
		base := makeRow(4200, 1700000000, 123456, "Finder", uid)
		other := makeRow(4201, 1700000000, 654321, "Dock", uid)
		rows := []unix.KinfoProc{base, other}

		toInspect, hits, size := cache.snapshotMatch(rows, int(uid))
		if len(toInspect) != 2 || hits != 0 || size != 0 {
			t.Fatalf("cold snapshotMatch = (%v, %d, %d), want 2 misses", toInspect, hits, size)
		}

		cache.update(rows, int(uid), []darwinNegativeUpdate{
			{pid: 4200, id: darwinNegativeKey(&base)},
			{pid: 4201, id: darwinNegativeKey(&other)},
		}, false)

		toInspect, hits, size = cache.snapshotMatch(rows, int(uid))
		if len(toInspect) != 0 || hits != 2 || size != 2 {
			t.Fatalf("warm snapshotMatch = (%v, %d, %d), want 2 hits", toInspect, hits, size)
		}

		// Recycled PID (different start time) must invalidate.
		recycled := makeRow(4200, 1700000005, 123456, "Finder", uid)
		toInspect, hits, size = cache.snapshotMatch([]unix.KinfoProc{recycled, other}, int(uid))
		if len(toInspect) != 1 || toInspect[0] != 0 || hits != 1 || size != 2 {
			t.Fatalf("recycled PID snapshotMatch = (%v, %d, %d), want miss at index 0", toInspect, hits, size)
		}

		// Exec into a new executable name (comm change) must invalidate.
		execd := makeRow(4200, 1700000000, 123456, "claude", uid)
		toInspect, hits, size = cache.snapshotMatch([]unix.KinfoProc{execd, other}, int(uid))
		if len(toInspect) != 1 || toInspect[0] != 0 || hits != 1 || size != 2 {
			t.Fatalf("exec comm change snapshotMatch = (%v, %d, %d), want miss at index 0", toInspect, hits, size)
		}

		// Exited PID must be pruned on update.
		cache.update([]unix.KinfoProc{other}, int(uid), nil, true)
		_, hits, size = cache.snapshotMatch([]unix.KinfoProc{other}, int(uid))
		if hits != 1 || size != 1 {
			t.Fatalf("after prune snapshotMatch hits=%d size=%d, want 1/1", hits, size)
		}
	})

	t.Run("Should walk each process table without state from the table before it", func(t *testing.T) {
		t.Parallel()

		table := func(links ...[2]int32) []unix.KinfoProc {
			rows := make([]unix.KinfoProc, 0, len(links))
			for _, link := range links {
				row := makeRow(link[0], 1700000000, 0, "proc", 501)
				row.Eproc.Ppid = link[1]
				rows = append(rows, row)
			}
			return rows
		}
		for _, tc := range []struct {
			rows []unix.KinfoProc
			want []int
		}{
			// The longer first table leaves matches, positions, and PID 13 behind for the next walks.
			{rows: table([2]int32{10, 1}, [2]int32{11, 10}, [2]int32{12, 11}, [2]int32{13, 10}), want: []int{10, 11, 12, 13}},
			{rows: table([2]int32{12, 13}, [2]int32{11, 1}, [2]int32{10, 1}), want: []int{10}},
			{rows: table([2]int32{11, 1}), want: []int{}},
		} {
			got := make([]int, 0, len(tc.want))
			for _, process := range filterDarwinDescendants(tc.rows, []int{10}, nil) {
				got = append(got, process.PID)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("descendants of 10 = %v, want %v", got, tc.want)
			}
		}
	})

	t.Run("Should scan descendants without returning unrelated host processes", func(t *testing.T) {
		t.Parallel()

		childPID := startScannedGroupHelper(t, 0)
		snap, err := ScanProcessDescendants(t.Context(), []int{os.Getpid()}, nil)
		if err != nil {
			t.Fatalf("ScanProcessDescendants() error = %v", err)
		}
		if !snap.Supported {
			t.Fatal("ScanProcessDescendants() Supported = false, want true")
		}
		foundSelf, foundChild := false, false
		for _, p := range snap.Processes {
			if p.PID == os.Getpid() {
				foundSelf = true
			}
			if p.PID == childPID {
				foundChild = true
			}
		}
		if !foundSelf || !foundChild {
			t.Fatalf("ScanProcessDescendants() self=%t child=%t (total=%d)", foundSelf, foundChild, len(snap.Processes))
		}
		// Watching only self with no roots avoids scanning unrelated host processes.
		watchedSnap, err := ScanProcessDescendants(t.Context(), nil, []int{os.Getpid()})
		if err != nil {
			t.Fatalf("ScanProcessDescendants(watched-only) error = %v", err)
		}
		if len(watchedSnap.Processes) != 1 || watchedSnap.Processes[0].PID != os.Getpid() {
			t.Fatalf("watched-only snapshot = %+v, want only self PID %d", watchedSnap.Processes, os.Getpid())
		}
	})

	t.Run("Should match InspectProcess StartedAt with zero-exec sysctl", func(t *testing.T) {
		t.Parallel()

		startedAt, err := StartedAt(os.Getpid())
		if err != nil {
			t.Fatalf("StartedAt() error = %v", err)
		}
		inspected, err := InspectProcess(os.Getpid())
		if err != nil {
			t.Fatalf("InspectProcess() error = %v", err)
		}
		if !startedAt.Equal(inspected.StartedAt) {
			t.Fatalf("StartedAt() = %v, InspectProcess().StartedAt = %v", startedAt, inspected.StartedAt)
		}
		if _, err := StartedAt(99999999); err == nil {
			t.Fatal("StartedAt(nonexistent) error = nil, want error")
		}
	})

	t.Run("Should populate negative cache on real scan without losing marked children", func(t *testing.T) {
		t.Parallel()

		childPID := startScannedGroupHelper(t, 0)
		var cache darwinProcArgsCache
		first, supported, err := scanProcessesWithCache(
			t.Context(),
			true,
			0,
			&cache,
			time.Now(),
			darwinNegativeCacheMinAge,
		)
		if err != nil || !supported {
			t.Fatalf("first scan = supported=%t err=%v", supported, err)
		}
		second, supported, err := scanProcessesWithCache(
			t.Context(),
			true,
			0,
			&cache,
			time.Now(),
			darwinNegativeCacheMinAge,
		)
		if err != nil || !supported {
			t.Fatalf("second scan = supported=%t err=%v", supported, err)
		}
		for label, rows := range map[string][]ScannedProcess{"first": first, "second": second} {
			found := false
			for _, p := range rows {
				if p.PID == childPID && p.SessionID == "sess-group-fence" {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("%s scan missed marked helper pid %d", label, childPID)
			}
		}
	})
}

func TestDarwinProcessTableReuse(t *testing.T) {
	t.Parallel()
	t.Run("Should read fresh kernel data into the same process table", func(t *testing.T) {
		t.Parallel()
		table := acquireDarwinTable()
		defer table.release()
		rows, err := table.read()
		if err != nil || len(rows) == 0 {
			t.Fatalf("initial process table: rows=%d, error=%v", len(rows), err)
		}
		// Leave space for unrelated processes that start between these two kernel calls.
		table.rows = make([]unix.KinfoProc, len(rows)+1024)
		first := &table.rows[0]
		rows, err = table.read()
		if err != nil || len(rows) == 0 || &rows[0] != first {
			t.Fatalf("second process table: rows=%d, error=%v, want buffer reuse", len(rows), err)
		}
		if !slices.ContainsFunc(rows, func(row unix.KinfoProc) bool { return int(row.Proc.P_pid) == os.Getpid() }) {
			t.Fatal("the second process table has no current process")
		}
	})
}
