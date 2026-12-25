package procutil

import (
	"errors"
	"os"
	"syscall"
)

// RequestStop lets a process finish its writes before it ends. Windows has no such signal, so the
// process is killed there. The handle, unlike a PID, cannot name a later process.
func RequestStop(process *os.Process) error {
	err := process.Signal(syscall.SIGTERM)
	if err == nil || errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return process.Kill()
}
