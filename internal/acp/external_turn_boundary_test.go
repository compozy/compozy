package acp

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// codexThreadIdleUpdate is the v1-visible codex-acp mapping of the app-server
// thread/status/changed notification: a session_info_update carrying the
// terminal thread status under _meta.codex.threadStatus. On ACP protocol v1
// codex-acp emits no terminal session/prompt-style stop event for the turn it
// starts itself after an async clarify answer (#2170).
func codexThreadIdleUpdate(t *testing.T, statusType string) []byte {
	t.Helper()
	return []byte(`{
		"sessionId":"sess-boundary",
		"update":{
			"sessionUpdate":"session_info_update",
			"_meta":{"codex":{"threadStatus":{"type":"` + statusType + `"}}}
		}
	}`)
}

// drainUntilDone reads the external-turn stream until a terminal Done event or
// the deadline. It returns the Done event and whether one was observed.
func drainExternalTurnUntilDone(t *testing.T, source <-chan AgentEvent, timeout time.Duration) (AgentEvent, bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return AgentEvent{}, false
		}
		select {
		case ev, ok := <-source:
			if !ok {
				return AgentEvent{}, false
			}
			if ev.Type == EventTypeDone {
				return ev, true
			}
		case <-time.After(remaining):
			return AgentEvent{}, false
		}
	}
}

// TestExternalTurnSynthesizesDoneOnCodexIdle is the #2170 terminal-boundary
// contract: after the adapter-started resume turn has produced activity and
// codex reports the root thread idle, the host-owned external turn must receive
// a synthetic Done so the session pump releases the run binding and clears the
// active turn. Before the boundary detector existed, the stream stayed open
// forever and the resumed turn never settled.
func TestExternalTurnSynthesizesDoneOnCodexIdle(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	source, finish, err := proc.BeginExternalTurn(ctx, "resume-turn-done", "run-resume-done", 3)
	if err != nil {
		t.Fatalf("BeginExternalTurn() error = %v", err)
	}
	defer finish()

	// The resumed turn is live: at least one event must be observed before an
	// idle status is accepted as terminal (guards against a stale idle from the
	// originating turn arriving around attachment).
	if !proc.emitPromptEvent(AgentEvent{
		Type: EventTypeAgentMessage, SessionID: "sess-boundary", TurnID: "resume-turn-done",
	}) {
		t.Fatal("emitPromptEvent() = false, want resumed turn activity routed")
	}

	if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "idle")); err != nil {
		t.Fatalf("handleSessionUpdate(idle) error = %v", err)
	}

	done, ok := drainExternalTurnUntilDone(t, source, 3*time.Second)
	if !ok {
		t.Fatal("timed out waiting for synthetic Done after codex thread idle")
	}
	if done.TurnID != "resume-turn-done" {
		t.Fatalf("synthetic Done TurnID = %q, want resume-turn-done", done.TurnID)
	}
	if done.PromptStopReason != PromptStopReasonEndTurn {
		t.Fatalf("synthetic Done stop reason = %q, want %q", done.PromptStopReason, PromptStopReasonEndTurn)
	}
}

func fastBoundaryConfig(now func() time.Time) externalBoundaryConfig {
	return externalBoundaryConfig{
		settle:   40 * time.Millisecond,
		fallback: 40 * time.Millisecond,
		tick:     5 * time.Millisecond,
		now:      now,
	}
}

