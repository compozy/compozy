//go:build !windows

package procutil

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
)

// HoldIdleSleep starts one system idle inhibitor. It never asks the display to stay on.
func HoldIdleSleep(ctx context.Context) (<-chan error, func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "/usr/bin/caffeinate", "-i", "/bin/cat")
	case "linux":
		cmd = exec.CommandContext(ctx, "systemd-inhibit", "--what=idle", "--mode=block", "--who=CompozyOS",
			"--why=CompozyOS requested idle sleep prevention", "/bin/cat")
	default:
		return nil, nil, errors.New("idle sleep prevention is unavailable")
	}
	// The parent owns the pipe. Even an abrupt daemon exit sends EOF to cat and releases the assertion.
	if _, err := cmd.StdinPipe(); err != nil {
		return nil, nil, err
	}
	done, err := StartParentOwnedCommand(cmd)
	if err != nil {
		return nil, nil, err
	}
	return done, func() error { return StopParentOwnedCommand(cmd, done) }, nil
}
