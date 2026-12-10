package situation

import (
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func TestContextForSessionLoopExecutionRedactionContract(t *testing.T) {
	t.Parallel()

	t.Run("Should redact raw claim tokens from Loop execution text and prompt output", func(t *testing.T) {
		t.Parallel()

		gen := int64(1)
		nodeID := "node-compozy_claim_NODE_SECRET"
		itemIndex := int64(0)
		execRecord := execution.Execution{
			ID:          "exec-redact",
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: "ws-1",
			LoopRunID:   "lr-redact",
			LoopName:    "loop-compozy_claim_LOOP_SECRET",
			Kind:        execution.KindWorker,
			Generation:  &gen,
			NodeID:      &nodeID,
			ItemIndex:   &itemIndex,
			Attempt:     2,
			MaxAttempts: 3,
			Status:      execution.StatusRunning,
			SessionID:   "sess-1",
			Error:       "failed with compozy_claim_ERROR_SECRET",
			QueuedAt:    fixedTime(),
			StartedAt:   fixedTime().Add(time.Minute),
		}
		service := NewService(Deps{
			Now: fixedNow,
			ExecutionStore: executionStoreStub{
				executions: []execution.Execution{execRecord},
			},
		})

		payload, err := service.ContextForSession(t.Context(), &session.Info{
			ID:          execRecord.SessionID,
			ProfileID:   store.DefaultProfileID,
			AgentName:   "coder",
			Provider:    "codex",
			WorkspaceID: execRecord.WorkspaceID,
			Workspace:   "/work/compozy",
			Type:        session.SessionTypeUser,
			State:       session.StateActive,
			CreatedAt:   fixedTime(),
			UpdatedAt:   fixedTime(),
		})
		if err != nil {
			t.Fatalf("ContextForSession() error = %v", err)
		}
		if !payload.LoopExecution.Available {
			t.Fatal("LoopExecution.Available = false, want true")
		}
		if strings.Contains(payload.LoopExecution.LoopName, "LOOP_SECRET") {
			t.Fatalf("LoopExecution.LoopName = %q, want claim token redacted", payload.LoopExecution.LoopName)
		}
		if strings.Contains(payload.LoopExecution.NodeID, "NODE_SECRET") {
			t.Fatalf("LoopExecution.NodeID = %q, want claim token redacted", payload.LoopExecution.NodeID)
		}
		if strings.Contains(payload.LoopExecution.HandoffError, "ERROR_SECRET") {
			t.Fatalf("LoopExecution.HandoffError = %q, want claim token redacted", payload.LoopExecution.HandoffError)
		}

		rendered, err := RenderPrompt(&payload)
		if err != nil {
			t.Fatalf("RenderPrompt() error = %v", err)
		}
		for _, leaked := range []string{"LOOP_SECRET", "NODE_SECRET", "ERROR_SECRET"} {
			if strings.Contains(rendered, leaked) {
				t.Fatalf("RenderPrompt() leaked %q: %s", leaked, rendered)
			}
		}
		if !strings.Contains(rendered, "compozy_claim_[REDACTED]") {
			t.Fatalf("RenderPrompt() = %s, want claim token redaction marker", rendered)
		}
		if strings.Contains(rendered, `"task":`) {
			t.Fatalf("RenderPrompt() still contained legacy task section: %s", rendered)
		}
	})
}
