package daemon

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
)

type goalStartRecordingExecService struct {
	claimLease execution.Lease
	startCalls int
}

func (s *goalStartRecordingExecService) Claim(
	_ context.Context,
	req execution.ClaimRequest,
	_ actorpkg.Context,
) (*execution.Claim, error) {
	lease := s.claimLease
	lease.Key = req.Key
	lease.Status = execution.StatusClaimed
	lease.ClaimedAt = req.At
	lease.LeaseUntil = req.At.Add(req.LeaseDuration)
	lease.ClaimTokenHash = "hash-goal-segment"
	return &execution.Claim{
		Lease:      lease,
		ClaimToken: "tok-goal-segment",
	}, nil
}

func (s *goalStartRecordingExecService) StartAction(
	_ context.Context,
	fence execution.Fence,
	_ actorpkg.Context,
) (execution.Lease, error) {
	s.startCalls++
	lease := s.claimLease
	lease.Key = fence.Key
	lease.Status = execution.StatusRunning
	lease.ClaimTokenHash = "hash-goal-segment"
	return lease, nil
}

func (*goalStartRecordingExecService) BindSession(context.Context, execution.Fence, string) error {
	return nil
}

func (*goalStartRecordingExecService) Heartbeat(
	context.Context,
	execution.Fence,
	execution.Usage,
) (execution.Lease, error) {
	return execution.Lease{}, nil
}

func (*goalStartRecordingExecService) ReserveSettlement(
	context.Context,
	execution.Fence,
	time.Time,
	actorpkg.Context,
) (func(), error) {
	return func() {}, nil
}

func (*goalStartRecordingExecService) Complete(
	context.Context,
	execution.Fence,
	execution.Completion,
	actorpkg.Context,
) (*execution.TerminalState, error) {
	return nil, nil
}

func (*goalStartRecordingExecService) Fail(
	context.Context,
	execution.Fence,
	execution.Failure,
	actorpkg.Context,
) (*execution.TerminalState, error) {
	return nil, nil
}

// waitingGoalRunner runs a Goal segment that waits for wake, and a worker that works until finish.
type waitingGoalRunner struct {
	unusedLoopActionRunner
	wake          chan struct{}
	finish        chan struct{}
	workerStarted atomic.Bool
	goalContinued atomic.Bool
}

func (r *waitingGoalRunner) ExecuteActionRun(
	ctx context.Context,
	exec *execution.Execution,
	_ actorpkg.Context,
) (execution.ActionResult, error) {
	if exec.Kind == execution.KindWorker {
		r.workerStarted.Store(true)
		<-r.finish
		return execution.ActionResult{}, nil
	}
	looppkg.ReleaseActionSlot(ctx)
	<-r.wake
	if err := looppkg.AcquireActionSlot(ctx); err != nil {
		return execution.ActionResult{}, err
	}
	r.goalContinued.Store(true)
	return execution.ActionResult{}, nil
}

// fullProjectClaims refuses a number of claims because the project has no free place.
type fullProjectClaims struct {
	loopActionExecutionService
	refusals int
}

func (s *fullProjectClaims) Claim(
	context.Context,
	execution.ClaimRequest,
	actorpkg.Context,
) (*execution.Claim, error) {
	if s.refusals > 0 {
		s.refusals--
		return nil, execution.ErrWorkspaceActiveRunCapReached
	}
	return nil, execution.ErrNoClaimableExecution
}

