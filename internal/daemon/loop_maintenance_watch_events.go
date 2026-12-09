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

const defaultWatchEventsGapScanPageSize = 100

var errLoopWatchEventsGapWakeStoreRequired = errors.New(
	"daemon: Loop maintenance store must support watch-events gap recovery",
)

var _ loopWatchEventsGapWakeStore = (*globaldb.GlobalDB)(nil)

type loopWatchEventsGapWakeStore interface {
	EnqueueWatchEventsGapWakesPage(
		context.Context,
		actorpkg.Origin,
		time.Time,
		looppkg.ParkedWatchEventScanCursor,
		int,
	) ([]execution.Execution, looppkg.ParkedWatchEventScanCursor, error)
}

type loopWatchEventsGapScanState struct {
	mu     sync.Mutex
	cursor looppkg.ParkedWatchEventScanCursor
}

func newLoopWatchEventsGapScanState() *loopWatchEventsGapScanState {
	return &loopWatchEventsGapScanState{}
}

func (s loopMaintenanceSource) enqueueWatchEventsGapWakes(
	ctx context.Context,
	origin actorpkg.Origin,
	now time.Time,
) error {
	if s.watchEventsGapScan == nil {
		return nil
	}
	gapWakes, ok := s.store.(loopWatchEventsGapWakeStore)
	if !ok {
		return errLoopWatchEventsGapWakeStoreRequired
	}
	s.watchEventsGapScan.mu.Lock()
	defer s.watchEventsGapScan.mu.Unlock()
	_, next, err := gapWakes.EnqueueWatchEventsGapWakesPage(
		ctx,
		origin,
		now,
		s.watchEventsGapScan.cursor,
		defaultWatchEventsGapScanPageSize,
	)
	s.watchEventsGapScan.cursor = next
	return err
}
