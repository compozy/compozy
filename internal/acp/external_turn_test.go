package acp

import (
	"context"
	"errors"
	"strings"
	"sync"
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

	t.Run("Should_route_resumed_turn_events_to_the_external_sink", func(t *testing.T) {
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
	})
}

// TestAgentProcessBeginExternalTurnRejectsCanceledContext ensures a context
// already canceled before the call does not publish a sink that immediately
// detaches and returns an empty closed stream (#2220 review).
func TestAgentProcessBeginExternalTurnRejectsCanceledContext(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	source, finish, err := proc.BeginExternalTurn(ctx, "turn-canceled", "run-canceled", 1)
	if err == nil {
		if finish != nil {
			finish()
		}
		t.Fatalf("BeginExternalTurn() error = nil, source=%v; want a context-canceled error", source != nil)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("BeginExternalTurn() error = %v, want context.Canceled", err)
	}
	if source != nil {
		t.Fatalf("source = %v, want nil on canceled context", source)
	}
	if proc.currentPrompt() != nil {
		t.Fatal("a canceled-context begin must not publish an active sink")
	}
}

// TestActivePromptStateFlagsFinishingSinkTerminal locks the Greptile P1 on
// #2220: runPrompt keeps the sink published and admitting after the
// session/prompt RPC returns while it drains steers, waits for quiescence, and
// emits the synthetic Done. Driver.Steer already treats that finishing window
// as "turn no longer steerable"; the async-resume probe must classify the same
// sink as terminal so an answer attaches a fresh external turn instead of
// joining a sink that is about to detach and drop the continuation.
func TestActivePromptStateFlagsFinishingSinkTerminal(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)
	active, err := proc.beginPromptState(
		t.Context(), "turn-finishing", "run-finishing", 1, trace.SpanContext{},
		defaultPromptBufSize, func() {},
	)
	if err != nil {
		t.Fatalf("beginPromptState() error = %v", err)
	}
	t.Cleanup(func() {
		proc.endPrompt(active)
		<-active.forwardDone
	})

	if id, terminal := proc.ActivePromptState(); id != "turn-finishing" || terminal {
		t.Fatalf("fresh sink state = (%q, %v), want (turn-finishing, false)", id, terminal)
	}

	// Mirror runPrompt's post-RPC marker (client_prompt.go).
	active.steerMu.Lock()
	active.finishing.Store(true)
	active.steerMu.Unlock()

	if id, terminal := proc.ActivePromptState(); id != "turn-finishing" || !terminal {
		t.Fatalf("finishing sink state = (%q, %v), want (turn-finishing, true)", id, terminal)
	}
}

// TestAgentProcessBeginExternalTurnRejectsIncompleteIdentity ensures the
// external-turn sink carries a real run identity so the hosted MCP run gate
// can bind it (the same invariant beginPromptForRun enforces).
func TestAgentProcessBeginExternalTurnRejectsIncompleteIdentity(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		turnID     string
		runID      string
		generation int64
	}{
		{name: "Should_reject_an_empty_run_id", turnID: "turn", runID: "", generation: 1},
		{name: "Should_reject_a_zero_generation", turnID: "turn", runID: "run", generation: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			proc := newElicitationTestProcess(t)
			if _, _, err := proc.BeginExternalTurn(t.Context(), tc.turnID, tc.runID, tc.generation); err == nil {
				t.Fatalf("BeginExternalTurn(%q, %q, %d) error = nil, want identity error",
					tc.turnID, tc.runID, tc.generation)
			} else {
				assertErrorContains(t, err, "prompt run identity is incomplete")
			}
			if proc.currentPrompt() != nil {
				t.Fatal("no active sink should be published after rejected begin")
			}
		})
	}
}

