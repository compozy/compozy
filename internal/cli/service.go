package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/service"
	compozyupdate "github.com/compozy/compozy/internal/update"
)

const serviceInstallVerb = "install"

var (
	errLocalDaemonAlreadyRunning = cliErrorf("cli: daemon already running")
	errServiceKeepAlive          = errors.New("cli: service manager restart requested")
	errServiceDaemonChanged      = cliErrorf("cli: the user service daemon changed before attachment. Retry bootstrap")
	errServiceDidNotStart        = cliErrorf(
		"cli: the user service did not start a daemon for this home. Check logs/compozy.log in the CompozyOS home",
	)
)

type userService interface {
	Install(context.Context) (service.Result, error)
	Uninstall(context.Context) (service.Result, error)
	Status(context.Context) (service.Result, error)
	Registration(context.Context) (service.Registration, error)
	MainPID(context.Context) (int, error)
	Start(context.Context) error
	Stop(context.Context) error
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
	stop := newDaemonStopCommand(deps)
	stop.Example = strings.ReplaceAll(stop.Example, "compozy daemon stop", "compozy service stop")
	cmd.AddCommand(
		install, stop,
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
				return serviceOperationError(err)
			}
			if name == serviceInstallVerb && result.Installed {
				probe := bootstrapDaemonProbe{deps: deps, homePaths: paths}
				if _, err := waitForServiceDaemon(cmd.Context(), &probe, manager, deps.startTimeout, nil); err != nil {
					if errors.Is(err, service.ErrDaemonConflict) {
						return withCommandExitCode(service.ConflictExitCode, err)
					}
					if errors.Is(err, context.DeadlineExceeded) {
						return withCommandExitCode(service.NotReadyExitCode, err)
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
					return humanLabel("This computer has no supported user service manager."), nil
				case result.Running:
					return fmt.Sprintf(humanLabel("CompozyOS service is running (%s)."), result.Manager), nil
				case result.Installed:
					return humanLabel("CompozyOS service is installed and stopped."), nil
				default:
					return humanLabel("CompozyOS service is not installed."), nil
				}
			}})
		}}
}

// startUserServiceDaemon starts or joins the daemon of the enabled user service. A detached daemon
// beside that service would hold the home, and the service manager would not restart it. The second
// result is false when this home has no enabled service.
func startUserServiceDaemon(
	ctx context.Context, deps commandDeps, paths config.HomePaths,
) (DaemonStatus, bool, error) {
	var registration service.Registration
	manager, err := deps.openUserService(paths, os.Args[0])
	if err == nil {
		registration, err = manager.Registration(ctx)
	}
	if err != nil {
		slog.WarnContext(ctx, "cli: read the user service registration", "error", err)
		return DaemonStatus{}, false, nil
	}
	if !registration.Enabled {
		return DaemonStatus{}, false, nil
	}
	pid, err := checkedServicePID(ctx, deps, paths, manager)
	if err != nil {
		return DaemonStatus{}, true, err
	}
	if pid == 0 {
		if err := manager.Start(ctx); err != nil {
			return DaemonStatus{}, true, serviceOperationError(err)
		}
	}
	probe := bootstrapDaemonProbe{deps: deps, homePaths: paths}
	status, err := waitForServiceDaemon(ctx, &probe, manager, deps.bootstrapAttachTimeout, nil)
	return status, true, err
}

