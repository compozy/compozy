package cli

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"time"

	compozydaemon "github.com/compozy/compozy/internal/daemon"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/service"
	compozyupdate "github.com/compozy/compozy/internal/update"

	"github.com/spf13/cobra"
)

const (
	daemonStartedValue = "Started"
	daemonStatusValue  = "Status"
	versionValue       = "Version"
	daemonDaemonKey    = "daemon"
	daemonDisabledKey  = "disabled"
	daemonStartKey     = "start"
	daemonStopKey      = "stop"
	daemonStartedAtKey = "started_at"
	daemonStatusKey    = "status"
	versionKey         = "version"
)

const internalChildFlagName = "internal-child"
const exitWhenOrphanedFlagName = "exit-when-orphaned"

type daemonProcess interface {
	PID() int
	Done() <-chan struct{}
	Wait() error
	Terminate() error
}

func newDaemonCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   daemonDaemonKey,
		Short: "Manage the CompozyOS daemon",
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateOutputFormat(cmd); err != nil {
				return err
			}
			if err := validateComputerFlag(cmd); err != nil {
				return err
			}
			if cmd.Name() == "restarts" {
				return nil
			}
			return rejectMachineProfileFlag(cmd)
		},
	}
	configureMachineProfileFlag(cmd, true)

	cmd.AddCommand(newDaemonProfileCommand(deps))
	cmd.AddCommand(newDaemonStorageCommand(deps))
	cmd.AddCommand(newDaemonStartCommand(deps), newStatusCommand(deps))
	cmd.AddCommand(newDaemonBootstrapCommand(deps))
	cmd.AddCommand(newDaemonRelaunchCommand(deps))
	cmd.AddCommand(newDaemonPreflightCommand(deps))
	cmd.AddCommand(newDaemonUpdateCoordinatorCommand(deps))
	cmd.AddCommand(newDaemonAppTransitionCommand(deps))
	cmd.AddCommand(newDaemonAppDiagnosticBundleCommand(deps))
	cmd.AddCommand(newDaemonStopCommand(deps), newDaemonRestartCommand(deps), newDaemonRestartsCommand(deps))
	return cmd
}

func newDaemonUpdateCoordinatorCommand(deps commandDeps) *cobra.Command {
	var operationID string
	var executorGeneration string
	cmd := &cobra.Command{
		Use:    "update-coordinator",
		Short:  "Internal detached update coordinator",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDaemonUpdateCoordinator(cmd.Context(), deps, operationID, executorGeneration)
		},
	}
	cmd.Flags().StringVar(&operationID, "operation-id", "", "Update operation id")
	cmd.Flags().StringVar(&executorGeneration, "executor-generation", "", "Update executor generation")
	mustMarkFlagRequired(cmd, "operation-id")
	mustMarkFlagRequired(cmd, "executor-generation")
	return cmd
}

