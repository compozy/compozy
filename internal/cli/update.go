package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	compozyupdate "github.com/compozy/compozy/internal/update"
	"github.com/spf13/cobra"
)

const (
	updateUpdateKey               = "update"
	updateOutcomeCanceled         = "canceled"
	updateOutcomeFailed           = "failed"
	updateReleaseField            = "release"
	updateMessageLabel            = "Message"
	defaultSettingsRestartTimeout = 45 * time.Second
	restartStatusReady            = "ready"
	restartStatusFailed           = "failed"
)

type updateManager interface {
	InstallMethod(context.Context) (string, bool, error)
	AppRunning() (bool, error)
	compozyupdate.CoordinatorManager
	CheckAll(context.Context, compozyupdate.CheckOptions) (compozyupdate.MultiState, *compozyupdate.Release, error)
	PlanOperation(
		context.Context,
		compozyupdate.Actor,
		[]compozyupdate.Target,
		compozyupdate.Holder,
	) (compozyupdate.OperationRequest, error)
	AcquireOperation(context.Context, compozyupdate.OperationRequest) (*compozyupdate.Operation, error)
	OperationStore() *compozyupdate.OperationStore
}

type updateRecord struct {
	Status    compozyupdate.Status            `json:"status"`
	Runtime   compozyupdate.RuntimeTrackState `json:"runtime"`
	App       *compozyupdate.AppTrackState    `json:"app,omitzero"`
	Operation *compozyupdate.OperationView    `json:"operation,omitzero"`
}

type updateCancelRecord struct {
	Status      compozyupdate.Status  `json:"status"`
	OperationID string                `json:"operation_id,omitempty"`
	Message     string                `json:"message"`
	Holder      *compozyupdate.Holder `json:"holder,omitzero"`
}

func newUpdateCommand(deps commandDeps) *cobra.Command {
	var options updateCommandOptions

	cmd := &cobra.Command{
		Use:   updateUpdateKey,
		Short: "Check for and apply CompozyOS runtime and app updates",
		Long: "Check for and apply CompozyOS runtime and app updates. " +
			"Use --if-idle to apply only when the daemon already reports safe_to_stop, " +
			"or --drain to close admission and wait for that status. These flags are mutually " +
			"exclusive and apply only when an update is available. An unsafe status or a drain " +
			"timeout exits non-zero. Use --drain-timeout only with --drain.",
		Example: strings.TrimSpace(`
  compozy update
  compozy update --check
  compozy update --cancel
  compozy update --if-idle
  compozy update --drain --drain-timeout 5m
  compozy update -o json
		`),
		Args:    cobra.NoArgs,
		PreRunE: func(cmd *cobra.Command, _ []string) error { return rejectMachineProfileFlag(cmd) },
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := options.validate(cmd); err != nil {
				return err
			}
			return runUpdateCommand(cmd, deps, options)
		},
	}
	configureMachineProfileFlag(cmd, false)
	cmd.Flags().BoolVar(&options.checkOnly, "check", false, "Check without applying updates")
	cmd.Flags().BoolVar(&options.cancel, "cancel", false, "Cancel a dormant update operation")
	cmd.Flags().
		BoolVar(&options.ifIdle, "if-idle", false, "Apply only if the local daemon already reports safe to stop")
	cmd.Flags().
		BoolVar(&options.drain, "drain", false, "Close admission and wait for the local daemon to be safe to stop")
	cmd.Flags().DurationVar(
		&options.drainTimeout, updateDrainTimeoutFlag, defaultUpdateDrainTimeout, "Maximum time to drain (requires --drain)",
	)
	return cmd
}