func (e *bootstrapExecution) attachUserService(probe *bootstrapDaemonProbe) (bool, error) {
	ctx := e.cmd.Context()
	manager, err := e.deps.openUserService(e.homePaths, e.installedPath)
	if err != nil {
		return false, writeBootstrapFailure(e.cmd, bootstrapPhaseResolve, bootstrapProbeUnavailable, err)
	}
	registration, err := manager.Registration(ctx)
	if err != nil {
		return false, writeBootstrapFailure(
			e.cmd,
			bootstrapPhaseResolve,
			bootstrapProbeUnavailable,
			serviceOperationError(err),
		)
	}
	if !registration.Enabled {
		return false, nil
	}
	if err := writeBootstrapEvent(e.cmd, bootstrapEvent{
		Type: bootstrapEventType, Phase: bootstrapPhaseAttach, Status: bootstrapStatusStarted,
		Resolution: bootstrapResolutionAttach, Message: "Connecting to the CompozyOS user service.",
	}); err != nil {
		return true, err
	}
	status, err := e.startOrWaitForService(ctx, probe, manager, registration.UsesBinary)
	if err != nil {
		return true, writeBootstrapFailure(e.cmd, bootstrapPhaseAttach, bootstrapProbeUnavailable, err)
	}
	// The serving phase can precede discovery publication. It allows attachment, but not replacement.
	if registration.UsesBinary && !e.options.servingAs(status, status.PID) &&
		compozyupdate.RuntimeOwnedByDesktopApp(e.homePaths, e.installedPath) {
		info, running, err := daemonInfo(e.homePaths, e.deps)
		if err != nil {
			return true, writeBootstrapFailure(e.cmd, bootstrapPhaseAttach, bootstrapProbeUnavailable, err)
		}
		if !running || info.PID != status.PID || !info.StartedAt.Equal(status.StartedAt) {
			return true, writeBootstrapFailure(
				e.cmd,
				bootstrapPhaseAttach,
				bootstrapProbeUnavailable,
				errServiceDaemonChanged,
			)
		}
		if !info.ServiceRestart {
			// Older daemons can start a daemon outside the service during an RPC restart.
			if err := validateBootstrapCompatibility(
				status,
				e.options.minimumRuntime,
				e.options.appVersion,
			); err != nil {
				err = wrapCLIError(
					"cli: wait for active turns to end, stop the user service, and reopen the desktop app",
					err,
				)
				return true, writeBootstrapFailure(e.cmd, bootstrapPhaseAttach, bootstrapProbeListeningUnhealthy, err)
			}
			return true, writeAttachedBootstrap(e.cmd, e.options, status)
		}
		_, err = e.replaceOutdatedDesktopRuntime(status, func() error {
			if err := e.bootstrapUpdateRuntime().restartRunningDaemon(ctx); err != nil {
				return err
			}
			var err error
			status, err = e.waitForUserService(ctx, probe, manager)
			return err
		})
		if err != nil {
			return true, writeBootstrapFailure(e.cmd, bootstrapPhaseProvision, bootstrapProbeListeningUnhealthy, err)
		}
	}
	return true, writeAttachedBootstrap(e.cmd, e.options, status)
}

func (e *bootstrapExecution) startOrWaitForService(
	ctx context.Context, probe *bootstrapDaemonProbe, manager userService, usesDesktopBinary bool,
) (DaemonStatus, error) {
	pid, err := checkedServicePID(ctx, probe.deps, probe.homePaths, manager)
	if err != nil {
		return DaemonStatus{}, err
	}
	if pid == 0 {
		if usesDesktopBinary {
			if err := e.provisionStoppedServiceRuntime(); err != nil {
				return DaemonStatus{}, err
			}
		}
		if err := manager.Start(ctx); err != nil {
			return DaemonStatus{}, serviceOperationError(err)
		}
	}
	return e.waitForUserService(ctx, probe, manager)
}

func (e *bootstrapExecution) provisionStoppedServiceRuntime() error {
	resolution := bootstrapResolutionStart
	switch {
	case compozyupdate.RuntimeOwnedByDesktopApp(e.homePaths, e.installedPath):
		replace, err := e.stoppedDesktopRuntimeNeedsProvision(e.installedPath)
		if err != nil {
			return err
		}
		if replace {
			resolution = bootstrapResolutionProvision
		}
	default:
		if _, err := os.Lstat(e.installedPath); errors.Is(err, os.ErrNotExist) {
			resolution = bootstrapResolutionProvision
		}
	}
	return provisionBootstrapRuntime(e.cmd, &bootstrapProvisionRequest{
		resolution: resolution, homePaths: e.homePaths, bundlePath: e.bundlePath,
		installedPath: e.installedPath, provenance: e.provenance(),
	})
}

func (e *bootstrapExecution) waitForUserService(
	ctx context.Context, probe *bootstrapDaemonProbe, manager userService,
) (DaemonStatus, error) {
	serving := bootstrapServingProbe{execution: e}
	return waitForServiceDaemon(ctx, probe, manager, e.deps.bootstrapAttachTimeout, &serving)
}

