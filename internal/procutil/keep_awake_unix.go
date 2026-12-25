//go:build !windows

package procutil

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
)

// HoldIdleSleep starts one system idle inhibitor. It never asks the display to stay on.
func HoldIdleSleep() (<-chan error, func() error, error) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	case "linux":
		// The helper and its child share an owned group. EOF also releases the inhibitor on daemon exit.
		cmd = exec.Command("systemd-inhibit", "--what=idle", "--mode=block", "--who=CompozyOS",
			"--why=CompozyOS requested idle sleep prevention", "/bin/cat")
		if _, err := cmd.StdinPipe(); err != nil {
			return nil, nil, err
		}
	default:
		return nil, nil, errors.New("idle sleep prevention is unavailable")
	}
	done, err := StartParentOwnedCommand(cmd)
	if err != nil {
		return nil, nil, err
	}
	return done, func() error { return StopParentOwnedCommand(cmd, done) }, nil
}
