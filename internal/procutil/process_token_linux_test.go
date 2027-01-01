package procutil

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
)

func TestProcessToken(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, stat string
		readErr    error
		want       string
		wantErr    string
	}{
		{name: "Should parse ticks after a command containing parentheses", stat: "42 (a ) b) S " + strings.Repeat("0 ", 18) + "98765 0", want: "boot-id:98765"},
		{name: "Should reject a truncated process stat", stat: "42 (a) S 0", wantErr: "invalid process identity"},
		{name: "Should reject malformed ticks", stat: "42 (a) S " + strings.Repeat("0 ", 18) + "oops", wantErr: "invalid process start ticks"},
		{name: "Should reject a vanished process", readErr: os.ErrNotExist, wantErr: "read process identity"},
		{name: "Should recognize a process exiting during stat read", readErr: syscall.ESRCH, wantErr: "read process identity"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := processToken(42, func(path string) ([]byte, error) {
				if path == "/proc/sys/kernel/random/boot_id" {
					return []byte("boot-id\n"), nil
				}
				if tc.readErr != nil {
					return nil, tc.readErr
				}
				return []byte(tc.stat), nil
			})
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("token = %q, %v", got, err)
			}
			if tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
			if tc.readErr != nil && (!errors.Is(err, tc.readErr) || !errors.Is(err, ErrProcessIdentityGone)) {
				t.Fatal(err)
			}
		})
	}
}

