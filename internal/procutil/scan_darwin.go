package procutil

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/execabs"
	"golang.org/x/sys/unix"
)

const processScanSupported = true

// Minimum age before caching a negative (non-Compozy) procargs2 observation so
// freshly forked/exec'ing processes are never cached before settling.
const darwinNegativeCacheMinAge = 2 * time.Second

func scanProcessGroup(ctx context.Context, pgid int) ([]ScannedProcess, bool, error) {
	return scanProcesses(ctx, true, pgid)
}

// scanProcessesForExit reads the process table again after the markers. A process that died in between
// can hide a fork.
func scanProcessesForExit(ctx context.Context) ([]ScannedProcess, bool, error) {
	rows, complete, err := scanProcesses(ctx, true, 0)
	if err != nil {
		return nil, false, err
	}
	after, afterComplete, err := scanProcesses(ctx, false, 0)
	if err != nil {
		return nil, false, err
	}
	alive := make(map[int]time.Time, len(after))
	for i := range after {
		if !after[i].Zombie {
			alive[after[i].PID] = after[i].StartedAt
		}
	}
	for i := range rows {
		started, ok := alive[rows[i].PID]
		if !rows[i].Zombie && (!ok || !started.Equal(rows[i].StartedAt)) {
			return rows, false, nil
		}
	}
	return rows, complete && afterComplete, nil
}

func scanProcesses(ctx context.Context, environment bool, pgid int) ([]ScannedProcess, bool, error) {
	return scanProcessesWithCache(
		ctx,
		environment,
		pgid,
		&darwinNegativeArgsCache,
		time.Now(),
		darwinNegativeCacheMinAge,
	)
}

func scanProcessesWithCache(
	ctx context.Context,
	environment bool,
	pgid int,
	cache *darwinProcArgsCache,
	now time.Time,
	minCacheAge time.Duration,
) ([]ScannedProcess, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	var rows []unix.KinfoProc
	var err error
	if pgid > 0 {
		// Exit verification repeatedly inspects one group. Ask the kernel for
		// that group only, keeping the identity check below before attribution.
		rows, err = unix.SysctlKinfoProcSlice("kern.proc.pgrp", pgid)
	} else {
		table := acquireDarwinTable()
		defer table.release()
		rows, err = table.read()
	}
	if err != nil {
		return nil, true, fmt.Errorf("scan process table: %w", err)
	}
	result := buildDarwinProcesses(rows, pgid)
	if !environment {
		return result, true, nil
	}

	uid := os.Getuid()
	if pgid > 0 {
		if err := populateDarwinGroupEnv(ctx, rows, result, uid, pgid); err != nil {
			return nil, true, err
		}
		return result, true, nil
	}

	toInspect, cacheHits, cacheSize := cache.snapshotMatch(rows, uid)
	selfPID := os.Getpid()
	var newNegatives []darwinNegativeUpdate
	for _, idx := range toInspect {
		if err := ctx.Err(); err != nil {
			return nil, true, err
		}
		raw, readErr := unix.SysctlRaw("kern.procargs2", result[idx].PID)
		hasMarker := false
		if readErr != nil {
			// Sandboxed/SIP-protected processes owned by the user return EPERM/EINVAL from
			// kern.procargs2. Cache those unchanged long-lived identities too so full scans
			// do not re-issue failing sysctls on hundreds of OS services every 5s.
			if !errors.Is(readErr, unix.EPERM) && !errors.Is(readErr, unix.EINVAL) {
				continue
			}
		} else {
			hasMarker = darwinParseEnvAndArgs(&result[idx], raw)
		}
		if !hasMarker &&
			!result[idx].Zombie &&
			result[idx].PPID != selfPID &&
			rows[idx].Proc.P_flag&darwinProcExecFlag != 0 &&
			now.Sub(result[idx].StartedAt) >= minCacheAge {
			newNegatives = append(newNegatives, darwinNegativeUpdate{
				pid: result[idx].PID,
				id:  darwinNegativeKey(&rows[idx]),
			})
		}
	}
	cache.update(rows, uid, newNegatives, cacheHits < cacheSize)
	return result, true, nil
}

