package cli

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"sync"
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
			return rejectMachineProfileFlag(cmd)
		},
	}
	configureMachineProfileFlag(cmd, true)

	cmd.AddCommand(newDaemonProfileCommand(deps))
	cmd.AddCommand(newDaemonStartCommand(deps), newStatusCommand(deps))
	cmd.AddCommand(newDaemonBootstrapCommand(deps))
	cmd.AddCommand(newDaemonRelaunchCommand(deps))
	cmd.AddCommand(newDaemonPreflightCommand(deps))
	cmd.AddCommand(newDaemonUpdateCoordinatorCommand(deps))
	cmd.AddCommand(newDaemonAppTransitionCommand(deps))
	cmd.AddCommand(newDaemonAppDiagnosticBundleCommand(deps))
	cmd.AddCommand(newDaemonStopCommand(deps), newDaemonRestartCommand(deps))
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
			status, startsAtLogin, err := stopLocalDaemon(cmd.Context(), deps)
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
	return &cobra.Command{
		Use: "restart", Short: "Restart the local CompozyOS daemon", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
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
}

// stopLocalDaemon also reports a user service that starts the daemon again at the next login.
func stopLocalDaemon(ctx context.Context, deps commandDeps) (DaemonStatus, bool, error) {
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
	startsAtLogin, err := requestDaemonStop(ctx, deps, runtime.HomePaths, info.PID)
	if err != nil {
		return DaemonStatus{}, false, err
	}
	deps.reportProgress(
		"Stopping the daemon. Active work has up to %s to end.",
		humanDuration(daemonStopWaitTimeout(deps.stopTimeout, &runtime.Config).String()),
	)
	status, err := waitForDaemonStop(ctx, deps, runtime, info)
	return status, startsAtLogin, err
}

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
	return runner.Run(ctx)
}
