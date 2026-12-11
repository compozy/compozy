package daemon

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/testutil"
)

func TestSubprocessHealthEscalator(t *testing.T) {
	t.Parallel()

	t.Run("Should surface without mutation when the gate is disabled", func(t *testing.T) {
		t.Parallel()

		runs := &subprocessHealthRunSourceStub{}
		actor := &subprocessHealthEscalationActorStub{runs: runs}
		escalator, err := newSubprocessHealthEscalator(runs, actor, 0, discardLogger())
		if err != nil {
			t.Fatalf("newSubprocessHealthEscalator() error = %v", err)
		}

		escalator.OnSubprocessHealth(testutil.Context(t), unhealthySubprocessObservation(9))

		if runs.listCalls != 0 || actor.markCalls != 0 {
			t.Fatalf("disabled calls = list:%d mark:%d, want 0/0", runs.listCalls, actor.markCalls)
		}
	})

	t.Run("Should escalate one exact nonterminal binding after the threshold", func(t *testing.T) {
		t.Parallel()

		runs := &subprocessHealthRunSourceStub{runs: []execution.Execution{{
			ID:        "exec-health",
			LoopRunID: "looprun-health",
			SessionID: "sess-health",
			Status:    execution.StatusRunning,
			Kind:      execution.KindWorker,
		}}}
		actor := &subprocessHealthEscalationActorStub{runs: runs}
		escalator, err := newSubprocessHealthEscalator(runs, actor, 3, discardLogger())
		if err != nil {
			t.Fatalf("newSubprocessHealthEscalator() error = %v", err)
		}

		escalator.OnSubprocessHealth(testutil.Context(t), unhealthySubprocessObservation(2))
		escalator.OnSubprocessHealth(testutil.Context(t), unhealthySubprocessObservation(3))
		escalator.OnSubprocessHealth(testutil.Context(t), unhealthySubprocessObservation(4))

		if got, want := runs.lastSessionID, "sess-health"; got != want {
			t.Fatalf("ListExecutionsBySession() sessionID = %q, want %q", got, want)
		}
		if got, want := actor.markCalls, 1; got != want {
			t.Fatalf("MarkExecutionNeedsAttention() calls = %d, want %d", got, want)
		}
		if actor.runID != "exec-health" || strings.Contains(actor.diagnostic, "super-secret") ||
			!strings.Contains(actor.diagnostic, "probe failed") {
			t.Fatalf(
				"escalation = execution:%q diagnostic:%q, want redacted correlated failure",
				actor.runID,
				actor.diagnostic,
			)
		}
	})

	t.Run("Should leave a terminal binding unchanged", func(t *testing.T) {
		t.Parallel()

		runs := &subprocessHealthRunSourceStub{runs: []execution.Execution{{
			ID:        "exec-terminal",
			LoopRunID: "looprun-terminal",
			SessionID: "sess-health",
			Status:    execution.StatusCompleted,
			Kind:      execution.KindWorker,
		}}}
		actor := &subprocessHealthEscalationActorStub{runs: runs}
		escalator, err := newSubprocessHealthEscalator(runs, actor, 3, discardLogger())
		if err != nil {
			t.Fatalf("newSubprocessHealthEscalator() error = %v", err)
		}

		escalator.OnSubprocessHealth(testutil.Context(t), unhealthySubprocessObservation(3))

		if actor.markCalls != 0 {
			t.Fatalf("MarkExecutionNeedsAttention() calls = %d, want 0", actor.markCalls)
		}
	})

	t.Run("Should leave a confirmed Loop worker crash to the Loop recovery owner", func(t *testing.T) {
		t.Parallel()

		runs := &subprocessHealthRunSourceStub{runs: []execution.Execution{{
			ID:        "exec-loop-crash",
			LoopRunID: "looprun-health",
			SessionID: "sess-health",
			Status:    execution.StatusRunning,
			Kind:      execution.KindWorker,
		}}}
		actor := &subprocessHealthEscalationActorStub{runs: runs}
		escalator, err := newSubprocessHealthEscalator(runs, actor, 3, discardLogger())
		if err != nil {
			t.Fatalf("newSubprocessHealthEscalator() error = %v", err)
		}

		stopped := session.NotificationSessionFromInfo(&session.Info{
			ID:          "sess-health",
			AgentName:   "coder",
			WorkspaceID: "ws-health",
			State:       session.StateStopped,
			StopReason:  store.StopAgentCrashed,
		})
		escalator.OnSessionStopped(testutil.Context(t), stopped)

		if actor.markCalls != 0 {
			t.Fatalf(
				"MarkExecutionNeedsAttention() calls = %d, want Loop crash recovery to remain authoritative",
				actor.markCalls,
			)
		}
	})
}

type subprocessHealthRunSourceStub struct {
	mu            sync.Mutex
	runs          []execution.Execution
	listCalls     int
	lastSessionID string
}

func (s *subprocessHealthRunSourceStub) ListExecutionsBySession(
	_ context.Context,
	sessionID string,
) ([]execution.Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listCalls++
	s.lastSessionID = sessionID
	return append([]execution.Execution(nil), s.runs...), nil
}

type subprocessHealthEscalationActorStub struct {
	mu         sync.Mutex
	runs       *subprocessHealthRunSourceStub
	markCalls  int
	runID      string
	diagnostic string
}

func (a *subprocessHealthEscalationActorStub) MarkExecutionNeedsAttention(
	_ context.Context,
	exec *execution.Execution,
	diagnostic string,
) (execution.Execution, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.markCalls++
	if exec != nil {
		a.runID = exec.ID
	}
	a.diagnostic = diagnostic

	a.runs.mu.Lock()
	defer a.runs.mu.Unlock()
	for idx := range a.runs.runs {
		if a.runs.runs[idx].ID != a.runID {
			continue
		}
		a.runs.runs[idx].Status = execution.StatusNeedsAttention
		return a.runs.runs[idx], nil
	}
	return execution.Execution{}, execution.ErrNotFound
}

func unhealthySubprocessObservation(failures int) session.SubprocessHealthSnapshot {
	return session.SubprocessHealthSnapshot{
		SessionID:   "sess-health",
		WorkspaceID: "ws-health",
		AgentName:   "coder",
		Health: subprocess.HealthState{
			Healthy:             false,
			Message:             "api_key=super-secret probe failed",
			LastCheckedAt:       time.Date(2026, 7, 16, 10, 0, 0, 0, time.UTC),
			ConsecutiveFailures: failures,
			LastError:           "context deadline exceeded",
		},
	}
}
