package daemon

import (
	"context"
	"errors"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

const loopActionClaimRetryInterval = time.Second

func (r *loopActionRuntime) executeStartedRun(
	ctx context.Context,
	exec *execution.Execution,
	reason string,
) error {
	waiting := false
	for {
		err := r.executeQueuedRunWithSlot(ctx, exec, reason)
		if !errors.Is(err, execution.ErrWorkspaceActiveRunCapReached) {
			return err
		}
		if !waiting {
			waiting = true
			r.logger.InfoContext(ctx, "daemon: loop action waits for a place in the project execution limit",
				daemonExecutionIDKey, exec.ID,
				daemonLoopRunIDKey, exec.LoopRunID,
				daemonWorkspaceIDKey, exec.WorkspaceID,
			)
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
	slot := &loopActionSlot{places: r.sem}
	if err := slot.Acquire(ctx); err != nil {
		return err
	}
	defer slot.Release()
	return r.executeQueuedRun(looppkg.ContextWithActionSlot(ctx, slot), exec, reason)
}

// loopActionSlot is one place in the daemon-wide limit of running actions. The goroutine that
// executes the action owns it, so an action that only waits can give the place to other actions.
type loopActionSlot struct {
	places chan struct{}
	held   bool
}

var _ looppkg.ActionSlot = (*loopActionSlot)(nil)

func (s *loopActionSlot) Acquire(ctx context.Context) error {
	if s.held {
		return nil
	}
	select {
	case s.places <- struct{}{}:
		s.held = true
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *loopActionSlot) Release() {
	if !s.held {
		return
	}
	s.held = false
	<-s.places
}