func TestCodexThreadStatusType(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"idle", `{"sessionUpdate":"session_info_update","_meta":{"codex":{"threadStatus":{"type":"idle"}}}}`, "idle"},
		{"active", `{"_meta":{"codex":{"threadStatus":{"type":"active","activeFlags":[]}}}}`, "active"},
		{"other codex meta", `{"_meta":{"codex":{"title":"x"}}}`, ""},
		{"no meta", `{"sessionUpdate":"session_info_update"}`, ""},
		{"malformed", `{not-json`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := codexThreadStatusType(json.RawMessage(tc.raw)); got != tc.want {
				t.Fatalf("codexThreadStatusType() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExternalTurnBoundaryEvaluate(t *testing.T) {
	t.Parallel()
	base := time.Unix(1_700_000_000, 0)
	cfg := externalBoundaryConfig{
		settle:   time.Second,
		fallback: 60 * time.Second,
		tick:     time.Millisecond,
		now:      func() time.Time { return base },
	}
	idleRaw := json.RawMessage(`{"_meta":{"codex":{"threadStatus":{"type":"idle"}}}}`)

	newBoundary := func(tools map[string]toolCallProjection) *externalTurnBoundary {
		active := &activePromptState{seenToolCalls: tools}
		return newExternalTurnBoundary(nil, active, cfg)
	}

	t.Run("no idle and short quiet does not complete", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil)
		if b.evaluate(base.Add(time.Second)) {
			t.Fatal("evaluate() = true, want false before fallback window")
		}
	})

	t.Run("fallback quiet completes only after activity", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil)
		b.noteEvent(AgentEvent{Type: EventTypeAgentMessage}) // arm at base
		if !b.evaluate(base.Add(61 * time.Second)) {
			t.Fatal("evaluate() = false, want true after armed fallback window")
		}
	})

	t.Run("unarmed silent start is not killed early but self-heals at startup timeout", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil) // no activity at all: slow first token / cold start
		if b.evaluate(base.Add(61 * time.Second)) {
			t.Fatal("evaluate() = true at 61s for an unarmed turn, want false before startup timeout")
		}
		if !b.evaluate(base.Add(3 * time.Minute)) {
			t.Fatal("evaluate() = false past the unarmed startup timeout, want true to release the slot")
		}
	})

	t.Run("idle before activity is not armed", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil)
		b.signalIdle()
		b.noteEvent(AgentEvent{Type: EventTypeSystem, Raw: idleRaw}) // status event must not arm
		if b.evaluate(base.Add(5 * time.Second)) {
			t.Fatal("evaluate() = true for stale idle with no turn activity, want false")
		}
	})

	t.Run("active status arms and clears a stale idle", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil)
		b.signalIdle() // ignored while unarmed
		activeRaw := json.RawMessage(
			`{"_meta":{"codex":{"threadStatus":{"type":"active"}}}}`,
		)
		b.noteEvent(AgentEvent{Type: EventTypeSystem, Raw: activeRaw})
		if b.armed.Load() != true || b.idleSeen.Load() {
			t.Fatalf(
				"active status state armed=%v idle=%v, want armed=true idle=false",
				b.armed.Load(), b.idleSeen.Load(),
			)
		}
	})

	t.Run("idle armed before settle does not complete", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil)
		b.noteEvent(AgentEvent{Type: EventTypeAgentMessage})
		b.signalIdle()
		if b.evaluate(base.Add(500 * time.Millisecond)) {
			t.Fatal("evaluate() = true before settle window, want false")
		}
	})

	t.Run("idle armed after settle completes", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil)
		b.noteEvent(AgentEvent{Type: EventTypeAgentMessage})
		b.signalIdle()
		if !b.evaluate(base.Add(1500 * time.Millisecond)) {
			t.Fatal("evaluate() = false after settle window, want true")
		}
	})

	t.Run("idle completes despite a stale open tool projection", func(t *testing.T) {
		t.Parallel()
		// codex-acp v1 silently clears unmatched calls at turn/completed, so an
		// unpaired projection must not pin the idle boundary forever (#2170).
		tools := map[string]toolCallProjection{"tool-1": {hasResult: false}}
		b := newBoundary(tools)
		b.noteEvent(AgentEvent{Type: EventTypeAgentMessage})
		b.signalIdle()
		if !b.evaluate(base.Add(10 * time.Second)) {
			t.Fatal("evaluate() = false for authoritative idle with a stale tool, want true")
		}
	})

	t.Run("fallback is blocked by an open tool call", func(t *testing.T) {
		t.Parallel()
		tools := map[string]toolCallProjection{"tool-1": {hasResult: false}}
		b := newBoundary(tools)
		b.noteEvent(AgentEvent{Type: EventTypeAgentMessage})
		if b.evaluate(base.Add(10 * time.Minute)) {
			t.Fatal("evaluate() = true with an outstanding tool call and no idle, want false")
		}
	})
}

// TestExternalTurnBoundaryRenewsQuietWindow verifies new activity pushes the
// quiet deadline forward.
func TestExternalTurnBoundaryRenewsQuietWindow(t *testing.T) {
	t.Parallel()
	base := time.Unix(1_700_000_000, 0)
	clock := base
	cfg := externalBoundaryConfig{
		settle:   time.Second,
		fallback: 60 * time.Second,
		tick:     time.Millisecond,
		now:      func() time.Time { return clock },
	}
	b := newExternalTurnBoundary(nil, &activePromptState{}, cfg)
	b.noteEvent(AgentEvent{Type: EventTypeAgentMessage}) // at base
	clock = base.Add(59 * time.Second)
	b.noteEvent(AgentEvent{Type: EventTypeAgentMessage}) // renew at +59s
	clock = base.Add(60 * time.Second)
	if b.evaluate(clock) {
		t.Fatal("evaluate() = true one second after renewed activity, want false")
	}
	clock = base.Add(121 * time.Second)
	if !b.evaluate(clock) {
		t.Fatal("evaluate() = false after the fallback window from the last activity, want true")
	}
}

