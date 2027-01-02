package daemon

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/events"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/retention"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
)

type recordingLeaseRecoverer struct {
	order     *[]string
	recovered []execution.ExpiredLeaseRecoveryResult
	err       error
}

func (r *recordingLeaseRecoverer) RecoverExpired(
	context.Context,
	execution.ExpiredLeaseRecovery,
	actorpkg.Context,
) ([]execution.ExpiredLeaseRecoveryResult, error) {
	*r.order = append(*r.order, "recover_expired")
	return r.recovered, r.err
}

type recordingMaintenanceBackstop struct {
	order   *[]string
	started int
	err     error
}

func (r *recordingMaintenanceBackstop) RunLoopCoordinatorBackstop(
	context.Context,
	time.Time,
	actorpkg.Context,
) (int, error) {
	*r.order = append(*r.order, "backstop")
	return r.started, r.err
}

type recordingPauseStore struct {
	order *[]string
	state globaldb.SchedulerPauseState
	err   error
}

func (r *recordingPauseStore) GetSchedulerPause(context.Context) (globaldb.SchedulerPauseState, error) {
	*r.order = append(*r.order, "get_pause")
	return r.state, r.err
}

func TestLoopMaintenanceRuntimePauseOrdering(t *testing.T) {
	now := time.Date(2026, 4, 28, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return now }

	t.Run(
		"Should run lease recovery and Loop backstop before scheduler_pause and skip proactive checks when paused",
		func(t *testing.T) {
			var order []string
			runtime, err := newLoopMaintenanceRuntime(
				&recordingLeaseRecoverer{
					order:     &order,
					recovered: make([]execution.ExpiredLeaseRecoveryResult, 2),
				},
				nil,
				&recordingMaintenanceBackstop{order: &order, started: 1},
				&recordingPauseStore{
					order: &order,
					state: globaldb.SchedulerPauseState{Paused: true, PausedBy: "operator", Reason: "maintenance"},
				},
				func(context.Context) error {
					order = append(order, "proactive_checks")
					return nil
				},
				nowFn,
			)
			if err != nil {
				t.Fatalf("newLoopMaintenanceRuntime() error = %v", err)
			}

			result, err := runtime.runOnce(testutil.Context(t))
			if err != nil {
				t.Fatalf("runOnce() error = %v", err)
			}
			if result.RecoveredLeases != 2 || result.StartedCoordinators != 1 || !result.Paused {
				t.Fatalf("runOnce() result = %+v, want leases=2 coordinators=1 paused=true", result)
			}
			want := []string{"recover_expired", "backstop", "get_pause"}
			if !slices.Equal(order, want) {
				t.Fatalf("call order = %v, want %v", order, want)
			}
		},
	)

	t.Run("Should run proactive checks after scheduler_pause when not paused", func(t *testing.T) {
		var order []string
		runtime, err := newLoopMaintenanceRuntime(
			&recordingLeaseRecoverer{order: &order},
			nil,
			&recordingMaintenanceBackstop{order: &order, started: 3},
			&recordingPauseStore{
				order: &order,
				state: globaldb.SchedulerPauseState{Paused: false},
			},
			func(context.Context) error {
				order = append(order, "proactive_checks")
				return nil
			},
			nowFn,
		)
		if err != nil {
			t.Fatalf("newLoopMaintenanceRuntime() error = %v", err)
		}

		result, err := runtime.runOnce(testutil.Context(t))
		if err != nil {
			t.Fatalf("runOnce() error = %v", err)
		}
		if result.StartedCoordinators != 3 || result.Paused {
			t.Fatalf("runOnce() result = %+v, want coordinators=3 paused=false", result)
		}
		want := []string{"recover_expired", "backstop", "get_pause", "proactive_checks"}
		if !slices.Equal(order, want) {
			t.Fatalf("call order = %v, want %v", order, want)
		}
	})
}

