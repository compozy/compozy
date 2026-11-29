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

type serviceRestartRequest struct {
	operationID string
	supervisor  service.Supervisor
}

func (d *Daemon) serviceRestartPath() string {
	return filepath.Join(d.homePaths.RestartsDir, "service-restart")
}

func (d *Daemon) finishServiceRestart(ctx context.Context, shutdownErr error) error {
	d.mu.Lock()
	request := d.serviceRestart
	d.serviceRestart = serviceRestartRequest{}
	d.mu.Unlock()
	if request.operationID == "" {
		return shutdownErr
	}

	store := newRestartStore(d.homePaths, d.now)
	operation := RestartOperation{OperationID: request.operationID}
	if shutdownErr != nil {
		_, err := failRestartOperation(store, operation, "shut down managed daemon", shutdownErr)
		return err
	}
	operation, err := store.Transition(request.operationID, restartTransition{status: RestartStatusWaitingRelease})
	if err != nil {
		_, err = failRestartOperation(
			store,
			RestartOperation{OperationID: request.operationID},
			"record service restart",
			err,
		)
		return err
	}
	if err := fileutil.AtomicWritePrivateFile(d.serviceRestartPath(), []byte(request.operationID)); err != nil {
		_, err = failRestartOperation(store, operation, "write service restart handoff", err)
		return err
	}
	if err := request.supervisor.RestartAfterShutdown(ctx); err != nil {
		_, err = failRestartOperation(store, operation, "request service restart", err)
		return err
	}
	return nil
}

// loadServiceRestart runs under the daemon lock before boot can report migration progress.
func (d *Daemon) loadServiceRestart(ctx context.Context, info Info) {
	if restartOperationIDFromEnv(d.getenv) != "" {
		return
	}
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
	if !operation.hasFreshDaemonInfo(info) || service.DetectSupervisor(ctx, info.PID) == "" {
		return nil
	}
	if operation.Status == RestartStatusWaitingRelease {
		if _, err := store.Transition(operationID, restartTransition{status: RestartStatusStarting}); err != nil {
			return err
		}
	} else if operation.Status != RestartStatusStarting {
		return fmt.Errorf("daemon: service restart %q has status %q", operationID, operation.Status)
	}
	d.restartBootID = operationID
	return nil
}

func (d *Daemon) finishServiceRestartBoot(ctx context.Context, bootErr error) {
	if d.restartBootID == "" {
		return
	}
	if bootErr != nil {
		store := newRestartStore(d.homePaths, d.now)
		if _, err := store.Transition(d.restartBootID, restartTransition{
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