// TestExternalTurnCancelClosesProducerForDrain reproduces the cancel-during
// setup hang: canceling the external-turn context must close the ingest gate
// (drain-preserving) so the forwarder flushes accepted events and closes the
// source. A persistence pump that survives execution cancellation can then
// drain and finish instead of waiting on an open channel forever (#2220).
func TestExternalTurnCancelClosesProducerForDrain(t *testing.T) {
	t.Parallel()

	t.Run("Should_close_the_producer_for_drain_when_canceled", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		ctx, cancel := context.WithCancel(t.Context())
		// Freeze the boundary clock and stretch the fallback so the autonomous
		// quiet completion cannot close the source before cancellation. Without
		// this, a 40ms fallback racing the emit/cancel could close the stream and
		// the test would pass even if cancellation never closed the producer.
		base := time.Unix(1_700_000_000, 0)
		clock := base
		cfg := externalBoundaryConfig{
			settle:   40 * time.Millisecond,
			fallback: time.Hour,
			startup:  time.Minute,
			tick:     5 * time.Millisecond,
			now:      func() time.Time { return clock },
		}
		source, finish, err := proc.beginExternalTurn(
			ctx, "turn-cancel", "run-cancel", 1, cfg,
		)
		if err != nil {
			cancel()
			t.Fatalf("beginExternalTurn() error = %v", err)
		}
		defer finish()

		if !proc.emitPromptEvent(AgentEvent{
			Type: EventTypePlan, TurnID: "turn-cancel", ToolCallID: "plan-cancel",
		}) {
			t.Fatal("emitPromptEvent(plan) = false")
		}

		cancel()

		// The source must eventually close after the buffered event is delivered.
		deadline := time.Now().Add(2 * time.Second)
		gotEvent := false
		for time.Now().Before(deadline) {
			select {
			case ev, ok := <-source:
				if !ok {
					if !gotEvent {
						t.Fatal("source closed before the buffered event was drained")
					}
					return
				}
				if ev.Type == EventTypeDone {
					t.Fatal("boundary emitted a terminal Done on cancellation; this test must close " +
						"via the canceled producer gate, not autonomous completion")
				}
				if ev.Type == EventTypePlan {
					gotEvent = true
				}
			case <-time.After(20 * time.Millisecond):
			}
		}
		t.Fatal("source did not close after cancellation; persistence pump would hang")
	})
}

// TestForwardIngestReleasesWhenAbandonedWithFullChannel reproduces the
// Heavy-lift finding: with a one-slot event buffer and no consumer, the
// forwarder blocks on send once the buffer is full. endPrompt closes the gate
// and detached; the forwarder must exit and close the returned channel instead
// of leaking (#2220).
func TestForwardIngestReleasesWhenAbandonedWithFullChannel(t *testing.T) {
	t.Parallel()

	t.Run("Should_release_the_forwarder_when_abandoned_with_a_full_channel", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		active, err := proc.beginPromptForRun(
			t.Context(), "turn-abandon", "run-abandon", 1, trace.SpanContext{}, 1, func() {},
		)
		if err != nil {
			t.Fatalf("beginPromptForRun() error = %v", err)
		}
		// Own the forwarder from the moment the sink exists so an early assertion
		// failure still releases and joins it instead of leaking a blocked goroutine.
		t.Cleanup(func() {
			// Close the ingest gate too: on an early failure before the body's
			// endPrompt, a forwarder parked in ingest.Next is only released by the
			// gate close, not by closing abandoned (which frees the send path).
			proc.endPrompt(active)
			active.abandonForwarder()
			select {
			case <-active.forwardDone:
			case <-time.After(2 * time.Second):
				t.Error("forwarder did not exit during cleanup after abandon")
			}
		})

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

		// endPrompt's detached signal alone must not release the forwarder: the
		// terminal path uses it while a pump may still drain. True consumer
		// abandonment is signaled by the finish handle (abandonForwarder).
		proc.endPrompt(active)
		select {
		case <-active.forwardDone:
			t.Fatal("forwarder exited on detached before the consumer was abandoned")
		case <-time.After(100 * time.Millisecond):
		}
		active.abandonForwarder()

		// No consumer drains the channel: the forwarder must exit via the
		// abandonment release and close forwardDone rather than leak.
		select {
		case <-active.forwardDone:
		case <-time.After(2 * time.Second):
			t.Fatal("forwarder did not release the abandoned full channel after abandonForwarder")
		}
	})
}