// TestExternalTurnBoundaryIdleCompletesWithStaleToolProjection locks the M3
// fix: an authoritative idle settles even if a tool projection was never
// paired, because codex-acp v1 silently clears unmatched calls at turn end.
func TestExternalTurnBoundaryIdleCompletesWithStaleToolProjection(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	source, finish, err := proc.beginExternalTurn(
		ctx, "resume-tool", "run-tool", 1, fastBoundaryConfig(time.Now),
	)
	if err != nil {
		t.Fatalf("beginExternalTurn() error = %v", err)
	}
	defer finish()

	if !proc.emitPromptEvent(AgentEvent{Type: EventTypeAgentMessage, TurnID: "resume-tool"}) {
		t.Fatal("arm event not routed")
	}
	if !proc.emitPromptEvent(AgentEvent{Type: EventTypeToolCall, ToolCallID: "tool-open", TurnID: "resume-tool"}) {
		t.Fatal("open tool call not routed")
	}
	if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "idle")); err != nil {
		t.Fatalf("handleSessionUpdate(idle) error = %v", err)
	}

	done, ok := drainExternalTurnUntilDone(t, source, 2*time.Second)
	if !ok {
		t.Fatal("timed out waiting for idle Done despite unpaired tool projection")
	}
	if done.PromptStopReason != PromptStopReasonEndTurn {
		t.Fatalf("stop reason = %q, want end_turn", done.PromptStopReason)
	}
}

// TestExternalTurnBoundaryFallbackWaitsForToolPairing proves the no-idle
// fallback still respects an open tool call: it must not settle until the
// result pairs the projection and the quiet window elapses.
func TestExternalTurnBoundaryFallbackWaitsForToolPairing(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	cfg := externalBoundaryConfig{
		settle:   40 * time.Millisecond,
		fallback: 80 * time.Millisecond,
		tick:     5 * time.Millisecond,
		now:      time.Now,
	}
	source, finish, err := proc.beginExternalTurn(ctx, "resume-fb-tool", "run-fb-tool", 1, cfg)
	if err != nil {
		t.Fatalf("beginExternalTurn() error = %v", err)
	}
	defer finish()

	if !proc.emitPromptEvent(AgentEvent{Type: EventTypeAgentMessage, TurnID: "resume-fb-tool"}) {
		t.Fatal("arm event not routed")
	}
	if !proc.emitPromptEvent(AgentEvent{Type: EventTypeToolCall, ToolCallID: "tool-fb", TurnID: "resume-fb-tool"}) {
		t.Fatal("open tool call not routed")
	}
	// Well past the fallback window, the open tool must still block Done.
	if done, ok := drainExternalTurnUntilDone(t, source, 250*time.Millisecond); ok {
		t.Fatalf("Done %+v arrived while fallback tool was unanswered", done)
	}

	if !proc.emitPromptEvent(AgentEvent{Type: EventTypeToolResult, ToolCallID: "tool-fb", TurnID: "resume-fb-tool"}) {
		t.Fatal("tool result not routed")
	}
	if done, ok := drainExternalTurnUntilDone(t, source, 2*time.Second); !ok {
		t.Fatal("timed out waiting for fallback Done after tool paired")
	} else if done.PromptStopReason != PromptStopReasonEndTurn {
		t.Fatalf("stop reason = %q, want end_turn", done.PromptStopReason)
	}
}

// TestExternalTurnBoundaryStaleIdleDoesNotCloseEmptyResume ensures an idle
// report emitted before any real resumed-turn event cannot terminate the sink.
func TestExternalTurnBoundaryStaleIdleDoesNotCloseEmptyResume(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	source, finish, err := proc.beginExternalTurn(
		ctx,
		"resume-stale",
		"run-stale",
		1,
		externalBoundaryConfig{
			settle:   40 * time.Millisecond,
			fallback: time.Hour,
			tick:     5 * time.Millisecond,
			now:      time.Now,
		},
	)
	if err != nil {
		t.Fatalf("beginExternalTurn() error = %v", err)
	}
	defer finish()

	if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "idle")); err != nil {
		t.Fatalf("handleSessionUpdate(idle) error = %v", err)
	}
	if done, ok := drainExternalTurnUntilDone(t, source, 200*time.Millisecond); ok {
		t.Fatalf("stale idle synthesized premature Done %+v", done)
	}
}

// TestExternalTurnBoundaryFallbackQuietCompletesWithoutIdle covers adapters
// that never emit the codex threadStatus idle report.
func TestExternalTurnBoundaryFallbackQuietCompletesWithoutIdle(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	source, finish, err := proc.beginExternalTurn(
		ctx, "resume-fallback", "run-fallback", 1, fastBoundaryConfig(time.Now),
	)
	if err != nil {
		t.Fatalf("beginExternalTurn() error = %v", err)
	}
	defer finish()

	if !proc.emitPromptEvent(AgentEvent{Type: EventTypeAgentMessage, TurnID: "resume-fallback"}) {
		t.Fatal("event not routed")
	}
	done, ok := drainExternalTurnUntilDone(t, source, 2*time.Second)
	if !ok {
		t.Fatal("timed out waiting for fallback Done after quiet window")
	}
	if done.TurnID != "resume-fallback" {
		t.Fatalf("Done TurnID = %q, want resume-fallback", done.TurnID)
	}
}
