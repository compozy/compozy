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

var _ loopWatchPollStore = (*globaldb.GlobalDB)(nil)

type loopWatchPollStore interface {
	EnqueueDueLoopWatchPollsPage(
		context.Context,
		actorpkg.Origin,
		time.Time,
		looppkg.ParkedWatchEventScanCursor,
		int,
	) ([]execution.Execution, looppkg.ParkedWatchEventScanCursor, error)
}

type loopWatchPollScanState struct {
	mu     sync.Mutex
	cursor looppkg.ParkedWatchEventScanCursor
}

func newLoopWatchPollScanState() *loopWatchPollScanState {
	return &loopWatchPollScanState{}
}

func (s loopMaintenanceSource) enqueueDueWatchPolls(
	ctx context.Context,
	origin actorpkg.Origin,
	now time.Time,
) error {
	if s.watchPollScan == nil {
		return nil
	}
	polls, ok := s.store.(loopWatchPollStore)
	if !ok {
		return errors.New("daemon: Loop maintenance store must support watch-source polls")
	}
	s.watchPollScan.mu.Lock()
	defer s.watchPollScan.mu.Unlock()
	_, next, err := polls.EnqueueDueLoopWatchPollsPage(
		ctx,
		origin,
		now,
		s.watchPollScan.cursor,
		defaultWatchEventsGapScanPageSize,
	)
	s.watchPollScan.cursor = next
	return err
}