func runUpdateCommand(cmd *cobra.Command, deps commandDeps, options updateCommandOptions) (returnErr error) {
	manager, homePaths, err := resolveUpdateManager(deps)
	if err != nil {
		return err
	}
	if options.cancel {
		return cancelUpdateOperation(cmd, manager)
	}

	deps.progress = commandProgress(cmd)
	deps.reportProgress("Checking for updates.")
	state, _, checkErr := manager.CheckAll(cmd.Context(), compozyupdate.CheckOptions{
		ForceRefresh: true,
	})
	record := updateRecordFromState(state)
	if checkErr != nil {
		return writeUpdateFailure(cmd, failedUpdateRecord(record, checkErr), checkErr)
	}
	targets := applicableUpdateTargets(state)
	if options.checkOnly || len(targets) == 0 {
		return writeCommandOutput(cmd, updateBundle(record, nil))
	}

	var drainControl drainClient
	if options.ifIdle || options.drain {
		drainControl, err = localUpdateDrainClient(deps, homePaths)
		if err != nil {
			return writeUpdateFailure(cmd, failedUpdateRecord(record, err, targets...), err)
		}
	}
	if options.ifIdle {
		if err := requireUpdateDrainSafe(cmd.Context(), drainControl); err != nil {
			return writeUpdateFailure(cmd, failedUpdateRecord(record, err, targets...), err)
		}
	}

	holder, err := newUpdateHolder(compozyupdate.ActorCLI, deps.now())
	if err != nil {
		return writeUpdateFailure(cmd, failedUpdateRecord(record, err, targets...), err)
	}
	request, err := manager.PlanOperation(cmd.Context(), compozyupdate.ActorCLI, targets, holder)
	if err != nil {
		return writeUpdateFailure(cmd, failedUpdateRecord(record, err, targets...), err)
	}
	runtime := newCLIUpdateRuntime(deps, homePaths)
	runtime.captureDaemonBeforeAppUpdate(request, record.Runtime)
	operation, restore, err := runtime.acquireUpdateOperation(cmd.Context(), manager, drainControl, options, &request)
	if restore != nil {
		defer func() {
			returnErr = errors.Join(returnErr, restore())
		}()
	}
	if err != nil {
		if operation != nil {
			return failAcquiredUpdate(cmd, manager, operation, record, err)
		}
		if blocked, ok := errors.AsType[*compozyupdate.BlockedError](err); ok {
			record = blockedUpdateRecord(record, &blocked.Operation, targets...)
		} else if options.ifIdle || options.drain {
			record = failedUpdateRecord(record, err, targets...)
		}
		return writeUpdateFailure(cmd, record, err)
	}
	deps.reportProgress("Installing the update. The download can take some minutes.")
	return runtime.runAcquiredUpdate(cmd, manager, operation, request, record)
}

func (r *cliUpdateRuntime) runAcquiredUpdate(
	cmd *cobra.Command,
	manager updateManager,
	operation *compozyupdate.Operation,
	request compozyupdate.OperationRequest,
	record updateRecord,
) error {
	coordinator, err := compozyupdate.NewCoordinator(compozyupdate.CoordinatorConfig{
		Store: manager.OperationStore(), ReleaseManager: manager, BinaryManager: manager, Runtime: r,
	})
	if err != nil {
		return failAcquiredUpdate(cmd, manager, operation, record, err)
	}
	runErr := coordinator.Run(cmd.Context(), operation.ID, operation.Holder.ExecutorGeneration)
	recovered := errors.Is(runErr, compozyupdate.ErrExecutorFenced)
	if !recovered && errors.Is(runErr, compozyupdate.ErrOperationConflict) {
		var readErr error
		recovered, readErr = updateRecoveryConfirmed(cmd.Context(), manager.OperationStore(), operation)
		if readErr != nil {
			return writeUpdateFailure(cmd, record, errors.Join(runErr, readErr))
		}
	}
	if recovered {
		return reportRecoveredUpdate(cmd, r.deps, manager, operation, record)
	}
	var archived *compozyupdate.Operation
	var appRunErr error
	if runErr == nil && request.App != nil && record.App != nil && record.App.Running {
		archived, appRunErr = waitForAppUpdateCompletion(
			cmd.Context(), r.deps, manager.OperationStore(), operation.ID, request.Deadline,
		)
	}
	record, runErr = r.finalizeUpdateRecord(cmd.Context(), record, request, runErr, archived, appRunErr)
	if runErr != nil {
		return writeUpdateFailure(cmd, record, runErr)
	}
	return writeCommandOutput(cmd, updateBundle(record, nil))
}

func resolveUpdateManager(deps commandDeps) (updateManager, compozyconfig.HomePaths, error) {
	homePaths, err := deps.resolveHome()
	if err != nil {
		return nil, compozyconfig.HomePaths{}, err
	}
	if deps.newUpdateManager == nil {
		return nil, compozyconfig.HomePaths{}, cliErrorf("cli: update manager factory is required")
	}
	manager, err := deps.newUpdateManager(homePaths)
	return manager, homePaths, err
}

func applicableUpdateTargets(state compozyupdate.MultiState) []compozyupdate.Target {
	targets := make([]compozyupdate.Target, 0, 2)
	if state.Runtime.Status == compozyupdate.StatusAvailable && !state.Runtime.Managed {
		targets = append(targets, compozyupdate.TargetRuntime)
	}
	if state.App != nil && state.App.Status == compozyupdate.StatusAvailable {
		targets = append(targets, compozyupdate.TargetApp)
	}
	return targets
}

