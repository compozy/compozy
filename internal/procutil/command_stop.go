package procutil

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

// CommandStopGrace is the time a stopped command gets to remove its lock and temporary files before SIGKILL.
const CommandStopGrace = 3 * time.Second

const commandKillWait = time.Second

// ErrCommandNotReaped reports a command that did not exit after SIGKILL, for example because it waits for an
// unreachable disk. Its output writers can still receive data, so the caller must not read them.
var ErrCommandNotReaped = errors.New("procutil: command did not exit after it was killed")

// StopCommandProcessGroup ends a started command that owns its process group. The caller sends the result of
// cmd.Wait on done, a channel with a buffer of one. SIGTERM comes first, and SIGKILL ends each group member that
// is left after grace. Every wait has a limit, so a process that cannot die never holds the caller.
// The error joins the result of cmd.Wait.
func StopCommandProcessGroup(cmd *exec.Cmd, done <-chan error, grace time.Duration) error {
	deadline := time.Now().Add(grace)
	signalErr := SignalCommandProcessGroup(cmd, syscall.SIGTERM)
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case waitErr := <-done:
		// A descendant can outlive the command. It keeps the rest of the grace period.
		if WaitForCommandProcessGroupExit(cmd, time.Until(deadline)) == nil {
			return waitErr
		}
		return errors.Join(waitErr, KillCommandProcessGroupAndWait(cmd, commandKillWait))
	case <-timer.C:
	}
	killErr := KillCommandProcessGroupAndWait(cmd, commandKillWait)
	timer.Reset(cmd.WaitDelay + commandKillWait)
	select {
	case waitErr := <-done:
		return errors.Join(waitErr, killErr)
	case <-timer.C:
		return errors.Join(ErrCommandNotReaped, signalErr, killErr)
	}
}