func TestLoopMaintenanceRuntimeActivatesRecoveredWorkers(t *testing.T) {
	now := time.Date(2026, 4, 28, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return now }

	t.Run("Should reactivate requeued worker and Goal executions without activating coordinators or exhausted rows",
		func(t *testing.T) {
			var order []string
			var activated []string
			recovered := []execution.ExpiredLeaseRecoveryResult{
				{
					Execution: execution.Execution{
						ID:        "exec-worker-requeued",
						LoopRunID: "run-1",
						Kind:      execution.KindWorker,
						Status:    execution.StatusQueued,
					},
				},
				{
					Execution: execution.Execution{
						ID:        "exec-goal-requeued",
						LoopRunID: "run-1",
						Kind:      execution.KindGoalSegment,
						Status:    execution.StatusQueued,
					},
				},
				{
					Execution: execution.Execution{
						ID:        "exec-coord-requeued",
						LoopRunID: "run-1",
						Kind:      execution.KindCoordinator,
						Status:    execution.StatusQueued,
					},
				},
				{
					Execution: execution.Execution{
						ID:        "exec-worker-exhausted",
						LoopRunID: "run-1",
						Kind:      execution.KindWorker,
						Status:    execution.StatusNeedsAttention,
					},
					Exhausted: true,
				},
				{
					Execution: execution.Execution{
						ID:        "exec-worker-queued-exhausted",
						LoopRunID: "run-1",
						Kind:      execution.KindWorker,
						Status:    execution.StatusQueued,
					},
					Exhausted: true,
				},
			}
			runtime, err := newLoopMaintenanceRuntime(
				&recordingLeaseRecoverer{order: &order, recovered: recovered},
				looppkg.WorkerRunActivatorFunc(func(_ context.Context, exec *execution.Execution) {
					order = append(order, "activate:"+exec.ID)
					activated = append(activated, exec.ID)
				}),
				&recordingMaintenanceBackstop{order: &order, started: 1},
				nil,
				nil,
				nowFn,
			)
			if err != nil {
				t.Fatalf("newLoopMaintenanceRuntime() error = %v", err)
			}

			result, err := runtime.runOnce(testutil.Context(t))
			if err != nil {
				t.Fatalf("runOnce() error = %v", err)
			}
			if result.RecoveredLeases != len(recovered) || result.ActivatedWorkers != 2 ||
				result.StartedCoordinators != 1 {
				t.Fatalf("runOnce() result = %+v, want recovered=%d activated=2 coordinators=1",
					result, len(recovered))
			}
			wantActivated := []string{"exec-worker-requeued", "exec-goal-requeued"}
			if !slices.Equal(activated, wantActivated) {
				t.Fatalf("activated = %v, want %v", activated, wantActivated)
			}
			wantOrder := []string{
				"recover_expired",
				"activate:exec-worker-requeued",
				"activate:exec-goal-requeued",
				"backstop",
			}
			if !slices.Equal(order, wantOrder) {
				t.Fatalf("call order = %v, want %v", order, wantOrder)
			}
		},
	)
}

// gatedCoordinatorBackstop holds each drain until release, like a coordinator that runs a slow gate.
type gatedCoordinatorBackstop struct {
	release chan struct{}
	calls   atomic.Int64
}

func (b *gatedCoordinatorBackstop) RunLoopCoordinatorBackstop(
	context.Context,
	time.Time,
	actorpkg.Context,
) (int, error) {
	b.calls.Add(1)
	<-b.release
	return 1, nil
}

// Invariant: a slow gate does not stop the other maintenance work, and shutdown joins the coordinator
// that the maintenance started. Owning layer: daemon Loop maintenance.
func TestLoopMaintenanceShouldContinueDuringASlowGate(t *testing.T) {
	t.Parallel()

	t.Run("Should recover leases and run proactive checks while a coordinator runs", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			backstop := &gatedCoordinatorBackstop{release: make(chan struct{})}
			drain := newLoopCoordinatorDrain(backstop, nil, time.Now)
			var recoveries []string
			checks := 0
			runtime, err := newLoopMaintenanceRuntime(
				&recordingLeaseRecoverer{order: &recoveries},
				nil,
				loopMaintenanceSource{store: &recordingRegistry{}, coordinatorBackstop: drain},
				nil,
				func(context.Context) error { checks++; return nil },
				time.Now,
			)
			if err != nil {
				t.Fatalf("newLoopMaintenanceRuntime() error = %v", err)
			}
			worker := &loopMaintenanceWorker{
				periodic: retention.NewPeriodicWorker("Loop maintenance", func(ctx context.Context) error {
					_, err := runtime.runOnce(ctx)
					return err
				}, defaultLoopMaintenanceInterval, func(err error) { t.Errorf("maintenance error = %v", err) }),
				drain: drain,
			}
			if err := worker.periodic.Start(t.Context()); err != nil {
				t.Fatalf("Start() error = %v", err)
			}
			time.Sleep(3*defaultLoopMaintenanceInterval + time.Second)
			synctest.Wait()
			if len(recoveries) != 4 || checks != 4 || backstop.calls.Load() != 1 {
				t.Errorf("work during the gate: recoveries=%d checks=%d drains=%d, want 4/4/1",
					len(recoveries), checks, backstop.calls.Load())
			}

			stopCtx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if err := worker.Shutdown(stopCtx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Shutdown(during the gate) error = %v, want the deadline", err)
			}
			close(backstop.release)
			if err := worker.Shutdown(t.Context()); err != nil {
				t.Fatalf("Shutdown(after the gate) error = %v", err)
			}
			if calls := backstop.calls.Load(); calls != 1 {
				t.Fatalf("drains after the shutdown = %d, want 1", calls)
			}
		})
	})

	t.Run("Should look again at the queue when a wake arrives during a drain", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			backstop := &gatedCoordinatorBackstop{release: make(chan struct{})}
			drain := newLoopCoordinatorDrain(backstop, nil, time.Now)
			request := func(step string, wantStarted int, wantDrains int64) {
				t.Helper()
				started, err := drain.RunLoopCoordinatorBackstop(t.Context(), time.Now(), actorpkg.Context{})
				synctest.Wait()
				if err != nil || started != wantStarted || backstop.calls.Load() != wantDrains {
					t.Errorf("%s: started=%d drains=%d error=%v, want %d/%d",
						step, started, backstop.calls.Load(), err, wantStarted, wantDrains)
				}
			}
			request("first wake", 0, 1)
			request("wake during the drain", 0, 1)
			backstop.release <- struct{}{}
			synctest.Wait()
			if calls := backstop.calls.Load(); calls != 2 {
				t.Errorf("drains after the first one ended = %d, want 2", calls)
			}
			backstop.release <- struct{}{}
			synctest.Wait()
			request("wake after the drains", 2, 3)
			close(backstop.release)
			if err := stopOwnedWorker(t.Context(), loopCoordinatorDrainLabel, drain.workers); err != nil {
				t.Fatalf("stopOwnedWorker() error = %v", err)
			}
		})
	})
}