func failAcquiredUpdate(
	cmd *cobra.Command,
	manager updateManager,
	operation *compozyupdate.Operation,
	record updateRecord,
	cause error,
) error {
	targets := []compozyupdate.Target(nil)
	if operation != nil && operation.Holder != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(cmd.Context()), defaultUnixSocketClientTimeout)
		defer cancel()
		targets = append(targets, operation.ActiveTarget)
		_, transitionErr := manager.OperationStore().Transition(
			ctx, operation.ID, operation.Holder.ExecutorGeneration, operation.Revision,
			compozyupdate.Transition{
				Kind: compozyupdate.TransitionPhase, Actor: compozyupdate.ActorCLI,
				Target: operation.ActiveTarget, Phase: compozyupdate.PhaseFailed,
				Percent: -1, LastError: cause.Error(), Outcome: updateOutcomeFailed,
			},
		)
		cause = errors.Join(cause, transitionErr)
	}
	return writeUpdateFailure(
		cmd,
		failedUpdateRecord(record, cause, targets...),
		cause,
	)
}

func cancelUpdateOperation(cmd *cobra.Command, manager updateManager) error {
	operation, err := manager.OperationStore().Read(cmd.Context())
	if err != nil {
		return err
	}
	if operation == nil {
		return writeCommandOutput(cmd, updateCancelBundle(updateCancelRecord{
			Status: compozyupdate.StatusCanceled, Message: "No update operation is active.",
		}))
	}
	canceled, err := manager.OperationStore().Transition(
		cmd.Context(), operation.ID, "", operation.Revision,
		compozyupdate.Transition{
			Kind: compozyupdate.TransitionCancel, Actor: compozyupdate.ActorCLI,
			Target: operation.ActiveTarget, Percent: -1, Outcome: updateOutcomeCanceled,
		},
	)
	if errors.Is(err, compozyupdate.ErrOperationNotCancelable) || errors.Is(err, compozyupdate.ErrExecutorFenced) {
		live, identityErr := manager.OperationStore().HolderLive(operation.Holder)
		if identityErr != nil {
			return identityErr
		}
		record := updateCancelRecord{
			Status: compozyupdate.StatusBlocked, OperationID: operation.ID, Holder: operation.Holder,
			Message: updateCancelDeclinedMessage(operation, live),
		}
		return writeUpdateCancelFailure(cmd, record, err)
	}
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, updateCancelBundle(updateCancelRecord{
		Status: compozyupdate.StatusCanceled, OperationID: canceled.ID,
		Message: "Canceled dormant update operation; the update channel is free.",
	}))
}

func updateCancelDeclinedMessage(operation *compozyupdate.Operation, holderLive bool) string {
	if !holderLive {
		return "The update operation has reached an irreversible installation phase and was not canceled."
	}
	if operation == nil || operation.Holder == nil {
		return "The update operation has a live executor and was not canceled."
	}
	return fmt.Sprintf(
		liveUpdateMessage,
		operation.ID,
		operation.Holder.PID,
		operation.Holder.Surface,
	)
}

func updateBundle(record updateRecord, cause error) outputBundle {
	return outputBundle{
		jsonValue: record,
		jsonl:     func(cmd *cobra.Command) error { return writeJSONLine(cmd, record) },
		human: func() (string, error) {
			rows := []keyValue{
				{Label: automationStatusValue, Value: humanUpdateStatus(record.Status)},
				{
					Label: "Runtime",
					Value: updateTrackSummary(
						record.Runtime.CurrentVersion,
						record.Runtime.LatestVersion,
						humanUpdateMethod(record.Runtime.InstallMethod),
					),
				},
			}
			if record.Runtime.Message != "" {
				rows = append(
					rows,
					keyValue{Label: updateMessageLabel, Value: humanUpdateMessage(&record.Runtime, cause)},
				)
			}
			if advice := humanUpdateAdvice(&record.Runtime); advice != "" {
				if record.Runtime.Managed {
					advice += " " + humanLabel("After the upgrade, run `compozy daemon restart`.")
				}
				rows = append(rows, keyValue{Label: "Recommendation", Value: advice})
			}
			if record.App != nil {
				rows = append(
					rows,
					keyValue{
						Label: "App",
						Value: updateTrackSummary(
							record.App.CurrentVersion,
							record.App.LatestVersion,
							humanLabel(appRunningLabel(record.App.Running)),
						),
					},
				)
			}
			if record.Runtime.ReleaseURL != "" {
				rows = append(rows, keyValue{Label: cliReleaseValue, Value: record.Runtime.ReleaseURL})
			}
			return renderHumanSection("Update", rows), nil
		},
		toon: func() (string, error) {
			fields := []string{automationStatusKey, loopRuntimeKey, updateReleaseField}
			values := []string{
				string(record.Status),
				updateTrackSummary(
					record.Runtime.CurrentVersion,
					record.Runtime.LatestVersion,
					record.Runtime.InstallMethod,
				),
				record.Runtime.ReleaseURL,
			}
			if record.App != nil {
				fields = slices.Insert(fields, 2, "app")
				values = slices.Insert(values, 2, updateTrackSummary(
					record.App.CurrentVersion,
					record.App.LatestVersion,
					appRunningLabel(record.App.Running),
				))
			}
			if record.Runtime.Managed && record.Runtime.Status == compozyupdate.StatusAvailable &&
				record.Runtime.Recommendation != "" {
				fields = append(fields, "recommendation")
				values = append(
					values,
					record.Runtime.Recommendation+" After the upgrade, run `compozy daemon restart`.",
				)
			}
			return renderToonObject(updateUpdateKey, fields, values), nil
		},
	}
}

