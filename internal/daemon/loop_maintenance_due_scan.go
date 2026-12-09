package daemon

import (
	"context"
	"errors"
	"sync"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const defaultLoopRetryDueScanPageSize = 100

var (
	errLoopRetryDueWakeStoreRequired = errors.New(
		"daemon: Loop maintenance store must support loop retry due-time recovery",
	)
	errLoopAdmissionClaimSweeperRequired = errors.New(
		"daemon: Loop maintenance store must support loop admission claim sweeping",
	)
)

var (
	_ loopRetryDueWakeStore     = (*globaldb.GlobalDB)(nil)
	_ loopWaitDueStore          = (*globaldb.GlobalDB)(nil)
	_ loopWaitEscalationStore   = (*globaldb.GlobalDB)(nil)
	_ loopAdmissionClaimSweeper = (*globaldb.GlobalDB)(nil)
)

type loopRetryDueWakeStore interface {
	EnqueueDueLoopRetryWakesPage(
		context.Context,
		actorpkg.Origin,
		time.Time,
		looppkg.RetryDueCursor,
		int,
	) ([]execution.Execution, looppkg.RetryDueCursor, error)
}

type loopWaitDueStore interface {
	ResumeDueLoopWaitsPage(
		context.Context,
		time.Time,
		looppkg.WaitDueCursor,
		int,
	) ([]execution.Execution, looppkg.WaitDueCursor, error)
}

type loopWaitEscalationStore interface {
	EscalateDueLoopWaitsPage(
		context.Context,
		time.Time,
		looppkg.WaitEscalationCursor,
		int,
	) (looppkg.WaitEscalationCursor, error)
}

type loopAdmissionClaimSweeper interface {
	SweepAdmissionClaims(context.Context, time.Time, int) (int, error)
}

type loopRetryDueScanState struct {
	mu     sync.Mutex
	cursor looppkg.RetryDueCursor
}

type loopWaitDueScanState struct {
	mu     sync.Mutex
	cursor looppkg.WaitDueCursor
}

type loopWaitEscalationScanState struct {
	mu     sync.Mutex
	cursor looppkg.WaitEscalationCursor
}

func newLoopRetryDueScanState() *loopRetryDueScanState {
	return &loopRetryDueScanState{}
}

func newLoopWaitDueScanState() *loopWaitDueScanState {
	return &loopWaitDueScanState{}
}

func newLoopWaitEscalationScanState() *loopWaitEscalationScanState {
	return &loopWaitEscalationScanState{}
}

func (s loopMaintenanceSource) enqueueDueLoopRetryWakes(
	ctx context.Context,
	origin actorpkg.Origin,
	now time.Time,
) error {
	if s.loopRetryDueScan == nil {
		return nil
	}
	dueWakes, ok := s.store.(loopRetryDueWakeStore)
	if !ok {
		return errLoopRetryDueWakeStoreRequired
	}
	s.loopRetryDueScan.mu.Lock()
	defer s.loopRetryDueScan.mu.Unlock()
	_, next, err := dueWakes.EnqueueDueLoopRetryWakesPage(
		ctx,
		origin,
		now,
		s.loopRetryDueScan.cursor,
		defaultLoopRetryDueScanPageSize,
	)
	if err != nil {
		return err
	}
	s.loopRetryDueScan.cursor = next
	return nil
}

func (s loopMaintenanceSource) resumeDueLoopWaits(ctx context.Context, now time.Time) error {
	if s.loopWaitDueScan == nil {
		return nil
	}
	store, ok := s.store.(loopWaitDueStore)
	if !ok {
		return errors.New("daemon: Loop maintenance store must support Loop wait recovery")
	}
	s.loopWaitDueScan.mu.Lock()
	defer s.loopWaitDueScan.mu.Unlock()
	_, next, err := store.ResumeDueLoopWaitsPage(
		ctx,
		now,
		s.loopWaitDueScan.cursor,
		defaultLoopRetryDueScanPageSize,
	)
	if err != nil {
		return err
	}
	s.loopWaitDueScan.cursor = next
	return nil
}

func (s loopMaintenanceSource) escalateDueLoopWaits(ctx context.Context, now time.Time) error {
	if s.loopWaitEscalationScan == nil {
		return nil
	}
	store, ok := s.store.(loopWaitEscalationStore)
	if !ok {
		return errors.New("daemon: Loop maintenance store must support Loop wait escalation")
	}
	s.loopWaitEscalationScan.mu.Lock()
	defer s.loopWaitEscalationScan.mu.Unlock()
	next, err := store.EscalateDueLoopWaitsPage(
		ctx,
		now,
		s.loopWaitEscalationScan.cursor,
		defaultLoopRetryDueScanPageSize,
	)
	if err != nil {
		return err
	}
	s.loopWaitEscalationScan.cursor = next
	return nil
}

func (s loopMaintenanceSource) sweepLoopAdmissionClaims(ctx context.Context, now time.Time) error {
	if !s.sweepAdmissionClaims {
		return nil
	}
	sweeper, ok := s.store.(loopAdmissionClaimSweeper)
	if !ok {
		return errLoopAdmissionClaimSweeperRequired
	}
	_, err := sweeper.SweepAdmissionClaims(
		ctx,
		now.UTC(),
		defaultLoopRetryDueScanPageSize,
	)
	return err
}
