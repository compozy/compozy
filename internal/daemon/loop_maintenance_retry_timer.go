package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const loopRetryTimerFireTimeout = 10 * time.Second

var (
	_ looppkg.CoordinatorTimerArmer = (*loopRetryTimerArmer)(nil)
	_ loopRetryTimerStore           = (*globaldb.GlobalDB)(nil)
)

type loopRetryTimerStore interface {
	EnqueueLoopRetryWakeIfCurrent(
		context.Context,
		actorpkg.Origin,
		looppkg.RetryDueCell,
		time.Time,
	) (execution.Execution, bool, bool, error)
}

type loopRetryTimerArmer struct {
	ctx    context.Context
	store  loopRetryTimerStore
	logger *slog.Logger
	now    func() time.Time
}

func newLoopRetryTimerArmer(
	ctx context.Context,
	store any,
	logger *slog.Logger,
	now func() time.Time,
) *loopRetryTimerArmer {
	timerStore, ok := store.(loopRetryTimerStore)
	if !ok || ctx == nil {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &loopRetryTimerArmer{ctx: ctx, store: timerStore, logger: logger, now: now}
}

func (a *loopRetryTimerArmer) ArmCoordinatorTimer(
	ctx context.Context,
	spec looppkg.CoordinatorTimerSpec,
	principal actorpkg.Context,
) error {
	if a == nil || a.store == nil || a.ctx == nil {
		return errors.New("daemon: loop retry timer armer is required")
	}
	if ctx == nil {
		return errors.New("daemon: loop retry timer context is required")
	}
	spec = spec.Normalize()
	if err := spec.Validate("coordinator_timer"); err != nil {
		return err
	}
	cell := retryDueCellFromTimer(spec)
	if got, want := spec.IdempotencyKey, looppkg.RetryWakeIdempotencyKey(cell); got != want {
		return fmt.Errorf("%w: retry timer idempotency key %q does not match %q", looppkg.ErrValidation, got, want)
	}
	delay := max(spec.FireAt.Sub(a.now().UTC()), 0)
	go a.fireAfter(delay, principal.Origin, cell)
	return nil
}

func (a *loopRetryTimerArmer) fireAfter(delay time.Duration, origin actorpkg.Origin, cell looppkg.RetryDueCell) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-a.ctx.Done():
		return
	case <-timer.C:
	}
	ctx, cancel := context.WithTimeout(a.ctx, loopRetryTimerFireTimeout)
	defer cancel()
	if _, _, _, err := a.store.EnqueueLoopRetryWakeIfCurrent(ctx, origin, cell, a.now().UTC()); err != nil {
		a.logger.Warn(
			"daemon: loop retry timer fire failed; maintenance backstop will recover",
			daemonLoopRunIDKey, cell.LoopRunID,
			watchEventsPayloadNodeIDKey, cell.NodeID,
			watchEventsPayloadAttemptKey, cell.Attempt,
			"issued_epoch", cell.Epoch,
			"error", err,
		)
	}
}

func retryDueCellFromTimer(spec looppkg.CoordinatorTimerSpec) looppkg.RetryDueCell {
	return looppkg.RetryDueCell{
		LoopRunID:     looppkg.RunID(spec.LoopRunID),
		Generation:    spec.Generation,
		NodeID:        looppkg.NodeID(spec.NodeID),
		ItemIndex:     spec.ItemIndex,
		Attempt:       spec.Attempt,
		Epoch:         spec.IssuedEpoch,
		NextAttemptAt: spec.FireAt.UTC(),
	}
}