func updateCancelBundle(record updateCancelRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		jsonl:     func(cmd *cobra.Command) error { return writeJSONLine(cmd, record) },
		human: func() (string, error) {
			return renderHumanSection("Update", []keyValue{
				{Label: automationStatusValue, Value: humanUpdateStatus(record.Status)},
				{Label: "Operation", Value: stringOrDash(record.OperationID)},
				{Label: updateMessageLabel, Value: humanUpdateCancelMessage(&record)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				updateUpdateKey,
				[]string{automationStatusKey, "operation_id", cliOutputMessageKey},
				[]string{
					string(record.Status), record.OperationID, record.Message,
				},
			), nil
		},
	}
}

func updateTrackSummary(current string, latest string, suffix string) string {
	value := stringOrDash(current)
	if latest != "" && latest != current {
		value += " → " + latest
	}
	if suffix != "" {
		value += " (" + suffix + ")"
	}
	return value
}

func appRunningLabel(running bool) string {
	if running {
		return daemonRunningStatus
	}
	return "closed"
}

func writeUpdateFailure(cmd *cobra.Command, record updateRecord, cause error) error {
	if writeErr := writeCommandOutput(cmd, updateBundle(record, cause)); writeErr != nil {
		return writeErr
	}
	if cause == nil {
		return errors.New(record.Runtime.Message)
	}
	return cause
}

func writeUpdateCancelFailure(cmd *cobra.Command, record updateCancelRecord, cause error) error {
	if writeErr := writeCommandOutput(cmd, updateCancelBundle(record)); writeErr != nil {
		return writeErr
	}
	return cause
}

func waitForSettingsRestart(
	ctx context.Context,
	deps commandDeps,
	client settingsRestartStatusClient,
	operationID string,
	progress *restartProgressWatch,
) error {
	if err := requirePollingContext(ctx); err != nil {
		return err
	}
	_, err := pollUntil(
		ctx,
		settingsRestartTimeout(deps),
		deps.pollInterval,
		nil,
		"cli: daemon restart did not complete before timeout",
		func(pollCtx context.Context, _ pollEvent) (SettingsRestartStatusRecord, bool, error) {
			status, err := client.GetSettingsRestartStatus(pollCtx, operationID)
			if err != nil {
				return SettingsRestartStatusRecord{}, false, nil
			}
			switch strings.TrimSpace(string(status.Status)) {
			case restartStatusReady:
				return status, true, nil
			case restartStatusFailed:
				if reason := strings.TrimSpace(status.FailureReason); reason != "" {
					return status, true, errors.New("cli: " + reason)
				}
				return status, true, cliErrorf("cli: daemon restart failed")
			default:
				if err := progress.observe(status); err != nil {
					return status, true, err
				}
				if progress.serves(pollCtx, status) {
					return status, true, nil
				}
				return SettingsRestartStatusRecord{}, false, nil
			}
		},
	)
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		// The caller stopped the wait. The restart can still complete, so this is not a timeout.
		return wrapCLIError("cli: the wait for the daemon restart was canceled", context.Canceled)
	}
	return err
}

type settingsRestartStatusClient interface {
	GetSettingsRestartStatus(context.Context, string) (SettingsRestartStatusRecord, error)
}

func settingsRestartTimeout(deps commandDeps) time.Duration {
	timeout := defaultSettingsRestartTimeout
	if deps.startTimeout > 0 && deps.stopTimeout > 0 {
		calculated := deps.startTimeout + deps.stopTimeout + (5 * time.Second)
		if calculated > timeout {
			timeout = calculated
		}
	}
	return timeout
}
