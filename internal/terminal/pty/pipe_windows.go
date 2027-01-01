//go:build windows

package pty

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

func configurePipeCommand(command *exec.Cmd) { procutil.ConfigureCommandProcessGroup(command) }

func registerPipeCommand(command *exec.Cmd) error {
	return procutil.RegisterCommandProcessGroup(command)
}

func signalPipeCommand(command *exec.Cmd, _ Signal) error {
	// Windows has no POSIX signal delivery; every supported request maps to
	// terminating the supervised process group.
	return procutil.SignalCommandProcessGroup(command, syscall.SIGTERM)
}

func forcePipeCommand(command *exec.Cmd) error {
	return procutil.KillCommandProcessGroupAndWait(command, processGroupGrace)
}

func escalatePipeCommand(command *exec.Cmd, _ time.Duration, beforeForce func()) error {
	if err := procutil.WaitForCommandProcessGroupExit(command, 0); err == nil {
		return nil
	}
	if beforeForce != nil {
		beforeForce()
	}
	return forcePipeCommand(command)
}

func reportedExitForSignal(requested Signal, exit Exit) Exit {
	if requested == "" {
		return exit
	}
	exit.Cause, exit.Code, exit.Signal = "signaled", nil, new(string(requested))
	return exit
}

// A synchronous Windows pipe write needs cancellation on its own thread before Close.
type credentialWriter struct {
	file   *os.File
	worker *windowsSyncIO
}

func credentialPipeWriter(file *os.File) (io.WriteCloser, error) {
	worker, err := newWindowsSyncIO("credential input", file.Write)
	if err != nil {
		return nil, err
	}
	return &credentialWriter{file, worker}, nil
}
func (w *credentialWriter) Write(data []byte) (int, error) { return w.worker.do(data) }
func (w *credentialWriter) Close() error {
	return errors.Join(w.worker.cancel(), w.worker.stop(), w.file.Close())
}
