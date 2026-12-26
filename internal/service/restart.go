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

const systemManager Supervisor = "systemd"

// ErrRestartSystemUnit requests the nonzero exit that activates systemd Restart=on-failure.
var ErrRestartSystemUnit = errors.New("service: systemd restart requested")

// Supervisor identifies the service manager that owns the daemon PID.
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
		if inSystemdSystemUnit(string(cgroups)) {
			output, err := run(ctx, "systemctl", "show", "--property=MainPID,Restart", unitName)
			if err != nil {
				return "", fmt.Errorf("service: read systemd system unit: %w", err)
			}
			return systemdSystemSupervisor(output, pidText)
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

func inSystemdSystemUnit(cgroups string) bool {
	for line := range strings.Lines(cgroups) {
		fields := strings.SplitN(line, ":", 3)
		if len(fields) == 3 && strings.TrimSpace(fields[2]) == "/system.slice/"+unitName {
			return true
		}
	}
	return false
}

func systemdSystemSupervisor(output, pid string) (Supervisor, error) {
	var mainPID, policy string
	for line := range strings.Lines(output) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch key {
		case "MainPID":
			mainPID = value
		case "Restart":
			policy = value
		}
	}
	if mainPID != pid {
		return "", nil
	}
	if policy != "on-failure" && policy != "always" {
		return "", errors.New("service: set Restart=on-failure for compozy.service or restart it with systemctl")
	}
	return systemManager, nil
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
	if s == systemManager {
		return ErrRestartSystemUnit
	}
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
