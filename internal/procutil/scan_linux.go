package procutil

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	processScanSupported = true
	linuxProcRoot        = "/proc"
	linuxPFKThread       = 0x00200000 // PF_KTHREAD in Linux task flags.
)

func scanProcesses(ctx context.Context, environment bool, pgid int) ([]ScannedProcess, bool, error) {
	clock, err := linuxProcessClock()
	if err != nil {
		return nil, true, err
	}
	return readLinuxProcesses(ctx, os.DirFS(linuxProcRoot), clock, environment, pgid)
}

func scanProcessesForExit(ctx context.Context) ([]ScannedProcess, bool, error) {
	clock, err := linuxProcessClock()
	if err != nil {
		return nil, false, err
	}
	return readLinuxProcessesForExit(ctx, os.DirFS(linuxProcRoot), clock)
}

// readLinuxProcessesForExit compares the PIDs listed before the scan with the rows that still have
// readable markers after it. A PID that is gone, or a process that died before its markers were read,
// can hide a fork.
func readLinuxProcessesForExit(ctx context.Context, proc fs.FS, clock linuxClock) ([]ScannedProcess, bool, error) {
	entries, err := fs.ReadDir(proc, ".")
	if err != nil {
		return nil, false, fmt.Errorf("read process directory: %w", err)
	}
	rows, complete, err := readLinuxProcesses(ctx, proc, clock, true, 0)
	if err != nil {
		return nil, false, err
	}
	read := make(map[int]*ScannedProcess, len(rows))
	for i := range rows {
		read[rows[i].PID] = &rows[i]
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		p := read[pid]
		if p == nil {
			return rows, false, nil
		}
		if p.Zombie {
			if err := reviveLinuxThreadGroup(ctx, proc, entry.Name(), p, clock); err != nil {
				return rows, false, ctx.Err()
			}
			continue
		}
		current, err := readLinuxProcessStatByName(proc, entry.Name(), pid, clock)
		if err != nil || current.Zombie || current.KernelToken != p.KernelToken {
			return rows, false, nil
		}
	}
	return rows, complete, ctx.Err()
}

// reviveLinuxThreadGroup clears Zombie when only the group leader exited. A live thread keeps the process
// running and still exposes the markers that the leader lost.
func reviveLinuxThreadGroup(
	ctx context.Context, proc fs.FS, name string, p *ScannedProcess, clock linuxClock,
) error {
	threads, err := fs.ReadDir(proc, name+"/task")
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read threads of PID %d: %w", p.PID, err)
	}
	for _, thread := range threads {
		if err := ctx.Err(); err != nil {
			return err
		}
		if thread.Name() == name {
			continue
		}
		path := name + "/task/" + thread.Name()
		current, err := readLinuxProcessStatByName(proc, path, p.PID, clock)
		if err != nil {
			return err
		}
		if current.Zombie {
			continue
		}
		env, err := fs.ReadFile(proc, path+"/environ")
		if err != nil && !errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("read environment of PID %d: %w", p.PID, err)
		}
		p.Zombie = false
		processMarkers(p, env)
		return nil
	}
	return nil
}

func scanProcessGroup(ctx context.Context, pgid int) ([]ScannedProcess, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	// Signal zero checks for existence without delivering a signal.
	switch err := syscall.Kill(-pgid, 0); {
	case errors.Is(err, syscall.ESRCH):
		return nil, true, nil
	case err != nil && !errors.Is(err, syscall.EPERM):
		return nil, false, fmt.Errorf("check process group %d: %w", pgid, err)
	}
	clock, err := linuxProcessClock()
	if err != nil {
		return nil, false, err
	}
	return readLinuxProcesses(ctx, os.DirFS(linuxProcRoot), clock, true, pgid)
}

func readLinuxProcesses(
	ctx context.Context, proc fs.FS, clock linuxClock, environment bool, pgid int,
) ([]ScannedProcess, bool, error) {
	entries, err := fs.ReadDir(proc, ".")
	if err != nil {
		return nil, false, fmt.Errorf("read process directory: %w", err)
	}
	complete := true
	rows := make([]ScannedProcess, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		name := entry.Name()
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		p, err := readLinuxProcessStatByName(proc, name, pid, clock)
		if err != nil {
			if !canSkipLinuxStatError(pgid, err) {
				complete = false
			}
			continue
		}
		if pgid > 0 && p.PGID != pgid {
			continue
		}
		if environment {
			if env, e := fs.ReadFile(proc, name+"/environ"); e == nil {
				processMarkers(&p, env)
				if p.RemoteConnector {
					executable, err := fs.ReadLink(proc, name+"/exe")
					if err == nil {
						p.ConnectorExecutable = executable
					}
				}
			} else if pgid > 0 {
				p.AttributionUnreadable = true
			}
		}
		if pgid > 0 && !p.Zombie {
			current, err := readLinuxProcessStatByName(proc, name, pid, clock)
			if err != nil || current.Zombie || current.PGID != p.PGID || current.KernelToken != p.KernelToken {
				complete = false
				continue
			}
		}

		rows = append(rows, p)
	}
	return rows, complete, ctx.Err()
}

