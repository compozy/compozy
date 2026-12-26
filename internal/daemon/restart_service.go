package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/service"
)

func (d *Daemon) serviceRestartPath() string {
	return filepath.Join(d.homePaths.RestartsDir, "service-restart")
}

func (d *Daemon) finishServiceRestart(ctx context.Context, shutdownErr error) error {
	d.mu.Lock()
	supervisor := d.serviceRestart
	d.serviceRestart = ""
	d.mu.Unlock()
	restartErr := supervisor.RestartAfterShutdown(ctx)
	if errors.Is(restartErr, service.ErrRestartSystemUnit) {
		if shutdownErr != nil {
			return shutdownErr
		}
		return restartErr
	}
	return errors.Join(shutdownErr, restartErr)
}

func (d *Daemon) claimServiceRestartAtBoot(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	// The replacement must observe early boot failures while it owns the daemon lock.
	_, err := os.Lstat(d.serviceRestartPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("daemon: inspect service restart handoff: %w", err)
	}
	return d.acquireBootLock(ctx, state, cleanup)
}

// loadServiceRestart runs under the daemon lock before boot can report migration progress.
func (d *Daemon) loadServiceRestart(ctx context.Context, info Info) {
	payload, err := fileutil.ReadPrivateFile(d.serviceRestartPath())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		err = d.resumeServiceRestart(ctx, string(payload), info)
	}
	if err != nil {
		slog.WarnContext(ctx, "daemon: load service restart handoff", "error", err)
	}
}

func (d *Daemon) resumeServiceRestart(ctx context.Context, operationID string, info Info) error {
	store := newRestartStore(d.homePaths, d.now)
	operation, err := store.Get(operationID)
	if err != nil {
		return err
	}
	if operation.terminal() {
		return os.Remove(d.serviceRestartPath())
	}
	if !operation.hasFreshDaemonInfo(info) {
		return nil
	}
	if supervisor, err := service.DetectSupervisor(ctx, info.PID); err != nil || supervisor == "" {
		reason := "replacement started outside the service manager"
		if err != nil {
			reason = "check replacement service manager: " + err.Error()
		}
		if _, err := store.Transition(operationID, restartTransition{
			status: RestartStatusFailed, failureReason: reason,
		}); err != nil {
			return err
		}
		return os.Remove(d.serviceRestartPath())
	}
	// The manager can start the replacement after a crash or a shutdown watchdog exit.
	if operation.Status == RestartStatusStopping {
		operation, err = store.Transition(operationID, restartTransition{status: RestartStatusWaitingRelease})
		if err != nil {
			return err
		}
	}
	if operation.Status == RestartStatusWaitingRelease {
		if _, err := store.Transition(operationID, restartTransition{status: RestartStatusStarting}); err != nil {
			return err
		}
	} else if operation.Status != RestartStatusStarting {
		return fmt.Errorf("daemon: service restart %q has status %q", operationID, operation.Status)
	}
	d.mu.Lock()
	d.restartBootID = operationID
	d.mu.Unlock()
	return nil
}

func (d *Daemon) finishServiceRestartBoot(ctx context.Context, bootErr error) {
	d.mu.Lock()
	id := d.restartBootID
	d.restartBootID = ""
	d.mu.Unlock()
	if id == "" {
		return
	}
	if bootErr != nil {
		store := newRestartStore(d.homePaths, d.now)
		if _, err := store.Transition(id, restartTransition{
			status: RestartStatusFailed, failureReason: "service replacement boot failed: " + bootErr.Error(),
		}); err != nil {
			slog.WarnContext(ctx, "daemon: record service replacement boot failure", "error", err)
			return
		}
	}
	if err := os.Remove(d.serviceRestartPath()); err != nil {
		slog.WarnContext(ctx, "daemon: remove service restart handoff", "error", err)
	}
}
