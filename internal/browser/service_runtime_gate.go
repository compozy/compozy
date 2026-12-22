package browser

import (
	"context"
	"math"

	"golang.org/x/sync/semaphore"
)

const runtimeGateWeight = int64(math.MaxInt64)

// A runtime writer can stop a tab and wait for its workers. Each worker
// must be able to cancel its wait for the gate when the tab stops.
// Do not nest reads. A queued writer blocks subsequent readers.
type runtimeGate struct {
	permits *semaphore.Weighted
}

func newRuntimeGate() runtimeGate {
	return runtimeGate{permits: semaphore.NewWeighted(runtimeGateWeight)}
}

func (g runtimeGate) RLock(ctx context.Context) error {
	return g.permits.Acquire(ctx, 1)
}

func (g runtimeGate) RUnlock() {
	g.permits.Release(1)
}

func (g runtimeGate) Lock(ctx context.Context) error {
	return g.permits.Acquire(ctx, runtimeGateWeight)
}

func (g runtimeGate) TryLock() bool {
	return g.permits.TryAcquire(runtimeGateWeight)
}

func (g runtimeGate) Unlock() {
	g.permits.Release(runtimeGateWeight)
}
