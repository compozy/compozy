package acp

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"
)

func assertErrorContains(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %q, want containing %q", err.Error(), want)
	}
}

// TestAgentProcessBeginExternalTurnRoutesEvents covers the #2170 seam: after an
// async Codex clarify answer, codex-acp starts a new turn on the bound session
// itself (internal steering) without a Compozy session/prompt. The host must
// still publish an active prompt sink so the resumed turn's session/update
// events are routed instead of being dropped by emitPromptEvent.
func TestAgentProcessBeginExternalTurnRoutesEvents(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	source, finish, err := proc.BeginExternalTurn(ctx, "resume-turn-1", "run-resume-1", 7)
	if err != nil {
		t.Fatalf("BeginExternalTurn() error = %v", err)
	}
	finishOnce := finish
	defer finishOnce()

	active := proc.currentPrompt()
	if active == nil {
		t.Fatal("active prompt state not published for external turn")
	}
	if active.turnID != "resume-turn-1" || active.runID != "run-resume-1" || active.generation != 7 {
		t.Fatalf("active identity = %q/%q/%d, want resume-turn-1/run-resume-1/7",
			active.turnID, active.runID, active.generation)
	}

	// The resumed turn's first event must reach the returned stream. Before
	// this seam existed, emitPromptEvent returned false with no active Prompt.
	if !proc.emitPromptEvent(AgentEvent{
		Type:      EventTypeAgentMessage,
		SessionID: "sess-direct",
		TurnID:    "resume-turn-1",
	}) {
		t.Fatal("emitPromptEvent() = false, want the external resume turn to receive events")
	}
	select {
	case ev, ok := <-source:
		if !ok {
			t.Fatal("source channel closed before the routed event was read")
		}
		if ev.Type != EventTypeAgentMessage || ev.TurnID != "resume-turn-1" {
			t.Fatalf("routed event = %+v, want agent_message on resume-turn-1", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the routed resume event")
	}

	// Only one turn sink may be active on a process at a time.
	if _, _, err := proc.BeginExternalTurn(ctx, "other-turn", "run-other", 1); err == nil {
		t.Fatal("second BeginExternalTurn() error = nil, want already-in-progress rejection")
	} else {
		assertErrorContains(t, err, "prompt already in progress")
	}

	finishOnce()
	select {
	case _, ok := <-source:
		if ok {
			t.Fatal("source channel still open after finish")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("source channel was not closed after finish")
	}
	if proc.currentPrompt() != nil {
		t.Fatal("active prompt still published after finish")
	}

	// finish must be idempotent.
	finishOnce()
}

// TestAgentProcessBeginExternalTurnRejectsIncompleteIdentity ensures the
// external-turn sink carries a real run identity so the hosted MCP run gate
// can bind it (the same invariant beginPromptForRun enforces).
func TestAgentProcessBeginExternalTurnRejectsIncompleteIdentity(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)

	if _, _, err := proc.BeginExternalTurn(t.Context(), "turn", "", 1); err == nil {
		t.Fatal("BeginExternalTurn() with empty runID error = nil, want identity error")
	} else {
		assertErrorContains(t, err, "prompt run identity is incomplete")
	}
	if _, _, err := proc.BeginExternalTurn(t.Context(), "turn", "run", 0); err == nil {
		t.Fatal("BeginExternalTurn() with generation 0 error = nil, want identity error")
	} else {
		assertErrorContains(t, err, "prompt run identity is incomplete")
	}
	if proc.currentPrompt() != nil {
		t.Fatal("no active sink should be published after rejected begin")
	}
}

// TestForwardIngestReleasesWhenAbandonedWithFullChannel reproduces the
// Heavy-lift finding: with a one-slot event buffer and no consumer, the
// forwarder blocks on send once the buffer is full. endPrompt closes the gate
// and detached; the forwarder must exit and close the returned channel instead
// of leaking (#2220).
func TestForwardIngestReleasesWhenAbandonedWithFullChannel(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)
	active, err := proc.beginPromptForRun(
		t.Context(), "turn-abandon", "run-abandon", 1, trace.SpanContext{}, 1, func() {},
	)
	if err != nil {
		t.Fatalf("beginPromptForRun() error = %v", err)
	}

	// Non-text events are not coalesced by the ingest gate, so the forwarder
	// really has a second event to block on once the one-slot buffer is full.
	for i := range 5 {
		if !proc.emitPromptEvent(AgentEvent{
			Type: EventTypePlan, TurnID: "turn-abandon", ToolCallID: "plan-" + string(rune('a'+i)),
		}) {
			t.Fatal("emitPromptEvent() = false while admitting backlog")
		}
	}

	// Wait until the one-slot buffer is full, meaning the forwarder is blocked
	// trying to send the next event.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(active.events) < 1 {
		time.Sleep(5 * time.Millisecond)
	}
	if len(active.events) != 1 {
		t.Fatalf("event buffer len = %d, want 1 full slot", len(active.events))
	}

	proc.endPrompt(active)

	// No consumer drains the channel: the forwarder must still exit via the
	// detached release and close forwardDone rather than leak.
	select {
	case <-active.forwardDone:
	case <-time.After(2 * time.Second):
		t.Fatal("forwarder did not release the abandoned full channel after endPrompt")
	}
}
