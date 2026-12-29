package procutil

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"golang.org/x/sys/unix"
)

// P_EXEC from macOS <sys/proc.h>: process has completed at least one execve(2).
const darwinProcExecFlag int32 = 0x00004000

type darwinNegativeIdentity struct {
	startSec  int64
	startUsec int32
	comm      [17]byte
	uid       uint32
}

type darwinNegativeUpdate struct {
	pid int
	id  darwinNegativeIdentity
}

type darwinProcArgsCache struct {
	mu      sync.RWMutex
	entries map[int]darwinNegativeIdentity
}

var darwinNegativeArgsCache darwinProcArgsCache

func darwinNegativeKey(row *unix.KinfoProc) darwinNegativeIdentity {
	return darwinNegativeIdentity{
		startSec:  row.Proc.P_starttime.Sec,
		startUsec: row.Proc.P_starttime.Usec,
		comm:      row.Proc.P_comm,
		uid:       row.Eproc.Ucred.Uid,
	}
}

func (c *darwinProcArgsCache) snapshotMatch(
	rows []unix.KinfoProc,
	uid int,
) (toInspect []int, cacheHits int, cacheSize int) {
	c.mu.RLock()
	entries := c.entries
	cacheSize = len(entries)
	toInspect = make([]int, 0, min(len(rows), 32))
	for i := range rows {
		row := &rows[i]
		if int(row.Eproc.Ucred.Uid) != uid {
			continue
		}
		if entries != nil {
			if cached, ok := entries[int(row.Proc.P_pid)]; ok && cached == darwinNegativeKey(row) {
				cacheHits++
				continue
			}
		}
		toInspect = append(toInspect, i)
	}
	c.mu.RUnlock()
	return toInspect, cacheHits, cacheSize
}

func (c *darwinProcArgsCache) update(
	rows []unix.KinfoProc,
	uid int,
	newNegatives []darwinNegativeUpdate,
	needsPrune bool,
) {
	if !needsPrune && len(newNegatives) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if needsPrune {
		next := make(map[int]darwinNegativeIdentity, len(c.entries)+len(newNegatives))
		for i := range rows {
			row := &rows[i]
			if int(row.Eproc.Ucred.Uid) != uid {
				continue
			}
			pid := int(row.Proc.P_pid)
			if cached, ok := c.entries[pid]; ok && cached == darwinNegativeKey(row) {
				next[pid] = cached
			}
		}
		for _, upd := range newNegatives {
			next[upd.pid] = upd.id
		}
		c.entries = next
		return
	}
	if c.entries == nil {
		c.entries = make(map[int]darwinNegativeIdentity, len(newNegatives))
	}
	for _, upd := range newNegatives {
		c.entries[upd.pid] = upd.id
	}
}

func scanProcessDescendants(ctx context.Context, roots, watched []int) ([]ScannedProcess, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if len(roots) == 0 {
		return scanDarwinWatchedOnly(ctx, watched)
	}
	table := acquireDarwinTable()
	defer table.release()
	rows, err := table.read()
	if err != nil {
		return nil, true, fmt.Errorf("scan process table: %w", err)
	}
	return filterDarwinDescendants(rows, roots, watched), true, nil
}

func scanDarwinWatchedOnly(ctx context.Context, watched []int) ([]ScannedProcess, bool, error) {
	if len(watched) == 0 {
		return []ScannedProcess{}, true, nil
	}
	result := make([]ScannedProcess, 0, len(watched))
	seen := make(map[int]struct{}, len(watched))
	for _, pid := range watched {
		if err := ctx.Err(); err != nil {
			return nil, true, err
		}
		if pid <= 0 {
			continue
		}
		if _, dup := seen[pid]; dup {
			continue
		}
		seen[pid] = struct{}{}
		p, err := scanProcessIdentity(pid)
		if errors.Is(err, ErrProcessIdentityGone) {
			continue
		}
		if err != nil {
			return nil, true, fmt.Errorf("scan watched process %d: %w", pid, err)
		}
		result = append(result, p)
	}
	return result, true, nil
}

