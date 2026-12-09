package cli

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/spf13/cobra"
)

const (
	updateDrainTimeoutFlag    = "drain-timeout"
	defaultUpdateDrainTimeout = 2 * time.Minute
)

type updateCommandOptions struct {
	checkOnly    bool
	cancel       bool
	ifIdle       bool
	drain        bool
	drainTimeout time.Duration
}

func (o updateCommandOptions) validate(cmd *cobra.Command) error {
	switch {
	case o.checkOnly && o.cancel:
		return errors.New("cli: --check and --cancel cannot be combined")
	case o.ifIdle && o.drain:
		return errors.New("cli: --if-idle and --drain cannot be combined")
	case (o.ifIdle || o.drain) && (o.checkOnly || o.cancel):
		return errors.New("cli: --if-idle and --drain are only for applying updates")
	case cmd.Flags().Changed(updateDrainTimeoutFlag) && !o.drain:
		return errors.New("cli: --drain-timeout requires --drain")
	case o.drain && o.drainTimeout <= 0:
		return errors.New("cli: --drain-timeout must be greater than zero")
	default:
		return nil
	}
}

func localUpdateDrainClient(deps commandDeps, homePaths compozyconfig.HomePaths) (drainClient, error) {
	target, err := resolveLocalClientTarget(deps, homePaths)
	if err != nil {
		return nil, err
	}
	return deps.newClient(target)
}

func requireUpdateDrainSafe(ctx context.Context, client drainClient) error {
	status, err := client.GetDrainStatus(ctx)
	if err != nil {
		return fmt.Errorf("cli: read daemon drain status: %w", err)
	}
	if status.SafeToStop {
		return nil
	}
	return fmt.Errorf(
		"cli: daemon is not safe to stop (admission closed: %t, active session executions: %d, active task claims: %d). "+
			"Use update --drain to wait",
		status.AdmissionClosed,
		status.ActiveSessionExecutions,
		status.ActiveTaskClaims,
	)
}

func (r *cliUpdateRuntime) prepareUpdateAdmission(
	ctx context.Context, client drainClient, options updateCommandOptions,
) (func() error, error) {
	switch {
	case options.ifIdle:
		return nil, requireUpdateDrainSafe(ctx, client)
	case options.drain:
		return r.drainForUpdate(ctx, client, options.drainTimeout)
	default:
		return nil, nil
	}
}

func (r *cliUpdateRuntime) drainForUpdate(
	ctx context.Context, client drainClient, timeout time.Duration,
) (func() error, error) {
	original, err := r.DaemonIdentity(ctx)
	if err != nil {
		return nil, fmt.Errorf("cli: identify daemon before draining: %w", err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	status, err := client.GetDrainStatus(waitCtx)
	if err != nil {
		return nil, fmt.Errorf("cli: read daemon drain status before update: %w", err)
	}

	var restore func() error
	if !status.AdmissionClosed {
		owner := uuid.NewV4().String()
		restore = func() error {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultUnixSocketClientTimeout)
			defer cancel()
			current, err := r.DaemonIdentity(cleanupCtx)
			if err != nil {
				return fmt.Errorf("cli: identify daemon before restoring admission: %w", err)
			}
			if current != original {
				return nil
			}
			if _, err := client.Undrain(cleanupCtx, owner); err != nil {
				return fmt.Errorf("cli: restore daemon admission; retry with compozy undrain: %w", err)
			}
			return nil
		}
		status, err = client.Drain(waitCtx, owner)
	}
	if err == nil {
		err = waitForUpdateDrain(waitCtx, client, status, timeout, r.deps.pollInterval)
	}
	if err != nil {
		if restore != nil {
			err = errors.Join(err, restore())
		}
		return nil, fmt.Errorf("cli: wait for daemon drain before update: %w", err)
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
		return errors.New("daemon admission reopened during drain")
	}
	if status.SafeToStop {
		return nil
	}
	_, err := pollUntil(ctx, timeout, interval, nil, "daemon did not drain before timeout",
		func(pollCtx context.Context, _ pollEvent) (DrainStatusRecord, bool, error) {
			status, err := client.GetDrainStatus(pollCtx)
			if err == nil && !status.AdmissionClosed {
				err = errors.New("daemon admission reopened during drain")
			}
			return status, status.SafeToStop, err
		},
	)
	if err != nil {
		return err
	}
	return ctx.Err()
}
