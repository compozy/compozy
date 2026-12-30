//go:build !windows

package procutil

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	linuxOS  = "linux"
	darwinOS = "darwin"

	processGroupPollInterval  = 10 * time.Millisecond
	processGroupDrainDeadline = 250 * time.Millisecond
)

var errProcessGroupEnumerationUnavailable = errors.New("process group enumeration unavailable")

type processGroupMember struct {
	pid   int
	state string
}

// ConfigureCommandSession starts the command in a new Unix session.
func ConfigureCommandSession(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
}

// ConfigureCommandTerminalSession starts the command in a new session with a controlling terminal.
func ConfigureCommandTerminalSession(cmd *exec.Cmd) {
	ConfigureCommandSession(cmd)
	if cmd == nil {
		return
	}
	cmd.SysProcAttr.Setctty = true
}

// ConfigureCommandProcessGroup starts the command in its own process group so
// callers can signal and observe the full descendant tree.
func ConfigureCommandProcessGroup(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// RegisterCommandProcessGroup keeps Unix parity with Windows job registration.
func RegisterCommandProcessGroup(_ *exec.Cmd) error {
	return nil
}

// ReleaseCommandProcessGroup has no effect because Unix group registration holds no handle.
func ReleaseCommandProcessGroup(_ *exec.Cmd) error {
	return nil
}

// SignalCommandProcessGroup delivers sig to the command's process group.
func SignalCommandProcessGroup(cmd *exec.Cmd, sig syscall.Signal) error {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return nil
	}

	pgid := cmd.Process.Pid
	return SignalProcessGroupID(pgid, sig)
}

// SignalProcessGroupID delivers sig to the process group identified by pgid.
func SignalProcessGroupID(pgid int, sig syscall.Signal) error {
	return signalProcessGroupID(pgid, sig, true)
}

// SignalProcessGroupIDStrict reports when no member remains to receive the signal.
func SignalProcessGroupIDStrict(pgid int, sig syscall.Signal) error {
	return signalProcessGroupID(pgid, sig, false)
}

func signalProcessGroupID(pgid int, sig syscall.Signal, ignoreMissing bool) error {
	if pgid <= 0 {
		return fmt.Errorf("procutil: invalid process group id %d", pgid)
	}
	if runtime.GOOS == linuxOS {
		err := signalProcessGroupMembersLinux(pgid, sig, ignoreMissing)
		switch {
		case err == nil:
			return nil
		case !errors.Is(err, errProcessGroupEnumerationUnavailable):
			return fmt.Errorf("signal process group members (pid %d, sig %v): %w", pgid, sig, err)
		}
	}

	if err := syscall.Kill(-pgid, sig); err != nil {
		if ignoreMissing && errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return fmt.Errorf("signal process group (pid %d, sig %v): %w", pgid, sig, err)
	}
	return nil
}

// WaitForCommandProcessGroupExit blocks until the command's process group no
// longer exists, which ensures descendants are gone before returning.
func WaitForCommandProcessGroupExit(cmd *exec.Cmd, timeout time.Duration) error {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return nil
	}

	pgid := cmd.Process.Pid
	return WaitForProcessGroupIDExit(pgid, timeout)
}

// WaitForProcessGroupIDExit blocks until the process group identified by pgid no longer exists.
func WaitForProcessGroupIDExit(pgid int, timeout time.Duration) error {
	return waitForProcessGroupIDExit(pgid, timeout, false)
}

func waitForProcessGroupIDExit(pgid int, timeout time.Duration, killed bool) error {
	if pgid <= 0 {
		return fmt.Errorf("procutil: invalid process group id %d", pgid)
	}
	if timeout <= 0 {
		timeout = processGroupPollInterval
	}

	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(processGroupPollInterval)
	defer ticker.Stop()
	for {
		err := syscall.Kill(-pgid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if err != nil && !errors.Is(err, syscall.EPERM) {
			return fmt.Errorf("check process group (pid %d): %w", pgid, err)
		}
		expired := !time.Now().Before(deadline)
		checkExited := killed && (runtime.GOOS == darwinOS || (runtime.GOOS == linuxOS && err == nil))
		if checkExited || expired {
			member, enumerationErr := liveProcessGroupMember(pgid)
			if checkExited && enumerationErr == nil && member.pid == 0 {
				return nil
			}
			if expired || !time.Now().Before(deadline) {
				waitErr := fmt.Errorf("wait for process group exit (pid %d): deadline exceeded after %s", pgid, timeout)
				if member.pid > 0 {
					return fmt.Errorf("%w: remaining member pid %d, state %s", waitErr, member.pid, member.state)
				}
				return errors.Join(waitErr, enumerationErr)
			}
		}
		<-ticker.C
	}
}

// KillCommandProcessGroupAndWait kills the command's group and waits until no members can execute.
func KillCommandProcessGroupAndWait(cmd *exec.Cmd, timeout time.Duration) error {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return nil
	}
	return KillProcessGroupIDAndWait(cmd.Process.Pid, timeout)
}

