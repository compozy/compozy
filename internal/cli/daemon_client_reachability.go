package cli

import (
	"context"

	compozydaemon "github.com/compozy/compozy/internal/daemon"
)

const daemonRunningStatus = "running"

// daemonClientIfRunning reports false when the caller can use the files of this computer. Another computer
// has no such files, so its errors reach the caller.
func daemonClientIfRunning(ctx context.Context, deps commandDeps) (DaemonClient, bool, error) {
	if otherComputerSelected(deps) {
		client, err := clientFromDeps(deps)
		return client, err == nil, err
	}
	homePaths, err := deps.resolveHome()
	if err != nil {
		return nil, false, err
	}

	info, running, err := daemonInfo(homePaths, deps)
	if err != nil {
		return nil, false, err
	}
	if !running {
		if info.PID <= 0 || !deps.processAlive(info.PID) {
			return nil, false, nil
		}

		client, clientErr := clientFromDeps(deps)
		if clientErr != nil {
			return nil, false, clientErr
		}
		status, statusErr := client.DaemonStatus(ctx)
		if statusErr != nil {
			if daemonStatusCanFallback(statusErr) {
				return nil, false, nil
			}
			return nil, false, statusErr
		}
		if status.Status != daemonRunningStatus {
			return nil, false, nil
		}
		return client, true, nil
	}
	if info == (compozydaemon.Info{}) {
		return nil, false, nil
	}

	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, false, err
	}
	return client, true, nil
}
