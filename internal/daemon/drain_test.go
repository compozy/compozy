package daemon

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
)

// admittedLoopClaims asks the daemon gate before a claim, as the execution service does. An admitted
// claim holds its worker until release closes.
type admittedLoopClaims struct {
	loopActionExecutionService
	gate     *admission.Gate
	release  chan struct{}
	refused  atomic.Int64
	admitted atomic.Int64
}

func (s *admittedLoopClaims) Claim(
	ctx context.Context,
	_ execution.ClaimRequest,
	_ actorpkg.Context,
) (*execution.Claim, error) {
	if err := s.gate.Check(ctx); err != nil {
		s.refused.Add(1)
		return nil, err
	}
	s.admitted.Add(1)
	<-s.release
	return nil, execution.ErrNoClaimableExecution
}

type unusedLoopActionRunner struct{}

func (unusedLoopActionRunner) ExecuteActionRun(
	context.Context,
	*execution.Execution,
	actorpkg.Context,
) (execution.ActionResult, error) {
	return execution.ActionResult{}, nil
}

func (unusedLoopActionRunner) ActionRunTimeout(
	context.Context,
	*execution.Execution,
) (time.Duration, bool, error) {
	return time.Minute, false, nil
}

// Invariant: a queued Loop worker that lost its goroutine starts again without a daemon restart, and
// a worker that has a goroutine starts only once. Owning layer: daemon admission.
func TestDaemonShouldStartRefusedLoopWorkersAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		d := &Daemon{logger: discardLogger()}
		claims := &admittedLoopClaims{gate: &d.admission, release: make(chan struct{})}
		release := sync.OnceFunc(func() { close(claims.release) })
		t.Cleanup(release)
		worker := execution.Execution{
			ID: "exec-worker", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
			LoopRunID: "looprun-1", Kind: execution.KindWorker, Status: execution.StatusQueued,
			QueuedAt: time.Now().UTC(),
		}
		runtime, err := newLoopActionRuntime(
			&stubLoopExecutionActivationStore{
				executions: map[string]execution.Execution{worker.ID: worker},
				queued:     []execution.Execution{worker},
			},
			unusedLoopActionRunner{}, nil, discardLogger(), nil, claims,
		)
		if err != nil {
			t.Fatalf("newLoopActionRuntime() error = %v", err)
		}
		d.loops = &loopRuntime{actions: runtime}
		assertClaims := func(step string, refused, admitted int64) {
			t.Helper()
			synctest.Wait()
			if claims.refused.Load() != refused || claims.admitted.Load() != admitted {
				t.Fatalf("%s: claims refused = %d, admitted = %d; want %d and %d",
					step, claims.refused.Load(), claims.admitted.Load(), refused, admitted)
			}
		}
		maintain := func(step string, want int) {
			t.Helper()
			started, err := d.reactivateQueuedLoopWorkers(t.Context(), d.loops)
			if err != nil || started != want {
				t.Fatalf("%s: started = %d, error = %v; want %d and no error", step, started, err, want)
			}
		}

		if err := d.Drain(t.Context()); err != nil {
			t.Fatalf("Drain() error = %v", err)
		}
		if err := runtime.OnLoopExecutionEnqueued(t.Context(), loopActionPayload(&worker)); err != nil {
			t.Fatalf("OnLoopExecutionEnqueued() error = %v", err)
		}
		assertClaims("start during the drain", 1, 0)
		time.Sleep(defaultLoopMaintenanceInterval)
		maintain("tick during the drain", 0)

		if err := d.Undrain(t.Context()); err != nil {
			t.Fatalf("Undrain() error = %v", err)
		}
		assertClaims("undrain", 1, 1)
		time.Sleep(defaultLoopMaintenanceInterval)
		maintain("tick while the worker has a goroutine", 0)

		release()
		assertClaims("end without a claim", 1, 1)
		maintain("tick directly after the end", 0)
		time.Sleep(defaultLoopMaintenanceInterval)
		maintain("tick after the delay", 1)
		assertClaims("start after the delay", 1, 2)
	})
}

func TestDaemonDrainState(t *testing.T) {
	t.Parallel()

	d := &Daemon{}
	if got := d.DrainState(); got != DrainStateActive {
		t.Fatalf("DrainState(initial) = %q, want %q", got, DrainStateActive)
	}
	if err := d.Drain(t.Context()); err != nil {
		t.Fatalf("Drain(first) error = %v", err)
	}
	if err := d.Drain(t.Context()); err != nil {
		t.Fatalf("Drain(second) error = %v", err)
	}
	if got := d.DrainState(); got != DrainStateDraining {
		t.Fatalf("DrainState(draining) = %q, want %q", got, DrainStateDraining)
	}
	if err := d.Undrain(t.Context()); err != nil {
		t.Fatalf("Undrain(first) error = %v", err)
	}
	if err := d.Undrain(t.Context()); err != nil {
		t.Fatalf("Undrain(second) error = %v", err)
	}
	if got := d.DrainState(); got != DrainStateActive {
		t.Fatalf("DrainState(active) = %q, want %q", got, DrainStateActive)
	}
}

func TestDaemonBeginBootShouldRestoreNewWorkAdmission(t *testing.T) {
	t.Parallel()

	d := &Daemon{}
	if err := d.Drain(t.Context()); err != nil {
		t.Fatalf("Drain() error = %v", err)
	}
	if err := d.beginBoot(); err != nil {
		t.Fatalf("beginBoot() error = %v", err)
	}
	if got := d.DrainState(); got != DrainStateActive {
		t.Fatalf("DrainState(begin boot) = %q, want %q", got, DrainStateActive)
	}
}
