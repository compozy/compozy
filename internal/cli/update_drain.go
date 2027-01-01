package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"time"
	"uuid"

	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	compozyupdate "github.com/compozy/compozy/internal/update"
	"github.com/spf13/cobra"
)

const (
	updateDrainTimeoutFlag    = "drain-timeout"
	defaultUpdateDrainTimeout = 2 * time.Minute
	updateAdmissionLockName   = "update-admission.lock"
)

type updateCommandOptions struct {
	whenIdle, wait bool
	checkOnly      bool
	cancel         bool
	ifIdle         bool
	drain          bool
	drainTimeout   time.Duration
}

func (o updateCommandOptions) validate(cmd *cobra.Command) error {
	switch {
	case o.whenIdle && (o.ifIdle || o.drain || o.checkOnly || o.cancel):
		return cliErrorf("cli: --when-idle conflicts with --if-idle, --drain, --check and --cancel")
	case o.wait && !o.whenIdle:
		return cliErrorf("cli: --wait requires --when-idle")
	case o.checkOnly && o.cancel:
		return cliErrorf("cli: --check and --cancel cannot be combined")
	case o.ifIdle && o.drain:
		return cliErrorf("cli: --if-idle and --drain cannot be combined")
	case (o.ifIdle || o.drain) && (o.checkOnly || o.cancel):
		return cliErrorf("cli: --if-idle and --drain are only for applying updates")
	case cmd.Flags().Changed(updateDrainTimeoutFlag) && !o.drain:
		return cliErrorf("cli: --drain-timeout requires --drain")
	case o.drain && o.drainTimeout <= 0:
		return cliErrorf("cli: --drain-timeout must be greater than zero")
	default:
		return nil
	}
}

func localUpdateDrainClient(deps commandDeps, homePaths compozyconfig.HomePaths) (drainClient, error) {
	target, err := resolveLocalClientTarget(deps, homePaths)
	if err != nil {
		return nil, err
	}
	return newClientForTarget(deps, target)
}

func requireUpdateDrainSafe(ctx context.Context, client drainClient) error {
	status, err := client.GetDrainStatus(ctx)
	if err != nil {
		return wrapCLIError("cli: read daemon drain status", err)
	}
	if status.SafeToStop {
		return nil
	}
	return &cliContextError{render: func(format OutputFormat) string {
		const message = "cli: daemon is not safe to stop (admission closed: %s, active session executions: %s, " +
			"active Loop execution claims: %s). Use update --drain to wait"
		return fmt.Sprintf(format.label(message), format.label(strconv.FormatBool(status.AdmissionClosed)),
			format.count(status.ActiveSessionExecutions), format.count(status.ActiveTaskClaims))
	}}
}

func (r *cliUpdateRuntime) acquireUpdateOperation(
	ctx context.Context,
	manager updateManager,
	client drainClient,
	options updateCommandOptions,
	request *compozyupdate.OperationRequest,
) (operation *compozyupdate.Operation, restore func() error, err error) {
	if !options.ifIdle && !options.drain {
		operation, err = manager.AcquireOperation(ctx, *request)
		return operation, nil, err
	}
	lock, err := compozydaemon.AcquireUpdateLock(
		filepath.Join(r.homePaths.HomeDir, updateAdmissionLockName),
		compozydaemon.UpdateLockOwner{PID: request.Holder.PID, StartedAt: request.Holder.PIDStartTime},
	)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		err = errors.Join(err, lock.Release())
	}()

	store := manager.OperationStore()
	existing, err := store.Read(ctx)
	if err != nil {
		return nil, nil, err
	}
	if existing != nil {
		live, err := store.HolderLive(existing.Holder)
		if err != nil {
			return nil, nil, err
		}
		if live {
			return nil, nil, &compozyupdate.BlockedError{Operation: *existing}
		}
	}

	beforeGuard := r.deps.now()
	if options.drain {
		restore, err = r.drainForUpdate(ctx, client, options.drainTimeout)
	} else {
		err = requireUpdateDrainSafe(ctx, client)
	}
	if err != nil {
		return nil, nil, err
	}
	now := r.deps.now()
	request.Holder.LeaseExpiresAt = now.Add(compozyupdate.DefaultLeaseDuration)
	request.Deadline = request.Deadline.Add(now.Sub(beforeGuard))
	operation, err = manager.AcquireOperation(ctx, *request)
	return operation, restore, err
}

func (r *cliUpdateRuntime) drainForUpdate(
	ctx context.Context, client drainClient, timeout time.Duration,
) (func() error, error) {
	original, err := r.DaemonIdentity(ctx)
	if err != nil {
		return nil, wrapCLIError("cli: identify daemon before draining", err)
	}
	r.deps.reportProgress("Waiting up to %s for the active work of the daemon.", humanDuration(timeout.String()))
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Older daemons lack the read endpoint and ignore drain ownership.
	if _, err := client.GetDrainStatus(waitCtx); err != nil {
		return nil, wrapCLIError("cli: read daemon drain status before update", err)
	}

	owner := uuid.NewV4().String()
	restore := func() error {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultUnixSocketClientTimeout)
		defer cancel()
		current, err := r.DaemonIdentity(cleanupCtx)
		if err != nil {
			return wrapCLIError("cli: identify daemon before restoring admission", err)
		}
		if current != original {
			return nil
		}
		if _, err := client.Undrain(cleanupCtx, owner); err != nil {
			return wrapCLIError("cli: restore daemon admission; retry with compozy undrain", err)
		}
		return nil
	}
	// An owned POST claims an explicit drain even while boot itself holds admission closed.
	status, err := client.Drain(waitCtx, owner)
	if err == nil {
		err = waitForUpdateDrain(waitCtx, client, status, timeout, r.deps.pollInterval)
	}
	if err != nil {
		return nil, wrapCLIError("cli: wait for daemon drain before update", errors.Join(err, restore()))
	}
	return restore, nil
}

func waitForUpdateDrain(
	ctx context.Context, client drainClient, status DrainStatusRecord, timeout time.Duration, interval time.Duration,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !status.AdmissionClosed {
		return cliErrorf("daemon admission reopened during drain")
	}
	if status.SafeToStop {
		return nil
	}
	_, err := pollUntil(ctx, timeout, interval, nil, "daemon did not drain before timeout",
		func(pollCtx context.Context, _ pollEvent) (DrainStatusRecord, bool, error) {
			status, err := client.GetDrainStatus(pollCtx)
			if err == nil && !status.AdmissionClosed {
				err = cliErrorf("daemon admission reopened during drain")
			}
			return status, status.SafeToStop, err
		},
	)
	if err != nil {
		return err
	}
	return ctx.Err()
}
