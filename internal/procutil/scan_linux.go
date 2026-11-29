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

const linuxProcRoot = "/proc"

func scanProcesses(ctx context.Context, environment bool, pgid int) ([]ScannedProcess, bool, error) {
	clock, err := linuxProcessClock()
	if err != nil {
		return nil, true, err
	}
	rows, err := readLinuxProcesses(ctx, os.DirFS(linuxProcRoot), clock, environment, pgid)
	return rows, true, err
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
	return readLinuxProcessGroup(ctx, os.DirFS(linuxProcRoot), clock, pgid)
}

func readLinuxProcessGroup(
	ctx context.Context, proc fs.FS, clock linuxClock, pgid int,
) ([]ScannedProcess, bool, error) {
	before, err := readLinuxForkCount(proc)
	if err != nil {
		return nil, false, err
	}
	rows, err := readLinuxProcesses(ctx, proc, clock, true, pgid)
	if err != nil {
		return nil, false, err
	}
	// A fork can replace a listed PID with a descendant that enumeration missed.
	after, err := readLinuxForkCount(proc)
	return rows, err == nil && before == after, err
}

func readLinuxForkCount(proc fs.FS) (uint64, error) {
	data, err := fs.ReadFile(proc, "stat")
	if err != nil {
		return 0, fmt.Errorf("read process fork count: %w", err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "processes "); ok {
			count, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
			if err != nil {
				return 0, fmt.Errorf("parse process fork count: %w", err)
			}
			return count, nil
		}
	}
	return 0, errors.New("process fork count unavailable")
}

func readLinuxProcesses(
	ctx context.Context, proc fs.FS, clock linuxClock, environment bool, pgid int,
) ([]ScannedProcess, error) {
	entries, err := fs.ReadDir(proc, ".")
	if err != nil {
		return nil, fmt.Errorf("read process directory: %w", err)
	}
	rows := make([]ScannedProcess, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		p, err := readLinuxProcess(ctx, proc, pid, clock)
		if err != nil || (pgid > 0 && p.PGID != pgid) {
			continue
		}
		if environment {
			if env, e := fs.ReadFile(proc, entry.Name()+"/environ"); e == nil {
				processMarkers(&p, env)
				if p.RemoteConnector {
					executable, err := fs.ReadLink(proc, entry.Name()+"/exe")
					if err == nil {
						p.ConnectorExecutable = executable
					}
				}
			} else if pgid > 0 && !errors.Is(e, fs.ErrNotExist) && !errors.Is(e, syscall.ESRCH) {
				p.AttributionUnreadable = true
			}
		}

		rows = append(rows, p)
	}
	return rows, ctx.Err()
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
	boot, ticks := clock.boot, clock.ticks
	data, err := fs.ReadFile(proc, strconv.Itoa(pid)+"/stat")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			err = errors.Join(ErrProcessIdentityGone, err)
		}
		return ScannedProcess{}, fmt.Errorf("read stat for PID %d: %w", pid, err)
	}
	_, rest, ok := strings.CutLast(string(data), ")")
	if !ok {
		return ScannedProcess{}, errors.New("invalid process stat")
	}
	fields := strings.Fields(rest)
	if len(fields) < 20 {
		return ScannedProcess{}, errors.New("incomplete process stat")
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return ScannedProcess{}, fmt.Errorf("parse parent for PID %d: %w", pid, err)
	}
	pgid, err := strconv.Atoi(fields[2])
	if err != nil {
		return ScannedProcess{}, fmt.Errorf("parse process group for PID %d: %w", pid, err)
	}
	start, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return ScannedProcess{}, fmt.Errorf("parse start ticks for PID %d: %w", pid, err)
	}
	return ScannedProcess{
		PID:         pid,
		KernelToken: clock.bootID + ":" + fields[19],
		PPID:        ppid,
		PGID:        pgid,
		StartedAt:   time.Unix(boot+start/ticks, (start%ticks)*int64(time.Second)/ticks).UTC(),
		Zombie:      fields[0] == "Z",
		Ports:       []int{},
	}, nil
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
