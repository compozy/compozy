package sessionprocess

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

// CheckoutSnapshot keeps external directories out of process lists, observations and termination targets.
func (s *Service) CheckoutSnapshot(ctx context.Context) (Snapshot, error) {
	owners, err := s.source.Owners(ctx)
	if err := checkoutScanError(ctx, "read owners", err); err != nil {
		return Snapshot{}, err
	}
	raw, observations, incomplete, err := s.checkoutInputs(ctx, owners)
	if err != nil || !raw.Supported {
		return Snapshot{}, err
	}
	terminals, err := s.source.Terminals(ctx)
	if err := checkoutScanError(ctx, "read terminal owners", err); err != nil {
		return Snapshot{}, err
	}
	scan, groups, err := s.attribute(ctx, raw, owners, terminals, true, observations)
	if err := checkoutScanError(ctx, "process attribution", err); err != nil {
		return Snapshot{}, err
	}
	snapshot := scan.checkoutSnapshot(groups, raw.ScannedAt, incomplete)
	if err := checkoutScanError(ctx, "process attribution", nil); err != nil {
		return Snapshot{}, err
	}
	return snapshot, nil
}

func (s *Service) checkoutInputs(
	ctx context.Context, owners []Owner,
) (procutil.ProcessSnapshot, map[Identity]Observation, bool, error) {
	if err := s.lockScan(ctx); err != nil {
		return procutil.ProcessSnapshot{}, nil, true, fmt.Errorf(
			"session processes: wait for scan gate (lockScan): %w",
			err,
		)
	}
	defer s.scanGate.Release(1)
	probe := s.processProbe()
	raw, err := probe.scanTable(ctx, owners, nil, true)
	if err := checkoutScanError(ctx, "read process table", err); err != nil || !raw.Supported {
		return procutil.ProcessSnapshot{}, nil, true, err
	}
	rows, incomplete, err := probe.checkoutDirectories(ctx, raw.Processes)
	raw.Processes = rows
	if err := checkoutScanError(ctx, "read working directories", err); err != nil {
		return procutil.ProcessSnapshot{}, nil, true, err
	}
	// Keep the immutable ownership evidence for this table across later publications.
	s.mu.RLock()
	observations, pending := s.observations, s.pending
	// An earlier table can still contain the only link to a newly detached child.
	incomplete = incomplete || !raw.Complete || s.attributing
	s.mu.RUnlock()
	// A partial refresh can omit a live writer. Attribution verifies both sets against this table.
	if len(observations) == 0 {
		observations = pending
	} else if len(pending) > 0 {
		observations = maps.Clone(observations)
		maps.Copy(observations, pending)
	}
	return raw, observations, incomplete, nil
}

func checkoutScanError(ctx context.Context, step string, err error) error {
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("session processes: %s: %w", step, err)
	}
	return nil
}

func (*Service) checkoutDirectories(
	ctx context.Context,
	rows []procutil.ScannedProcess,
) ([]procutil.ScannedProcess, bool, error) {
	return collectCheckoutDirectories(
		ctx,
		rows,
		procutil.WorkingDirectory,
		procutil.InspectProcess,
		procutil.ProcessOwnedByOtherUser,
	)
}

func (scan *attributionScan) checkoutSnapshot(terminals map[int]Terminal, at time.Time, incomplete bool) Snapshot {
	rows := scan.checkoutProcesses(terminals)
	// A session or terminal can retain a child after it changes user.
	incomplete = incomplete || slices.ContainsFunc(rows, func(p Process) bool { return p.CWD == "" })
	return Snapshot{
		Supported: true, Incomplete: incomplete, ScannedAt: at,
		Duration: time.Since(at), Processes: rows,
	}
}

func (scan *attributionScan) checkoutProcesses(terminals map[int]Terminal) []Process {
	rows := make([]Process, 0, len(scan.next))
	external := make(map[string]bool)
	for _, p := range scan.byPID {
		if p.PID <= 0 || p.PID == scan.selfPID {
			continue
		}
		owner, leader := scan.leaders[p.PID]
		if !leader {
			owner = scan.next[identity(*p)].Owner
		}
		terminal, inTerminal := terminals[p.PGID]
		if inTerminal {
			owner = terminal.Owner
		}
		if owner.SessionID == "" && !inTerminal {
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
			if ancestor, attached := scan.lookupAncestorOwner(*p); attached && ancestor.SessionID == owner.SessionID {
				row.Kind = kindTool
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// Read only working directories for this scan. General enrichment also reads arguments and ports.
func collectCheckoutDirectories(
	ctx context.Context, rows []procutil.ScannedProcess,
	read func(int) (string, error), inspect func(int) (procutil.ScannedProcess, error), otherUser func(int) bool,
) ([]procutil.ScannedProcess, bool, error) {
	verified := rows[:0]
	incomplete := false
	for i := range rows {
		if err := ctx.Err(); err != nil {
			return nil, true, err
		}
		p := &rows[i]
		if p.Zombie || p.KernelThread || p.PID <= 0 {
			continue
		}
		if p.PID == os.Getpid() {
			verified = append(verified, *p) // Keep the daemon group protected during attribution.
			continue
		}
		cwd, readErr := read(p.PID)
		err := verifyCheckoutDirectory(p, cwd, readErr, inspect, otherUser)
		if err == nil {
			verified = append(verified, *p)
		} else if !errors.Is(err, procutil.ErrProcessIdentityGone) {
			incomplete = true
		}
	}
	return verified, incomplete, ctx.Err()
}

var errCheckoutScanIncomplete = errors.New("session processes: incomplete checkout scan")

// Read credentials between identity checks. A reused PID cannot exempt a process.
func verifyCheckoutDirectory(
	p *procutil.ScannedProcess, cwd string, readErr error,
	inspect func(int) (procutil.ScannedProcess, error), otherUser func(int) bool,
) error {
	unreadable := readErr != nil || !filepath.IsAbs(cwd)
	// A sandboxed process of the same user, such as a browser renderer, can deny its directory.
	// Without a session marker it is as opaque as a process of another user.
	denied := errors.Is(readErr, os.ErrPermission)
	foreign := unreadable && p.SessionID == "" && (denied || otherUser(p.PID))
	current, err := inspect(p.PID)
	if errors.Is(err, procutil.ErrProcessIdentityGone) || procutil.IsProcessMissingError(err) ||
		errors.Is(err, os.ErrNotExist) || (err == nil && current.Zombie) {
		return procutil.ErrProcessIdentityGone
	}
	if err != nil || current.PID != p.PID ||
		!current.StartedAt.Equal(p.StartedAt) || current.KernelToken != p.KernelToken ||
		(p.StartedAt.IsZero() && p.KernelToken == "") {
		return errCheckoutScanIncomplete
	}
	if unreadable {
		if !foreign {
			return errCheckoutScanIncomplete
		}
		// Retain the process until ancestry and terminal attribution can exclude it.
		cwd = ""
	}
	p.CWD = cwd
	return nil
}
