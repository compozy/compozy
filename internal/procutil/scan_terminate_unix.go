//go:build darwin || linux

package procutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"syscall"
	"time"
)

const (
	terminationDone     = "terminated"
	terminationExited   = "already_exited"
	terminationMismatch = "identity_mismatch"
	terminationFailed   = "failed"
	terminationUnproven = "unproven"
)

type ProcessTermination struct {
	Outcome string
	Err     error
}

// terminationKey names one process across the targets of a batch.
type terminationKey struct {
	pid       int
	startedAt int64
}

// signaledTermination is a target of a batch that waits for the exit of its members.
type signaledTermination struct {
	members []ScannedProcess
	result  *ProcessTermination
}

// TerminateScannedProcesses stops the targets in order and returns one outcome for each of them. They share one
// machine scan and one grace period, and a process that several targets reach gets one SIGTERM. It never uses the
// launch-time skew tolerance for user-selected process identities.
func TerminateScannedProcesses(
	ctx context.Context,
	targets []ScannedTermination,
	grace time.Duration,
) []ProcessTermination {
	results := make([]ProcessTermination, len(targets))
	pending := make([]int, 0, len(targets))
	for i := range targets {
		if settled := checkTerminationTarget(targets[i].Process); settled != nil {
			results[i] = *settled
			continue
		}
		pending = append(pending, i)
	}
	if len(pending) == 0 {
		return results
	}
	snapshot, err := ScanProcesses(ctx)
	if err != nil {
		for _, i := range pending {
			results[i] = ProcessTermination{Outcome: terminationUnproven, Err: err}
		}
		return results
	}
	signaled := make(map[terminationKey]bool)
	waiting := make([]signaledTermination, 0, len(pending))
	for _, i := range pending {
		members, settled := terminationMembers(snapshot, targets[i])
		if settled != nil {
			results[i] = *settled
			continue
		}
		// A process can join a group after any snapshot. Signal the verified members
		// individually so a late joiner never inherits this operation's authority.
		if err := terminateMembersOnce(ctx, members, signaled); err != nil {
			results[i] = ProcessTermination{Outcome: terminationFailed, Err: err}
			continue
		}
		waiting = append(waiting, signaledTermination{members: members, result: &results[i]})
	}
	awaitGracefulScannedExits(ctx, waiting, grace)
	return results
}

// checkTerminationTarget returns the outcome of a target that needs no signal or must not get one.
func checkTerminationTarget(target ScannedProcess) *ProcessTermination {
	if target.PID <= 1 || target.PID == os.Getpid() || target.PGID == syscall.Getpgrp() || target.SessionID == "" {
		return &ProcessTermination{Outcome: terminationFailed, Err: errors.New("protected or unattributed process")}
	}
	_, settled := observeTerminationTarget(target)
	return settled
}

// observeTerminationTarget reads the live process of a target, or returns the outcome when the exact identity is
// gone or unreadable.
func observeTerminationTarget(target ScannedProcess) (ScannedProcess, *ProcessTermination) {
	observed, err := scanProcessIdentity(target.PID)
	switch {
	case errors.Is(err, ErrProcessIdentityGone), err == nil && observed.Zombie:
		return observed, &ProcessTermination{Outcome: terminationExited}
	case err != nil:
		return observed, &ProcessTermination{Outcome: terminationUnproven, Err: err}
	case !observed.StartedAt.Equal(target.StartedAt):
		return observed, &ProcessTermination{Outcome: terminationMismatch}
	}
	return observed, nil
}

// terminationMembers selects the processes that a signal for the target reaches, or returns its outcome.
func terminationMembers(
	snapshot ProcessSnapshot,
	target ScannedTermination,
) ([]ScannedProcess, *ProcessTermination) {
	// Recheck the anchor after snapshot acquisition: another target of the batch can take it along when it ends.
	observed, settled := observeTerminationTarget(target.Process)
	if settled != nil {
		return nil, settled
	}
	if observed.PGID == syscall.Getpgrp() {
		return nil, &ProcessTermination{
			Outcome: terminationFailed, Err: errors.New("process moved into protected group"),
		}
	}
	members, valid := scannedSignalMembers(snapshot, target.Process, target.Lineage)
	if !valid {
		return nil, &ProcessTermination{
			Outcome: terminationUnproven, Err: errors.New("process attribution changed"),
		}
	}
	if observed.PGID != target.Process.PGID {
		members = []ScannedProcess{target.Process}
	}
	return members, nil
}

// terminateMembersOnce skips a process that already got SIGTERM in this batch: many programs treat a second one
// as a request to quit without cleanup.
func terminateMembersOnce(ctx context.Context, members []ScannedProcess, signaled map[terminationKey]bool) error {
	for i := range members {
		key := terminationKey{pid: members[i].PID, startedAt: members[i].StartedAt.UnixNano()}
		if signaled[key] {
			continue
		}
		if err := signalScannedMembers(ctx, members[i:i+1], syscall.SIGTERM, false); err != nil {
			return err
		}
		signaled[key] = true
	}
	return nil
}

