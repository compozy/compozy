//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package pty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

func configurePipeCommand(command *exec.Cmd) {
	procutil.ConfigureCommandSession(command)
}

func registerPipeCommand(*exec.Cmd) error { return nil }

func signalPipeCommand(command *exec.Cmd, signal Signal) error {
	resolved, err := unixSignal(signal)
	if err != nil {
		return err
	}
	return procutil.SignalCommandProcessGroup(command, resolved)
}

func forcePipeCommand(command *exec.Cmd) error {
	if command == nil || command.Process == nil {
		return nil
	}
	// macOS refuses a signal to a group that holds only an exited leader. The wait proves the exit,
	// so a refused TERM is an error only when the group also survives the kill.
	termErr := procutil.SignalCommandProcessGroup(command, syscall.SIGTERM)
	if err := procutil.WaitForCommandProcessGroupExit(command, processGroupGrace); err == nil {
		return nil
	}
	killErr := procutil.KillCommandProcessGroupAndWait(command, processGroupGrace)
	if killErr == nil {
		return nil
	}
	if termErr != nil {
		termErr = fmt.Errorf("signal TERM: %w", termErr)
	}
	return errors.Join(termErr, killErr)
}

func escalatePipeCommand(command *exec.Cmd, wait time.Duration, beforeForce func()) error {
	if command == nil || command.Process == nil {
		return nil
	}
	if err := procutil.WaitForCommandProcessGroupExit(command, wait); err == nil {
		return nil
	}
	if beforeForce != nil {
		beforeForce()
	}
	return procutil.KillCommandProcessGroupAndWait(command, processGroupGrace)
}

func reportedExitForSignal(requested Signal, exit Exit) Exit {
	if requested != SignalKILL {
		return exit
	}
	exit.Cause, exit.Code, exit.Signal = "signaled", nil, new(string(SignalKILL))
	return exit
}

func credentialPipeWriter(file *os.File) (io.WriteCloser, error) { return file, nil }