// A vanished PID can still hide a fork in a group scan.
func canSkipLinuxStatError(pgid int, err error) bool {
	return pgid == 0 && errors.Is(err, ErrProcessIdentityGone)
}

type linuxClock struct {
	boot, ticks int64
	bootID      string
}

// Keep the wall-time projection stable for the daemon lifetime; kernel tokens
// preserve identity when a later daemon starts after a wall-clock correction.
var processClockCache linuxClockCache

type linuxClockCache struct {
	mu    sync.Mutex
	clock linuxClock
}

func (c *linuxClockCache) get(load func() (linuxClock, error)) (linuxClock, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.clock.ticks > 0 {
		return c.clock, nil
	}
	clock, err := load()
	if err != nil {
		return linuxClock{}, err
	}
	c.clock = clock
	return clock, nil
}

func linuxProcessClock() (linuxClock, error) {
	return processClockCache.get(loadLinuxClock)
}

func loadLinuxClock() (linuxClock, error) {
	boot, ticks, err := readLinuxProcessClock()
	if err != nil {
		return linuxClock{}, err
	}
	id, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return linuxClock{}, err
	}
	if strings.TrimSpace(string(id)) == "" {
		return linuxClock{}, errors.New("empty boot identity")
	}
	return linuxClock{boot: boot, ticks: ticks, bootID: strings.TrimSpace(string(id))}, nil
}

func readLinuxProcessClock() (int64, int64, error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, err
	}
	var boot int64
	for line := range strings.SplitSeq(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "btime "); ok {
			boot, err = strconv.ParseInt(value, 10, 64)
			if err != nil {
				return 0, 0, err
			}
			break
		}
	}
	aux, err := os.ReadFile("/proc/self/auxv")
	if err != nil {
		return 0, 0, err
	}
	width := strconv.IntSize / 8
	for len(aux) >= width*2 {
		var key, value uint64
		if width == 8 {
			key = binary.NativeEndian.Uint64(aux)
			value = binary.NativeEndian.Uint64(aux[width:])
		} else {
			key = uint64(binary.NativeEndian.Uint32(aux))
			value = uint64(binary.NativeEndian.Uint32(aux[width:]))
		}
		if key == 17 && value > 0 && value <= math.MaxInt64 && boot > 0 {
			return boot, int64(value), nil
		}
		aux = aux[width*2:]
	}
	return 0, 0, errors.New("process clock unavailable")
}

func readLinuxProcess(ctx context.Context, proc fs.FS, pid int, clock linuxClock) (ScannedProcess, error) {
	if err := ctx.Err(); err != nil {
		return ScannedProcess{}, err
	}
	return readLinuxProcessStat(proc, pid, clock)
}

// A single procfs stat read is synchronous and also serves context-free identity checks.
func readLinuxProcessStat(proc fs.FS, pid int, clock linuxClock) (ScannedProcess, error) {
	return readLinuxProcessStatByName(proc, strconv.Itoa(pid), pid, clock)
}

func readLinuxProcessStatByName(proc fs.FS, pidName string, pid int, clock linuxClock) (ScannedProcess, error) {
	boot, ticks := clock.boot, clock.ticks
	data, err := fs.ReadFile(proc, pidName+"/stat")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			err = errors.Join(ErrProcessIdentityGone, err)
		}
		return ScannedProcess{}, fmt.Errorf("read stat for PID %d: %w", pid, err)
	}
	prefix, rest, ok := strings.CutLast(string(data), ")")
	if !ok {
		return ScannedProcess{}, errors.New("invalid process stat")
	}
	stateField, ppidField, pgidField, flagsField, startField, ok := parseLinuxStatFields(rest)
	if !ok {
		return ScannedProcess{}, errors.New("incomplete process stat")
	}
	ppid, err := strconv.Atoi(ppidField)
	if err != nil {
		return ScannedProcess{}, fmt.Errorf("parse parent for PID %d: %w", pid, err)
	}
	pgid, err := strconv.Atoi(pgidField)
	if err != nil {
		return ScannedProcess{}, fmt.Errorf("parse process group for PID %d: %w", pid, err)
	}
	flags, err := strconv.ParseUint(flagsField, 10, 64)
	if err != nil {
		return ScannedProcess{}, fmt.Errorf("parse flags for PID %d: %w", pid, err)
	}
	start, err := strconv.ParseInt(startField, 10, 64)
	if err != nil {
		return ScannedProcess{}, fmt.Errorf("parse start ticks for PID %d: %w", pid, err)
	}
	_, comm, _ := strings.Cut(prefix, "(")
	return ScannedProcess{
		PID:          pid,
		KernelName:   strings.Clone(comm),
		KernelToken:  clock.bootID + ":" + startField,
		PPID:         ppid,
		PGID:         pgid,
		StartedAt:    time.Unix(boot+start/ticks, (start%ticks)*int64(time.Second)/ticks).UTC(),
		Zombie:       stateField == "Z",
		KernelThread: flags&linuxPFKThread != 0,
		Ports:        []int{},
	}, nil
}