func scannedSignalMembers(snapshot ProcessSnapshot, target ScannedProcess, lineage bool) ([]ScannedProcess, bool) {
	attributed := false
	for _, p := range snapshot.Processes {
		if p.PID == target.PID && p.StartedAt.Equal(target.StartedAt) && p.SessionID == target.SessionID &&
			p.Home == target.Home {
			attributed = true
			break
		}
	}
	if !attributed && !lineage {
		return nil, false
	}
	members := []ScannedProcess{target}
	// A group leader is an anchor; unreadable or foreign members force a PID-only signal.
	if !lineage && target.PID == target.PGID && target.PGID > 1 {
		safe := true
		group := []ScannedProcess{}
		for _, p := range snapshot.Processes {
			if p.PGID != target.PGID || p.Zombie {
				continue
			}
			if p.SessionID != target.SessionID || p.Home != target.Home || p.PID == os.Getpid() {
				safe = false
				break
			}
			group = append(group, p)
		}
		if safe && len(group) > 0 {
			members = group
		}
	}
	return members, true
}

// awaitGracefulScannedExit waits for one target that already got SIGTERM.
func awaitGracefulScannedExit(ctx context.Context, members []ScannedProcess, grace time.Duration) ProcessTermination {
	var result ProcessTermination
	awaitGracefulScannedExits(ctx, []signaledTermination{{members: members, result: &result}}, grace)
	return result
}

// awaitGracefulScannedExits settles each target when its members are gone. After the grace period, it kills the
// members that remain and waits one more second for all of them.
func awaitGracefulScannedExits(ctx context.Context, waiting []signaledTermination, grace time.Duration) {
	survivors := pollScannedExits(ctx, waiting, grace, 50*time.Millisecond)
	survivors = slices.DeleteFunc(survivors, func(target signaledTermination) bool {
		err := signalScannedMembers(ctx, target.members, syscall.SIGKILL, false)
		if err != nil {
			*target.result = ProcessTermination{Outcome: terminationUnproven, Err: err}
		}
		return err != nil
	})
	for _, target := range pollScannedExits(ctx, survivors, time.Second, 20*time.Millisecond) {
		*target.result = ProcessTermination{Outcome: terminationUnproven}
	}
}

// pollScannedExits returns the targets that still have a live member at the limit.
func pollScannedExits(
	ctx context.Context,
	waiting []signaledTermination,
	limit, interval time.Duration,
) []signaledTermination {
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	poll := time.NewTicker(interval)
	defer poll.Stop()
	for {
		waiting = slices.DeleteFunc(waiting, func(target signaledTermination) bool {
			gone, err := scannedMembersGone(target.members)
			switch {
			case err != nil:
				*target.result = ProcessTermination{Outcome: terminationUnproven, Err: err}
			case gone:
				*target.result = ProcessTermination{Outcome: terminationDone}
			}
			return gone || err != nil
		})
		if len(waiting) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			for _, target := range waiting {
				*target.result = ProcessTermination{Outcome: terminationUnproven, Err: ctx.Err()}
			}
			return nil
		case <-deadline.C:
			return waiting
		case <-poll.C:
		}
	}
}

// SignalScannedGroupMembers signals individual identities that still belong to the scanned group.
func SignalScannedGroupMembers(ctx context.Context, members []ScannedProcess, signal syscall.Signal) error {
	return signalScannedMembers(ctx, members, signal, true)
}

func signalScannedMembers(
	ctx context.Context, members []ScannedProcess, signal syscall.Signal, requireGroup bool,
) error {
	for _, p := range members {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := signalScannedMember(ctx, p, signal, requireGroup); err != nil {
			return fmt.Errorf("signal process %d with %s: %w", p.PID, signal, err)
		}
	}
	return nil
}

func signalScannedMember(ctx context.Context, p ScannedProcess, signal syscall.Signal, requireGroup bool) (err error) {
	if p.PID <= 1 || p.PID == os.Getpid() {
		return errors.New("protected process")
	}
	// Open the Linux pidfd before checking the identity that it will signal.
	process, err := os.FindProcess(p.PID)
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, process.Release()) }()
	current, err := scanProcessIdentity(p.PID)
	if errors.Is(err, ErrProcessIdentityGone) {
		return nil
	}
	if err != nil {
		return err
	}
	if current.Zombie || !current.StartedAt.Equal(p.StartedAt) ||
		(p.KernelToken != "" && current.KernelToken != p.KernelToken) ||
		(requireGroup && current.PGID != p.PGID) {
		return nil
	}
	if current.PGID == syscall.Getpgrp() {
		return errors.New("process moved into protected group")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := process.Signal(signal); err != nil && !errors.Is(err, os.ErrProcessDone) && !IsProcessMissingError(err) {
		return err
	}
	return nil
}

func scannedMembersGone(members []ScannedProcess) (bool, error) {
	gone := true
	for _, p := range members {
		observed, err := scanProcessIdentity(p.PID)
		if errors.Is(err, ErrProcessIdentityGone) {
			continue
		}
		if err != nil {
			return false, err
		}
		if !observed.Zombie && observed.StartedAt.Equal(p.StartedAt) {
			gone = false
		}
	}
	return gone, nil
}