// coordinatorQueueLab models the queue, the claim, and the run of coordinators with one clock.
type coordinatorQueueLab struct {
	*recordingRegistry
	now    time.Time
	gate   time.Duration
	busy   bool
	queued []execution.QueuedCoordinator
	leases []time.Duration
}

func (l *coordinatorQueueLab) ListQueuedLoopCoordinatorWorkspaces(
	context.Context,
	actorpkg.ReadScope,
) ([]string, error) {
	return []string{"ws-1"}, nil
}

func (l *coordinatorQueueLab) NextQueuedLoopCoordinator(
	context.Context,
	execution.Scope,
) (execution.QueuedCoordinator, error) {
	if len(l.queued) == 0 {
		return execution.QueuedCoordinator{}, execution.ErrNoClaimableExecution
	}
	return l.queued[0], nil
}

func (l *coordinatorQueueLab) Claim(
	_ context.Context,
	request execution.ClaimRequest,
	_ actorpkg.Context,
) (*execution.Claim, error) {
	if l.busy {
		return nil, execution.ErrActiveCoordinatorLease
	}
	claimedAt := request.At
	if claimedAt.IsZero() {
		claimedAt = l.now
	}
	l.queued = l.queued[1:]
	l.leases = append(l.leases, claimedAt.Add(request.LeaseDuration).Sub(l.now))
	return &execution.Claim{Lease: execution.Lease{Key: request.Key}, ClaimToken: "token"}, nil
}

func (l *coordinatorQueueLab) Start(
	context.Context,
	execution.Fence,
	actorpkg.Context,
) (*execution.TerminalState, error) {
	l.now = l.now.Add(l.gate)
	return &execution.TerminalState{Status: execution.StatusCompleted}, nil
}

type parallelGateLab struct {
	started  chan string
	release  chan struct{}
	failures map[string]error
}