func populateDarwinGroupEnv(
	ctx context.Context,
	rows []unix.KinfoProc,
	result []ScannedProcess,
	uid int,
	pgid int,
) error {
	resIdx := 0
	for i := range rows {
		row := &rows[i]
		if int(row.Eproc.Pgid) != pgid {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// Retain inaccessible members too: a group signal requires proven ownership of every member.
		if int(row.Eproc.Ucred.Uid) == uid {
			raw, readErr := unix.SysctlRaw("kern.procargs2", result[resIdx].PID)
			if readErr == nil {
				darwinParseEnvAndArgs(&result[resIdx], raw)
			} else if !errors.Is(readErr, unix.ESRCH) {
				result[resIdx].AttributionUnreadable = true
			}
		} else {
			result[resIdx].AttributionUnreadable = true
		}
		resIdx++
	}
	return nil
}

// buildDarwinProcesses converts kernel rows while packing all P_comm strings into
// one shared buffer to avoid one heap string allocation per host process.
func buildDarwinProcesses(rows []unix.KinfoProc, pgid int) []ScannedProcess {
	result := make([]ScannedProcess, 0, len(rows))
	type commSpan struct{ off, length int }
	spans := make([]commSpan, 0, len(rows))
	commBuf := make([]byte, 0, len(rows)*12)
	for i := range rows {
		row := &rows[i]
		if pgid > 0 && int(row.Eproc.Pgid) != pgid {
			continue
		}
		comm := row.Proc.P_comm[:]
		n := bytes.IndexByte(comm, 0)
		if n < 0 {
			n = len(comm)
		}
		off := len(commBuf)
		commBuf = append(commBuf, comm[:n]...)
		spans = append(spans, commSpan{off: off, length: n})
		result = append(result, ScannedProcess{
			PID:       int(row.Proc.P_pid),
			PPID:      int(row.Eproc.Ppid),
			PGID:      int(row.Eproc.Pgid),
			StartedAt: time.Unix(row.Proc.P_starttime.Sec, int64(row.Proc.P_starttime.Usec)*1000).UTC(),
			Zombie:    row.Proc.P_stat == darwinZombieState,
			Ports:     []int{},
		})
	}
	commStr := string(commBuf)
	for i, span := range spans {
		result[i].Argv0 = commStr[span.off : span.off+span.length]
		result[i].KernelName = result[i].Argv0
	}
	return result
}

func darwinProcess(row *unix.KinfoProc) ScannedProcess {
	comm := unix.ByteSliceToString(row.Proc.P_comm[:])
	return ScannedProcess{
		PID:        int(row.Proc.P_pid),
		PPID:       int(row.Eproc.Ppid),
		PGID:       int(row.Eproc.Pgid),
		StartedAt:  time.Unix(row.Proc.P_starttime.Sec, int64(row.Proc.P_starttime.Usec)*1000).UTC(),
		Argv0:      comm,
		KernelName: comm,
		Zombie:     row.Proc.P_stat == darwinZombieState,
		Ports:      []int{},
	}
}

func darwinParseEnvAndArgs(p *ScannedProcess, raw []byte) bool {
	if len(raw) < 4 || !bytes.Contains(raw, compozyEnvMarkerPrefix) {
		return false
	}
	execBytes, argsBytes, envBytes, argc, ok := splitDarwinProcArgs2(raw)
	if !ok {
		return false
	}
	processMarkers(p, envBytes)
	hasMarker := p.SessionID != "" || p.RemoteConnector || p.Home != "" || p.Profile != "" || p.Workspace != ""
	if !hasMarker {
		return false
	}
	darwinSetCommandFromArgs(p, argsBytes, argc)
	if p.RemoteConnector {
		p.ConnectorExecutable = string(execBytes)
	}
	return true
}

func darwinPopulateCommand(p *ScannedProcess) {
	raw, err := unix.SysctlRaw("kern.procargs2", p.PID)
	if err != nil {
		return
	}
	_, argsBytes, _, argc, ok := splitDarwinProcArgs2(raw)
	if !ok {
		return
	}
	darwinSetCommandFromArgs(p, argsBytes, argc)
}

func splitDarwinProcArgs2(raw []byte) (execBytes, argsBytes, envBytes []byte, argc int, ok bool) {
	if len(raw) < 4 {
		return nil, nil, nil, 0, false
	}
	argc = int(binary.NativeEndian.Uint32(raw[:4]))
	rest := raw[4:]
	end := bytes.IndexByte(rest, 0)
	if end < 0 || argc < 1 {
		return nil, nil, nil, 0, false
	}
	execBytes = rest[:end]
	rest = bytes.TrimLeft(rest[end+1:], "\x00")
	argsStart := rest
	consumed := 0
	for range argc {
		end = bytes.IndexByte(rest, 0)
		if end < 0 {
			return nil, nil, nil, 0, false
		}
		consumed += end + 1
		rest = rest[end+1:]
	}
	return execBytes, argsStart[:consumed], rest, argc, true
}

func darwinSetCommandFromArgs(p *ScannedProcess, argsBytes []byte, argc int) {
	if argc < 1 || len(argsBytes) == 0 {
		return
	}
	var builder strings.Builder
	builder.Grow(len(argsBytes))
	rest := argsBytes
	for i := range argc {
		end := bytes.IndexByte(rest, 0)
		if end < 0 {
			return
		}
		arg := rest[:end]
		if i == 0 {
			p.Argv0 = string(arg)
		} else {
			builder.WriteByte(' ')
		}
		builder.Write(arg)
		rest = rest[end+1:]
	}
	p.Command = builder.String()
}

// ProcessOwnedByOtherUser requires every kernel UID to exclude the daemon user.
func ProcessOwnedByOtherUser(pid int) bool {
	row, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	return err == nil && row != nil && int(row.Proc.P_pid) == pid && darwinOtherProcessUser(row, os.Geteuid())
}

func darwinOtherProcessUser(row *unix.KinfoProc, uid int) bool {
	return int(row.Eproc.Ucred.Uid) != uid && int(row.Eproc.Pcred.P_ruid) != uid &&
		int(row.Eproc.Pcred.P_svuid) != uid
}

func scanProcessIdentity(pid int) (ScannedProcess, error) {
	row, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if errors.Is(err, unix.ESRCH) || (err != nil && errors.Is(unix.Kill(pid, 0), unix.ESRCH)) ||
		(err == nil && row.Proc.P_pid == 0) {
		return ScannedProcess{}, ErrProcessIdentityGone
	}
	if err != nil {
		return ScannedProcess{}, err
	}
	return darwinProcess(row), nil
}

// lsof is a bounded, best-effort fallback for cwd and TCP listeners without a cgo dependency.
func darwinProcessFiles(ctx context.Context, rows []ScannedProcess) {
	ids := make([]string, 0, len(rows))
	byPID := make(map[int]int, len(rows))
	for i, p := range rows {
		if p.SessionID != "" && !p.Zombie {
			ids = append(ids, strconv.Itoa(p.PID))
			byPID[p.PID] = i
		}
	}
	if len(ids) == 0 {
		return
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := execabs.CommandContext(lookupCtx, "/usr/sbin/lsof", "-nP", "-a", "-p", strings.Join(ids, ","), "-FpcftnT")
	output, err := cmd.Output()
	if err != nil && len(output) == 0 {
		return
	}
	parseDarwinProcessFiles(output, rows, byPID)
}

func parseDarwinProcessFiles(output []byte, rows []ScannedProcess, byPID map[int]int) {
	index := -1
	fd := ""
	port := 0
	listening := false
	flush := func() {
		if index >= 0 && port > 0 && listening {
			rows[index].Ports = append(rows[index].Ports, port)
		}
		port = 0
		listening = false
	}
	for line := range strings.SplitSeq(string(output), "\n") {
		if len(line) < 2 {
			continue
		}
		switch line[0] {
		case 'p':
			flush()
			pid, e := strconv.Atoi(line[1:])
			index = -1
			if i, ok := byPID[pid]; e == nil && ok {
				index = i
			}
		case 'f':
			flush()
			fd = line[1:]
		case 'n':
			if index < 0 {
				continue
			}
			if fd == "cwd" {
				rows[index].CWD = line[1:]
				continue
			}
			if _, value, ok := strings.CutLast(line, ":"); ok {
				if n, e := strconv.Atoi(value); e == nil {
					port = n
				}
			}
		case 'T':
			if line == "TST=LISTEN" {
				listening = true
			}
		}
	}
	flush()
}

func enrichProcesses(ctx context.Context, rows []ScannedProcess) {
	if len(rows) == 0 {
		return
	}
	for i := range rows {
		if ctx.Err() != nil {
			return
		}
		if rows[i].Command == "" && !rows[i].Zombie {
			darwinPopulateCommand(&rows[i])
		}
	}
	darwinProcessFiles(ctx, rows)
}
