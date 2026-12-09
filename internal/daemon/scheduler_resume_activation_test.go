package daemon

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb"
)

type stubSchedulerPauseStore struct {
	pauseState globaldb.SchedulerPauseState
	resumeErr  error
	resumed    int
}

func (s *stubSchedulerPauseStore) GetSchedulerPause(context.Context) (globaldb.SchedulerPauseState, error) {
	return s.pauseState, nil
}

func (s *stubSchedulerPauseStore) SetSchedulerPaused(
	_ context.Context,
	actorRef string,
	reason string,
) (globaldb.SchedulerPauseState, error) {
	s.pauseState = globaldb.SchedulerPauseState{
		Paused:   true,
		PausedBy: actorRef,
		Reason:   reason,
	}
	return s.pauseState, nil
}

func (s *stubSchedulerPauseStore) SetSchedulerResumed(context.Context) (globaldb.SchedulerPauseState, error) {
	s.resumed++
	if s.resumeErr != nil {
		return globaldb.SchedulerPauseState{}, s.resumeErr
	}
	s.pauseState = globaldb.SchedulerPauseState{}
	return s.pauseState, nil
}

func (s *stubSchedulerPauseStore) ListOpenExecutions(context.Context) ([]execution.Execution, error) {
	return nil, nil
}

type stubLoopExecutionActivationStore struct {
	executions map[string]execution.Execution
	queued     []execution.Execution
}

func (s *stubLoopExecutionActivationStore) GetExecution(
	_ context.Context,
	id string,
) (execution.Execution, error) {
	exec, ok := s.executions[id]
	if !ok {
		return execution.Execution{}, execution.ErrNotFound
	}
	return exec, nil
}

func (s *stubLoopExecutionActivationStore) ListExecutionsByStatus(
	_ context.Context,
	_ []execution.Status,
) ([]execution.Execution, error) {
	return slices.Clone(s.queued), nil
}

type recordingLoopExecutionObserver struct {
	payloads []hooks.LoopExecutionEnqueuedPayload
}

func (o *recordingLoopExecutionObserver) OnLoopExecutionEnqueued(
	_ context.Context,
	payload hooks.LoopExecutionEnqueuedPayload,
) error {
	o.payloads = append(o.payloads, payload)
	return nil
}

func TestDaemonSchedulerServiceResumeTriggersActivation(t *testing.T) {
	t.Parallel()

	t.Run("Should invoke onResume only after resume commits for an operator", func(t *testing.T) {
		t.Parallel()

		storeStub := &stubSchedulerPauseStore{
			pauseState: globaldb.SchedulerPauseState{Paused: true, PausedBy: "operator"},
		}
		var calls int
		svc := &daemonSchedulerService{
			store: storeStub,
			now:   func() time.Time { return time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC) },
			onResume: func(context.Context) {
				calls++
			},
		}
		operator, err := actorpkg.DeriveHumanContext("operator", actorpkg.OriginKindHTTP, "scheduler.resume")
		if err != nil {
			t.Fatalf("DeriveHumanContext() error = %v", err)
		}
		status, err := svc.Resume(t.Context(), "done", operator)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		if status.Paused {
			t.Fatalf("Resume() paused = true, want false")
		}
		if calls != 1 {
			t.Fatalf("onResume calls = %d, want 1", calls)
		}
	})

	t.Run("Should skip onResume when resume is denied or fails to persist", func(t *testing.T) {
		t.Parallel()

		var calls int
		storeStub := &stubSchedulerPauseStore{resumeErr: errors.New("write failed")}
		svc := &daemonSchedulerService{
			store:    storeStub,
			now:      func() time.Time { return time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC) },
			onResume: func(context.Context) { calls++ },
		}
		agentActor, err := actorpkg.DeriveAgentSessionContext("sess-1", "ws-1")
		if err != nil {
			t.Fatalf("DeriveAgentSessionContext() error = %v", err)
		}
		if _, err := svc.Resume(t.Context(), "", agentActor); err == nil {
			t.Fatal("Resume(agent) error = nil, want permission denied")
		}
		operator, err := actorpkg.DeriveHumanContext("operator", actorpkg.OriginKindHTTP, "scheduler.resume")
		if err != nil {
			t.Fatalf("DeriveHumanContext() error = %v", err)
		}
		if _, err := svc.Resume(t.Context(), "", operator); err == nil {
			t.Fatal("Resume(store error) error = nil, want error")
		}
		if calls != 0 {
			t.Fatalf("onResume calls = %d, want 0", calls)
		}
	})
}