func (l *parallelGateLab) Start(
	ctx context.Context,
	fence execution.Fence,
	_ actorpkg.Context,
) (*execution.TerminalState, error) {
	l.started <- fence.ExecutionID
	if err := l.failures[fence.ExecutionID]; err != nil {
		return nil, err
	}
	if fence.ExecutionID == "slow" {
		select {
		case <-l.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return &execution.TerminalState{Status: execution.StatusCompleted}, nil
}

// Invariant: a coordinator that follows a slow gate starts with a full lease, and an operator can see
// which Loop run waits for the gate. Owning layer: daemon coordinator drain.
func TestLoopCoordinatorBackstopShouldServeRunsBehindASlowGate(t *testing.T) {
	t.Parallel()

	newLab := func(executionIDs ...string) (*coordinatorQueueLab, *bytes.Buffer, loopMaintenanceSource) {
		lab := &coordinatorQueueLab{
			recordingRegistry: &recordingRegistry{},
			now:               time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC),
			gate:              4 * execution.DefaultLeaseDuration,
		}
		for _, id := range executionIDs {
			lab.queued = append(lab.queued, execution.QueuedCoordinator{
				WorkspaceID: "ws-1", RunID: "run-" + id, ExecutionID: id,
			})
		}
		logs := &bytes.Buffer{}
		return lab, logs, loopMaintenanceSource{
			coordinators: lab, executions: lab, store: lab,
			coordinatorWait: &loopCoordinatorWait{logger: slog.New(slog.NewTextHandler(logs, nil))},
		}
	}

	t.Run("Should start an independent run before a slow gate finishes", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			lab, _, source := newLab("slow", "fast")
			gates := &parallelGateLab{started: make(chan string, 2), release: make(chan struct{})}
			source.coordinators = gates
			source.coordinatorConcurrency = 2
			result := make(chan int, 1)
			go func() {
				n, err := source.RunLoopCoordinatorBackstop(t.Context(), lab.now, actorpkg.Context{})
				if err != nil {
					t.Error(err)
				}
				result <- n
			}()
			synctest.Wait()
			if len(gates.started) != 2 || len(result) != 0 {
				t.Errorf("started %d runs, finished %d drains", len(gates.started), len(result))
			}
			close(gates.release)
			if n := <-result; n != 2 {
				t.Fatalf("started %d runs, want 2", n)
			}
		})
	})
	t.Run("Should refill all available slots before joining a slow gate", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			lab, _, source := newLab("slow", "two", "three", "four", "five", "six", "seven")
			want := len(lab.queued)
			gates := &parallelGateLab{started: make(chan string, want), release: make(chan struct{})}
			source.coordinators = gates
			source.coordinatorConcurrency = 4
			result := make(chan int, 1)
			go func() {
				n, err := source.RunLoopCoordinatorBackstop(t.Context(), lab.now, actorpkg.Context{})
				if err != nil {
					t.Error(err)
				}
				result <- n
			}()
			synctest.Wait()
			if got := len(gates.started); got != want || len(result) != 0 || len(lab.queued) != 0 {
				t.Errorf("started %d of %d, queued %d, finished %d drains", got, want, len(lab.queued), len(result))
			}
			close(gates.release)
			if n := <-result; n != want {
				t.Fatalf("started %d runs, want %d", n, want)
			}
		})
	})
	t.Run("Should serve later runs and report all failed starts after a slow gate releases", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			lab, _, source := newLab("slow", "first", "second", "healthy")
			first, second := errors.New("first start failed"), errors.New("second start failed")
			gates := &parallelGateLab{
				started: make(chan string, len(lab.queued)), release: make(chan struct{}),
				failures: map[string]error{"first": first, "second": second},
			}
			source.coordinators = gates
			source.coordinatorConcurrency = 2
			result := make(chan int, 1)
			go func() {
				n, err := source.RunLoopCoordinatorBackstop(t.Context(), lab.now, actorpkg.Context{})
				if !errors.Is(err, first) || !errors.Is(err, second) {
					t.Errorf("drain error = %v, want both failed starts", err)
				}
				result <- n
			}()
			synctest.Wait()
			if len(gates.started) != 4 || len(lab.queued) != 0 || len(result) != 0 {
				t.Errorf(
					"starts = %d, queued = %d, finished drains = %d",
					len(gates.started),
					len(lab.queued),
					len(result),
				)
			}
			close(gates.release)
			if n := <-result; n != 2 {
				t.Fatalf("successful starts = %d, want the slow and healthy runs", n)
			}
		})
	})
	t.Run("Should claim the next coordinator with a full lease after a gate longer than a lease", func(t *testing.T) {
		t.Parallel()

		lab, _, source := newLab("exec-1", "exec-2")
		started, err := source.RunLoopCoordinatorBackstop(t.Context(), lab.now, actorpkg.Context{})
		if err != nil || started != 2 {
			t.Fatalf("RunLoopCoordinatorBackstop() = %d, %v, want 2 coordinators", started, err)
		}
		want := []time.Duration{execution.DefaultLeaseDuration, execution.DefaultLeaseDuration}
		if !slices.Equal(lab.leases, want) {
			t.Fatalf("leases at the claim = %v, want %v", lab.leases, want)
		}
	})

	t.Run("Should report a long wait one time and start a new report after the wait", func(t *testing.T) {
		t.Parallel()

		lab, logs, source := newLab("exec-1", "exec-2")
		attempt := func(step string, wantReports int) {
			t.Helper()
			if _, err := source.RunLoopCoordinatorBackstop(t.Context(), lab.now, actorpkg.Context{}); err != nil {
				t.Fatalf("%s: RunLoopCoordinatorBackstop() error = %v", step, err)
			}
			if got := strings.Count(logs.String(), "execution_id="); got != wantReports {
				t.Fatalf("%s: reports = %d, want %d:\n%s", step, got, wantReports, logs.String())
			}
		}
		lab.busy = true
		attempt("start of the wait", 0)
		lab.now = lab.now.Add(loopCoordinatorWaitReportDelay)
		attempt("long wait", 1)
		lab.now = lab.now.Add(loopCoordinatorWaitReportDelay)
		attempt("longer wait", 1)
		if !strings.Contains(logs.String(), "execution_id=exec-1") {
			t.Fatalf("report does not name the waiting execution:\n%s", logs.String())
		}
		lab.busy = false
		attempt("end of the wait", 1)
		lab.busy = true
		lab.queued = append(lab.queued, execution.QueuedCoordinator{
			WorkspaceID: "ws-1", RunID: "run-exec-3", ExecutionID: "exec-3",
		})
		attempt("start of a new wait", 1)
		lab.now = lab.now.Add(loopCoordinatorWaitReportDelay)
		attempt("long new wait", 2)
	})
}

