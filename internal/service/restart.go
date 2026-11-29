package service

import (
	"context"
	"errors"
	"fmt"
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
func DetectSupervisor(ctx context.Context, pid int) (Supervisor, error) {
	if pid <= 0 {
		return "", nil
	}
	pidText := strconv.Itoa(pid)
	switch runtime.GOOS {
	case linuxPlatform:
		if os.Getenv("INVOCATION_ID") == "" {
			return "", nil
		}
		cgroups, err := os.ReadFile("/proc/self/cgroup")
		if err != nil {
			return "", fmt.Errorf("service: read daemon cgroup: %w", err)
		}
		if !inSystemdUserUnit(string(cgroups), os.Geteuid()) {
			return "", nil
		}
		output, err := systemctl(ctx, "show", "--property=MainPID", "--value", unitName)
		if err != nil {
			return "", fmt.Errorf("service: read systemd main PID: %w", err)
		}
		if strings.TrimSpace(output) == pidText {
			return linuxManager, nil
		}
	case darwinPlatform:
		output, err := run(ctx, "/bin/launchctl", "list")
		return launchdSupervisor(output, pidText, os.Getenv("XPC_SERVICE_NAME"), err)
	}
	return "", nil
}

func inSystemdUserUnit(cgroups string, uid int) bool {
	userManager := "/user@" + strconv.Itoa(uid) + ".service/"
	for line := range strings.Lines(cgroups) {
		fields := strings.SplitN(line, ":", 3)
		if len(fields) == 3 && strings.Contains(fields[2], userManager) &&
			strings.HasSuffix(strings.TrimSpace(fields[2]), "/"+unitName) {
			return true
		}
	}
	return false
}

func launchdSupervisor(output, pid, serviceName string, queryErr error) (Supervisor, error) {
	if queryErr != nil {
		// The launch environment is only a hint when the manager cannot answer.
		if serviceName == launchLabel {
			return "", fmt.Errorf("service: read launchd jobs: %w", queryErr)
		}
		return "", nil
	}
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[2] == launchLabel && fields[0] == pid {
			return macManager, nil
		}
	}
	return "", nil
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
