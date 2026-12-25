package daemon

import (
	"context"
	"sync/atomic"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
)

// loopCoordinatorBootGate keeps every coordinator activation source inert
// until boot reconciliation finishes.
type loopCoordinatorBootGate struct {
	backstop loopCoordinatorBackstopRunner
	ready    atomic.Bool
	signIn   func() error
	wait     *loopCoordinatorWait
}

var _ loopCoordinatorBackstopRunner = (*loopCoordinatorBootGate)(nil)

func newLoopCoordinatorBootGate(backstop loopCoordinatorBackstopRunner) *loopCoordinatorBootGate {
	return &loopCoordinatorBootGate{backstop: backstop}
}

func (g *loopCoordinatorBootGate) Activate() {
	g.ready.Store(true)
}

func (g *loopCoordinatorBootGate) RunLoopCoordinatorBackstop(
	ctx context.Context,
	now time.Time,
	actor actorpkg.Context,
) (int, error) {
	if !g.ready.Load() || (g.signIn != nil && g.signIn() != nil) {
		return 0, nil
	}
	return g.backstop.RunLoopCoordinatorBackstop(ctx, now, actor)
}
