package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/procutil"
	compozyupdate "github.com/compozy/compozy/internal/update"
	"github.com/compozy/compozy/internal/version"
)

type settingsUpdateController struct {
	manager       settingsUpdateManager
	spawn         func(context.Context, *compozyupdate.Operation) error
	holder        func(compozyupdate.Actor) (compozyupdate.Holder, error)
	restartStatus func(context.Context) *contract.RuntimeRestartPayload
	restart       func(context.Context) (RestartOperation, error)
}

var _ core.SettingsUpdateController = settingsUpdateController{}

type settingsUpdateManager interface {
	Snapshot(context.Context) (compozyupdate.MultiState, error)
	Refresh(context.Context) (compozyupdate.MultiState, error)
	PlanOperation(context.Context, compozyupdate.Actor, []compozyupdate.Target, compozyupdate.Holder) (
		compozyupdate.OperationRequest,
		error,
	)
	AcquireOperation(context.Context, compozyupdate.OperationRequest) (*compozyupdate.Operation, error)
	OperationStore() *compozyupdate.OperationStore
}

func (c settingsUpdateController) GetUpdate(ctx context.Context) (compozyupdate.MultiState, error) {
	if c.manager == nil {
		return compozyupdate.MultiState{}, errors.New("daemon: settings update manager is required")
	}
	return c.manager.Snapshot(ctx)
}

func (c settingsUpdateController) CheckUpdate(ctx context.Context) (compozyupdate.MultiState, error) {
	if c.manager == nil {
		return compozyupdate.MultiState{}, errors.New("daemon: settings update manager is required")
	}
	return c.manager.Refresh(ctx)
}

// RuntimeRestartStatus omits restart guidance while an update owns the runtime transition.
func (c settingsUpdateController) RuntimeRestartStatus(ctx context.Context) *contract.RuntimeRestartPayload {
	if c.restartStatus == nil {
		return nil
	}
	restart := c.restartStatus(ctx)
	if restart == nil {
		return nil
	}
	store := c.manager.OperationStore()
	operation, err := store.Read(ctx)
	if err != nil {
		return nil
	}
	blocked, err := store.BlocksManualDaemonRestart(operation)
	if err != nil || blocked {
		return nil
	}
	return restart
}

func (c settingsUpdateController) ApplyUpdate(
	ctx context.Context,
	targets []compozyupdate.Target,
) (core.SettingsUpdateApply, error) {
	if c.manager == nil || c.spawn == nil || c.holder == nil {
		return core.SettingsUpdateApply{}, errors.New("daemon: settings update apply is not configured")
	}
	if slices.Contains(targets, compozyupdate.TargetRuntime) && c.restartStatus != nil && c.restart != nil {
		if result, err := c.restartInstalledTarget(ctx); err != nil || result.Status != "" {
			return result, err
		}
	}
	holder, err := c.holder(compozyupdate.ActorDaemon)
	if err != nil {
		return core.SettingsUpdateApply{}, err
	}
	requestedTargets := slices.Clone(targets)
	request, err := c.manager.PlanOperation(ctx, compozyupdate.ActorWeb, targets, holder)
	if err != nil {
		return core.SettingsUpdateApply{
			Targets: requestedTargets, Status: compozyupdate.ApplyStatusFailed, Message: err.Error(),
		}, err
	}
	operation, err := c.manager.AcquireOperation(ctx, request)
	if err != nil {
		if blocked, ok := errors.AsType[*compozyupdate.BlockedError](err); ok {
			return core.SettingsUpdateApply{
				Targets: requestedTargets, Status: compozyupdate.ApplyStatusBlocked,
				OperationID: blocked.Operation.ID, Message: "An update operation is already active.",
				Holder: blocked.Operation.Holder,
			}, nil
		}
		return core.SettingsUpdateApply{
			Targets: requestedTargets, Status: compozyupdate.ApplyStatusFailed, Message: err.Error(),
		}, err
	}
	// The planner can defer a target. Report only the targets that this operation owns.
	acceptedTargets := slices.Clone(operation.Targets)
	detachedCtx := context.WithoutCancel(ctx)
	if err := c.spawn(detachedCtx, operation); err != nil {
		_, transitionErr := c.manager.OperationStore().Transition(
			detachedCtx, operation.ID, operation.Holder.ExecutorGeneration, operation.Revision,
			compozyupdate.Transition{
				Kind: compozyupdate.TransitionPhase, Actor: compozyupdate.ActorDaemon,
				Target: operation.ActiveTarget, Phase: compozyupdate.PhaseFailed, Percent: -1,
				LastError: err.Error(), Outcome: string(compozyupdate.StatusFailed),
			},
		)
		result := core.SettingsUpdateApply{
			Targets: acceptedTargets, Status: compozyupdate.ApplyStatusAccepted, OperationID: operation.ID,
			Message: "Update accepted.",
		}
		if transitionErr != nil {
			return result, errors.Join(err, transitionErr)
		}
		return result, nil
	}
	return core.SettingsUpdateApply{
		Targets: acceptedTargets, Status: compozyupdate.ApplyStatusAccepted, OperationID: operation.ID,
		Message: "Update accepted.",
	}, nil
}

