package cli

import (
	"context"
	"errors"

	"os"

	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/procutil"

	"github.com/compozy/compozy/internal/version"
)

const daemonStopWaitMargin = time.Second

func waitForDaemonStop(
	ctx context.Context,
	deps commandDeps,
	runtime *runtimeContext,
	info compozydaemon.Info,
) (DaemonStatus, error) {
	if err := requirePollingContext(ctx); err != nil {
		return DaemonStatus{}, err
	}
	return pollUntil(
		ctx,
		daemonStopWaitTimeout(deps.stopTimeout, &runtime.Config),
		deps.pollInterval,
		nil,
		"cli: daemon did not stop before timeout",
		func(_ context.Context, _ pollEvent) (DaemonStatus, bool, error) {
			// Discovery is withdrawn before the database and logger finish closing.
			if deps.processAlive(info.PID) {
				process, err := deps.inspectProcess(info.PID)
				if err != nil {
					return DaemonStatus{}, false, nil
				}
				if !process.Zombie {
					// A failed identity lookup is not exit evidence. Clock drift can
					// also change the observed start time while the daemon owns its lock.
					if process.StartedAt.IsZero() ||
						procutil.MatchesObservedStartTime(process.StartedAt, info.StartedAt) {
						return DaemonStatus{}, false, nil
					}
					ownsLock := deps.processOwnsFileLock
					if ownsLock == nil {
						ownsLock = procutil.OwnsFileLock
					}
					if held, err := ownsLock(info.PID, runtime.HomePaths.DaemonLock); err != nil || held {
						return DaemonStatus{}, false, nil
					}
				}
			}
			return daemonStatusWithState(runtime, info, "stopped"), true, nil
		},
	)
}

func daemonStopWaitTimeout(configured time.Duration, config *compozyconfig.Config) time.Duration {
	if configured != defaultStopTimeout {
		return configured
	}
	return max(
		configured,
		compozydaemon.GracefulShutdownTimeout(config)+daemonStopWaitMargin,
	)
}

func daemonStatusFromDeps(ctx context.Context, deps commandDeps, runtime *runtimeContext) (DaemonStatus, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return DaemonStatus{}, err
	}
	status, statusErr := client.DaemonStatus(ctx)
	if statusErr == nil {
		return status, nil
	}
	if !daemonStatusCanFallback(statusErr) {
		return DaemonStatus{}, statusErr
	}

	info, running, err := daemonInfo(runtime.HomePaths, deps)
	if err != nil {
		return DaemonStatus{}, err
	}
	if !running {
		return daemonStatusWithState(runtime, info, "stopped"), nil
	}
	return daemonStatusWithState(runtime, info, "starting"), nil
}

func daemonStatusCanFallback(err error) bool {
	return isDaemonUnavailableTransportError(err)
}

func daemonInfo(homePaths compozyconfig.HomePaths, deps commandDeps) (compozydaemon.Info, bool, error) {
	info, err := deps.readDaemonInfo(homePaths.DaemonInfo)
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		return compozydaemon.Info{}, false, nil
	default:
		return compozydaemon.Info{}, false, err
	}

	if !deps.processAlive(info.PID) {
		return info, false, nil
	}
	if !deps.processMatchesStartTime(info.PID, info.StartedAt) {
		ownsLock := deps.processOwnsFileLock
		if ownsLock == nil {
			ownsLock = procutil.OwnsFileLock
		}
		running, err := ownsLock(info.PID, homePaths.DaemonLock)
		return info, running, err
	}
	return info, true, nil
}

func daemonStatusWithState(runtime *runtimeContext, info compozydaemon.Info, status string) DaemonStatus {
	host, port := runtime.Config.HTTP.Endpoint(0)
	return DaemonStatus{
		Status:         status,
		PID:            info.PID,
		StartedAt:      info.StartedAt,
		Socket:         runtime.Config.Daemon.Socket,
		HTTPHost:       host,
		HTTPPort:       port,
		ActiveSessions: 0,
		TotalSessions:  0,
		Version:        version.Current().Version,
	}
}
