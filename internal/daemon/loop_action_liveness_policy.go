package daemon

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/loop/execution"
)

type loopActionLivenessPolicy struct {
	actionTimeout    time.Duration
	silenceWindow    time.Duration
	deathStreakLimit int
	timeoutReason    string
	leaseDuration    time.Duration
}

func (r *loopActionRuntime) actionLivenessPolicyForRun(
	ctx context.Context,
	exec *execution.Execution,
) (loopActionLivenessPolicy, error) {
	actionTimeout, authoredTimeout, err := r.actionTimeoutSpecForRun(ctx, exec)
	if err != nil {
		return loopActionLivenessPolicy{}, err
	}
	silenceWindow, err := r.actionSilenceWindowForRun(ctx, exec)
	if err != nil {
		return loopActionLivenessPolicy{}, err
	}
	deathStreakLimit, err := r.actionDeathStreakLimitForRun(ctx, exec)
	if err != nil {
		return loopActionLivenessPolicy{}, err
	}
	timeoutReason := loopActionReasonNodeTimeout
	if authoredTimeout {
		timeoutReason, err = r.actionTimeoutReasonForRun(ctx, exec)
		if err != nil {
			return loopActionLivenessPolicy{}, err
		}
	}
	return loopActionLivenessPolicy{
		actionTimeout:    actionTimeout,
		silenceWindow:    silenceWindow,
		deathStreakLimit: deathStreakLimit,
		timeoutReason:    timeoutReason,
		leaseDuration:    leaseDurationForActionTimeout(actionTimeout),
	}, nil
}