// Invariant: the limit of running actions counts actions that work, and an operator can see why a
// queued action does not start. Owning layer: daemon action runtime.
func TestLoopActionRuntimeConcurrencyLimits(t *testing.T) {
	t.Parallel()

	t.Run("Should run another action while a Goal waits and hold the Goal until a slot is free", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			goalSegment := execution.Execution{
				ID: "exec-goal", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
				LoopRunID: "looprun-1", Kind: execution.KindGoalSegment, Status: execution.StatusQueued,
			}
			worker := goalSegment
			worker.ID, worker.Kind = "exec-worker", execution.KindWorker
			runner := &waitingGoalRunner{wake: make(chan struct{}), finish: make(chan struct{})}
			runtime, err := newLoopActionRuntime(
				&stubLoopExecutionActivationStore{executions: map[string]execution.Execution{
					goalSegment.ID: goalSegment, worker.ID: worker,
				}},
				runner, nil, discardLogger(), nil, &goalStartRecordingExecService{},
			)
			if err != nil {
				t.Fatalf("newLoopActionRuntime() error = %v", err)
			}
			runtime.sem = make(chan struct{}, 1)
			for _, exec := range []*execution.Execution{&goalSegment, &worker} {
				if err := runtime.OnLoopExecutionEnqueued(t.Context(), loopActionPayload(exec)); err != nil {
					t.Fatalf("OnLoopExecutionEnqueued(%s) error = %v", exec.ID, err)
				}
				synctest.Wait()
			}
			if !runner.workerStarted.Load() {
				t.Error("a waiting Goal keeps the only slot")
			}
			close(runner.wake)
			synctest.Wait()
			if runner.goalContinued.Load() {
				t.Error("the Goal continued while another action held the only slot")
			}
			close(runner.finish)
			synctest.Wait()
			if !runner.goalContinued.Load() {
				t.Error("the Goal did not continue with a free slot")
			}
			if err := runtime.shutdown(t.Context()); err != nil {
				t.Fatalf("shutdown() error = %v", err)
			}
			if held := len(runtime.sem); held != 0 {
				t.Fatalf("slots after the last action = %d, want 0", held)
			}
		})
	})

	t.Run("Should report once that an action waits for the project limit", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			worker := execution.Execution{
				ID: "exec-worker", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
				LoopRunID: "looprun-1", Kind: execution.KindWorker, Status: execution.StatusQueued,
			}
			var logs bytes.Buffer
			runtime, err := newLoopActionRuntime(
				&stubLoopExecutionActivationStore{
					executions: map[string]execution.Execution{worker.ID: worker},
				},
				unusedLoopActionRunner{}, nil, slog.New(slog.NewTextHandler(&logs, nil)), nil,
				&fullProjectClaims{refusals: 3},
			)
			if err != nil {
				t.Fatalf("newLoopActionRuntime() error = %v", err)
			}
			if err := runtime.OnLoopExecutionEnqueued(t.Context(), loopActionPayload(&worker)); err != nil {
				t.Fatalf("OnLoopExecutionEnqueued() error = %v", err)
			}
			if err := runtime.wait(t.Context()); err != nil {
				t.Fatalf("wait() error = %v", err)
			}
			if got := strings.Count(logs.String(), "execution_id="+worker.ID); got != 1 {
				t.Fatalf("reports of one wait = %d, want 1:\n%s", got, logs.String())
			}
			if err := runtime.shutdown(t.Context()); err != nil {
				t.Fatalf("shutdown() error = %v", err)
			}
		})
	})
}

func TestGoalSegmentStartActionAndBootRequeueRecovery(t *testing.T) {
	t.Parallel()

	t.Run("Should start Goal segment into running with started_at populated", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
		execSvc := &goalStartRecordingExecService{
			claimLease: execution.Lease{
				Kind:      execution.KindGoalSegment,
				ClaimedBy: actorpkg.Ref{Kind: actorpkg.KindDaemon, Ref: loopActionRuntimeActorRef},
			},
		}
		rt := &loopActionRuntime{
			executions: execSvc,
			now:        func() time.Time { return now },
		}
		actor, err := actorpkg.DeriveDaemonContext(loopActionRuntimeActorRef, loopActionRuntimeOriginRef)
		if err != nil {
			t.Fatalf("DeriveDaemonContext() error = %v", err)
		}
		exec := &execution.Execution{
			ID:          "exec-goal-1",
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: "ws-1",
			LoopRunID:   "looprun-goal-1",
			Kind:        execution.KindGoalSegment,
			Status:      execution.StatusQueued,
		}
		claimed, err := rt.claimQueuedRun(t.Context(), exec, execution.DefaultLeaseDuration, actor)
		if err != nil {
			t.Fatalf("claimQueuedRun() error = %v", err)
		}
		if execSvc.startCalls != 1 {
			t.Fatalf("StartAction calls = %d, want 1", execSvc.startCalls)
		}
		if claimed.exec.Status != execution.StatusRunning {
			t.Fatalf("claimed Goal segment status = %q, want %q", claimed.exec.Status, execution.StatusRunning)
		}
		record := claimed.exec.ToRecord()
		if record.StartedAt == nil || !record.StartedAt.Equal(now) {
			t.Fatalf("claimed Goal segment started_at = %v, want %v", record.StartedAt, now)
		}
	})

	t.Run("Should plan BootRecoveryRequeue for running and starting Goal segments on restart", func(t *testing.T) {
		t.Parallel()
		sessions := &fakeSessionManager{}
		for _, status := range []execution.Status{execution.StatusStarting, execution.StatusRunning} {
			goalExec := &execution.Execution{
				ID:          "exec-goal-" + string(status),
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: "ws-1",
				LoopRunID:   "looprun-goal-1",
				Kind:        execution.KindGoalSegment,
				Status:      status,
			}
			req, err := planExecutionRecovery(t.Context(), sessions, goalExec)
			if err != nil {
				t.Fatalf("planExecutionRecovery(goal %s) error = %v", status, err)
			}
			if req == nil || req.Action != execution.BootRecoveryRequeue {
				t.Fatalf("planExecutionRecovery(goal %s) = %#v, want BootRecoveryRequeue", status, req)
			}

			workerExec := &execution.Execution{
				ID:          "exec-worker-" + string(status),
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: "ws-1",
				LoopRunID:   "looprun-worker-1",
				Kind:        execution.KindWorker,
				Status:      status,
			}
			workerReq, err := planExecutionRecovery(t.Context(), sessions, workerExec)
			if err != nil {
				t.Fatalf("planExecutionRecovery(worker %s) error = %v", status, err)
			}
			if workerReq == nil || workerReq.Action != execution.BootRecoveryFail {
				t.Fatalf("planExecutionRecovery(worker %s) = %#v, want BootRecoveryFail", status, workerReq)
			}
		}
	})
}