// The substring after ')' starts at field 3 (state) in /proc/<pid>/stat.
// Index 6 is field 9 (flags) and index 19 is field 22 (starttime).
func parseLinuxStatFields(rest string) (state, ppid, pgid, flags, start string, ok bool) {
	fieldIdx := 0
	for i := 0; i < len(rest); {
		for i < len(rest) && (rest[i] == ' ' || rest[i] == '\t' || rest[i] == '\n' || rest[i] == '\r') {
			i++
		}
		if i >= len(rest) {
			break
		}
		begin := i
		for i < len(rest) && rest[i] != ' ' && rest[i] != '\t' && rest[i] != '\n' && rest[i] != '\r' {
			i++
		}
		switch fieldIdx {
		case 0:
			state = rest[begin:i]
		case 1:
			ppid = rest[begin:i]
		case 2:
			pgid = rest[begin:i]
		case 6:
			flags = rest[begin:i]
		case 19:
			start = rest[begin:i]
			return state, ppid, pgid, flags, start, true
		}
		fieldIdx++
	}
	return "", "", "", "", "", false
}

// WorkingDirectory reads the current directory of one process.
func WorkingDirectory(pid int) (string, error) {
	return os.Readlink(filepath.Join(linuxProcRoot, strconv.Itoa(pid), "cwd"))
}

// ProcessOwnedByOtherUser requires all process credentials to exclude the daemon user.
// A non-dumpable process can have root-owned proc files even when its effective UID matches.
func ProcessOwnedByOtherUser(pid int) bool {
	status, err := os.ReadFile(filepath.Join(linuxProcRoot, strconv.Itoa(pid), "status"))
	return err == nil && linuxOtherProcessUser(string(status), os.Geteuid())
}

func linuxOtherProcessUser(status string, uid int) bool {
	for line := range strings.SplitSeq(status, "\n") {
		value, ok := strings.CutPrefix(line, "Uid:")
		if !ok {
			continue
		}
		ids := strings.Fields(value)
		if len(ids) != 4 {
			return false
		}
		for _, id := range ids {
			parsed, err := strconv.ParseUint(id, 10, 32)
			if err != nil || int(parsed) == uid {
				return false
			}
		}
		return true
	}
	return false
}

func scanProcessIdentity(pid int) (ScannedProcess, error) {
	clock, err := linuxProcessClock()
	if err != nil {
		return ScannedProcess{}, err
	}
	return readLinuxProcessStat(os.DirFS(linuxProcRoot), pid, clock)
}

func linuxListeners() map[string]int {
	ports := make(map[string]int)
	for _, path := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 10 || fields[3] != "0A" {
				continue
			}
			_, hex, ok := strings.Cut(fields[1], ":")
			if !ok {
				continue
			}
			port, err := strconv.ParseInt(hex, 16, 32)
			if err == nil {
				ports[fields[9]] = int(port)
			}
		}
	}
	return ports
}

func linuxProcessPorts(root string, listeners map[string]int) []int {
	ports := []int{}
	entries, err := os.ReadDir(filepath.Join(root, "fd"))
	if err != nil {
		return ports
	}
	for _, entry := range entries {
		link, err := os.Readlink(filepath.Join(root, "fd", entry.Name()))
		if err != nil {
			continue
		}
		if inode, ok := strings.CutPrefix(link, "socket:["); ok {
			if port, ok := listeners[strings.TrimSuffix(inode, "]")]; ok {
				ports = append(ports, port)
			}
		}
	}
	return ports
}

func enrichProcesses(ctx context.Context, rows []ScannedProcess) {
	listeners := linuxListeners()
	for i := range rows {
		if ctx.Err() != nil {
			return
		}
		root := fmt.Sprintf("/proc/%d", rows[i].PID)
		if cmd, e := os.ReadFile(filepath.Join(root, "cmdline")); e == nil {
			processArguments(&rows[i], strings.Split(strings.TrimRight(string(cmd), "\x00"), "\x00"))
		}
		if cwd, e := os.Readlink(filepath.Join(root, "cwd")); e == nil {
			rows[i].CWD = cwd
		}
		rows[i].Ports = linuxProcessPorts(root, listeners)
	}
}

func processArguments(p *ScannedProcess, args []string) {
	if len(args) == 0 {
		return
	}
	p.Argv0 = args[0]
	p.Command = strings.Join(args, " ")
}