// Invariants: the Linux proc reader discovers descendants without reading unrelated processes,
// and a child disappearing during enumeration cannot hide a surviving sibling.
// Owning layer and canonical suite: procutil Linux process inspection at the filesystem boundary.
func TestLinuxProcessTree(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		exit bool
	}{
		{name: "Should keep the host scan complete when a listed process exits", exit: true},
		{name: "Should mark the host scan incomplete when a listed process has invalid stat data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			proc := &changingProcessDirectory{
				MapFS: fstest.MapFS{
					"101/stat": linuxGroupStat(101, 100),
					"102/stat": linuxGroupStat(102, 100),
				},
				afterList: func(files fstest.MapFS) {
					if tc.exit {
						delete(files, "102/stat")
					} else {
						files["102/stat"] = &fstest.MapFile{Data: []byte("truncated")}
					}
				},
			}
			rows, complete, err := readLinuxProcesses(t.Context(), proc, linuxClock{boot: 100, ticks: 100}, true, 0)
			if err != nil || complete != tc.exit || !slices.Equal(scannedPIDs(rows), []int{101}) {
				t.Fatalf("host scan = %v, complete = %v, error = %v", scannedPIDs(rows), complete, err)
			}
		})
	}

	for _, tc := range []struct {
		name                 string
		exitList, exitMarker bool
	}{
		{name: "Should prove absence when every listed process stays alive"},
		{name: "Should not prove absence when a listed process exits before its identity is read", exitList: true},
		{name: "Should not prove absence when a process exits while its markers are read", exitMarker: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			exit := func(files fstest.MapFS) { delete(files, "102/stat") }
			proc := &changingProcessDirectory{
				MapFS: fstest.MapFS{
					"101/stat": linuxGroupStat(101, 100),
					"102/stat": linuxGroupStat(102, 100),
				},
				afterList: func(files fstest.MapFS) {
					if tc.exitList {
						exit(files)
					}
				},
				beforeRead: func(files fstest.MapFS, name string) {
					if tc.exitMarker && name == "102/environ" {
						exit(files)
					}
				},
			}
			_, complete, err := readLinuxProcessesForExit(t.Context(), proc, linuxClock{boot: 100, ticks: 100})
			if want := !tc.exitList && !tc.exitMarker; err != nil || complete != want {
				t.Fatalf("exit scan complete = %v, error = %v; want %v", complete, err, want)
			}
		})
	}

	for _, tc := range []struct {
		name, worker string
		zombie       bool
	}{
		{name: "Should attribute a process whose leader exited before another thread", worker: "S"},
		{name: "Should keep a process with no live thread as a zombie", worker: "Z", zombie: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stat := func(state string) *fstest.MapFile {
				live := string(linuxGroupStat(101, 100).Data)
				return &fstest.MapFile{Data: []byte(strings.Replace(live, ") S ", ") "+state+" ", 1))}
			}
			proc := fstest.MapFS{
				"101/stat":             stat("Z"),
				"101/task/101/stat":    stat("Z"),
				"101/task/102/stat":    stat(tc.worker),
				"101/task/102/environ": {Data: []byte("COMPOZY_SESSION_ID=sess-threads\x00")},
			}
			rows, complete, err := readLinuxProcessesForExit(t.Context(), proc, linuxClock{boot: 100, ticks: 100})
			if err != nil || !complete || len(rows) != 1 {
				t.Fatalf("exit scan = %+v, complete = %v, error = %v; want one row", rows, complete, err)
			}
			if rows[0].Zombie != tc.zombie || (rows[0].SessionID == "sess-threads") == tc.zombie {
				t.Fatalf("process = %+v, want zombie = %v", rows[0], tc.zombie)
			}
		})
	}

	t.Run("Should stop the thread walk when the scan is canceled", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		zombie := &fstest.MapFile{
			Data: []byte(strings.Replace(string(linuxGroupStat(101, 100).Data), ") S ", ") Z ", 1)),
		}
		reads := 0
		proc := &changingProcessDirectory{
			MapFS: fstest.MapFS{"101/stat": zombie, "101/task/101/stat": zombie, "101/task/102/stat": zombie},
			afterList: func(fstest.MapFS) {
				if reads > 0 { // The leader was read, so this lists its threads.
					cancel()
				}
			},
			beforeRead: func(_ fstest.MapFS, name string) {
				reads++
				if strings.Contains(name, "/task/") {
					t.Errorf("read %s after cancellation", name)
				}
			},
		}
		_, complete, err := readLinuxProcessesForExit(ctx, proc, linuxClock{boot: 100, ticks: 100})
		if complete || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled exit scan complete = %v, error = %v; want context.Canceled", complete, err)
		}
	})

	t.Run("Should distinguish kernel threads by flags even with identical command names", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			flags           string
			kernel, invalid bool
		}{
			{flags: "2097153", kernel: true},
			{flags: "1"},
			{flags: "invalid", invalid: true},
		} {
			stat := "2 (kworker/0:1) S 0 0 0 0 0 " + tc.flags + " " + strings.Repeat("0 ", 12) + "98765 0"
			proc := fstest.MapFS{"2/stat": {Data: []byte(stat)}}
			p, err := readLinuxProcessStat(proc, 2, linuxClock{boot: 100, ticks: 100})
			if tc.invalid {
				parseErr, ok := errors.AsType[*strconv.NumError](err)
				if !ok || parseErr.Num != tc.flags || !strings.Contains(err.Error(), "parse flags for PID 2") {
					t.Fatalf("flags %q gave an unexpected parse error: %v", tc.flags, err)
				}
				return
			}
			if err != nil || p.KernelThread != tc.kernel {
				t.Fatalf("flags %q gave kernel thread %v, error %v", tc.flags, p.KernelThread, err)
			}
		}
	})
	t.Run(
		"Should read grandchildren across threads and keep watched PIDs without scanning the host",
		func(t *testing.T) {
			t.Parallel()
			proc := scopedProcFixture("101")
			rows, complete, err := readLinuxProcessTree(
				t.Context(),
				proc,
				linuxClock{boot: 100, ticks: 100},
				[]int{100},
				[]int{200},
			)
			if err != nil || !complete {
				t.Fatalf("scoped scan complete = %v, error = %v", complete, err)
			}
			if got := scannedPIDs(rows); !slices.Equal(got, []int{100, 101, 102, 200}) {
				t.Fatalf("PIDs = %v, want leader, child, grandchild and detached observation", got)
			}
			if slices.Contains(proc.reads, "900/stat") {
				t.Fatalf("read unrelated process: %v", proc.reads)
			}
		},
	)
	t.Run("Should find a surviving descendant when a listed sibling exits before its stat read", func(t *testing.T) {
		t.Parallel()
		proc := scopedProcFixture("103") // 103 disappeared and 101 was omitted from the children file.
		rows, complete, err := readLinuxProcessTree(
			t.Context(),
			proc,
			linuxClock{boot: 100, ticks: 100},
			[]int{100},
			nil,
		)
		if err != nil || !complete {
			t.Fatalf("fallback scan complete = %v, error = %v", complete, err)
		}
		got := scannedPIDs(rows)
		if !slices.Contains(got, 102) || slices.Contains(got, 103) {
			t.Fatalf("PIDs = %v, want the surviving grandchild and no vanished process", got)
		}
	})
	t.Run("Should report an incomplete fallback scan if a process cannot be read", func(t *testing.T) {
		t.Parallel()
		proc := scopedProcFixture("103")
		proc.FS.(fstest.MapFS)["101/stat"] = &fstest.MapFile{Data: []byte("truncated")}
		rows, complete, err := readLinuxProcessTree(
			t.Context(),
			proc,
			linuxClock{boot: 100, ticks: 100},
			[]int{100},
			nil,
		)
		if err != nil || complete || !slices.Contains(scannedPIDs(rows), 100) {
			t.Fatalf("partial fallback = %v, complete = %v, error = %v", scannedPIDs(rows), complete, err)
		}
	})
}