// TestForwardIngestDrainsTerminalAfterDetachWithSlowConsumer is the paired
// counter-case to TestForwardIngestReleasesWhenAbandonedWithFullChannel. A live
// but slow pump must still receive the synthesized terminal event after the
// boundary's terminal endPrompt closes detached. detached marks ownership
// release; it must not be treated as consumer abandonment while the pump is
// still draining, or backpressure can drop the trailing Done and turn a
// successful turn into a false transport failure (#2220 review).
func TestForwardIngestDrainsTerminalAfterDetachWithSlowConsumer(t *testing.T) {
	t.Parallel()

	t.Run("Should_drain_the_terminal_event_after_detach_with_a_slow_consumer", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		active, err := proc.beginPromptForRun(
			t.Context(), "turn-drain", "run-drain", 1, trace.SpanContext{}, 1, func() {},
		)
		if err != nil {
			t.Fatalf("beginPromptForRun() error = %v", err)
		}

		got := make(chan AgentEvent, 64)
		readFirst := make(chan struct{})
		resume := make(chan struct{})
		var closeResume sync.Once
		releaseReader := func() { closeResume.Do(func() { close(resume) }) }
		readerDone := make(chan struct{})
		readerStarted := false

		// Register cleanup immediately after the sink exists, BEFORE the admission
		// assertions below can t.Fatal: an emit failure must still release and join
		// the forwarder. The reader is joined only if the goroutine was launched.
		t.Cleanup(func() {
			releaseReader()
			active.abandonForwarder()
			proc.endPrompt(active)
			if readerStarted {
				select {
				case <-readerDone:
				case <-time.After(2 * time.Second):
					t.Error("slow-consumer reader did not exit within 2s of cleanup")
				}
			}
			select {
			case <-active.forwardDone:
			case <-time.After(2 * time.Second):
				t.Error("ingest forwarder did not exit within 2s of cleanup")
			}
		})

		// Non-coalescing plan events plus the terminal Done, all admitted ahead of
		// the slow consumer.
		for i := range 6 {
			if !proc.emitPromptEvent(AgentEvent{
				Type: EventTypePlan, TurnID: "turn-drain", ToolCallID: "plan-" + string(rune('a'+i)),
			}) {
				t.Fatalf("emitPromptEvent(plan %d) = false", i)
			}
		}
		if !proc.emitPromptEvent(AgentEvent{
			Type: EventTypeDone, TurnID: "turn-drain",
			StopReason:       string(PromptStopReasonEndTurn),
			PromptStopReason: PromptStopReasonEndTurn,
		}) {
			t.Fatal("emitPromptEvent(Done) = false")
		}

		readerStarted = true
		go func() {
			defer close(readerDone)
			first, ok := <-active.events
			if !ok {
				return
			}
			got <- first
			close(readFirst)
			select {
			case <-resume:
			case <-t.Context().Done():
				return
			}
			for {
				select {
				case ev, ok := <-active.events:
					if !ok {
						return
					}
					got <- ev
				case <-t.Context().Done():
					return
				}
			}
		}()

		select {
		case <-readFirst:
		case <-time.After(2 * time.Second):
			t.Fatal("slow consumer did not read the first event")
		}

		// Wait for the one-slot buffer to refill and the forwarder to park on the
		// next blocked send, then let it settle in the select.
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && len(active.events) < 1 {
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)

		// Mirror boundary.complete(): Done is already admitted, then endPrompt
		// closes detached and the ingest gate while the pump is still alive.
		proc.endPrompt(active)
		releaseReader()

		sawDone := false
		deadline = time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && !sawDone {
			select {
			case ev := <-got:
				if ev.Type == EventTypeDone {
					sawDone = true
				}
			case <-time.After(50 * time.Millisecond):
			}
		}
		if !sawDone {
			t.Fatal("terminal Done was dropped after detached teardown with a live slow consumer")
		}
	})
}