// KillProcessGroupIDAndWait forcefully terminates any remaining members of a process group.
func KillProcessGroupIDAndWait(pgid int, timeout time.Duration) error {
	signalErr := SignalProcessGroupID(pgid, syscall.SIGKILL)
	// macOS can return EPERM for a group with only zombies.
	checkExited := signalErr == nil || (runtime.GOOS == darwinOS && errors.Is(signalErr, syscall.EPERM))
	waitErr := waitForProcessGroupIDExit(pgid, timeout, checkExited)
	return joinProcessGroupKillResult(signalErr, waitErr)
}

func joinProcessGroupKillResult(signalErr error, waitErr error) error {
	// A best-effort SIGKILL can race with the process group exiting on its own.
	// If the follow-up wait proves the group is gone, an EPERM from the signal
	// attempt is stale noise rather than a real shutdown failure.
	if waitErr == nil && errors.Is(signalErr, syscall.EPERM) {
		return nil
	}
	return errors.Join(signalErr, waitErr)
}

func signalProcessGroupMembersLinux(pgid int, sig syscall.Signal, ignoreMissing bool) error {
	members, err := linuxProcessGroupMembers(pgid, false)
	if err != nil {
		return err
	}
	if len(members) == 0 {
		return errProcessGroupEnumerationUnavailable
	}

	signaled := false
	for _, member := range members {
		pid := member.pid
		if pid == pgid {
			continue
		}
		delivered, signalErr := signalPID(pid, sig, ignoreMissing)
		if signalErr != nil && !errors.Is(signalErr, syscall.ESRCH) {
			return signalErr
		}
		if delivered {
			signaled = true
		}
	}

	if len(members) > 1 {
		waitForLinuxDescendantsToExit(pgid, processGroupDrainDeadline)
	}

	// Only SIGKILL may be repeated without shortening a descendant's grace period.
	if sig != syscall.SIGKILL {
		delivered, err := signalPID(pgid, sig, ignoreMissing)
		if err != nil {
			if errors.Is(err, syscall.ESRCH) && signaled {
				return nil
			}
			return err
		}
		if delivered || ignoreMissing {
			return nil
		}
		return syscall.ESRCH
	}
	// A leader can replace a signaled child while descendants drain.
	if err := syscall.Kill(-pgid, sig); err != nil {
		if errors.Is(err, syscall.ESRCH) && (signaled || ignoreMissing) {
			return nil
		}
		return err
	}
	return nil
}

func waitForLinuxDescendantsToExit(pgid int, timeout time.Duration) {
	if timeout <= 0 {
		return
	}

	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(processGroupPollInterval)
	defer ticker.Stop()

	for {
		members, err := linuxProcessGroupMembers(pgid, false)
		if err != nil {
			return
		}

		descendantsRemain := false
		for _, member := range members {
			if member.pid != pgid {
				descendantsRemain = true
				break
			}
		}
		if !descendantsRemain || time.Now().After(deadline) {
			return
		}

		<-ticker.C
	}
}

func linuxProcessGroupMembers(pgid int, excludeExited bool) ([]processGroupMember, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, errProcessGroupEnumerationUnavailable
	}

	members := make([]processGroupMember, 0, 4)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}

		candidatePGID, state, err := linuxProcessGroupState(pid)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
				continue
			}
			return nil, fmt.Errorf("%w: read process %d: %w", errProcessGroupEnumerationUnavailable, pid, err)
		}
		if candidatePGID != pgid {
			continue
		}
		if excludeExited && (state == "Z" || state == "X") {
			continue
		}
		members = append(members, processGroupMember{pid: pid, state: state})
	}

	slices.SortFunc(members, func(a, b processGroupMember) int { return a.pid - b.pid })
	return members, nil
}

func linuxProcessGroupState(pid int) (int, string, error) {
	statPath := fmt.Sprintf("/proc/%d/stat", pid)
	data, err := os.ReadFile(statPath)
	if err != nil {
		return 0, "", err
	}

	line := string(data)
	_, suffix, found := strings.CutLast(line, ")")
	if !found || len(suffix) <= 1 {
		return 0, "", fmt.Errorf("parse %s: malformed stat payload", statPath)
	}

	fields := strings.Fields(suffix[1:])
	if len(fields) < 3 {
		return 0, "", fmt.Errorf("parse %s: missing pgid field", statPath)
	}

	pgid, err := strconv.Atoi(fields[2])
	if err != nil {
		return 0, "", fmt.Errorf("parse %s pgid %q: %w", statPath, fields[2], err)
	}
	return pgid, fields[0], nil
}

func signalPID(pid int, sig syscall.Signal, ignoreMissing bool) (bool, error) {
	if pid <= 0 {
		return false, nil
	}

	if err := syscall.Kill(pid, sig); err != nil {
		if ignoreMissing && errors.Is(err, syscall.ESRCH) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
