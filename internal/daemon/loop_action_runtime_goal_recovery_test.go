package daemon

import (
	"context"
	"testing"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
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