type recordingMaintenanceSweepStore struct {
	*recordingRegistry
	order         *[]string
	watchGapNext  looppkg.ParkedWatchEventScanCursor
	watchGapErr   error
	watchPollNext looppkg.ParkedWatchEventScanCursor
	retryNext     looppkg.RetryDueCursor
	waitNext      looppkg.WaitDueCursor
	escalateNext  looppkg.WaitEscalationCursor
	dueErr        error
}

func (s *recordingMaintenanceSweepStore) EnqueueWatchEventsGapWakesPage(
	context.Context,
	actorpkg.Origin,
	time.Time,
	looppkg.ParkedWatchEventScanCursor,
	int,
) ([]execution.Execution, looppkg.ParkedWatchEventScanCursor, error) {
	*s.order = append(*s.order, "watch_gap")
	return nil, s.watchGapNext, s.watchGapErr
}

func (s *recordingMaintenanceSweepStore) EnqueueDueLoopWatchPollsPage(
	context.Context,
	actorpkg.Origin,
	time.Time,
	looppkg.ParkedWatchEventScanCursor,
	int,
) ([]execution.Execution, looppkg.ParkedWatchEventScanCursor, error) {
	*s.order = append(*s.order, "watch_poll")
	return nil, s.watchPollNext, s.dueErr
}

func (s *recordingMaintenanceSweepStore) EnqueueDueLoopRetryWakesPage(
	context.Context,
	actorpkg.Origin,
	time.Time,
	looppkg.RetryDueCursor,
	int,
) ([]execution.Execution, looppkg.RetryDueCursor, error) {
	*s.order = append(*s.order, "retry_due")
	return nil, s.retryNext, s.dueErr
}

func (s *recordingMaintenanceSweepStore) ResumeDueLoopWaitsPage(
	context.Context,
	time.Time,
	looppkg.WaitDueCursor,
	int,
) ([]execution.Execution, looppkg.WaitDueCursor, error) {
	*s.order = append(*s.order, "wait_resume")
	return nil, s.waitNext, s.dueErr
}

func (s *recordingMaintenanceSweepStore) EscalateDueLoopWaitsPage(
	context.Context,
	time.Time,
	looppkg.WaitEscalationCursor,
	int,
) (looppkg.WaitEscalationCursor, error) {
	*s.order = append(*s.order, "wait_escalate")
	return s.escalateNext, s.dueErr
}

func (s *recordingMaintenanceSweepStore) SweepAdmissionClaims(
	context.Context,
	time.Time,
	int,
) (int, error) {
	*s.order = append(*s.order, "admission_sweep")
	return 0, nil
}

type recordingEventWaitRecoverer struct {
	order *[]string
	err   error
}

func (r *recordingEventWaitRecoverer) RecoverParkedEventWaits(context.Context) error {
	*r.order = append(*r.order, "event_waits")
	return r.err
}