func runDaemonUpdateCoordinator(
	ctx context.Context,
	deps commandDeps,
	operationID string,
	executorGeneration string,
) error {
	manager, homePaths, err := resolveUpdateManager(deps)
	if err != nil {
		return err
	}
	operation, err := manager.OperationStore().Read(ctx)
	if err != nil {
		return err
	}
	if operation == nil || operation.ID != strings.TrimSpace(operationID) || operation.Holder == nil ||
		operation.Holder.ExecutorGeneration != strings.TrimSpace(executorGeneration) {
		return compozyupdate.ErrExecutorFenced
	}
	startedAt, err := procutil.StartedAt(os.Getpid())
	if err != nil {
		return wrapCLIError("cli: resolve detached update executor identity", err)
	}
	holder := *operation.Holder
	holder.PID = os.Getpid()
	holder.PIDStartTime = startedAt
	holder.ProcessToken = procutil.CreationProcessToken(holder.PID)
	holder.Surface = compozyupdate.ActorDaemon
	holder.LeaseExpiresAt = deps.now().UTC().Add(compozyupdate.DefaultLeaseDuration)
	transitionKind := compozyupdate.TransitionRenewLease
	fenceGeneration := executorGeneration
	live, err := manager.OperationStore().HolderLive(operation.Holder)
	if err != nil {
		return err
	}
	if !live {
		transitionKind = compozyupdate.TransitionAcquireLease
		fenceGeneration = ""
	}
	operation, err = manager.OperationStore().Transition(
		ctx,
		operation.ID,
		fenceGeneration,
		operation.Revision,
		compozyupdate.Transition{
			Kind: transitionKind, Actor: compozyupdate.ActorDaemon, Target: operation.ActiveTarget,
			Holder: &holder, Percent: operation.Percent,
		},
	)
	if err != nil {
		return err
	}
	runtime := newCLIUpdateRuntime(deps, homePaths)
	coordinator, err := compozyupdate.NewCoordinator(compozyupdate.CoordinatorConfig{
		Store: manager.OperationStore(), ReleaseManager: manager, BinaryManager: manager, Runtime: runtime,
	})
	if err != nil {
		return err
	}
	return coordinator.Run(ctx, operation.ID, holder.ExecutorGeneration)
}

func newDaemonStartCommand(deps commandDeps) *cobra.Command {
	var (
		foreground       bool
		internalChild    bool
		internalService  bool
		exitWhenOrphaned bool
	)

	cmd := &cobra.Command{
		Use:   daemonStartKey,
		Short: "Start the CompozyOS daemon",
		Example: `  # Start CompozyOS in the background and wait for readiness
  compozy daemon start

  # Keep logs attached to the current terminal
  compozy daemon start --foreground`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if internalService {
				if runtime.GOOS == platformDarwin {
					captureServiceOutput(cmd.Context(), deps)
				}
				return runServiceDaemon(cmd, deps, runtime.GOOS)
			}
			if internalChild {
				return runDaemonForegroundChild(cmd.Context(), deps, exitWhenOrphaned)
			}
			if foreground {
				err := runDaemonForeground(cmd.Context(), deps, exitWhenOrphaned)
				if runtime.GOOS == platformLinux && serviceDaemonConflict(err) {
					supervisor, detectErr := service.DetectSupervisor(cmd.Context(), os.Getpid())
					if detectErr == nil && supervisor != "" {
						return serviceDaemonExit(cmd, err, false)
					}
				}
				return err
			}
			deps.progress = commandProgress(cmd)
			status, err := runDaemonDetached(cmd.Context(), deps)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, daemonStatusBundle(status, deps.now))
		},
	}
	cmd.Flags().BoolVar(&foreground, "foreground", false, "Run the daemon in the foreground")
	cmd.Flags().BoolVar(&internalChild, internalChildFlagName, false, "Internal detached child mode")
	mustMarkFlagHidden(cmd, internalChildFlagName)
	cmd.Flags().BoolVar(&internalService, "internal-service", false, "Internal user service mode")
	mustMarkFlagHidden(cmd, "internal-service")
	cmd.Flags().BoolVar(
		&exitWhenOrphaned,
		exitWhenOrphanedFlagName,
		false,
		"Exit when the parent process exits (test harness use)",
	)
	mustMarkFlagHidden(cmd, exitWhenOrphanedFlagName)
	return cmd
}

func newDaemonRelaunchCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:    "relaunch",
		Short:  "Internal daemon relaunch helper",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime, err := loadRuntimeContext(deps)
			if err != nil {
				return err
			}

			sandbox := os.Environ()
			if runtime.HomePaths.HomeDir != "" {
				sandbox = withSandboxEnvVar(sandbox, compozyHomeEnvKey, runtime.HomePaths.HomeDir)
			}
			return deps.runRelaunchHelper(cmd.Context(), &compozydaemon.RelaunchHelperConfig{
				HomePaths:      runtime.HomePaths,
				ReleaseTimeout: compozydaemon.GracefulShutdownTimeout(&runtime.Config) + 5*time.Second,
				OperationID:    strings.TrimSpace(os.Getenv(compozydaemon.RestartOperationEnvKey)),
				Executable:     deps.executable,
				Sandbox:        sandbox,
			})
		},
	}
}

func newDaemonStopCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   daemonStopKey,
		Short: "Stop the CompozyOS daemon",
		Example: `  # Ask the running daemon to stop
  compozy daemon stop`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			deps.progress = commandProgress(cmd)
			status, startsAtLogin, err := stopLocalDaemon(cmd.Context(), deps, cmd.Parent().Name() == "service")
			if err != nil {
				return err
			}
			if startsAtLogin {
				const notice = "The user service starts the daemon again at the next login. " +
					"To remove the service, run `compozy service uninstall`"
				cmd.PrintErrln(commandLabel(cmd, notice))
			}
			return writeCommandOutput(cmd, daemonStatusBundle(status, deps.now))
		},
	}
}

func newDaemonRestartCommand(deps commandDeps) *cobra.Command {
	var opts restartOptions
	cmd := &cobra.Command{
		Use:     "restart [schedule-id]",
		Example: "# Output example\ncompozy daemon restart --dry-run\ncompozy daemon restart --status ID",
		Short:   "Restart the local CompozyOS daemon",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.selected() || len(args) > 0 {
				return opts.run(cmd, deps, args)
			}
			runtime, err := loadRuntimeContext(deps)
			if err != nil {
				return err
			}
			deps.progress = commandProgress(cmd)
			if err := newCLIUpdateRuntime(deps, runtime.HomePaths).RestartDaemon(cmd.Context()); err != nil {
				return err
			}
			status, err := daemonStatusFromDeps(cmd.Context(), deps, runtime)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, daemonStatusBundle(status, deps.now))
		},
	}
	opts.flags(cmd)
	return cmd
}

// stopLocalDaemon also reports a user service that starts the daemon again at the next login.
func stopLocalDaemon(
	ctx context.Context,
	deps commandDeps,
	serviceOnly bool,
) (_ DaemonStatus, _ bool, returnErr error) {
	runtime, err := loadRepairRuntimeContext(deps)
	if err != nil {
		return DaemonStatus{}, false, err
	}
	info, running, err := daemonInfo(runtime.HomePaths, deps)
	if err != nil {
		return DaemonStatus{}, false, err
	}
	if !running {
		return DaemonStatus{}, false, cliErrorf("cli: daemon is not running; start it with `compozy daemon start`")
	}
	manager, startsAtLogin := daemonUserService(ctx, deps, runtime.HomePaths, info.PID)
	if serviceOnly && manager == nil {
		return DaemonStatus{}, false, serviceOperationError(service.ErrDaemonConflict)
	}
	release, err := compozydaemon.HoldStopIntent(ctx, runtime.HomePaths.DaemonInfo, info)
	if err != nil {
		return DaemonStatus{}, false, wrapCLIError("cli: record daemon stop", err)
	}
	defer func() { returnErr = errors.Join(returnErr, release()) }()
	err = signalDaemonStop(ctx, deps, manager, info.PID)
	if err != nil {
		return DaemonStatus{}, false, err
	}
	deps.reportProgress(
		"Stopping the daemon. Active work has up to %s to end.",
		humanDuration(daemonStopWaitTimeout(deps.stopTimeout, &runtime.Config).String()),
	)
	status, err := waitForDaemonStop(ctx, deps, runtime, info)
	if err == nil && runtime.HomePaths.DaemonInfo != "" {
		// Forced termination can prevent the daemon from recording the stop itself.
		err = compozydaemon.WriteInfo(compozydaemon.StopReceiptPath(runtime.HomePaths.DaemonInfo, info), info)
	}
	return status, startsAtLogin, err
}
