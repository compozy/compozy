package acp

import (
	"context"
	"errors"
	"io"
	"testing"
)

func TestIngestGateTerminalReservation(t *testing.T) {
	t.Parallel()

	t.Run("Should deliver reserved terminal after ring events when saturated", func(t *testing.T) {
		t.Parallel()
		gate := NewIngestGate(2, 1<<20)

		if err := gate.Admit(AgentEvent{Type: EventTypeToolCall, ToolCallID: "one"}); err != nil {
			t.Fatalf("Admit(one) error = %v", err)
		}
		if err := gate.Admit(AgentEvent{Type: EventTypeToolCall, ToolCallID: "two"}); err != nil {
			t.Fatalf("Admit(two) error = %v", err)
		}
		if err := gate.Admit(
			AgentEvent{Type: EventTypeToolCall, ToolCallID: "three"},
		); !errors.Is(
			err,
			ErrIngestSaturated,
		) {
			t.Fatalf("overflow Admit error = %v, want ErrIngestSaturated", err)
		}

		done := AgentEvent{Type: EventTypeDone, TurnID: "turn-terminal"}
		if err := gate.AdmitTerminal(done); err != nil {
			t.Fatalf("AdmitTerminal(done) error = %v, want nil", err)
		}
		gate.Close(nil)

		ctx := context.Background()
		for _, want := range []string{"one", "two"} {
			event, err := gate.Next(ctx)
			if err != nil {
				t.Fatalf("Next() error = %v", err)
			}
			if event.ToolCallID != want {
				t.Fatalf("event ToolCallID = %q, want %q", event.ToolCallID, want)
			}
		}
		terminal, err := gate.Next(ctx)
		if err != nil {
			t.Fatalf("terminal Next() error = %v", err)
		}
		if terminal.Type != EventTypeDone || terminal.TurnID != "turn-terminal" {
			t.Fatalf("terminal event = %#v, want Done for turn-terminal", terminal)
		}
		if _, err := gate.Next(ctx); !errors.Is(err, io.EOF) {
			t.Fatalf("Next() after terminal error = %v, want io.EOF", err)
		}
	})

	t.Run("Should reject terminal admission after the gate is closed", func(t *testing.T) {
		t.Parallel()
		gate := NewIngestGate(1, 1<<20)
		gate.Close(ErrIngestSaturated)
		if err := gate.AdmitTerminal(AgentEvent{Type: EventTypeDone}); !errors.Is(err, ErrIngestClosed) {
			t.Fatalf("AdmitTerminal after Close error = %v, want ErrIngestClosed", err)
		}
	})
}

func TestPromptTerminalEventSurvivesSaturatedGate(t *testing.T) {
	t.Parallel()

	t.Run("Should pump the intended Done instead of a transport failure", func(t *testing.T) {
		t.Parallel()
		active := &activePromptState{
			turnID: "turn-saturated-terminal",
			ingest: NewIngestGate(2, 4096),
			events: make(chan AgentEvent),
		}
		for _, id := range []string{"first", "second"} {
			if !active.sendEventLocked(AgentEvent{Type: EventTypeToolCall, ToolCallID: id}) {
				t.Fatalf("sendEventLocked(%s) rejected", id)
			}
		}
		// The ring is full; a normal admission would saturate and fail the gate.
		if !active.sendEventLocked(AgentEvent{Type: EventTypeDone, TurnID: active.turnID}) {
			t.Fatal("terminal Done rejected by a saturated gate")
		}
		active.ingest.Close(nil)

		proc := &AgentProcess{SessionID: "session"}
		go proc.forwardIngestEvents(context.WithoutCancel(t.Context()), active)

		for _, id := range []string{"first", "second"} {
			event := <-active.events
			if event.ToolCallID != id {
				t.Fatalf("pumped event ToolCallID = %q, want %q", event.ToolCallID, id)
			}
		}
		terminal := <-active.events
		if terminal.Type != EventTypeDone || terminal.TurnID != active.turnID {
			t.Fatalf("pumped terminal = %#v, want Done for %s", terminal, active.turnID)
		}
		if _, ok := <-active.events; ok {
			t.Fatal("pump stayed open after the terminal Done")
		}
	})
}
