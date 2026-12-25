package loop_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
)

type fakeCoordinatorExecService struct {
	startedLease execution.Lease
	startErr     error
	leaseErr     error
	currentExec  execution.Execution
	getExecErr   error
	failCalls    []execution.Failure
	failState    *execution.TerminalState
	failErr      error
}

func (f *fakeCoordinatorExecService) StartCoordinator(
	_ context.Context,
	_ execution.Fence,
	_ actorpkg.Context,
) (execution.Lease, error) {
	if f.startErr != nil {
		return execution.Lease{}, f.startErr
	}
	return f.startedLease, nil
}

func (f *fakeCoordinatorExecService) RunWithCoordinatorLease(
	ctx context.Context,
	_ execution.Fence,
	_ execution.Lease,
	_ actorpkg.Context,
	evaluate func(context.Context) error,
) error {
	if f.leaseErr != nil {
		return f.leaseErr
	}
	return evaluate(ctx)
}

func (f *fakeCoordinatorExecService) GetExecution(_ context.Context, _ string) (execution.Execution, error) {
	if f.getExecErr != nil {
		return execution.Execution{}, f.getExecErr
	}
	return f.currentExec, nil
}

func (f *fakeCoordinatorExecService) Fail(
	_ context.Context,
	fence execution.Fence,
	failure execution.Failure,
	_ actorpkg.Context,
) (*execution.TerminalState, error) {
	f.failCalls = append(f.failCalls, failure)
	if f.failErr != nil {
		return nil, f.failErr
	}
	if f.failState != nil {
		return f.failState, nil
	}
	return &execution.TerminalState{ExecutionID: fence.ExecutionID, Status: execution.StatusFailed}, nil
}

type fakeCoordinatorPlanStore struct {
	mutations []*loop.CoordinatorPlanMutation
	results   []loop.CoordinatorCompletionResult
	errs      []error
}

func (f *fakeCoordinatorPlanStore) ApplyLoopCoordinatorPlan(
	_ context.Context,
	mutation *loop.CoordinatorPlanMutation,
	_ loop.GenerationStateFinalizer,
) (loop.CoordinatorCompletionResult, error) {
	idx := len(f.mutations)
	f.mutations = append(f.mutations, mutation)
	var res loop.CoordinatorCompletionResult
	if idx < len(f.results) {
		res = f.results[idx]
	}
	var err error
	if idx < len(f.errs) {
		err = f.errs[idx]
	}
	return res, err
}

type fakeCoordinatorPlanner func(context.Context, string) (loop.CoordinatorCompletionPlan, error)

func (f fakeCoordinatorPlanner) Run(ctx context.Context, executionID string) (loop.CoordinatorCompletionPlan, error) {
	return f(ctx, executionID)
}

type noopFinalizer struct{}

func (noopFinalizer) WriteGenerationSnapshot(context.Context, loop.Tx, loop.GenerationSnapshot) error {
	return nil
}

type recordingCoordinatorEffects struct {
	parentCloses []loop.CoordinatorParentCloseSpec
	laneCancels  []loop.CoordinatorLaneCancelSpec
	timers       []loop.CoordinatorTimerSpec
	publications []*loop.CoordinatorCompletionResult
}

func (r *recordingCoordinatorEffects) ApplyCoordinatorPostCommit(
	_ context.Context,
	parentCloses []loop.CoordinatorParentCloseSpec,
	laneCancels []loop.CoordinatorLaneCancelSpec,
	_ actorpkg.Context,
) error {
	r.parentCloses = append(r.parentCloses, parentCloses...)
	r.laneCancels = append(r.laneCancels, laneCancels...)
	return nil
}

func (r *recordingCoordinatorEffects) ArmCoordinatorTimer(
	_ context.Context,
	spec loop.CoordinatorTimerSpec,
	_ actorpkg.Context,
) error {
	r.timers = append(r.timers, spec)
	return nil
}