// The checkout scan needs kernel credentials even when the process denies access to its cwd.
func TestLinuxProcessUser(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, ids string
		other     bool
	}{
		{name: "Should identify a system service", ids: "0 0 0 0", other: true},
		{name: "Should retain a non-dumpable process with the daemon UID", ids: "1000 1000 1000 1000"},
		{name: "Should retain a matching real UID", ids: "1000 0 0 0"},
		{name: "Should retain a matching effective UID", ids: "0 1000 0 0"},
		{name: "Should retain a matching saved UID", ids: "0 0 1000 0"},
		{name: "Should retain a matching filesystem UID", ids: "0 0 0 1000"},
		{name: "Should retain unknown credentials", ids: "0 0"},
		{name: "Should retain malformed credentials", ids: "0 bad 0 0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			status := "Name:\tworker\nUid:\t" + tc.ids + "\nGid:\t0 0 0 0\n"
			if got := linuxOtherProcessUser(status, 1000); got != tc.other {
				t.Fatalf("other process user = %t, want %t", got, tc.other)
			}
		})
	}
}

func TestLinuxProcessGroup(t *testing.T) {
	t.Parallel()
	t.Run("Should reject empty scans across consecutive fork replacements", func(t *testing.T) {
		t.Parallel()
		pid := 101
		proc := &changingProcessDirectory{
			MapFS: fstest.MapFS{"101/stat": linuxGroupStat(pid, 100)},
			afterList: func(files fstest.MapFS) {
				if pid < 103 {
					delete(files, fmt.Sprintf("%d/stat", pid))
					pid++
					files[fmt.Sprintf("%d/stat", pid)] = linuxGroupStat(pid, 100)
				}
			},
		}
		clock := linuxClock{boot: 100, ticks: 100}
		for range 2 {
			rows, valid, err := readLinuxProcesses(t.Context(), proc, clock, true, 100)
			if err != nil || valid || len(rows) != 0 {
				t.Fatalf("scan during fork = %v, valid = %v, error = %v", scannedPIDs(rows), valid, err)
			}
		}
		rows, valid, err := readLinuxProcesses(t.Context(), proc, clock, true, 100)
		if err != nil || !valid || !slices.Equal(scannedPIDs(rows), []int{103}) {
			t.Fatalf("scan after forks = %v, valid = %v, error = %v", scannedPIDs(rows), valid, err)
		}
	})
	t.Run("Should classify the group while unrelated processes fork", func(t *testing.T) {
		t.Parallel()
		next := 202
		proc := &changingProcessDirectory{
			MapFS: fstest.MapFS{
				"stat":        {Data: []byte("processes 201\n")},
				"101/stat":    linuxGroupStat(101, 100),
				"101/environ": {Data: []byte("COMPOZY_PROFILE_ID=foreign\x00")},
				"201/stat":    linuxGroupStat(201, 200),
			},
			afterList: func(files fstest.MapFS) {
				files[fmt.Sprintf("%d/stat", next)] = linuxGroupStat(next, 200)
				files["stat"] = &fstest.MapFile{Data: fmt.Appendf(nil, "processes %d\n", next)}
				next++
			},
		}
		clock := linuxClock{boot: 100, ticks: 100}
		for range 2 {
			rows, valid, err := readLinuxProcesses(t.Context(), proc, clock, true, 100)
			if err != nil || !valid || len(rows) != 1 || rows[0].PID != 101 || rows[0].Profile != "foreign" {
				t.Fatalf("group scan = %+v, valid = %v, error = %v", rows, valid, err)
			}
		}
	})
	t.Run("Should keep a group scan incomplete when a listed stat is invalid", func(t *testing.T) {
		t.Parallel()
		proc := fstest.MapFS{"101/stat": {Data: []byte("101 (task) S 1 100")}}
		rows, valid, err := readLinuxProcesses(t.Context(), proc, linuxClock{boot: 100, ticks: 100}, true, 100)
		if err != nil || valid || len(rows) != 0 {
			t.Fatalf("group scan = %+v, valid = %v, error = %v", rows, valid, err)
		}
	})
}