func TestLoopMaintenanceSourceIsolatesWatchGapErrors(t *testing.T) {
	var order []string
	nextCursor := looppkg.ParkedWatchEventScanCursor{
		WorkspaceID: "ws-1",
		LoopRunID:   "looprun-1",
		NodeID:      "watch-node",
	}
	watchGapErr := errors.New("watch subscription failed")
	sweepStore := &recordingMaintenanceSweepStore{
		recordingRegistry: &recordingRegistry{},
		order:             &order,
		watchGapNext:      nextCursor,
		watchGapErr:       watchGapErr,
	}
	eventWaitErr := errors.New("event wait failed")
	watchState := newLoopWatchEventsGapScanState()
	source := loopMaintenanceSource{
		store:                  sweepStore,
		watchEventsGapScan:     watchState,
		watchPollScan:          newLoopWatchPollScanState(),
		eventWaits:             &recordingEventWaitRecoverer{order: &order, err: eventWaitErr},
		loopRetryDueScan:       newLoopRetryDueScanState(),
		loopWaitDueScan:        newLoopWaitDueScanState(),
		loopWaitEscalationScan: newLoopWaitEscalationScanState(),
		sweepAdmissionClaims:   true,
		coordinatorBackstop:    &recordingMaintenanceBackstop{order: &order, started: 1},
	}

	principal, err := actorpkg.DeriveDaemonContext("loop-maintenance", "daemon.loop_maintenance")
	if err != nil {
		t.Fatalf("DeriveDaemonContext() error = %v", err)
	}
	started, err := source.RunLoopCoordinatorBackstop(
		testutil.Context(t),
		time.Date(2026, 4, 28, 12, 0, 0, 0, time.UTC),
		principal,
	)
	if !errors.Is(err, watchGapErr) || !errors.Is(err, eventWaitErr) {
		t.Fatalf("RunLoopCoordinatorBackstop() error = %v, want %v and %v", err, watchGapErr, eventWaitErr)
	}
	if started != 1 {
		t.Fatalf("RunLoopCoordinatorBackstop() started = %d, want 1", started)
	}
	if watchState.cursor != nextCursor {
		t.Fatalf("watchEventsGapScan.cursor = %+v, want %+v", watchState.cursor, nextCursor)
	}
	want := []string{
		"watch_gap",
		"watch_poll",
		"event_waits",
		"retry_due",
		"wait_resume",
		"wait_escalate",
		"admission_sweep",
		"backstop",
	}
	if !slices.Equal(order, want) {
		t.Fatalf("sweep order = %v, want %v", order, want)
	}
}

func TestLoopMaintenanceSourceKeepsDueScanProgressAfterRowErrors(t *testing.T) {
	t.Parallel()

	var order []string
	dueAt := time.Date(2026, 4, 28, 11, 0, 0, 0, time.UTC)
	rowErr := errors.New("one row failed")
	sweepStore := &recordingMaintenanceSweepStore{
		recordingRegistry: &recordingRegistry{},
		order:             &order,
		watchPollNext: looppkg.ParkedWatchEventScanCursor{
			WorkspaceID: "ws-1", LoopRunID: "looprun-4", NodeID: "watch-node",
		},
		retryNext:    looppkg.RetryDueCursor{NextAttemptAt: dueAt, LoopRunID: "looprun-1", Generation: 1},
		waitNext:     looppkg.WaitDueCursor{ResumeAt: dueAt, LoopRunID: "looprun-2", Generation: 1},
		escalateNext: looppkg.WaitEscalationCursor{NextEscalationAt: dueAt, LoopRunID: "looprun-3", Generation: 1},
		dueErr:       rowErr,
	}
	source := loopMaintenanceSource{
		store:                  sweepStore,
		watchPollScan:          newLoopWatchPollScanState(),
		loopRetryDueScan:       newLoopRetryDueScanState(),
		loopWaitDueScan:        newLoopWaitDueScanState(),
		loopWaitEscalationScan: newLoopWaitEscalationScanState(),
	}
	ctx := testutil.Context(t)
	now := dueAt.Add(time.Hour)
	for name, scan := range map[string]func() error{
		"poll":     func() error { return source.enqueueDueWatchPolls(ctx, actorpkg.Origin{}, now) },
		"retry":    func() error { return source.enqueueDueLoopRetryWakes(ctx, actorpkg.Origin{}, now) },
		"timer":    func() error { return source.resumeDueLoopWaits(ctx, now) },
		"escalate": func() error { return source.escalateDueLoopWaits(ctx, now) },
	} {
		if err := scan(); !errors.Is(err, rowErr) {
			t.Fatalf("%s scan error = %v, want %v", name, err, rowErr)
		}
	}
	if source.watchPollScan.cursor != sweepStore.watchPollNext ||
		source.loopRetryDueScan.cursor != sweepStore.retryNext ||
		source.loopWaitDueScan.cursor != sweepStore.waitNext ||
		source.loopWaitEscalationScan.cursor != sweepStore.escalateNext {
		t.Fatalf(
			"due cursors = %+v, %+v, %+v, %+v, want the progress of each page",
			source.watchPollScan.cursor,
			source.loopRetryDueScan.cursor,
			source.loopWaitDueScan.cursor,
			source.loopWaitEscalationScan.cursor,
		)
	}
}