func TestLoopExecutionActivationDispatcherRecoverAndRecoverNode(t *testing.T) {
	t.Parallel()

	nodeA := "build"
	nodeB := "review"
	queued := []execution.Execution{
		{
			ID:          "exec-worker-a",
			ProfileID:   "profile-1",
			WorkspaceID: "ws-1",
			LoopRunID:   "run-1",
			LoopName:    "delivery",
			Kind:        execution.KindWorker,
			NodeID:      &nodeA,
			Attempt:     1,
			Status:      execution.StatusQueued,
			Origin:      actorpkg.Origin{Kind: actorpkg.OriginKindDaemon, Ref: "loop"},
		},
		{
			ID:          "exec-worker-b",
			ProfileID:   "profile-1",
			WorkspaceID: "ws-1",
			LoopRunID:   "run-1",
			LoopName:    "delivery",
			Kind:        execution.KindWorker,
			NodeID:      &nodeB,
			Attempt:     1,
			Status:      execution.StatusQueued,
			Origin:      actorpkg.Origin{Kind: actorpkg.OriginKindDaemon, Ref: "loop"},
		},
		{
			ID:          "exec-coord",
			ProfileID:   "profile-1",
			WorkspaceID: "ws-1",
			LoopRunID:   "run-1",
			LoopName:    "delivery",
			Kind:        execution.KindCoordinator,
			Attempt:     1,
			Status:      execution.StatusQueued,
			Origin:      actorpkg.Origin{Kind: actorpkg.OriginKindDaemon, Ref: "loop"},
		},
	}
	byID := make(map[string]execution.Execution, len(queued))
	for i := range queued {
		byID[queued[i].ID] = queued[i]
	}

	t.Run("Should activate queued workers and skip coordinators on Recover", func(t *testing.T) {
		t.Parallel()

		observer := &recordingLoopExecutionObserver{}
		dispatcher, err := newLoopExecutionActivationDispatcher(
			&stubLoopExecutionActivationStore{executions: byID, queued: queued},
			observer,
			nil,
		)
		if err != nil {
			t.Fatalf("newLoopExecutionActivationDispatcher() error = %v", err)
		}
		dispatcher.Recover(t.Context())
		if len(observer.payloads) != 2 {
			t.Fatalf("activated count = %d, want 2 (%#v)", len(observer.payloads), observer.payloads)
		}
	})

	t.Run("Should activate only matching node workers on RecoverNode", func(t *testing.T) {
		t.Parallel()

		observer := &recordingLoopExecutionObserver{}
		dispatcher, err := newLoopExecutionActivationDispatcher(
			&stubLoopExecutionActivationStore{executions: byID, queued: queued},
			observer,
			nil,
		)
		if err != nil {
			t.Fatalf("newLoopExecutionActivationDispatcher() error = %v", err)
		}
		dispatcher.RecoverNode(t.Context(), "run-1", "build")
		if len(observer.payloads) != 1 {
			t.Fatalf("activated count = %d, want 1 (%#v)", len(observer.payloads), observer.payloads)
		}
		if observer.payloads[0].ExecutionID != "exec-worker-a" || observer.payloads[0].NodeID != "build" {
			t.Fatalf("activated payload = %#v, want exec-worker-a/build", observer.payloads[0])
		}
	})
}
