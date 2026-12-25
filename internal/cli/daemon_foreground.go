package cli

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	compozylogger "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/service"
	"github.com/compozy/compozy/internal/version"
)

func runDaemonForeground(ctx context.Context, deps commandDeps, exitWhenOrphaned bool) error {
	return runDaemonForegroundMode(ctx, deps, exitWhenOrphaned, true)
}

func runDaemonForegroundChild(ctx context.Context, deps commandDeps, exitWhenOrphaned bool) error {
	return runDaemonForegroundMode(ctx, deps, exitWhenOrphaned, false)
}

func runDaemonForegroundMode(
	ctx context.Context,
	deps commandDeps,
	exitWhenOrphaned bool,
	acquireUpdateLock bool,
) (returnErr error) {
	deps = deps.withDaemonRuntimeDefaults()
	homePaths, err := deps.resolveHome()
	if err != nil {
		return err
	}
	defer func() { recordDaemonFailure(ctx, deps, homePaths, returnErr) }()
	runtime, err := loadRuntimeContext(deps)
	if err != nil {
		return err
	}
	if err := deps.ensureHome(runtime.HomePaths); err != nil {
		return err
	}
	refreshDesktopOwnedRuntimePathBeforeStart(ctx, deps, runtime.HomePaths)
	var updateLock *compozydaemon.UpdateLock
	if acquireUpdateLock {
		updateLock, err = acquireDaemonStartUpdateLock(daemonStartUpdateLockPath(runtime.HomePaths))
		if err != nil {
			return err
		}
		defer func() {
			if updateLock != nil {
				if unlockErr := updateLock.Release(); unlockErr != nil {
					returnErr = errors.Join(returnErr, unlockErr)
				}
			}
		}()
	}

	if _, running, err := daemonInfo(runtime.HomePaths, deps); err != nil {
		return err
	} else if running {
		return errLocalDaemonAlreadyRunning
	}

	runner, err := deps.newDaemon()
	if err != nil {
		return err
	}
	if updateLock != nil {
		if err := updateLock.Release(); err != nil {
			return err
		}
		updateLock = nil
	}

	// A harness-launched daemon self-terminates gracefully when its launcher
	// dies abruptly (SIGKILL / test timeout), which would otherwise orphan it.
	if exitWhenOrphaned {
		watchCtx, cancel := context.WithCancel(ctx)
		var watchers sync.WaitGroup
		watchers.Go(func() {
			procutil.WatchParentExit(watchCtx, 0, cancel)
		})
		defer func() {
			cancel()
			watchers.Wait()
		}()
		ctx = watchCtx
	}
	err = runner.Run(ctx)
	if errors.Is(err, service.ErrRestartSystemUnit) {
		return withCommandExitCode(1, errServiceKeepAlive)
	}
	return err
}

// recordDaemonFailure writes the reason of a failed daemon process to the daemon log. A failure
// before the daemon creates its logger has no other record there, and a service manager hides or
// discards the error output.
func recordDaemonFailure(
	ctx context.Context,
	deps commandDeps,
	homePaths compozyconfig.HomePaths,
	failure error,
) {
	if failure == nil || errors.Is(failure, errServiceKeepAlive) || homePaths.LogFile == "" ||
		serviceDaemonConflict(failure) {
		return
	}
	// A running daemon owns its log file, and a second writer can damage it.
	if info, running, err := daemonInfo(homePaths, deps); err == nil && running && info.PID != os.Getpid() {
		return
	}
	logger, closeLogger, err := compozylogger.New(
		compozylogger.WithFile(homePaths.LogFile),
		compozylogger.WithMirrorToStderr(false),
	)
	if err != nil {
		slog.WarnContext(ctx, "cli: open the daemon log", "error", err)
		return
	}
	level := slog.LevelError
	if errors.Is(failure, context.Canceled) {
		level = slog.LevelWarn
	}
	logger.Log(ctx, level, "daemon: exited with an error",
		"error", failure, "version", version.Current().Version, "pid", os.Getpid())
	if err := closeLogger(); err != nil {
		slog.WarnContext(ctx, "cli: close the daemon log", "error", err)
	}
}

// captureServiceOutput keeps the raw output of the launchd service, which launchd discards. It holds
// the errors before the daemon log exists and the trace of a crash.
func captureServiceOutput(ctx context.Context, deps commandDeps) {
	homePaths, err := deps.resolveHome()
	if err == nil {
		err = service.CaptureOutput(homePaths.DaemonStdioLogFile)
	}
	if err == nil {
		// The error output is now a file without rotation. It must not get a copy of the daemon log.
		err = compozylogger.DisableStderrMirror()
	}
	if err != nil {
		slog.WarnContext(ctx, "cli: capture the output of the user service", "error", err)
	}
}