type recordingBootRecoveryStore struct {
	active []execution.Execution
	*recordingRegistry
	order *[]string
}

func (s *recordingBootRecoveryStore) ListTerminalCommands(context.Context) ([]execution.TerminalCommand, error) {
	*s.order = append(*s.order, "terminal_intents")
	return nil, nil
}

func (s *recordingBootRecoveryStore) ListParkedWatchEventSubscriptions(
	context.Context,
	looppkg.ParkedWatchEventScanCursor,
	int,
) ([]looppkg.ParkedWatchEventSubscription, error) {
	*s.order = append(*s.order, "retire_parked_watches")
	return nil, nil
}

func (s *recordingBootRecoveryStore) QuarantineParkedWatchNode(
	context.Context,
	looppkg.ParkedWatchQuarantineRequest,
) (bool, error) {
	return false, nil
}

func (s *recordingBootRecoveryStore) ListExecutionsByStatus(
	context.Context,
	[]execution.Status,
) ([]execution.Execution, error) {
	*s.order = append(*s.order, "list_active_executions")
	return s.active, nil
}

func (s *recordingBootRecoveryStore) RecoverExpiredExecutions(
	_ context.Context,
	req execution.ExpiredLeaseRecovery,
) ([]execution.ExpiredLeaseRecoveryResult, error) {
	for i := range s.active {
		if !req.Deferred(&s.active[i]) {
			return nil, errors.New("interrupted lease reached expiry recovery")
		}
	}
	*s.order = append(*s.order, "recover_expired")
	return nil, nil
}

func (s *recordingBootRecoveryStore) ReconcileLoopCoordinatorsOnBoot(
	context.Context,
	actorpkg.Origin,
	time.Time,
) ([]execution.Execution, error) {
	*s.order = append(*s.order, "reconcile_coordinators")
	return nil, nil
}

type interruptedLoopBootStore struct {
	*recordingBootRecoveryStore
	looppkg.NodePauseStore
	action execution.Execution
	paused []looppkg.NodePauseMutation
}

func (s *interruptedLoopBootStore) ListExecutionsByStatus(
	context.Context,
	[]execution.Status,
) ([]execution.Execution, error) {
	return []execution.Execution{s.action}, nil
}

func (s *interruptedLoopBootStore) PauseNode(
	_ context.Context,
	mutation looppkg.NodePauseMutation,
) (looppkg.NodePauseResult, error) {
	s.paused = append(s.paused, mutation)
	return looppkg.NodePauseResult{Applied: true}, nil
}

