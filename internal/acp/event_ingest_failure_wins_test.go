package acp

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestFullEmissionPathFailureWinsWhenGateCloses pins the accepted boundary
// behind the reserved terminal slot (#2220 CodeRabbit thread 4867143938 /
// follow-up 4890435117).
//
// The reserved slot guarantees the turn-ending event when the ring is full but
// the gate is still open. It cannot deliver Done after an earlier event has
// already been rejected and closed the gate with a stored failure: lossless
// ordering is already broken at that point, so the stored failure wins and the
// consumer drains the accepted events before receiving it. These tests drive
// the two full emission paths the review named, not sendEventLocked directly.
func TestFullEmissionPathFailureWinsWhenGateCloses(t *testing.T) {
	t.Parallel()

	t.Run("Should let the deferred result flush failure close the gate before Done", func(t *testing.T) {
		t.Parallel()

		gate := NewIngestGate(2, 1<<20)
		active := &activePromptState{
			turnID:               "deferred-flush",
			ingest:               gate,
			activity:             make(chan struct{}, 1),
			seenToolCalls:        map[string]toolCallProjection{},
			pendingToolResultIDs: map[string]struct{}{},
		}

		for _, id := range []string{"one", "two"} {
			if err := gate.Admit(AgentEvent{Type: EventTypeToolCall, ToolCallID: id}); err != nil {
				t.Fatalf("fill Admit(%s) error = %v", id, err)
			}
		}

		// A result deferred until Done because its tool call projection is not
		// present yet. The Done flush must admit it before the terminal.
		active.pendingToolResults = []AgentEvent{
			{Type: EventTypeToolResult, TurnID: active.turnID, ToolCallID: "deferred"},
		}

		proc := &AgentProcess{}
		if proc.emitEventLocked(active, AgentEvent{Type: EventTypeDone, TurnID: active.turnID}) {
			t.Fatal("emitEventLocked(Done) = true, want false after the flush saturated the gate")
		}

		assertGateClosedWithSaturation(t, gate)
		assertDrainEndsWithSaturation(t, gate, "one", "two")
	})

	t.Run("Should let the prompt delivery admission failure close the gate before Done", func(t *testing.T) {
		t.Parallel()

		gate := NewIngestGate(2, 1<<20)
		active := &activePromptState{
			turnID:               "prompt-delivery",
			ingest:               gate,
			activity:             make(chan struct{}, 1),
			seenToolCalls:        map[string]toolCallProjection{},
			pendingToolResultIDs: map[string]struct{}{},
		}

		for _, id := range []string{"one", "two"} {
			if err := gate.Admit(AgentEvent{Type: EventTypeToolCall, ToolCallID: id}); err != nil {
				t.Fatalf("fill Admit(%s) error = %v", id, err)
			}
		}

		proc := &AgentProcess{activePrompt: active}

		if proc.emitPromptEvent(AgentEvent{Type: EventTypePromptDelivery, TurnID: active.turnID}) {
			t.Fatal("emitPromptEvent(PromptDelivery) = true, want false when admission saturates")
		}

		if proc.emitPromptEvent(AgentEvent{Type: EventTypeDone, TurnID: active.turnID}) {
			t.Fatal("emitPromptEvent(Done) = true, want false once the gate is closed")
		}

		assertGateClosedWithSaturation(t, gate)
		assertDrainEndsWithSaturation(t, gate, "one", "two")
	})

	t.Run("Should still reserve Done through the full path while the gate stays open", func(t *testing.T) {
		t.Parallel()

		gate := NewIngestGate(2, 1<<20)
		active := &activePromptState{
			turnID:               "open-full-ring",
			ingest:               gate,
			activity:             make(chan struct{}, 1),
			seenToolCalls:        map[string]toolCallProjection{},
			pendingToolResultIDs: map[string]struct{}{},
		}

		for _, id := range []string{"one", "two"} {
			if err := gate.Admit(AgentEvent{Type: EventTypeToolCall, ToolCallID: id}); err != nil {
				t.Fatalf("fill Admit(%s) error = %v", id, err)
			}
		}

		proc := &AgentProcess{}
		if !proc.emitEventLocked(active, AgentEvent{Type: EventTypeDone, TurnID: active.turnID}) {
			t.Fatal("emitEventLocked(Done) = false, want the reserved terminal to survive a full open ring")
		}

		if gate.closed {
			t.Fatal("gate closed after a successful reserved terminal")
		}

		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()

		for _, wantID := range []string{"one", "two"} {
			event, err := gate.Next(ctx)
			if err != nil {
				t.Fatalf("Next() for %s error = %v", wantID, err)
			}

			if event.ToolCallID != wantID {
				t.Fatalf("Next() ToolCallID = %q, want %q", event.ToolCallID, wantID)
			}
		}

		terminal, err := gate.Next(ctx)
		if err != nil {
			t.Fatalf("Next() terminal error = %v, want reserved Done", err)
		}

		if terminal.Type != EventTypeDone {
			t.Fatalf("terminal event Type = %q, want %q", terminal.Type, EventTypeDone)
		}
	})
}

func assertGateClosedWithSaturation(t *testing.T, gate *IngestGate) {
	t.Helper()

	gate.mu.Lock()
	closed, reason, terminal := gate.closed, gate.reason, gate.terminal
	gate.mu.Unlock()

	if !closed {
		t.Fatal("gate is open, want it closed by the failed admission")
	}

	if !errors.Is(reason, ErrIngestSaturated) {
		t.Fatalf("gate reason = %v, want ErrIngestSaturated", reason)
	}

	if terminal != nil {
		t.Fatal("a terminal event was reserved after the gate closed; the stored failure must win")
	}
}

func assertDrainEndsWithSaturation(t *testing.T, gate *IngestGate, wantIDs ...string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	for _, wantID := range wantIDs {
		event, err := gate.Next(ctx)
		if err != nil {
			t.Fatalf("Next() for admitted %s error = %v", wantID, err)
		}

		if event.ToolCallID != wantID {
			t.Fatalf("Next() ToolCallID = %q, want %q", event.ToolCallID, wantID)
		}
	}

	_, err := gate.Next(ctx)
	if !errors.Is(err, ErrIngestSaturated) {
		t.Fatalf("final Next() error = %v, want ErrIngestSaturated (stored failure wins, no Done)", err)
	}
}
