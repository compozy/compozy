package cli

import (
	"context"
	"errors"
	"strings"
	"time"
)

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
