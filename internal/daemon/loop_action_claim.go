package daemon

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/loop/execution"
)

const loopActionClaimRetryInterval = time.Second

func (r *loopActionRuntime) executeStartedRun(
	ctx context.Context,
	exec *execution.Execution,
	reason string,
) error {
	for {
		err := r.executeQueuedRunWithSlot(ctx, exec, reason)
		if !errors.Is(err, execution.ErrWorkspaceActiveRunCapReached) {
			return err
		}
		timer := time.NewTimer(r.claimRetryInterval)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

func (r *loopActionRuntime) executeQueuedRunWithSlot(
	ctx context.Context,
	exec *execution.Execution,
	reason string,
) error {
	if err := r.acquireSlot(ctx); err != nil {
		return err
	}
	defer r.releaseSlot()
	return r.executeQueuedRun(ctx, exec, reason)
}

func (r *loopActionRuntime) acquireSlot(ctx context.Context) error {
	select {
	case r.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *loopActionRuntime) releaseSlot() {
	<-r.sem
}
