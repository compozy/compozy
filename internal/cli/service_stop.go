package cli

import (
	"context"
	"os"
	"syscall"

	"github.com/compozy/compozy/internal/config"
)

// requestDaemonStop asks the owner of the daemon process to stop it. launchd starts its job again on
// each exit, so a signal alone does not stop a daemon that the user service owns. The first result
// reports a service that starts the daemon again at the next login.
func requestDaemonStop(ctx context.Context, deps commandDeps, paths config.HomePaths, pid int) (bool, error) {
	manager, startsAtLogin := daemonUserService(ctx, deps, paths, pid)
	return startsAtLogin, signalDaemonStop(ctx, deps, manager, pid)
}

func signalDaemonStop(ctx context.Context, deps commandDeps, manager userService, pid int) error {
	if manager == nil {
		return deps.signalProcess(pid, syscall.SIGTERM)
	}
	if err := manager.Stop(ctx); err != nil {
		return serviceOperationError(err)
	}
	return nil
}

// daemonUserService returns the user service only when its main process is this daemon. A manager that
// does not answer cannot stop the daemon, so the caller signals the process instead.
func daemonUserService(
	ctx context.Context, deps commandDeps, paths config.HomePaths, pid int,
) (manager userService, startsAtLogin bool) {
	manager, err := deps.openUserService(paths, os.Args[0])
	if err != nil {
		return nil, false
	}
	registration, err := manager.Registration(ctx)
	if err != nil || !registration.OwnsHome {
		return nil, false
	}
	if mainPID, err := manager.MainPID(ctx); err != nil || mainPID != pid {
		return nil, false
	}
	return manager, registration.Enabled
}

// removeHomeUserService removes a service that would start the removed daemon again. One user has one
// service, so a service that runs another home stays.
func removeHomeUserService(ctx context.Context, deps commandDeps, paths config.HomePaths) (bool, error) {
	manager, err := deps.openUserService(paths, os.Args[0])
	if err != nil {
		return false, err
	}
	registration, err := manager.Registration(ctx)
	if err != nil {
		return false, serviceOperationError(err)
	}
	if !registration.OwnsHome {
		return false, nil
	}
	if _, err := manager.Uninstall(ctx); err != nil {
		return false, serviceOperationError(err)
	}
	return true, nil
}

// waitForDaemonRelease refuses to remove the files of a daemon that still runs or still starts.
func waitForDaemonRelease(ctx context.Context, deps commandDeps, runtime *runtimeContext) error {
	released := func() (bool, error) {
		owner, err := deps.inspectDaemonLock(runtime.HomePaths.DaemonLock)
		if err != nil {
			return false, wrapCLIError("cli: inspect daemon lock owner", err)
		}
		return !owner.Held, nil
	}
	if done, err := released(); err != nil || done {
		return err
	}
	_, err := pollUntil(
		ctx,
		daemonStopWaitTimeout(deps.stopTimeout, &runtime.Config),
		deps.pollInterval,
		nil,
		"cli: a daemon still uses this CompozyOS home, so uninstall kept its files. Stop it and retry",
		func(context.Context, pollEvent) (struct{}, bool, error) {
			done, err := released()
			return struct{}{}, done, err
		},
	)
	return err
}