const (
	darwinDescendantUnknown uint8 = iota
	darwinDescendantOutside
	darwinDescendantMatch
	darwinDescendantVisiting
)

// darwinTreeScratch is the working memory of one walk over the process table. The walk clears it
// before use, so nothing from an earlier table reaches a result.
type darwinTreeScratch struct {
	indexByPID map[int]int
	state      []uint8
	trail      []int
}

var darwinTreeScratchPool = sync.Pool{New: func() any {
	return &darwinTreeScratch{indexByPID: make(map[int]int)}
}}

func (s *darwinTreeScratch) reset(rows int) {
	clear(s.indexByPID)
	s.state = slices.Grow(s.state[:0], rows)[:rows]
	clear(s.state)
}

func filterDarwinDescendants(rows []unix.KinfoProc, roots, watched []int) []ScannedProcess {
	rootSet := make(map[int]struct{}, len(roots))
	wantSet := make(map[int]struct{}, len(roots)+len(watched))
	for _, pid := range roots {
		if pid > 1 {
			rootSet[pid] = struct{}{}
			wantSet[pid] = struct{}{}
		}
	}
	for _, pid := range watched {
		if pid > 0 {
			wantSet[pid] = struct{}{}
		}
	}
	scratch, ok := darwinTreeScratchPool.Get().(*darwinTreeScratch)
	if !ok {
		scratch = &darwinTreeScratch{indexByPID: make(map[int]int, len(rows))}
	}
	defer darwinTreeScratchPool.Put(scratch)
	scratch.reset(len(rows))
	indexByPID, state := scratch.indexByPID, scratch.state
	for i := range rows {
		indexByPID[int(rows[i].Proc.P_pid)] = i
	}
	for i := range rows {
		if state[i] == darwinDescendantUnknown {
			scratch.trail = markDarwinDescendantChain(i, rows, rootSet, indexByPID, state, scratch.trail[:0])
		}
	}

	result := make([]ScannedProcess, 0, len(wantSet)+8)
	for i := range rows {
		pid := int(rows[i].Proc.P_pid)
		if state[i] == darwinDescendantMatch {
			result = append(result, darwinProcess(&rows[i]))
			continue
		}
		if _, wanted := wantSet[pid]; wanted {
			result = append(result, darwinProcess(&rows[i]))
		}
	}
	return result
}

func markDarwinDescendantChain(
	start int,
	rows []unix.KinfoProc,
	rootSet map[int]struct{},
	indexByPID map[int]int,
	state []uint8,
	trail []int,
) []int {
	cur := start
	outcome := darwinDescendantOutside
	for {
		if s := state[cur]; s != darwinDescendantUnknown {
			if s == darwinDescendantMatch {
				outcome = darwinDescendantMatch
			}
			break
		}
		if _, isRoot := rootSet[int(rows[cur].Proc.P_pid)]; isRoot {
			outcome = darwinDescendantMatch
			break
		}
		state[cur] = darwinDescendantVisiting
		trail = append(trail, cur)
		ppid := int(rows[cur].Eproc.Ppid)
		parentIdx, ok := indexByPID[ppid]
		if ppid <= 1 || !ok || darwinStartedAfter(&rows[parentIdx], &rows[cur]) {
			break
		}
		if _, isRoot := rootSet[ppid]; isRoot {
			outcome = darwinDescendantMatch
			break
		}
		cur = parentIdx
	}
	for _, idx := range trail {
		state[idx] = outcome
	}
	return trail
}

func darwinStartedAfter(a, b *unix.KinfoProc) bool {
	if a.Proc.P_starttime.Sec != b.Proc.P_starttime.Sec {
		return a.Proc.P_starttime.Sec > b.Proc.P_starttime.Sec
	}
	return a.Proc.P_starttime.Usec > b.Proc.P_starttime.Usec
}