func waitForServiceDaemon(
	ctx context.Context, probe *bootstrapDaemonProbe, manager userService, timeout time.Duration,
	serving *bootstrapServingProbe,
) (DaemonStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	boot := serviceBootWait{deadline: time.Now().Add(probe.deps.startTimeout)}
	return pollUntil(ctx, timeout, probe.deps.pollInterval, nil,
		"cli: the user service daemon did not become ready. "+
			"Check 'compozy service status' and logs/compozy.log in the CompozyOS home",
		func(ctx context.Context, _ pollEvent) (DaemonStatus, bool, error) {
			pid, err := checkedServicePID(ctx, probe.deps, probe.homePaths, manager)
			if ctx.Err() != nil {
				return DaemonStatus{}, false, ctx.Err()
			}
			if err != nil {
				return DaemonStatus{}, false, err
			}
			status, ready, err := probe.status(ctx)
			if _, ok := errors.AsType[*bootstrapConfigFailure](err); ok {
				return DaemonStatus{}, false, err
			}
			if ready && status.PID == pid && ctx.Err() == nil {
				return status, true, nil
			}
			if pid > 0 && serving != nil {
				if status, ok := serving.status(ctx, pid); ok &&
					probe.deps.processMatchesStartTime(pid, status.StartedAt) && ctx.Err() == nil {
					return status, true, nil
				}
			}
			if timeout > probe.deps.startTimeout {
				return DaemonStatus{}, false, boot.observe(pid)
			}
			return DaemonStatus{}, false, nil
		})
}

type serviceBootWait struct {
	deadline time.Time
	pid      int
}

func (w *serviceBootWait) observe(pid int) error {
	if pid > 0 && pid == w.pid {
		return nil
	}
	if time.Now().After(w.deadline) {
		return errServiceDidNotStart
	}
	w.pid = pid
	return nil
}

func checkedServicePID(
	ctx context.Context,
	deps commandDeps,
	paths config.HomePaths,
	manager userService,
) (int, error) {
	pid, err := manager.MainPID(ctx)
	if err != nil {
		return 0, serviceOperationError(err)
	}
	info, running, err := daemonInfo(paths, deps)
	if err != nil || !running || info.PID == pid {
		return pid, err
	}
	// The manager can replace its process between the PID and discovery reads.
	pid, err = manager.MainPID(ctx)
	if err != nil {
		return 0, serviceOperationError(err)
	}
	info, running, err = daemonInfo(paths, deps)
	if err == nil && running && info.PID != pid {
		return 0, service.ErrDaemonConflict
	}
	return pid, err
}

func runServiceDaemon(cmd *cobra.Command, deps commandDeps, platform string) error {
	return serviceDaemonExit(cmd, runDaemonForeground(cmd.Context(), deps, false), platform == platformDarwin)
}

func serviceDaemonConflict(err error) bool {
	return errors.Is(err, errLocalDaemonAlreadyRunning) || errors.Is(err, compozydaemon.ErrAlreadyRunning)
}

func serviceDaemonExit(cmd *cobra.Command, err error, launchd bool) error {
	switch {
	case serviceDaemonConflict(err):
		cmd.PrintErrln(service.ErrDaemonConflict)
		if err != errLocalDaemonAlreadyRunning && err != compozydaemon.ErrAlreadyRunning {
			cmd.PrintErrln(err)
		}
		return nil
	case err == nil && launchd:
		// launchd restarts after normal shutdown. A lock conflict is the only clean exit.
		return withCommandExitCode(1, errServiceKeepAlive)
	default:
		return err
	}
}

// Only the service manager supplies these operation labels. Keep paths and
// errors from the operating system verbatim.
func serviceOperationError(err error) error {
	if !usePortuguese() || !strings.HasPrefix(err.Error(), "service: ") {
		return err
	}
	return &cliContextError{cause: err, render: func(format OutputFormat) string {
		if format != OutputHuman {
			return err.Error()
		}
		cause := errors.Unwrap(err)
		if cause == nil {
			return humanLabel(err.Error())
		}
		label, found := strings.CutSuffix(err.Error(), ": "+cause.Error())
		if !found {
			return err.Error()
		}
		for _, prefix := range []string{"service: create directory for ", "service: write "} {
			if path, ok := strings.CutPrefix(label, prefix); ok {
				label = fmt.Sprintf(humanLabel(prefix+"%s"), path)
				return label + ": " + humanCLIErrorText(cause)
			}
		}
		return humanLabel(label) + ": " + humanCLIErrorText(cause)
	}}
}
