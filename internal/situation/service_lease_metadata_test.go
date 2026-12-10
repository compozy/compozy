package situation

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func TestContextForSessionActiveLeaseMetadataContract(t *testing.T) {
	t.Run("Should include active Loop execution lease timing metadata in situation context", func(t *testing.T) {
		t.Parallel()

		leaseUntil := fixedTime().Add(10 * time.Minute)
		heartbeatAt := fixedTime().Add(5 * time.Minute)
		gen := int64(1)
		nodeID := "build"
		itemIndex := int64(0)
		execRecord := execution.Execution{
			ID:             "exec-1",
			ProfileID:      store.DefaultProfileID,
			WorkspaceID:    "ws-1",
			LoopRunID:      "lr-1",
			LoopName:       "nightly",
			Kind:           execution.KindWorker,
			Generation:     &gen,
			NodeID:         &nodeID,
			ItemIndex:      &itemIndex,
			Attempt:        1,
			MaxAttempts:    3,
			Status:         execution.StatusRunning,
			SessionID:      "sess-1",
			ClaimedBy:      actor.Ref{Kind: actor.KindAgentSession, Ref: "sess-1"},
			ClaimTokenHash: "sha256:claim-token",
			LeaseUntil:     leaseUntil,
			HeartbeatAt:    heartbeatAt,
		}
		service := NewService(Deps{
			Now: fixedNow,
			ExecutionStore: executionStoreStub{
				executions: []execution.Execution{execRecord},
			},
		})

		payload, err := service.ContextForSession(t.Context(), &session.Info{
			ID:          "sess-1",
			ProfileID:   store.DefaultProfileID,
			AgentName:   "coder",
			Provider:    "codex",
			WorkspaceID: "ws-1",
			Workspace:   "/work/compozy",
			Type:        session.SessionTypeUser,
			State:       session.StateActive,
			CreatedAt:   fixedTime(),
			UpdatedAt:   fixedTime(),
		})
		if err != nil {
			t.Fatalf("ContextForSession() error = %v", err)
		}
		if !payload.LoopExecution.Available || payload.LoopExecution.Lease == nil {
			t.Fatalf("LoopExecution = %#v, want active lease summary", payload.LoopExecution)
		}
		if payload.LoopExecution.Lease.ExecutionID != execRecord.ID {
			t.Fatalf(
				"LoopExecution.Lease.ExecutionID = %q, want %q",
				payload.LoopExecution.Lease.ExecutionID,
				execRecord.ID,
			)
		}
		if payload.LoopExecution.Lease.ClaimTokenHash != execRecord.ClaimTokenHash {
			t.Fatalf(
				"LoopExecution.Lease.ClaimTokenHash = %q, want %q",
				payload.LoopExecution.Lease.ClaimTokenHash,
				execRecord.ClaimTokenHash,
			)
		}
		if payload.LoopExecution.Lease.LeaseUntil == nil ||
			!payload.LoopExecution.Lease.LeaseUntil.Equal(leaseUntil) {
			t.Fatalf(
				"LoopExecution.Lease.LeaseUntil = %#v, want %s",
				payload.LoopExecution.Lease.LeaseUntil,
				leaseUntil,
			)
		}
		if payload.LoopExecution.Lease.HeartbeatAt == nil ||
			!payload.LoopExecution.Lease.HeartbeatAt.Equal(heartbeatAt) {
			t.Fatalf(
				"LoopExecution.Lease.HeartbeatAt = %#v, want %s",
				payload.LoopExecution.Lease.HeartbeatAt,
				heartbeatAt,
			)
		}
		if len(payload.ActiveExecutionLeases) != 1 || payload.ActiveExecutionLeases[0].ExecutionID != execRecord.ID {
			t.Fatalf(
				"ActiveExecutionLeases = %#v, want single active lease %q",
				payload.ActiveExecutionLeases,
				execRecord.ID,
			)
		}
	})
}