type changingProcessDirectory struct {
	fstest.MapFS
	afterList  func(fstest.MapFS)
	beforeRead func(fstest.MapFS, string)
}

func (p *changingProcessDirectory) ReadFile(name string) ([]byte, error) {
	if p.beforeRead != nil {
		p.beforeRead(p.MapFS, name)
	}
	return p.MapFS.ReadFile(name)
}

func (p *changingProcessDirectory) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := p.MapFS.ReadDir(name)
	if err == nil {
		p.afterList(p.MapFS)
	}
	return entries, err
}

func linuxGroupStat(pid, pgid int) *fstest.MapFile {
	return &fstest.MapFile{Data: fmt.Appendf(nil, "%d (task) S 1 %d %s100", pid, pgid, strings.Repeat("0 ", 16))}
}

type recordedProcFS struct {
	fs.FS
	reads []string
}

func (p *recordedProcFS) ReadFile(name string) ([]byte, error) {
	p.reads = append(p.reads, name)
	return fs.ReadFile(p.FS, name)
}

func scopedProcFixture(children string) *recordedProcFS {
	files := fstest.MapFS{
		"100/task/100/children": {},
		"100/task/110/children": {Data: []byte(children)},
		"101/task/101/children": {Data: []byte("102")},
		"102/task/102/children": {},
	}
	for pid, parent := range map[int]int{100: 1, 101: 100, 102: 101, 200: 1, 900: 1} {
		stat := fmt.Sprintf("%d (task) S %d 100 %s100", pid, parent, strings.Repeat("0 ", 16))
		files[fmt.Sprintf("%d/stat", pid)] = &fstest.MapFile{Data: []byte(stat)}
	}
	return &recordedProcFS{FS: files}
}

func scannedPIDs(rows []ScannedProcess) []int {
	pids := make([]int, 0, len(rows))
	for _, row := range rows {
		pids = append(pids, row.PID)
	}
	slices.Sort(pids)
	return pids
}

// Invariant: scanner and durable token reads identify the same live kernel process.
// Owner/canonical suite: procutil Linux identity.
func TestScannedKernelToken(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the kernel token stable when the boot projection shifts", func(t *testing.T) {
		clock, err := linuxProcessClock()
		if err != nil {
			t.Fatal(err)
		}
		original, err := readLinuxProcess(t.Context(), os.DirFS("/proc"), os.Getpid(), clock)
		if err != nil {
			t.Fatal(err)
		}
		token, err := ProcessToken(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		clock.boot += 3600
		shifted, err := readLinuxProcess(t.Context(), os.DirFS("/proc"), os.Getpid(), clock)
		if err != nil {
			t.Fatal(err)
		}
		if original.KernelToken != token || shifted.KernelToken != token ||
			original.StartedAt.Equal(shifted.StartedAt) {
			t.Fatalf("original=%+v shifted=%+v token=%q", original, shifted, token)
		}
	})
}

// Invariant: a transient clock read failure must not permanently disable process scans.
// Owner/canonical suite: procutil Linux identity; load models the proc filesystem I/O boundary.
func TestLinuxProcessClock(t *testing.T) {
	t.Parallel()
	t.Run("Should retry failed reads and retain the first successful projection", func(t *testing.T) {
		var cache linuxClockCache
		calls := 0
		want := linuxClock{boot: 100, ticks: 100, bootID: "boot-id"}
		load := func() (linuxClock, error) {
			calls++
			if calls == 1 {
				return linuxClock{}, os.ErrPermission
			}
			return want, nil
		}
		if _, err := cache.get(load); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("first read: %v", err)
		}
		for range 2 {
			if got, err := cache.get(load); err != nil || got != want {
				t.Fatalf("clock=%+v error=%v", got, err)
			}
		}
		if calls != 2 {
			t.Fatalf("loads=%d, want 2", calls)
		}
	})
}