func (r *recordingCoordinatorEffects) PublishLoopCoordinator(
	_ context.Context,
	_ execution.Lease,
	result *loop.CoordinatorCompletionResult,
	_ actorpkg.Context,
) error {
	r.publications = append(r.publications, result)
	return nil
}

type supersededPlanError struct{}

func (supersededPlanError) Error() string              { return "coordinator plan superseded" }
func (supersededPlanError) CoordinatorPlanSuperseded() {}

func TestCoordinatorExecutor(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	daemonActor, err := actorpkg.DeriveDaemonContext("loop", "daemon.loop")
	if err != nil {
		t.Fatalf("DeriveDaemonContext() error = %v", err)
	}
	rawToken, err := actorpkg.NewClaimToken()
	if err != nil {
		t.Fatalf("NewClaimToken() error = %v", err)
	}
	tokenHash, err := actorpkg.ClaimTokenHash(rawToken)
	if err != nil {
		t.Fatalf("ClaimTokenHash() error = %v", err)
	}
	key := execution.Key{
		ReadScope:   actorpkg.ReadScope{ProfileID: "profile-a"},
		WorkspaceID: "ws-1",
		RunID:       "run-1",
		ExecutionID: "exec-coord-1",
	}
	fence := execution.Fence{Key: key, ClaimToken: rawToken}

	t.Run("Should commit plan, run post-commit effects, and publish", func(t *testing.T) {
		t.Parallel()

		execSvc := &fakeCoordinatorExecService{
			startedLease: execution.Lease{
				Key: key, Kind: execution.KindCoordinator, Status: execution.StatusRunning, ClaimTokenHash: tokenHash,
			},
		}
		planStore := &fakeCoordinatorPlanStore{
			results: []loop.CoordinatorCompletionResult{{
				Execution: execution.Execution{ID: "exec-coord-1", Status: execution.StatusCompleted},
				LoopRunID: "run-1",
			}},
		}
		effects := &recordingCoordinatorEffects{}
		planner := fakeCoordinatorPlanner(func(_ context.Context, _ string) (loop.CoordinatorCompletionPlan, error) {
			return loop.CoordinatorCompletionPlan{
				Snapshot: loop.GenerationSnapshot{LoopRunID: "run-1", Generation: 1},
				Terminal: &loop.CoordinatorTerminal{Status: string(loop.StatusDone)},
				ParentCloses: []loop.CoordinatorParentCloseSpec{{
					ParentLoopRunID: "run-1",
					ChildLoopRunID:  "child-1",
					Policy:          "cancel",
					ParentStatus:    string(loop.StatusDone),
				}},
				PostCommitTimers: []loop.CoordinatorTimerSpec{{
					LoopRunID: "run-1", Generation: 1, NodeID: "wait", ItemIndex: 0, Attempt: 1,
					IssuedEpoch: 1, FireAt: now.Add(time.Minute), IdempotencyKey: "timer-1",
				}},
			}, nil
		})
		executor, err := loop.NewCoordinatorExecutor(
			execSvc,
			planStore,
			planner,
			noopFinalizer{},
			loop.WithCoordinatorExecutionEffects(effects, effects),
			loop.WithCoordinatorExecutionPublication(effects),
			loop.WithCoordinatorExecutionClock(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatalf("NewCoordinatorExecutor() error = %v", err)
		}

		state, err := executor.Start(t.Context(), fence, daemonActor)
		if err != nil || state.Status != execution.StatusCompleted {
			t.Fatalf("Start() = %#v, %v; want completed", state, err)
		}
		if len(effects.parentCloses) != 1 || len(effects.timers) != 1 || len(effects.publications) != 1 {
			t.Fatalf("effects = closes:%d timers:%d pubs:%d, want 1/1/1",
				len(effects.parentCloses), len(effects.timers), len(effects.publications))
		}
	})

	t.Run("Should retry superseded plan with yield and wake while skipping stale effects", func(t *testing.T) {
		t.Parallel()

		execSvc := &fakeCoordinatorExecService{
			startedLease: execution.Lease{
				Key: key, Kind: execution.KindCoordinator, Status: execution.StatusRunning, ClaimTokenHash: tokenHash,
			},
		}
		planStore := &fakeCoordinatorPlanStore{
			errs: []error{supersededPlanError{}, nil},
			results: []loop.CoordinatorCompletionResult{
				{},
				{
					Execution: execution.Execution{ID: "exec-coord-1", Status: execution.StatusCompleted},
					LoopRunID: "run-1",
				},
			},
		}
		effects := &recordingCoordinatorEffects{}
		planner := fakeCoordinatorPlanner(func(_ context.Context, _ string) (loop.CoordinatorCompletionPlan, error) {
			return loop.CoordinatorCompletionPlan{
				Snapshot: loop.GenerationSnapshot{LoopRunID: "run-1", Generation: 2},
				Terminal: &loop.CoordinatorTerminal{Status: string(loop.StatusDone)},
				ParentCloses: []loop.CoordinatorParentCloseSpec{{
					ParentLoopRunID: "run-1", ChildLoopRunID: "child-1", Policy: "cancel", ParentStatus: "done",
				}},
			}, nil
		})
		executor, err := loop.NewCoordinatorExecutor(
			execSvc,
			planStore,
			planner,
			noopFinalizer{},
			loop.WithCoordinatorExecutionEffects(effects, effects),
			loop.WithCoordinatorExecutionPublication(effects),
			loop.WithCoordinatorExecutionClock(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatalf("NewCoordinatorExecutor() error = %v", err)
		}

		state, err := executor.Start(t.Context(), fence, daemonActor)
		if err != nil || state.Status != execution.StatusCompleted {
			t.Fatalf("Start(superseded) = %#v, %v; want completed", state, err)
		}
		if len(planStore.mutations) != 2 || !planStore.mutations[1].Plan.Yield ||
			len(planStore.mutations[1].Plan.PostCommitWakes) != 1 {
			t.Fatalf("superseded retry mutation = %#v, want yield + wake", planStore.mutations)
		}
		if len(effects.parentCloses) != 0 {
			t.Fatalf("stale parent closes applied on superseded plan: %#v", effects.parentCloses)
		}
		if len(effects.publications) != 1 || !effects.publications[0].PlanSuperseded {
			t.Fatalf("publications = %#v, want PlanSuperseded=true", effects.publications)
		}
	})

	t.Run("Should fail with safe coordinator envelope when planner errors on live execution", func(t *testing.T) {
		t.Parallel()

		execSvc := &fakeCoordinatorExecService{
			startedLease: execution.Lease{
				Key: key, Kind: execution.KindCoordinator, Status: execution.StatusRunning, ClaimTokenHash: tokenHash,
			},
			currentExec: execution.Execution{
				ID: "exec-coord-1", Status: execution.StatusRunning, ClaimTokenHash: tokenHash,
			},
		}
		effects := &recordingCoordinatorEffects{}
		planner := fakeCoordinatorPlanner(func(_ context.Context, _ string) (loop.CoordinatorCompletionPlan, error) {
			return loop.CoordinatorCompletionPlan{}, errors.New("boom internal secret")
		})
		executor, err := loop.NewCoordinatorExecutor(
			execSvc,
			&fakeCoordinatorPlanStore{},
			planner,
			noopFinalizer{},
			loop.WithCoordinatorExecutionPublication(effects),
			loop.WithCoordinatorExecutionClock(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatalf("NewCoordinatorExecutor() error = %v", err)
		}

		state, err := executor.Start(t.Context(), fence, daemonActor)
		if err == nil || state == nil || state.Status != execution.StatusFailed {
			t.Fatalf("Start(planner error) = %#v, %v; want failed state + error", state, err)
		}
		if len(execSvc.failCalls) != 1 {
			t.Fatalf("Fail calls = %d, want 1", len(execSvc.failCalls))
		}
		var meta execution.CoordinatorFailure
		if err := json.Unmarshal(execSvc.failCalls[0].Metadata, &meta); err != nil {
			t.Fatalf("Unmarshal(safe failure metadata) error = %v", err)
		}
		if meta.Kind != execution.CoordinatorFailureKind {
			t.Fatalf("safe failure kind = %q, want %q", meta.Kind, execution.CoordinatorFailureKind)
		}
	})

	t.Run("Should repeat the plan and the commit while the database is busy", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			busy := &store.WriteContentionError{
				Operation: "test",
				Phase:     "begin",
				Err:       errors.New("database is locked"),
			}
			execSvc := &fakeCoordinatorExecService{startedLease: execution.Lease{
				Key: key, Kind: execution.KindCoordinator, Status: execution.StatusRunning, ClaimTokenHash: tokenHash,
			}}
			planStore := &fakeCoordinatorPlanStore{
				errs: []error{busy, busy, nil},
				results: []loop.CoordinatorCompletionResult{{}, {}, {
					Execution: execution.Execution{ID: "exec-coord-1", Status: execution.StatusCompleted},
					LoopRunID: "run-1",
				}},
			}
			plans := 0
			planner := fakeCoordinatorPlanner(
				func(_ context.Context, _ string) (loop.CoordinatorCompletionPlan, error) {
					plans++
					if plans < 3 {
						return loop.CoordinatorCompletionPlan{}, busy
					}
					return loop.CoordinatorCompletionPlan{
						Snapshot: loop.GenerationSnapshot{LoopRunID: "run-1", Generation: 1},
						Terminal: &loop.CoordinatorTerminal{Status: string(loop.StatusDone)},
					}, nil
				},
			)
			executor, err := loop.NewCoordinatorExecutor(execSvc, planStore, planner, noopFinalizer{})
			if err != nil {
				t.Fatalf("NewCoordinatorExecutor() error = %v", err)
			}

			state, err := executor.Start(t.Context(), fence, daemonActor)
			if err != nil || state.Status != execution.StatusCompleted {
				t.Fatalf("Start(busy database) = %#v, %v; want completed", state, err)
			}
			if plans != 3 || len(planStore.mutations) != 3 || len(execSvc.failCalls) != 0 {
				t.Fatalf("attempts = plans:%d commits:%d fails:%d, want 3/3/0",
					plans, len(planStore.mutations), len(execSvc.failCalls))
			}
		})
	})

	t.Run("Should fail the execution when the database stays busy", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			busy := &store.WriteContentionError{
				Operation: "test",
				Phase:     "begin",
				Err:       errors.New("database is locked"),
			}
			execSvc := &fakeCoordinatorExecService{
				startedLease: execution.Lease{
					Key:            key,
					Kind:           execution.KindCoordinator,
					Status:         execution.StatusRunning,
					ClaimTokenHash: tokenHash,
				},
				currentExec: execution.Execution{
					ID: "exec-coord-1", Status: execution.StatusRunning, ClaimTokenHash: tokenHash,
				},
			}
			planner := fakeCoordinatorPlanner(
				func(_ context.Context, _ string) (loop.CoordinatorCompletionPlan, error) {
					return loop.CoordinatorCompletionPlan{}, busy
				},
			)
			executor, err := loop.NewCoordinatorExecutor(
				execSvc, &fakeCoordinatorPlanStore{}, planner, noopFinalizer{},
			)
			if err != nil {
				t.Fatalf("NewCoordinatorExecutor() error = %v", err)
			}

			if _, err := executor.Start(t.Context(), fence, daemonActor); !errors.Is(err, busy) {
				t.Fatalf("Start(busy database) error = %v, want %v", err, busy)
			}
			if len(execSvc.failCalls) != 1 {
				t.Fatalf("Fail calls = %d, want 1 after the last attempt", len(execSvc.failCalls))
			}
		})
	})
}