// restartInstalledTarget avoids downloading and replacing an already installed runtime.
func (c settingsUpdateController) restartInstalledTarget(ctx context.Context) (core.SettingsUpdateApply, error) {
	status := c.restartStatus(ctx)
	if status == nil || status.InstalledVersion == "" {
		return core.SettingsUpdateApply{}, nil
	}
	snapshot, err := c.manager.Snapshot(ctx)
	if err != nil || snapshot.Operation != nil {
		return core.SettingsUpdateApply{}, err
	}
	installed, err := semver.NewVersion(status.InstalledVersion)
	if err != nil {
		return core.SettingsUpdateApply{}, nil
	}
	target, err := semver.NewVersion(snapshot.Runtime.LatestVersion)
	if err != nil || installed.LessThan(target) {
		return core.SettingsUpdateApply{}, nil
	}
	targets := []compozyupdate.Target{compozyupdate.TargetRuntime}
	operation, err := c.restart(ctx)
	if err != nil {
		if blocked, ok := errors.AsType[*compozyupdate.BlockedError](err); ok {
			return core.SettingsUpdateApply{
				Targets: targets, Status: compozyupdate.ApplyStatusBlocked,
				OperationID: blocked.Operation.ID, Message: "An update operation is already active.",
				Holder: blocked.Operation.Holder,
			}, nil
		}
		return core.SettingsUpdateApply{
			Targets: targets, Status: compozyupdate.ApplyStatusFailed, Message: err.Error(),
		}, err
	}
	// An app update, if available, stays on offer after the daemon reconnects.
	return core.SettingsUpdateApply{
		Targets: targets, Status: compozyupdate.ApplyStatusAccepted,
		RestartOperationID: operation.OperationID, Message: "Restart accepted.",
	}, nil
}

func (c settingsUpdateController) CancelUpdate(ctx context.Context) (core.SettingsUpdateCancel, error) {
	if c.manager == nil {
		return core.SettingsUpdateCancel{}, errors.New("daemon: settings update manager is required")
	}
	operation, err := c.manager.OperationStore().Read(ctx)
	if err != nil {
		return core.SettingsUpdateCancel{}, err
	}
	if operation == nil {
		return core.SettingsUpdateCancel{
			Status: compozyupdate.StatusCanceled, Message: "No update operation is active.",
		}, nil
	}
	canceled, err := c.manager.OperationStore().Transition(
		ctx, operation.ID, "", operation.Revision,
		compozyupdate.Transition{
			Kind: compozyupdate.TransitionCancel, Actor: compozyupdate.ActorWeb,
			Target: operation.ActiveTarget, Percent: -1, Outcome: string(compozyupdate.StatusCanceled),
		},
	)
	if errors.Is(err, compozyupdate.ErrOperationNotCancelable) {
		return core.SettingsUpdateCancel{
			Status: compozyupdate.StatusBlocked, OperationID: operation.ID,
			Message: fmt.Sprintf(
				"The update operation cannot be canceled during the %s phase.",
				settingsUpdateOperationPhase(operation),
			),
			Holder: operation.Holder,
		}, nil
	}
	if errors.Is(err, compozyupdate.ErrExecutorFenced) {
		return core.SettingsUpdateCancel{
			Status: compozyupdate.StatusBlocked, OperationID: operation.ID,
			Message: "The update operation has a live executor and was not canceled.", Holder: operation.Holder,
		}, nil
	}
	if err != nil {
		return core.SettingsUpdateCancel{}, err
	}
	return core.SettingsUpdateCancel{
		Status: compozyupdate.StatusCanceled, OperationID: canceled.ID,
		Message: "Canceled dormant update operation; the update channel is free.",
	}, nil
}

