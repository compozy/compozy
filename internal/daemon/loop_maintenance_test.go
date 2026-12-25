package daemon

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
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
	return nil, nil
}

func (s *recordingBootRecoveryStore) RecoverExpiredExecutions(
	context.Context,
	execution.ExpiredLeaseRecovery,
) ([]execution.ExpiredLeaseRecoveryResult, error) {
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

func TestRecoverBootLoopExecutionsEnforcesRecoveryOrder(t *testing.T) {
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
}
