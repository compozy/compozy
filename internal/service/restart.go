package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// Supervisor identifies the user service manager that owns the daemon PID.
type Supervisor string

// DetectSupervisor checks the manager's main PID because child processes inherit its environment.
func DetectSupervisor(ctx context.Context, pid int) Supervisor {
	if pid <= 0 {
		return ""
	}
	pidText := strconv.Itoa(pid)
	switch runtime.GOOS {
	case linuxPlatform:
		if os.Getenv("INVOCATION_ID") == "" {
			return ""
		}
		output, err := systemctl(ctx, "show", "--property=MainPID", "--value", unitName)
		if err == nil && strings.TrimSpace(output) == pidText {
			return linuxManager
		}
	case darwinPlatform:
		output, err := run(ctx, "launchctl", "list")
		if err == nil && launchdOwnsPID(output, pidText) {
			return macManager
		}
	}
	return ""
}

func launchdOwnsPID(output, pid string) bool {
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[2] == launchLabel {
			return fields[0] == pid
		}
	}
	return false
}

// RestartAfterShutdown schedules systemd's replacement. A launchd KeepAlive job starts again on exit.
func (s Supervisor) RestartAfterShutdown(ctx context.Context) error {
	if s != linuxManager {
		return nil
	}
	_, err := systemctl(ctx, "--no-block", "restart", unitName)
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		// systemd can signal the caller's cgroup as soon as it queues the restart.
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signal() == syscall.SIGTERM {
			return nil
		}
	}
	return err
}
