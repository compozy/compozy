package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/procutil"
)

func runDaemonDetached(ctx context.Context, deps commandDeps) (
	status DaemonStatus,
	returnErr error,
) {
	runtime, err := loadRuntimeContext(deps)
	if err != nil {
		return DaemonStatus{}, err
	}
	if err := deps.ensureHome(runtime.HomePaths); err != nil {
		return DaemonStatus{}, err
	}
	// The service process takes the start lock itself, so this step runs before the lock.
	serviceStatus, serviceOwned, err := startUserServiceDaemon(ctx, deps, runtime.HomePaths)
	if err != nil || serviceOwned {
		return serviceStatus, err
	}
	updateLock, err := acquireDaemonStartUpdateLock(daemonStartUpdateLockPath(runtime.HomePaths))
	if err != nil {
		return DaemonStatus{}, err
	}
	defer func() {
		returnErr = errors.Join(returnErr, updateLock.Release())
	}()

	if info, running, err := daemonInfo(runtime.HomePaths, deps); err != nil {
		return DaemonStatus{}, err
	} else if running {
		return DaemonStatus{}, cliErrorf(
			"cli: daemon already running (pid=%d); start it again with `compozy daemon restart`", info.PID,
		)
	}

	deps.reportProgress("Starting the daemon.")
	previousLog := daemonStartLogSize(runtime.HomePaths)
	child, err := deps.spawnDetached(ctx, runtime.HomePaths)
	if err != nil {
		return DaemonStatus{}, err
	}
	if child == nil {
		return DaemonStatus{}, cliErrorf("cli: detached daemon process is required")
	}

	status, err = waitForDaemonStart(ctx, deps, child)
	if err != nil {
		if ctx.Err() == nil {
			err = daemonStartFailure(runtime.HomePaths, previousLog, err)
		}
		return DaemonStatus{}, err
	}
	return status, nil
}

func daemonStartLogSize(homePaths compozyconfig.HomePaths) int64 {
	info, err := os.Stat(daemonStdioLogPath(homePaths))
	if err != nil {
		return 0
	}
	return info.Size()
}

// daemonStartFailure adds the reason that only the log of the child has. The log also has the lines
// of earlier starts, so an unchanged log gives no reason.
func daemonStartFailure(homePaths compozyconfig.HomePaths, previousLog int64, cause error) error {
	reason := ""
	if daemonStartLogSize(homePaths) != previousLog {
		reason = diagnosticspkg.Redact(daemonStartLogTail(homePaths))
	}
	return &cliContextError{cause: cause, render: func(format OutputFormat) string {
		detail := cause.Error()
		if format == OutputHuman {
			detail = humanCLIErrorText(cause)
		}
		lines := []string{detail}
		if reason != "" {
			lines = append(lines, format.label("Last lines of the daemon start log")+":", reason)
		}
		next := format.label("To find the cause, run `compozy doctor` or read %s")
		return strings.Join(append(lines, fmt.Sprintf(next, daemonStdioLogPath(homePaths))), "\n")
	}}
}

func daemonStartUpdateLockPath(homePaths compozyconfig.HomePaths) string {
	return filepath.Join(homePaths.HomeDir, compozyconfig.UpdateLockName)
}

func acquireDaemonStartUpdateLock(path string) (*compozydaemon.UpdateLock, error) {
	startedAt, err := procutil.StartedAt(os.Getpid())
	if err != nil {
		return nil, wrapCLIError("cli: resolve daemon start identity", err)
	}
	lock, err := compozydaemon.AcquireUpdateLock(path, compozydaemon.UpdateLockOwner{
		PID:       os.Getpid(),
		StartedAt: startedAt,
	})
	if err != nil {
		return nil, wrapCLIError("cli: acquire daemon start mutation lock", err)
	}
	return lock, nil
}

// waitForDaemonStart observes readiness until success, actual exit, or caller cancellation.
// Polling windows report slow startup without killing a possibly migrating daemon.
func waitForDaemonStart(ctx context.Context, deps commandDeps, child daemonProcess) (DaemonStatus, error) {
	for {
		status, err := waitForDaemonStartWindow(ctx, deps, child)
		if err != nil && ctx != nil && ctx.Err() != nil && child != nil {
			return status, wrapCLIError(
				"cli: stopped waiting for daemon pid=%d; it may still be starting; "+
					"inspect the runtime log before retrying",
				err,
				child.PID(),
			)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			return status, err
		}
		deps.reportProgress(
			"The daemon is still starting (pid %d). An upgrade of its data can take some minutes.", child.PID(),
		)
	}
}

// waitForDaemonStartWindow checks process exit and daemon readiness within one polling window.
func waitForDaemonStartWindow(ctx context.Context, deps commandDeps, child daemonProcess) (DaemonStatus, error) {
	const daemonEarlyExitMessage = "cli: detached daemon exited before readiness"
	if err := requirePollingContext(ctx); err != nil {
		return DaemonStatus{}, err
	}
	if child == nil {
		return DaemonStatus{}, cliErrorf("cli: detached daemon process is required")
	}
	childPID := child.PID()
	if childPID <= 0 {
		return DaemonStatus{}, cliErrorf("cli: detached daemon process pid is required")
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return DaemonStatus{}, err
	}

	processAlive := deps.processAlive
	if processAlive == nil {
		processAlive = procutil.Alive
	}

	return pollUntil(
		ctx,
		deps.startTimeout,
		deps.pollInterval,
		child.Done(),
		"cli: daemon did not become ready before timeout",
		func(pollCtx context.Context, event pollEvent) (DaemonStatus, bool, error) {
			if event == pollEventInterrupt {
				if err := child.Wait(); err != nil {
					return DaemonStatus{}, true, wrapCLIError(daemonEarlyExitMessage, err)
				}
				return DaemonStatus{}, true, cliErrorf(daemonEarlyExitMessage)
			}

			status, statusErr := client.DaemonStatus(pollCtx)
			if statusErr == nil && daemonReadyAs(status, childPID) {
				return status, true, nil
			}
			if !processAlive(childPID) {
				return DaemonStatus{}, true, cliErrorf(daemonEarlyExitMessage)
			}
			return DaemonStatus{}, false, nil
		},
	)
}

// daemonReadyAs reports whether status is the running readiness answer of the expected daemon pid.
// Start waits expect their spawned child; bootstrap attach waits expect the live lock owner.
func daemonReadyAs(status DaemonStatus, pid int) bool {
	return pid > 0 && status.PID == pid && strings.TrimSpace(status.Status) == daemonRunningStatus
}
