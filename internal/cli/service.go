package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/service"
)

const serviceInstallVerb = "install"

var (
	errLocalDaemonAlreadyRunning = errors.New("cli: daemon already running")
	errLaunchdKeepAlive          = errors.New("cli: launchd daemon exited after shutdown")
)

type userService interface {
	Install(context.Context) (service.Result, error)
	Uninstall(context.Context) (service.Result, error)
	Status(context.Context) (service.Result, error)
	Enabled(context.Context) (bool, error)
	MainPID(context.Context) (int, error)
	Start(context.Context) error
}

func (deps commandDeps) openUserService(paths config.HomePaths, executable string) (userService, error) {
	if deps.newUserService != nil {
		return deps.newUserService(paths, executable)
	}
	return service.New(paths, executable)
}

func newServiceCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: "service", Short: "Manage the persistent user daemon"}
	install := serviceVerb(deps, serviceInstallVerb, "Install and start the user service", userService.Install)
	// Older host binaries reject this flag before they can start an unverified service.
	install.Flags().Bool(service.InstallOwnerFlag, false, "Require the user service to own the daemon")
	mustMarkFlagHidden(install, service.InstallOwnerFlag)
	cmd.AddCommand(
		install,
		serviceVerb(deps, "uninstall", "Stop and remove the user service", userService.Uninstall),
		serviceVerb(deps, "status", "Show user service status", userService.Status),
	)
	return cmd
}

func serviceVerb(
	deps commandDeps, name, short string, run func(userService, context.Context) (service.Result, error),
) *cobra.Command {
	return &cobra.Command{Use: name, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			paths, err := deps.resolveHome()
			if err != nil {
				return err
			}
			manager, err := deps.openUserService(paths, os.Args[0])
			if err != nil {
				return err
			}
			result, err := run(manager, cmd.Context())
			if err != nil {
				return err
			}
			if name == serviceInstallVerb && result.Installed {
				probe := bootstrapDaemonProbe{deps: deps, homePaths: paths}
				if _, err := waitForServiceDaemon(cmd.Context(), &probe, manager, deps.startTimeout); err != nil {
					if errors.Is(err, service.ErrDaemonConflict) {
						return withCommandExitCode(service.ConflictExitCode, err)
					}
					return err
				}
				result.Running = true
			} else if result.Running {
				info, running, err := daemonInfo(paths, deps)
				if err != nil {
					return err
				}
				result.Running = running && info.PID == result.MainPID
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: result, human: func() (string, error) {
				switch {
				case result.Warning == service.NoManager:
					return "This computer has no supported user service manager.", nil
				case result.Running:
					return fmt.Sprintf("CompozyOS service is running (%s).", result.Manager), nil
				case result.Installed:
					return "CompozyOS service is installed and stopped.", nil
				default:
					return "CompozyOS service is not installed.", nil
				}
			}})
		}}
}

func (e *bootstrapExecution) attachUserService(probe *bootstrapDaemonProbe) (bool, error) {
	ctx := e.cmd.Context()
	manager, err := e.deps.openUserService(e.homePaths, e.bundlePath)
	if err != nil {
		return false, writeBootstrapFailure(e.cmd, bootstrapPhaseResolve, bootstrapProbeUnavailable, err)
	}
	enabled, err := manager.Enabled(ctx)
	if err != nil {
		return false, writeBootstrapFailure(e.cmd, bootstrapPhaseResolve, bootstrapProbeUnavailable, err)
	}
	if !enabled {
		return false, nil
	}
	status, err := e.startOrWaitForService(ctx, probe, manager)
	if err != nil {
		return true, writeBootstrapFailure(e.cmd, bootstrapPhaseAttach, bootstrapProbeUnavailable, err)
	}
	return true, writeAttachedBootstrap(e.cmd, e.options, status)
}

func (e *bootstrapExecution) startOrWaitForService(
	ctx context.Context, probe *bootstrapDaemonProbe, manager userService,
) (DaemonStatus, error) {
	pid, err := manager.MainPID(ctx)
	if err != nil {
		return DaemonStatus{}, err
	}
	if err := checkServiceDaemonOwner(e.deps, e.homePaths, pid); err != nil {
		return DaemonStatus{}, err
	}
	if pid == 0 {
		if err := manager.Start(ctx); err != nil {
			return DaemonStatus{}, err
		}
	}
	return waitForServiceDaemon(ctx, probe, manager, e.deps.bootstrapAttachTimeout)
}

func waitForServiceDaemon(
	ctx context.Context, probe *bootstrapDaemonProbe, manager userService, timeout time.Duration,
) (DaemonStatus, error) {
	return pollUntil(ctx, timeout, probe.deps.pollInterval, nil,
		"cli: the user service daemon did not become ready. Check 'compozy service status' and the service manager log",
		func(ctx context.Context, _ pollEvent) (DaemonStatus, bool, error) {
			pid, err := manager.MainPID(ctx)
			if err != nil {
				return DaemonStatus{}, false, err
			}
			if err := checkServiceDaemonOwner(probe.deps, probe.homePaths, pid); err != nil {
				return DaemonStatus{}, false, err
			}
			status, ready, err := probe.status(ctx)
			if _, ok := errors.AsType[*bootstrapConfigFailure](err); ok {
				return DaemonStatus{}, false, err
			}
			return status, ready && status.PID == pid, nil
		})
}

func checkServiceDaemonOwner(deps commandDeps, paths config.HomePaths, servicePID int) error {
	info, running, err := daemonInfo(paths, deps)
	if err != nil {
		return err
	}
	if running && info.PID != servicePID {
		return service.ErrDaemonConflict
	}
	return nil
}

func runServiceDaemon(cmd *cobra.Command, deps commandDeps, platform string) error {
	err := runDaemonForeground(cmd.Context(), deps, false)
	switch {
	case errors.Is(err, errLocalDaemonAlreadyRunning), errors.Is(err, compozydaemon.ErrAlreadyRunning):
		cmd.PrintErrln(service.ErrDaemonConflict)
		return nil
	case err == nil && platform == "darwin":
		// launchd restarts after normal shutdown. A lock conflict is the only clean exit.
		return withCommandExitCode(1, errLaunchdKeepAlive)
	default:
		return err
	}
}