func TestRecoverBootLoopExecutionsEnforcesRecoveryOrder(t *testing.T) {
	t.Run("Should defer interrupted nodes without pausing or requeuing their leases", func(t *testing.T) {
		t.Parallel()
		var order []string
		active := execution.Execution{
			ID:             "exec",
			LoopRunID:      "run",
			SessionID:      "owner",
			Status:         execution.StatusRunning,
			ClaimTokenHash: "original",
		}
		db := &recordingBootRecoveryStore{
			recordingRegistry: &recordingRegistry{},
			order:             &order,
			active:            []execution.Execution{active},
		}
		sessions := &fakeSessionManager{
			infos: []*session.Info{{ID: active.SessionID, State: session.StateStopped, StopReason: store.StopShutdown}},
		}
		svc, err := execution.NewService(execution.WithStore(db))
		if err != nil {
			t.Fatal(err)
		}
		state := &bootState{restartPaused: true, sessions: sessions, logger: discardLogger(),
			loops: &loopRuntime{actions: &loopActionRuntime{store: db, sessions: sessions, logger: discardLogger()}}}
		if err := recoverBootLoopExecutions(t.Context(), state, svc, db, time.Now); err != nil {
			t.Fatal(err)
		}
		if !svc.LeaseRecoveryDeferred(&active) {
			t.Fatal("interrupted lease not deferred")
		}
		active.ClaimTokenHash = "replacement"
		if svc.LeaseRecoveryDeferred(&active) {
			t.Fatal("replacement lease was deferred")
		}
	})
	var order []string
	now := time.Date(2026, 4, 28, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return now }
	recoveryStore := &recordingBootRecoveryStore{
		recordingRegistry: &recordingRegistry{},
		order:             &order,
	}
	executions, err := execution.NewService(
		execution.WithStore(recoveryStore),
		execution.WithClock(nowFn),
	)
	if err != nil {
		t.Fatalf("execution.NewService() error = %v", err)
	}
	state := &bootState{
		logger:   discardLogger(),
		sessions: &fakeSessionManager{},
		loops: &loopRuntime{
			executions: executions,
			store:      recoveryStore,
			actions: &loopActionRuntime{
				store:    recoveryStore,
				sessions: &fakeSessionManager{},
				logger:   discardLogger(),
				now:      nowFn,
			},
		},
	}

	if err := recoverBootLoopExecutions(testutil.Context(t), state, executions, recoveryStore, nowFn); err != nil {
		t.Fatalf("recoverBootLoopExecutions() error = %v", err)
	}
	want := []string{
		"terminal_intents",
		"retire_parked_watches",
		"list_active_executions",
		"recover_expired",
		"list_active_executions",
		"reconcile_coordinators",
	}
	if !slices.Equal(order, want) {
		t.Fatalf("boot recovery order = %s, want %s", strings.Join(order, " -> "), strings.Join(want, " -> "))
	}
	// Boot must fence an interrupted action even if its workspace is temporarily unavailable.
	t.Run("Should pause only the interrupted Loop action when workspace resolution fails", func(t *testing.T) {
		ctx := t.Context()
		home := testHomePaths(t)
		route := &store.SessionAcceptedRoute{Provider: "mock"}
		meta := &store.SessionMeta{
			ID:              "sess-loop-restart",
			ProfileID:       store.DefaultProfileID,
			WorkspaceID:     "ws-loop",
			AgentName:       "coder",
			Provider:        route.Provider,
			SessionType:     string(session.SessionTypeSystem),
			State:           string(session.StateStopped),
			StopReason:      new(store.StopShutdown),
			RuntimeStatus:   store.SessionRuntimeReady,
			AcceptedRoute:   route,
			RestartBoundary: &store.SessionRestartCheckpoint{TurnID: "interrupted", Route: route},
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		dir := filepath.Join(home.SessionsDir, meta.ID)
		if err := store.WriteSessionMeta(store.SessionMetaFile(dir), meta); err != nil {
			t.Fatal(err)
		}
		content, err := transcript.MarshalAgentEvent(
			acp.AgentEvent{
				Type:      acp.EventTypeUserMessage,
				Text:      "run action",
				TurnID:    meta.RestartBoundary.TurnID,
				Timestamp: now,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		history, err := sessiondb.OpenSessionDB(
			ctx,
			store.SessionDBOwner{SessionID: meta.ID, WorkspaceID: meta.WorkspaceID},
			store.SessionDBFile(dir),
		)
		if err != nil {
			t.Fatal(err)
		}
		err = history.Record(
			ctx,
			store.SessionEvent{
				ID:        "ev-action",
				SessionID: meta.ID,
				AgentName: meta.AgentName,
				TurnID:    meta.RestartBoundary.TurnID,
				Type:      acp.EventTypeUserMessage,
				Content:   content,
				Timestamp: now,
			},
		)
		if err := errors.Join(err, history.Close(ctx)); err != nil {
			t.Fatal(err)
		}
		manager, err := session.NewManager(session.WithHomePaths(home), session.WithLogger(discardLogger()),
			session.WithWorkspaceResolver(&loopAPIWorkspaceResolverErrorStub{err: errors.New("workspace busy")}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if err := manager.CaptureRestartInterruptions(
			ctx,
			[]*session.Info{{ID: meta.ID, StopReason: store.StopShutdown}},
		); err != nil {
			t.Fatal(err)
		}
		actions := &interruptedLoopBootStore{recordingBootRecoveryStore: recoveryStore, action: execution.Execution{
			ID: "exec-restart", LoopRunID: "run-restart", SessionID: meta.ID, Status: execution.StatusRunning,
			Metadata: []byte(`{"generation":1,"node_id":"worker","item_index":0,"attempt":1,"epoch":0}`),
		}}
		state.loops.actions.store, state.loops.actions.sessions = actions, manager
		if err := recoverBootLoopExecutions(ctx, state, executions, recoveryStore, nowFn); err != nil {
			t.Fatal(err)
		}
		if len(actions.paused) != 1 || actions.paused[0].NodeID != "worker" ||
			actions.paused[0].RunID != "run-restart" {
			t.Fatalf("paused nodes = %+v", actions.paused)
		}
		rows, err := manager.Events(ctx, meta.ID, store.EventQuery{Type: events.SessionRestartSkipped, Limit: 2})
		if err != nil || len(rows) != 1 || !strings.Contains(rows[0].Content, "workspace_unavailable") {
			t.Fatalf("workspace refusal = %+v, %v", rows, err)
		}
	})
}