func settingsUpdateOperationPhase(operation *compozyupdate.Operation) compozyupdate.OperationPhase {
	if operation == nil {
		return ""
	}
	if operation.ActiveTarget == compozyupdate.TargetRuntime && operation.Runtime != nil {
		return operation.Runtime.Phase
	}
	if operation.ActiveTarget == compozyupdate.TargetApp && operation.App != nil {
		return operation.App.Phase
	}
	return ""
}

func newSettingsUpdateManager(d *Daemon, logger *slog.Logger) (*compozyupdate.Manager, error) {
	if d == nil || logger == nil {
		return nil, errors.New("daemon: settings update daemon is required")
	}
	return compozyupdate.NewManager(&compozyupdate.Config{
		HomePaths:       d.homePaths,
		CurrentVersion:  version.Current().Version,
		ExecutablePath:  d.installedExecutable,
		Getenv:          os.Getenv,
		OperationEvents: compozyupdate.NewSlogOperationEventEmitter(logger),
	})
}

func newSettingsUpdateController(d *Daemon, manager settingsUpdateManager) settingsUpdateController {
	return settingsUpdateController{
		manager:       manager,
		restartStatus: d.RuntimeRestartStatus,
		restart:       d.RequestRestart,
		holder: func(surface compozyupdate.Actor) (compozyupdate.Holder, error) {
			return newDaemonUpdateHolder(d, surface)
		},
		spawn: func(ctx context.Context, operation *compozyupdate.Operation) error {
			return spawnDetachedUpdateCoordinator(context.WithoutCancel(ctx), d, operation)
		},
	}
}

func newDaemonUpdateHolder(d *Daemon, surface compozyupdate.Actor) (compozyupdate.Holder, error) {
	if d == nil || d.pid == nil || d.processStartedAt == nil || d.processToken == nil || d.now == nil {
		return compozyupdate.Holder{}, errors.New("daemon: update executor identity dependencies are required")
	}
	pid := d.pid()
	startedAt, err := d.processStartedAt(pid)
	if err != nil {
		return compozyupdate.Holder{}, fmt.Errorf("daemon: resolve update executor identity: %w", err)
	}
	token, tokenErr := d.processToken(pid)
	if tokenErr != nil {
		token = ""
	}
	generation, err := compozyupdate.NewExecutorGeneration()
	if err != nil {
		return compozyupdate.Holder{}, err
	}
	return compozyupdate.Holder{
		PID: pid, PIDStartTime: startedAt, ProcessToken: token, Surface: surface,
		ExecutorGeneration: generation, LeaseExpiresAt: d.now().UTC().Add(2 * time.Minute),
	}, nil
}

func spawnDetachedUpdateCoordinator(
	ctx context.Context,
	d *Daemon,
	operation *compozyupdate.Operation,
) error {
	if d == nil || operation == nil || operation.Holder == nil {
		return errors.New("daemon: update coordinator operation is required")
	}
	binary, err := d.installedExecutable()
	if err != nil {
		return fmt.Errorf("daemon: resolve update coordinator executable: %w", err)
	}
	process, err := d.startDetached(ctx, detachedStartRequest{
		binary: binary,
		args: []string{
			string(compozyupdate.ActorDaemon), "update-coordinator",
			"--operation-id", operation.ID,
			"--executor-generation", operation.Holder.ExecutorGeneration,
		},
		sandbox: procutil.WithoutInternalHandoffEnv(os.Environ()),
		logPath: d.homePaths.DaemonStdioLogFile,
	})
	if err != nil {
		return fmt.Errorf("daemon: spawn update coordinator: %w", err)
	}
	if process == nil || process.PID() <= 0 {
		return errors.New("daemon: detached update coordinator process is invalid")
	}
	return nil
}
