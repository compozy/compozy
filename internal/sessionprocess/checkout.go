package sessionprocess

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"golang.org/x/sys/execabs"
)

// CheckoutSnapshot keeps external directories out of process lists, observations and termination targets.
func (s *Service) CheckoutSnapshot(ctx context.Context) (Snapshot, error) {
	owners, err := s.source.Owners(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	if err := s.lockScan(ctx); err != nil {
		return Snapshot{}, err
	}
	defer s.scanGate.Release(1)
	raw, terminals, err := s.scanInputs(ctx, owners, true)
	if err != nil || !raw.Supported {
		return Snapshot{}, err
	}
	if err := readCheckoutDirectories(ctx, raw.Processes); err != nil {
		return Snapshot{}, err
	}
	scan, groups, err := s.attribute(ctx, raw, owners, terminals, true)
	if err != nil {
		return Snapshot{}, err
	}
	rows := scan.checkoutProcesses(groups)
	return Snapshot{
		Supported: true, ScannedAt: raw.ScannedAt, Duration: time.Since(raw.ScannedAt), Processes: rows,
	}, ctx.Err()
}

func (scan *attributionScan) checkoutProcesses(terminals map[int]Terminal) []Process {
	rows := make([]Process, 0, len(scan.next))
	external := make(map[string]bool)
	for _, p := range scan.byPID {
		if p.PID <= 1 || p.PID == scan.selfPID {
			continue
		}
		owner, leader := scan.leaders[p.PID]
		if !leader {
			owner = scan.next[identity(p)].Owner
		}
		terminal, inTerminal := terminals[p.PGID]
		if inTerminal {
			owner = terminal.Owner
		}
		if owner.SessionID == "" {
			// The filesystem root is the default directory for many system services.
			if !external[p.CWD] && filepath.IsAbs(p.CWD) && filepath.Dir(p.CWD) != p.CWD {
				external[p.CWD] = true
				rows = append(rows, Process{CWD: p.CWD})
			}
			continue
		}
		row := Process{PID: p.PID, CWD: p.CWD, Owner: owner}
		if !leader && p.PID == owner.LeaderPID {
			// A session marker cannot prove that a reused PID belongs to the active runtime.
			row.Owner.LeaderPID = 0
		}
		if !leader && !inTerminal {
			if ancestor, attached := scan.lookupAncestorOwner(p); attached && ancestor.SessionID == owner.SessionID {
				row.Kind = kindTool
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// Read only working directories for this scan. General enrichment also reads arguments and ports.
func readCheckoutDirectories(ctx context.Context, rows []procutil.ScannedProcess) error {
	var directories map[int]string
	if runtime.GOOS == "darwin" {
		lookup, cancel := context.WithTimeout(ctx, CaptureTimeout)
		defer cancel()
		output, err := execabs.CommandContext(lookup, "/usr/sbin/lsof", "-nP", "-d", "cwd", "-F0pn").Output()
		if err != nil {
			return fmt.Errorf("session processes: read working directories: %w", err)
		}
		directories = parseCheckoutDirectories(output)
	}
	for i := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		p := &rows[i]
		if p.Zombie || p.PID <= 1 || p.PID == os.Getpid() {
			continue
		}
		cwd := directories[p.PID]
		if runtime.GOOS == "linux" {
			path, err := os.Readlink("/proc/" + strconv.Itoa(p.PID) + "/cwd")
			if err != nil {
				continue
			}
			cwd = path
		}
		if cwd == "" {
			continue
		}
		current, err := procutil.InspectProcess(p.PID)
		if err == nil && !current.Zombie && current.StartedAt.Equal(p.StartedAt) &&
			current.KernelToken == p.KernelToken {
			p.CWD = cwd
		}
	}
	return ctx.Err()
}

// lsof terminates fields with NUL and separates records with a newline.
func parseCheckoutDirectories(output []byte) map[int]string {
	directories := make(map[int]string)
	var pid int
	for field := range bytes.SplitSeq(output, []byte{0}) {
		field = bytes.TrimPrefix(field, []byte{'\n'})
		if len(field) == 0 {
			continue
		}
		switch field[0] {
		case 'p':
			id, err := strconv.Atoi(string(field[1:]))
			if err != nil {
				pid = 0
				continue
			}
			pid = id
		case 'n':
			if pid > 1 {
				directories[pid] = string(field[1:])
			}
		}
	}
	return directories
}
