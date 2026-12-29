package acp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"go.opentelemetry.io/otel/trace"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/store"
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
		t.Run("Should "+tc.name, func(t *testing.T) {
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
		b := newExternalTurnBoundary(nil, active, cfg)
		b.startStartupClock()
		return b
	}

	t.Run("Should not complete without activity within the short quiet window", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil)
		if b.evaluate(base.Add(time.Second)) {
			t.Fatal("evaluate() = true, want false before fallback window")
		}
	})

	t.Run("Should complete on the fallback quiet window only after activity", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil)
		b.noteEvent(AgentEvent{Type: EventTypeAgentMessage}) // arm at base
		if !b.evaluate(base.Add(61 * time.Second)) {
			t.Fatal("evaluate() = false, want true after armed fallback window")
		}
	})

	t.Run("Should not kill an unarmed silent start early but self-heal at startup timeout", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil) // no activity at all: slow first token / cold start
		if b.evaluate(base.Add(61 * time.Second)) {
			t.Fatal("evaluate() = true at 61s for an unarmed turn, want false before startup timeout")
		}
		if !b.evaluate(base.Add(3 * time.Minute)) {
			t.Fatal("evaluate() = false past the unarmed startup timeout, want true to release the slot")
		}
	})

	t.Run("Should not arm on idle reported before activity", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil)
		b.signalIdle()
		b.noteEvent(AgentEvent{Type: EventTypeSystem, Raw: idleRaw}) // status event must not arm
		if b.evaluate(base.Add(5 * time.Second)) {
			t.Fatal("evaluate() = true for stale idle with no turn activity, want false")
		}
	})

	t.Run("Should arm on active status and clear a stale idle", func(t *testing.T) {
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

	t.Run("Should not complete when idle is armed before settle", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil)
		b.noteEvent(AgentEvent{Type: EventTypeAgentMessage})
		b.signalIdle()
		if b.evaluate(base.Add(500 * time.Millisecond)) {
			t.Fatal("evaluate() = true before settle window, want false")
		}
	})

	t.Run("Should complete when idle is armed after settle", func(t *testing.T) {
		t.Parallel()
		b := newBoundary(nil)
		b.noteEvent(AgentEvent{Type: EventTypeAgentMessage})
		b.signalIdle()
		if !b.evaluate(base.Add(1500 * time.Millisecond)) {
			t.Fatal("evaluate() = false after settle window, want true")
		}
	})

	t.Run("Should complete on idle despite a stale open tool projection", func(t *testing.T) {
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

	t.Run("Should block fallback while a tool call is open", func(t *testing.T) {
		t.Parallel()
		tools := map[string]toolCallProjection{"tool-1": {hasResult: false}}
		b := newBoundary(tools)
		b.noteEvent(AgentEvent{Type: EventTypeAgentMessage})
		if b.evaluate(base.Add(10 * time.Minute)) {
			t.Fatal("evaluate() = true with an outstanding tool call and no idle, want false")
		}
	})
}

// TestExternalTurnIdleRestartsSettleClock guards the Major race where an idle
// report arriving after a long quiet gap set idleSeen without renewing the
// activity timestamp, so the next tick could emit Done before the settle window
// protected trailing results. The idle arrival itself must start the clock.
func TestExternalTurnIdleRestartsSettleClock(t *testing.T) {
	t.Parallel()

	base := time.Unix(1_700_000_000, 0)
	clock := base
	cfg := externalBoundaryConfig{
		settle:   time.Second,
		fallback: time.Minute,
		tick:     time.Millisecond,
		now:      func() time.Time { return clock },
	}
	active := &activePromptState{}
	b := newExternalTurnBoundary(nil, active, cfg)

	// Arm with real progress at base, then let a long gap pass with no events.
	b.noteEvent(AgentEvent{Type: EventTypeAgentMessage})
	clock = base.Add(5 * time.Second)

	// Idle arrives at the late time. Under the old code the settle check still
	// measured from base and completed immediately at this same timestamp.
	b.signalIdle()
	if b.evaluate(clock) {
		t.Fatal("evaluate() = true immediately after idle, want false (settle must restart at idle)")
	}
	if b.evaluate(clock.Add(900 * time.Millisecond)) {
		t.Fatal("evaluate() = true before the full settle window after idle, want false")
	}
	clock = clock.Add(1100 * time.Millisecond)
	if !b.evaluate(clock) {
		t.Fatal("evaluate() = false after the settle window following idle, want true")
	}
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
	// Prove the owning pairing invariant before idle: exactly one projection is
	// still open, so the later completion is driven by authoritative idle rather
	// than an accidentally paired call.
	if active := proc.currentPrompt(); active == nil {
		t.Fatal("active prompt missing before idle")
	} else if open := active.openToolCallCount(); open != 1 {
		t.Fatalf("open tool projections before idle = %d, want 1", open)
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

	// Make the open tool call the FIRST progress event: its admission both arms
	// the boundary and creates the open-tool projection in one critical section,
	// so under -race preemption the short fallback cannot settle in the gap
	// between a separate arming message and the tool projection (#2220 review).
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

	// The negative drain above also returns false if the stream was closed.
	// Prove the sink survived: real progress arms the turn and a fresh idle then
	// settles a Done on the SAME source (#2220 review).
	if !proc.emitPromptEvent(AgentEvent{
		Type: EventTypeAgentMessage, SessionID: proc.SessionID, TurnID: "resume-stale",
	}) {
		t.Fatal("progress event after stale idle not routed")
	}
	if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "idle")); err != nil {
		t.Fatalf("handleSessionUpdate(fresh idle) error = %v", err)
	}
	done, ok := drainExternalTurnUntilDone(t, source, 2*time.Second)
	if !ok {
		t.Fatal("sink closed or no Done after valid progress + fresh idle")
	}
	if done.TurnID != "resume-stale" || done.Type != EventTypeDone {
		t.Fatalf("terminal event = %+v, want Done for resume-stale", done)
	}
}

// TestExternalTurnInvalidSessionInfoDoesNotRecordIdle locks the review fix:
// a session_info_update carrying valid codex idle metadata but an invalid
// typed field (numeric title) is rejected by decoding, so the boundary must not
// record idle and settle the active turn (#2220 review).
func TestExternalTurnInvalidSessionInfoDoesNotRecordIdle(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	_, finish, err := proc.beginExternalTurn(
		ctx, "resume-bad-title", "run-bad-title", 1,
		externalBoundaryConfig{
			settle:   time.Hour,
			fallback: time.Hour,
			tick:     5 * time.Millisecond,
			now:      time.Now,
		},
	)
	if err != nil {
		t.Fatalf("beginExternalTurn() error = %v", err)
	}
	defer finish()

	boundary := proc.currentPrompt().externalBoundary.Load()
	boundary.noteEvent(AgentEvent{Type: EventTypeAgentMessage}) // arm so a valid idle would stick

	updateRaw := []byte(`{
		"sessionUpdate":"session_info_update",
		"title":123,
		"_meta":{"codex":{"threadStatus":{"type":"idle"}}}
	}`)
	// Schema 1.39.1 defaults malformed title patches to absent. The harness
	// requires a string or null before it can act on sibling idle metadata.
	var info sessionInfoFields
	if err := json.Unmarshal(updateRaw, &info); err == nil {
		t.Fatal("expected the session info decoder to reject a numeric title")
	} else if typeErr, matched := errors.AsType[*json.UnmarshalTypeError](err); !matched {
		t.Fatalf("typed decode error = %T %v, want *json.UnmarshalTypeError", err, err)
	} else if !strings.Contains(strings.ToLower(typeErr.Field), "title") {
		t.Fatalf("UnmarshalTypeError field = %q, want a title field", typeErr.Field)
	}

	raw := []byte(`{
		"sessionId":"sess-boundary",
		"update":` + string(updateRaw) + `
	}`)
	if err := proc.handleSessionUpdate(raw); err == nil {
		t.Fatal("numeric title update expected the handler decode to reject it, got nil")
	} else if !strings.Contains(err.Error(), "acp: decode session notification:") {
		t.Fatalf("handler error = %v, want the typed notification decode stage", err)
	} else if field, ok := errors.AsType[*json.UnmarshalTypeError](err); !ok || !strings.Contains(strings.ToLower(field.Field), "title") {
		t.Fatalf("handler lost the invalid title error: %v", err)
	}
	if boundary.idleSeen.Load() {
		t.Fatal("boundary recorded idle for an update the typed decode rejected")
	}
}

// newManualBoundary builds a fully wired process sink and boundary without
// starting the autonomous run loop, so a commit race can be driven step by step.
func newManualBoundary(
	t *testing.T,
	turnID string,
	generation int64,
	cfg externalBoundaryConfig,
) (*AgentProcess, *activePromptState, *externalTurnBoundary, <-chan AgentEvent) {
	t.Helper()

	proc := newElicitationTestProcess(t)
	active, err := proc.beginPromptForRun(
		t.Context(), turnID, "run-"+turnID, generation, trace.SpanContext{},
		externalTurnEventBuffer, func() {},
	)
	if err != nil {
		t.Fatalf("beginPromptForRun() error = %v", err)
	}
	t.Cleanup(func() { proc.endPrompt(active) })

	boundary := newExternalTurnBoundary(proc, active, cfg)
	active.externalBoundary.Store(boundary)
	boundary.startStartupClock()

	return proc, active, boundary, active.events
}

// TestExternalTurnCompleteRechecksActivityAtCommit reproduces the evaluate→
// complete race: a progress event admitted in the gap after evaluate approved
// idle completion clears idleSeen and renews activity. complete must re-check
// the settle condition at commit time (under the event-admission lock) and
// withhold Done rather than finish a turn Codex is still working on (#2220).
func TestExternalTurnCompleteRechecksActivityAtCommit(t *testing.T) {
	t.Parallel()

	base := time.Unix(1_700_000_000, 0)
	clock := base
	cfg := externalBoundaryConfig{
		settle:   40 * time.Millisecond,
		fallback: 40 * time.Millisecond,
		tick:     5 * time.Millisecond,
		now:      func() time.Time { return clock },
	}
	_, _, boundary, source := newManualBoundary(t, "resume-race", 1, cfg)

	// Arm and report an authoritative idle, then let the settle window pass.
	boundary.noteEvent(AgentEvent{Type: EventTypeAgentMessage})
	boundary.signalIdle()
	clock = base.Add(60 * time.Millisecond)
	if !boundary.evaluate(clock) {
		t.Fatal("evaluate() = false, want idle completion before the racing event")
	}

	// A new progress event lands in the evaluate→complete gap: it clears the
	// idle and renews the quiet window.
	clock = base.Add(61 * time.Millisecond)
	boundary.noteEvent(AgentEvent{Type: EventTypeAgentMessage})

	if boundary.complete() {
		t.Fatal("complete() = true after fresh progress invalidated idle, want false")
	}
	if done, ok := drainExternalTurnUntilDone(t, source, 200*time.Millisecond); ok {
		t.Fatalf("Done %+v arrived despite rejected commit", done)
	}
}

// TestExternalTurnCompleteFencesTerminalEventToOwnSink reproduces the
// wrong-sink race: a delayed boundary commit for turn A runs after A detached
// and turn B attached. A's Done must never be delivered to B's stream
// (#2220, CodeRabbit Major).
func TestExternalTurnCompleteFencesTerminalEventToOwnSink(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	// Freeze A's boundary clock during setup so the autonomous loop cannot emit
	// a valid Done in the gap between signalIdle and finishA; otherwise the
	// A-stream assertion could mistake that pre-detach Done for a late one.
	base := time.Unix(1_700_000_000, 0)
	clock := base
	cfgA := externalBoundaryConfig{
		settle:   40 * time.Millisecond,
		fallback: time.Hour,
		startup:  time.Minute,
		tick:     5 * time.Millisecond,
		now:      func() time.Time { return clock },
	}
	sourceA, finishA, err := proc.beginExternalTurn(
		ctx, "turn-A", "run-A", 1, cfgA,
	)
	if err != nil {
		t.Fatalf("beginExternalTurn(A) error = %v", err)
	}
	activeA := proc.currentPrompt()
	boundaryA := activeA.externalBoundary.Load()

	// Make A's boundary ready to commit (clock still frozen at base).
	boundaryA.noteEvent(AgentEvent{Type: EventTypeAgentMessage})
	boundaryA.signalIdle()

	// A detaches and B attaches before A's delayed commit runs.
	finishA()

	sourceB, finishB, err := proc.beginExternalTurn(
		ctx, "turn-B", "run-B", 2, fastBoundaryConfig(time.Now),
	)
	if err != nil {
		t.Fatalf("beginExternalTurn(B) error = %v", err)
	}
	defer finishB()

	// Advance A's clock and run its stale commit now. A is already closed by
	// finishA, so the fenced commit must not emit anywhere. Assert the commit
	// is actually reached: a false return would make the stream assertions
	// vacuous (neither stream receives Done).
	clock = base.Add(100 * time.Millisecond)
	if !boundaryA.complete() {
		t.Fatal("boundaryA.complete() = false after the idle settle window, want the fenced commit to run")
	}

	// B must not receive A's terminal event.
	select {
	case ev, ok := <-sourceB:
		t.Fatalf("B received event %+v (ok=%v) from A's stale commit; terminal event must be fenced to A", ev, ok)
	case <-time.After(200 * time.Millisecond):
	}

	// A's own stream is torn down with its sink; it must not carry a stray Done.
	select {
	case ev, ok := <-sourceA:
		if ok && ev.Type == EventTypeDone {
			t.Fatalf("A received a late Done after detach: %+v", ev)
		}
	case <-time.After(200 * time.Millisecond):
	}
}

// TestExternalTurnCompleteFencesToOwnSinkDeterministic is the race-free version
// of the sink-fence invariant. It uses a manual boundary (no autonomous run loop)
// and reproduces the endPrompt window where ownership is cleared but the closed
// flag is not yet set, so B attaches before A's explicit commit. A's Done must
// reach A's stream and never B's (#2220, CodeRabbit test finding).
func TestExternalTurnCompleteFencesToOwnSinkDeterministic(t *testing.T) {
	t.Parallel()

	base := time.Unix(1_700_000_000, 0)
	clock := base
	cfg := externalBoundaryConfig{
		settle:   time.Second,
		fallback: time.Minute,
		tick:     time.Millisecond,
		now:      func() time.Time { return clock },
	}
	proc, _, boundaryA, sourceA := newManualBoundary(t, "turn-A", 1, cfg)

	boundaryA.noteEvent(AgentEvent{Type: EventTypeAgentMessage})
	boundaryA.signalIdle()
	clock = base.Add(2 * time.Second)

	// Clear ownership (the promptMu phase of endPrompt) without setting closed
	// yet, opening the window in which B attaches.
	proc.promptMu.Lock()
	proc.activePrompt = nil
	proc.promptMu.Unlock()

	activeB, err := proc.beginPromptForRun(
		t.Context(), "turn-B", "run-B", 2, trace.SpanContext{}, externalTurnEventBuffer, func() {},
	)
	if err != nil {
		t.Fatalf("beginPromptForRun(B) error = %v", err)
	}
	t.Cleanup(func() { proc.endPrompt(activeB) })
	sourceB := activeB.events

	if !boundaryA.complete() {
		t.Fatal("boundaryA.complete() = false, want a committed terminal event")
	}

	select {
	case ev, ok := <-sourceB:
		t.Fatalf("B received event %+v (ok=%v) from A's stale commit; terminal event must be fenced to A", ev, ok)
	case <-time.After(200 * time.Millisecond):
	}

	deadline := time.Now().Add(2 * time.Second)
	gotDone := false
	for time.Now().Before(deadline) && !gotDone {
		select {
		case ev := <-sourceA:
			if ev.Type == EventTypeDone && ev.TurnID == "turn-A" {
				gotDone = true
			}
		case <-time.After(20 * time.Millisecond):
		}
	}
	if !gotDone {
		t.Fatal("A did not receive its own fenced terminal Done")
	}
}

// TestExternalTurnBoundaryFailsWhenProcessExits reproduces Greptile P1: when
// Codex dies during an adapter-started external turn there is no prompt RPC to
// return an error and process exit alone does not close the ingest gate. The
// boundary must watch proc.Done and inject a terminal error on its own sink so
// the pump can run recovery/final cleanup instead of waiting minutes (#2220).
func TestExternalTurnBoundaryFailsWhenProcessExits(t *testing.T) {
	t.Parallel()

	proc := newElicitationTestProcess(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	source, finish, err := proc.beginExternalTurn(
		ctx, "resume-crash", "run-crash", 1, fastBoundaryConfig(time.Now),
	)
	if err != nil {
		t.Fatalf("beginExternalTurn() error = %v", err)
	}
	defer finish()

	// Simulate the subprocess exiting (the direct test process owns this chan
	// and no waitForExit goroutine closes it).
	close(proc.done)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case ev, ok := <-source:
			if !ok {
				t.Fatal("source closed before a terminal process-exit error was delivered")
			}
			if ev.Type == EventTypeError {
				if ev.Failure == nil || ev.Failure.Kind != store.FailureProcess {
					t.Fatalf("process-exit error Failure = %+v, want kind %q", ev.Failure, store.FailureProcess)
				}
				return
			}
			if ev.Type == EventTypeDone {
				t.Fatalf("process crash produced clean Done %+v, want an error terminal", ev)
			}
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("timed out waiting for process-exit error after proc.Done closed")
}

// TestExternalTurnStartupClockWaitsForExplicitStart locks the review fix: the
// unarmed startup deadline must not run while the host is still inside the
// pre-Accept turn.start hook. The clock starts only when the host calls
// startStartupClock after the hook finishes.
func TestExternalTurnStartupClockWaitsForExplicitStart(t *testing.T) {
	t.Parallel()

	base := time.Unix(1_700_000_000, 0)
	clock := base
	cfg := externalBoundaryConfig{
		startup: 100 * time.Millisecond,
		now:     func() time.Time { return clock },
	}
	b := newExternalTurnBoundary(nil, &activePromptState{}, cfg)

	// Even well past the startup window, an unstarted clock must not fire.
	clock = base.Add(time.Hour)
	if b.evaluate(clock) {
		t.Fatal("evaluate() = true before the startup clock starts, want false")
	}

	// Starting anchors the deadline at the current clock: an immediate evaluate
	// must be false even though the pre-start timestamp was an hour old.
	b.startStartupClock()
	if b.evaluate(clock) {
		t.Fatal("evaluate() = true immediately after startStartupClock, want false (deadline must reset)")
	}
	clock = base.Add(time.Hour + 150*time.Millisecond)
	if !b.evaluate(clock) {
		t.Fatal("evaluate() = false after the started startup deadline, want true")
	}
}

// TestExternalTurnStartupTimeoutReportsErrorNotCleanDone locks the :228 quick
// win: an unarmed attachment that reaches the startup deadline must emit a
// timeout-classified error, not a clean end_turn Done with no failure evidence.
func TestExternalTurnStartupTimeoutReportsErrorNotCleanDone(t *testing.T) {
	t.Parallel()

	base := time.Unix(1_700_000_000, 0)
	clock := base
	cfg := externalBoundaryConfig{
		settle:   40 * time.Millisecond,
		fallback: time.Hour,
		startup:  100 * time.Millisecond,
		tick:     5 * time.Millisecond,
		now:      func() time.Time { return clock },
	}
	_, _, boundary, source := newManualBoundary(t, "resume-start-timeout", 1, cfg)

	clock = base.Add(150 * time.Millisecond)
	if !boundary.complete() {
		t.Fatal("complete() = false at startup deadline, want true")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case ev, ok := <-source:
			if !ok {
				t.Fatal("source closed before the timeout error was delivered")
			}
			if ev.Type == EventTypeDone {
				t.Fatalf("startup timeout produced clean Done %+v, want a timeout error", ev)
			}
			if ev.Type == EventTypeError {
				if ev.Failure == nil || ev.Failure.Kind != store.FailureTimeout {
					t.Fatalf("startup error Failure = %+v, want %q", ev.Failure, store.FailureTimeout)
				}
				return
			}
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("timed out waiting for startup timeout error")
}

// TestExternalTurnStartupDeadlineIgnoresStaleUpdates locks the M1 quick win:
// unrelated/stale updates that renew lastActivity without arming the turn must
// not push out the unarmed startup timeout, which is anchored at attachment.
func TestExternalTurnStartupDeadlineIgnoresStaleUpdates(t *testing.T) {
	t.Parallel()

	base := time.Unix(1_700_000_000, 0)
	clock := base
	cfg := externalBoundaryConfig{
		settle:   time.Second,
		fallback: time.Minute,
		startup:  2 * time.Minute,
		tick:     time.Millisecond,
		now:      func() time.Time { return clock },
	}
	boundary := newExternalTurnBoundary(nil, &activePromptState{}, cfg)
	boundary.startStartupClock()

	// Non-progress metadata/status events renew activity but never arm.
	for i := range 20 {
		clock = base.Add(time.Duration(i+1) * 5 * time.Second)
		boundary.noteEvent(AgentEvent{Type: EventTypeSystem, Raw: json.RawMessage(`{"unrelated":true}`)})
		if boundary.armed.Load() {
			t.Fatal("unrelated metadata event armed the boundary")
		}
	}
	// Last stale update is at +100s, but attachment was at base; the startup
	// deadline (+120s from attachment) must still fire.
	clock = base.Add(121 * time.Second)
	if !boundary.evaluate(clock) {
		t.Fatal("evaluate() = false past the attachment-anchored startup timeout despite stale updates")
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

// ACP owns notification order while the prompt RPC and the session pump drain.
func TestExternalTurnAsyncResumeHandoff(t *testing.T) {
	t.Parallel()

	sendCommands := func(proc *AgentProcess, name string) error {
		return proc.handleSessionUpdate([]byte(`{"sessionId":"sess-boundary","update":{
			"sessionUpdate":"available_commands_update","availableCommands":[{"name":"` + name + `","description":"test"}]}}`))
	}

	pauseReplay := func(t *testing.T, proc *AgentProcess) (<-chan AgentEvent, func(), func()) {
		t.Helper()
		// Pause the unknown update at diagnostic I/O after the batch leaves the queue.
		reader, writer := io.Pipe()
		t.Cleanup(func() { _ = writer.Close() })
		proc.logger = slog.New(slog.NewTextHandler(writer, nil))
		finished := make(chan struct{})
		var finish func()
		var events <-chan AgentEvent
		finishReplay := sync.OnceFunc(func() {
			if err := reader.Close(); err != nil {
				t.Error(err)
			}
			select {
			case <-finished:
			case <-time.After(5 * time.Second):
				t.Error("replay did not stop after the diagnostic writer was released")
			}
		})
		t.Cleanup(finishReplay)
		go func() {
			defer close(finished)
			proc.SettleAsyncResume("origin", func(ctx context.Context, p *AgentProcess, _ string) error {
				var err error
				events, finish, err = p.ResumeExternalTurn("origin")(ctx, "resumed", "run", 1)
				return err
			})
		}()
		synctest.Wait()
		if finish == nil {
			t.Fatal("the resumed sink never opened")
		}
		t.Cleanup(finish)
		select {
		case <-finished:
			t.Fatal("replay completed before the blocked update")
		default:
		}

		return events, finish, finishReplay
	}

	t.Run("Should apply config snapshots before later control responses even while the turn waits", func(t *testing.T) {
		t.Parallel()
		proc := newElicitationTestProcess(t)
		proc.bindSessionRoute("sess-boundary")
		origin := beginACPTestRun(t, proc, "origin")
		if !proc.WatchAsyncResume(origin.turnID, "yes") {
			t.Fatal("missing handoff")
		}
		origin.finishing.Store(true)
		if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "active")); err != nil {
			t.Fatal(err)
		}
		if err := proc.handleSessionUpdate([]byte(`{"sessionId":"sess-boundary","update":{
			"sessionUpdate":"config_option_update","configOptions":[{
				"id":"mode","name":"Mode","type":"select","currentValue":"plan",
				"options":[{"value":"plan","name":"Plan"},{"value":"code","name":"Code"}]}]}}`)); err != nil {
			t.Fatal(err)
		}
		if opts := proc.CapsSnapshot().ConfigOptions; len(opts) != 1 || opts[0].CurrentValueID != "plan" {
			t.Errorf("config before response = %+v", opts)
		}
		proc.setConfigOptionsResponse(
			[]SessionConfigOption{{ID: "mode", CurrentValueID: "code"}},
			proc.configRevisionAfterResponse(),
		)
		proc.endPrompt(origin)
		var events <-chan AgentEvent
		var finish func()
		proc.SettleAsyncResume(origin.turnID, func(ctx context.Context, p *AgentProcess, _ string) error {
			var err error
			events, finish, err = p.ResumeExternalTurn(origin.turnID)(ctx, "resumed", "run", 1)
			return err
		})
		if finish == nil {
			t.Fatal("missing successor")
		}
		finish()
		if opts := proc.CapsSnapshot().ConfigOptions; len(opts) != 1 || opts[0].CurrentValueID != "code" {
			t.Errorf("config after replay = %+v", opts)
		}
		got := collectEvents(t, events)
		if len(got) != 2 || got[1].Title != sessionUpdateConfigOption || got[1].TurnID != "resumed" {
			t.Errorf("config event on resumed turn = %+v", got)
		}
	})

	for _, tc := range []struct {
		name    string
		replace bool
	}{
		{name: "Should deliver in-flight output when the captured handoff finishes during decoding"},
		{name: "Should drop in-flight output after the captured handoff loses its sink", replace: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			proc := newElicitationTestProcess(t)
			proc.bindSessionRoute("sess-boundary")
			origin := beginACPTestRun(t, proc, "origin")
			if !proc.WatchAsyncResume("origin", "yes") {
				t.Fatal("missing resume registration")
			}
			proc.endPrompt(origin)
			if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "active")); err != nil {
				t.Fatal(err)
			}
			raw := wireSessionNotification{
				SessionID: "sess-boundary",
				Update: json.RawMessage(
					`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"late"}}`,
				),
			}
			update := &boundSessionUpdate{params: mustMarshalJSON(raw), raw: raw, kind: sessionUpdateAgentMessage}
			target := proc.captureSessionTarget(update)
			var events <-chan AgentEvent
			var finish func()
			proc.SettleAsyncResume("origin", func(ctx context.Context, p *AgentProcess, _ string) error {
				var err error
				events, finish, err = p.ResumeExternalTurn("origin")(ctx, "resumed", "run", 1)
				return err
			})
			if finish == nil {
				t.Fatal("missing resumed sink")
			}
			t.Cleanup(finish)
			var next *activePromptState
			if tc.replace {
				finish()
				next = beginACPTestRun(t, proc, "next")
			}
			if err := proc.routeBoundSessionUpdate(target, update); err != nil {
				t.Fatal(err)
			}
			if tc.replace {
				if got := drainObservedPrompt(proc, next); len(got) != 0 {
					t.Fatalf("replacement received old output: %+v", got)
				}
				return
			}
			finish()
			if got := collectEvents(t, events); len(got) != 2 || got[1].Text != "late" || got[1].TurnID != "resumed" {
				t.Errorf("resumed events = %+v", got)
			}
		})
	}

	t.Run("Should retain the hosted approval identity even when the announced turn cannot attach", func(t *testing.T) {
		t.Parallel()
		proc := newElicitationTestProcess(t)
		proc.bindSessionRoute("sess-boundary")
		proc.hostedIdentity = hostedToolIdentity{launched: true, codex: true}
		origin := beginACPTestRun(t, proc, "origin")
		if !proc.WatchAsyncResume(origin.turnID, "yes") {
			t.Fatal("missing handoff")
		}
		proc.endPrompt(origin)
		if err := proc.handleSessionUpdate([]byte(`{"sessionId":"sess-boundary","update":{
			"sessionUpdate":"tool_call","toolCallId":"announced","title":"notify","status":"in_progress",
			"rawInput":{"server":"compozy-hosted-tools","tool":"compozy__notify","arguments":{}}}}`)); err != nil {
			t.Fatal(err)
		}
		req := acpsdk.RequestPermissionRequest{ToolCall: acpsdk.ToolCallUpdate{ToolCallId: "announced"}}
		if call, ok := proc.hostedToolCall(req); !ok || call.toolID != "compozy__notify" {
			t.Errorf("approval while waiting = %+v, found = %t", call, ok)
		}
		if !proc.AbortAsyncResume(origin.turnID) {
			t.Fatal("missing staged call")
		}
		if call, ok := proc.hostedToolCall(req); !ok || call.toolID != "compozy__notify" {
			t.Errorf("approval after abort = %+v, found = %t", call, ok)
		}
		if proc.currentPrompt() != nil {
			t.Fatal("an announcement created a turn")
		}
	})

	for _, tc := range []struct {
		name     string
		overflow bool
		exit     bool
		stall    bool
		echo     bool
	}{
		{name: "Should deliver accepted output before idle completion"},
		{name: "Should ignore user echoes without filling the replay queue", echo: true},
		{name: "Should release the next prompt after a stalled replay even when the turn showed activity", stall: true},
		{name: "Should surface replay overflow instead of idle completion", overflow: true},
		{name: "Should close the resumed sink on process exit while replay is blocked", exit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				proc := newElicitationTestProcess(t)
				proc.bindSessionRoute("sess-boundary")
				origin := beginACPTestRun(t, proc, "origin")
				if !proc.WatchAsyncResume(origin.turnID, "yes") {
					t.Fatal("missing handoff")
				}
				proc.endPrompt(origin)
				for _, frame := range [][]byte{
					codexThreadIdleUpdate(t, "active"),
					codexThreadIdleUpdate(t, "idle"),
					[]byte(`{"sessionId":"sess-boundary","update":{"sessionUpdate":"slow_update"}}`),
					[]byte(`{"sessionId":"sess-boundary","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"tail"}}}`),
					codexThreadIdleUpdate(t, "idle"),
				} {
					if err := proc.handleSessionUpdate(frame); err != nil {
						t.Fatal(err)
					}
				}
				events, finish, release := pauseReplay(t, proc)
				defer finish()
				defer release()
				proc.StartExternalTurnStartupClock("resumed")
				if tc.stall {
					time.Sleep(externalTurnStartTimeout + 2*externalTurnBoundaryTick)
					if id := proc.ActivePromptTurnID(); id != "" {
						t.Fatalf("replay still owns %q after the deadline", id)
					}
					got := collectEvents(t, events)
					if len(got) == 0 {
						t.Fatal("replay closed without a timeout")
					}
					last := got[len(got)-1]
					if last.Type != EventTypeError || last.Failure == nil || last.Failure.Kind != store.FailureTimeout {
						t.Errorf("terminal event = %+v", last)
					}
					next := beginACPTestRun(t, proc, "next")
					release()
					if extra := drainObservedPrompt(proc, next); len(extra) != 0 {
						t.Fatalf("next prompt received the old tail: %+v", extra)
					}
					return
				}
				if tc.exit {
					close(proc.done)
					got := collectEvents(t, events)
					if len(got) == 0 || got[len(got)-1].Type != EventTypeError {
						t.Fatalf("events on process exit = %+v", got)
					}
					release()
					return
				}
				if tc.overflow || tc.echo {
					frame := []byte(
						`{"sessionId":"sess-boundary","update":{"sessionUpdate":"usage_update","used":0,"size":0}}`,
					)
					if tc.echo {
						frame = []byte(
							`{"sessionId":"sess-boundary","update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"input"}}}`,
						)
					}
					for i := 0; i <= defaultIngestCapacity; i++ {
						err := proc.handleSessionUpdate(frame)
						if tc.echo {
							if err != nil {
								t.Fatalf("user echo %d: %v", i, err)
							}
							continue
						}
						if errors.Is(err, ErrIngestSaturated) {
							break
						}
						if err != nil || i == defaultIngestCapacity {
							t.Fatalf("expected saturation, got %v", err)
						}
					}
				}
				time.Sleep(2 * externalTurnIdleSettle)
				if proc.ActivePromptTurnID() != "resumed" {
					t.Error("idle detached the sink before replay finished")
				}
				release()
				got := collectEvents(t, events)
				if len(got) < 2 {
					t.Fatalf("short replay = %+v", got)
				}
				var tail []string
				for _, event := range got[:len(got)-1] {
					if event.Type == EventTypeAgentMessage {
						tail = append(tail, event.Text)
					}
					if event.Type == EventTypeDone || event.Type == EventTypeError {
						t.Errorf("early terminal event: %+v", event)
					}
				}
				if strings.Join(tail, ",") != "tail" {
					t.Errorf("accepted text = %v", tail)
				}
				last := got[len(got)-1]
				if tc.overflow {
					if last.Type != EventTypeError || last.Failure == nil ||
						last.Failure.Kind != store.FailureTransport ||
						last.Error != ErrIngestSaturated.Error() {
						t.Errorf("overflow terminal event = %+v", last)
					}
				} else if last.Type != EventTypeDone {
					t.Errorf("terminal event = %+v", last)
				}
			})
		})
	}

	t.Run("Should keep session commands after the origin fails without creating a turn", func(t *testing.T) {
		t.Parallel()
		proc := newElicitationTestProcess(t)
		proc.bindSessionRoute("sess-boundary")
		origin := beginACPTestRun(t, proc, "origin")
		if !proc.WatchAsyncResume(origin.turnID, "yes") {
			t.Fatal("missing resume registration")
		}
		proc.endPrompt(origin)
		changed := 0
		proc.SetSessionStateHandler(func(*AgentProcess) { changed++ })
		for _, update := range []string{
			`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"staged"}}`,
			`{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"new","description":"new"}]}`,
		} {
			if err := proc.handleSessionUpdate(
				[]byte(`{"sessionId":"sess-boundary","update":` + update + `}`),
			); err != nil {
				t.Fatal(err)
			}
		}
		proc.AbortAsyncResume("stale")
		if changed != 0 {
			t.Fatal("a stale failure drained queued commands")
		}
		proc.AbortAsyncResume("origin")
		proc.AbortAsyncResume("origin")
		proc.SettleAsyncResume("origin", func(context.Context, *AgentProcess, string) error {
			t.Fatal("a fatal prompt opened a resume sink")
			return nil
		})
		commands, ok := proc.LatestAdvertisedCommands()
		if !ok || len(commands) != 1 || commands[0].Name != "new" || changed != 1 || proc.currentPrompt() != nil {
			t.Fatalf(
				"after fatal prompt: commands=%v, updates=%d, active=%q",
				commands,
				changed,
				proc.ActivePromptTurnID(),
			)
		}
	})

	t.Run("Should preserve queued commands if a new prompt wins admission", func(t *testing.T) {
		t.Parallel()
		proc := newElicitationTestProcess(t)
		proc.bindSessionRoute("sess-boundary")
		old := beginACPTestRun(t, proc, "old")
		if !proc.WatchAsyncResume(old.turnID, "yes") {
			t.Fatal("missing handoff")
		}
		proc.endPrompt(old)
		for _, update := range []string{
			`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"old"}}`,
			`{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"new","description":"new"}]}`,
		} {
			if err := proc.handleSessionUpdate(
				[]byte(`{"sessionId":"sess-boundary","update":` + update + `}`),
			); err != nil {
				t.Fatal(err)
			}
		}
		current := beginACPTestRun(t, proc, "current")
		commands, ok := proc.LatestAdvertisedCommands()
		if !ok || len(commands) != 1 || commands[0].Name != "new" {
			t.Errorf("new commands=%v", commands)
		}
		if got := drainObservedPrompt(proc, current); len(got) != 0 {
			t.Fatalf("new prompt got retired events %v", got)
		}
	})

	for _, outcome := range []string{"attach", "replace", "abort", "cancel"} {
		t.Run("Should authorize a terminal only for its own resumed run "+outcome, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				proc := newElicitationTestProcess(t)
				proc.bindSessionRoute("sess-boundary")
				old := beginACPTestRun(t, proc, "origin")
				if !proc.WatchAsyncResume(old.turnID, "yes") {
					t.Fatal("missing handoff")
				}
				if _, _, waited := proc.AwaitAsyncResume(t.Context(), old.runID); waited {
					t.Fatal("live steer waited for a new prompt")
				}
				for _, status := range []string{"idle", "active"} {
					if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, status)); err != nil {
						t.Fatal(err)
					}
				}
				if _, _, waited := proc.AwaitAsyncResume(t.Context(), "unrelated"); waited {
					t.Fatal("unrelated run joined the handoff")
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				done := make(chan struct{})
				var id string
				var gen int64
				var waited bool
				go func() {
					defer close(done)
					id, gen, waited = proc.AwaitAsyncResume(ctx, old.runID)
				}()
				synctest.Wait()
				select {
				case <-done:
					t.Fatal("terminal escaped before attachment")
				default:
				}
				proc.endPrompt(old)
				switch outcome {
				case "attach":
					proc.SettleAsyncResume(old.turnID, func(ctx context.Context, p *AgentProcess, _ string) error {
						_, finish, err := p.ResumeExternalTurn(old.turnID)(ctx, "resumed", "successor", 7)
						if err == nil {
							t.Cleanup(finish)
						}
						return err
					})
				case "replace":
					beginACPTestRun(t, proc, "new")
				case "abort":
					proc.AbortAsyncResume(old.turnID)
				case "cancel":
					cancel()
				}
				<-done
				if !waited {
					t.Fatal("lost wait for a confirmed resume")
				}
				if outcome == "attach" {
					if id != "successor" || gen != 7 {
						t.Fatalf("got run %q generation %d", id, gen)
					}
					again, g, ok := proc.AwaitAsyncResume(t.Context(), old.runID)
					if !ok || again != id || g != gen {
						t.Fatal("missed attachment between authentication and dispatch")
					}
				} else if id != "" || gen != 0 {
					t.Fatalf("unexpected run %q generation %d", id, gen)
				}
			})
		})
	}

	t.Run("Should refuse a canceled successor after the resume queue closes", func(t *testing.T) {
		t.Parallel()
		proc := newElicitationTestProcess(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		// Keep the sink published between ingest cancellation and boundary teardown.
		sink, err := proc.beginPromptStateWithPrepare(ctx, "resumed", "next", 2, trace.SpanContext{}, 8, cancel,
			func(active *activePromptState) error {
				active.resumedFrom = "previous"
				return nil
			})
		if err != nil {
			t.Fatal(err)
		}
		defer proc.endPrompt(sink)
		sink.failIngest(ErrIngestSaturated)
		for _, observed := range []string{"previous", "next"} {
			if run, gen, handled := proc.AwaitAsyncResume(t.Context(), observed); !handled || run != "" || gen != 0 {
				t.Errorf("canceled transfer from %q returned %q generation %d, handled=%t", observed, run, gen, handled)
			}
		}
	})

	t.Run("Should retire only session state when the process exits during attachment", func(t *testing.T) {
		t.Parallel()
		proc := newElicitationTestProcess(t)
		proc.bindSessionRoute("sess-boundary")
		origin := beginACPTestRun(t, proc, "origin")
		if !proc.WatchAsyncResume(origin.turnID, "yes") {
			t.Fatal("missing handoff")
		}
		proc.endPrompt(origin)
		for _, update := range []string{
			`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"discard"}}`,
			`{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"known","description":"known"}]}`,
		} {
			if err := proc.handleSessionUpdate(
				[]byte(`{"sessionId":"sess-boundary","update":` + update + `}`),
			); err != nil {
				t.Fatal(err)
			}
		}
		raw := wireSessionNotification{
			SessionID: "sess-boundary",
			Update: json.RawMessage(
				`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"in-flight"}}`,
			),
		}
		update := &boundSessionUpdate{params: mustMarshalJSON(raw), raw: raw, kind: sessionUpdateAgentMessage}
		target := proc.captureSessionTarget(update)
		// Process exit publishes retired commands before the sink closes.
		// Finish decoding an earlier notification in that window.
		observed := false
		proc.SetSessionStateHandler(func(p *AgentProcess) {
			observed = p.ActivePromptTurnID() == "resumed"
			if err := p.routeBoundSessionUpdate(target, update); err != nil {
				t.Error(err)
			}
		})
		var resumed <-chan AgentEvent
		proc.SettleAsyncResume(origin.turnID, func(_ context.Context, p *AgentProcess, _ string) error {
			events, finish, err := p.ResumeExternalTurn(origin.turnID)(t.Context(), "resumed", "next", 2)
			if err != nil {
				return err
			}
			t.Cleanup(finish)
			resumed = events
			p.waitForExit(t.Context(), time.Second)
			return nil
		})
		if resumed == nil {
			t.Fatal("the resumed sink never opened")
		}
		if !observed {
			t.Error("the command snapshot did not arrive before sink teardown")
		}
		proc.endPrompt(proc.currentPrompt())
		for _, event := range collectEvents(t, resumed) {
			if event.Type == EventTypeAgentMessage || event.Type == EventTypeAvailableCommands {
				t.Errorf("process exit replayed %s on the old sink", event.Type)
			}
		}
		if got, ok := proc.LatestAdvertisedCommands(); !ok || len(got) != 1 || got[0].Name != "known" {
			t.Errorf("commands on exit = %v", got)
		}
	})

	t.Run("Should keep commands at and after the resume buffer limit", func(t *testing.T) {
		t.Parallel()
		proc := newElicitationTestProcess(t)
		proc.bindSessionRoute("sess-boundary")
		origin := beginACPTestRun(t, proc, "origin")
		if !proc.WatchAsyncResume(origin.turnID, "yes") {
			t.Fatal("missing handoff")
		}
		proc.endPrompt(origin)
		var observed []string
		proc.SetSessionStateHandler(func(p *AgentProcess) {
			if got, ok := p.LatestAdvertisedCommands(); ok && len(got) == 1 {
				observed = append(observed, got[0].Name)
			}
		})
		for i := 1; i < defaultIngestCapacity; i++ {
			if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "active")); err != nil {
				t.Fatal(err)
			}
		}
		if err := sendCommands(proc, "before"); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"limit", "after"} {
			if err := sendCommands(proc, name); !errors.Is(err, ErrIngestSaturated) {
				t.Fatalf("overflow error = %v", err)
			}
		}
		if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "active")); !errors.Is(err, ErrIngestSaturated) {
			t.Errorf("turn admitted output after saturation: %v", err)
		}
		if !proc.AbortAsyncResume(origin.turnID) {
			t.Fatal("lost the admitted updates")
		}
		if strings.Join(observed, ",") != "before,limit,after" {
			t.Errorf("observed commands after overflow = %v", observed)
		}
		if got, ok := proc.LatestAdvertisedCommands(); !ok || len(got) != 1 || got[0].Name != "after" {
			t.Errorf("last command after overflow = %v", got)
		}
	})

	t.Run("Should wait for publication when the hosted bind already names the next run", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			proc := newElicitationTestProcess(t)
			proc.bindSessionRoute("sess-boundary")
			old := beginACPTestRun(t, proc, "origin")
			if !proc.WatchAsyncResume(old.turnID, "yes") {
				t.Fatal("missing handoff")
			}
			proc.endPrompt(old)
			if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "active")); err != nil {
				t.Fatal(err)
			}
			ready := make(chan struct{})
			finished := make(chan struct{})
			release := sync.OnceFunc(func() {
				close(ready)
				<-finished
			})
			defer release()
			go func() {
				defer close(finished)
				proc.SettleAsyncResume(old.turnID, func(ctx context.Context, p *AgentProcess, _ string) error {
					<-ready
					_, finish, err := p.ResumeExternalTurn(old.turnID)(ctx, "resumed", "bound", 2)
					if err == nil {
						t.Cleanup(finish)
					}
					return err
				})
			}()
			synctest.Wait()
			responses := make(chan bool, 2)
			for _, observed := range []string{"bound", "unrelated"} {
				go func() {
					id, generation, waited := proc.AwaitAsyncResume(t.Context(), observed)
					if observed == "bound" {
						responses <- waited && id == observed && generation == 2
					} else {
						responses <- waited && id == "" && generation == 0
					}
				}()
			}
			synctest.Wait()
			if len(responses) > 0 {
				t.Fatal("terminal passed before the manager published the successor")
			}
			release()
			for range 2 {
				if !<-responses {
					t.Fatal("the bind did not match the admitted successor")
				}
			}
		})
	})

	t.Run("Should deliver each message once when the pump attaches during notification intake", func(t *testing.T) {
		t.Parallel()
		for range 32 {
			proc := newElicitationTestProcess(t)
			proc.bindSessionRoute("sess-boundary")
			old := beginACPTestRun(t, proc, "old")
			if !proc.WatchAsyncResume(old.turnID, "yes") {
				t.Fatal("missing handoff")
			}
			proc.endPrompt(old)
			if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "active")); err != nil {
				t.Fatal(err)
			}
			var events <-chan AgentEvent
			var finish func()
			sent := make(chan error, 1)
			go func() {
				sent <- proc.handleSessionUpdate([]byte(`{"sessionId":"sess-boundary","update":{
                    "sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"once"}}}`))
			}()
			proc.SettleAsyncResume("old", func(ctx context.Context, p *AgentProcess, _ string) error {
				var err error
				events, finish, err = p.ResumeExternalTurn("old")(ctx, "resumed", "run", 1)
				return err
			})
			if err := <-sent; err != nil {
				t.Fatal(err)
			}
			if finish == nil {
				t.Fatal("missing resumed sink")
			}
			proc.endPrompt(proc.currentPrompt())
			var text strings.Builder
			for _, e := range collectEvents(t, events) {
				if e.TurnID != "resumed" {
					t.Fatalf("wrong turn %q", e.TurnID)
				}
				text.WriteString(e.Text)
			}
			finish()
			if text.String() != "once" {
				t.Fatalf("resumed text=%q", text.String())
			}
		}
	})

	t.Run("Should expire a silent handoff with the configured startup window", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			proc := newElicitationTestProcess(t)
			proc.bindSessionRoute("sess-boundary")
			cfg := defaultExternalBoundaryConfig()
			cfg.startup = 2 * time.Second
			_, finish, err := proc.beginExternalTurn(t.Context(), "origin", "run", 1, cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer finish()
			if !proc.WatchAsyncResume("origin", "yes") {
				t.Fatal("missing resume registration")
			}
			finish()
			proc.SettleAsyncResume("origin", func(context.Context, *AgentProcess, string) error {
				t.Fatal("the expired answer opened another turn")
				return nil
			})
			<-time.After(cfg.startup)
			synctest.Wait()
			if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "active")); err != nil {
				t.Fatal(err)
			}
		})
	})

	t.Run("Should keep a later command snapshot when an earlier answer retires", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			proc := newElicitationTestProcess(t)
			proc.bindSessionRoute("sess-boundary")
			origin := beginACPTestRun(t, proc, "origin")
			if !proc.WatchAsyncResume(origin.turnID, "yes") {
				t.Fatal("missing handoff")
			}
			proc.endPrompt(origin)
			if err := proc.handleSessionUpdate(codexThreadIdleUpdate(t, "active")); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"first", "second"} {
				if err := sendCommands(proc, name); err != nil {
					t.Fatal(err)
				}
			}
			if err := proc.handleSessionUpdate([]byte(`{"sessionId":"sess-boundary","update":{
				"sessionUpdate":"config_option_update","configOptions":[{
					"id":"mode","name":"Mode","type":"select","currentValue":"plan",
					"options":[{"value":"plan","name":"Plan"},{"value":"code","name":"Code"}]}]}}`)); err != nil {
				t.Fatal(err)
			}
			// Hold the first idle notification while a new prompt changes the mode and commands.
			entered, release := make(chan struct{}), make(chan struct{})
			proc.SetSessionStateHandler(func(p *AgentProcess) {
				if got, ok := p.LatestAdvertisedCommands(); ok && len(got) == 1 && got[0].Name == "first" {
					close(entered)
					<-release
				}
			})
			retired := make(chan bool, 1)
			finishRetirement := sync.OnceValue(func() bool {
				close(release)
				return <-retired
			})
			defer finishRetirement()
			go func() { retired <- proc.AbortAsyncResume(origin.turnID) }()
			<-entered
			latest := beginACPTestRun(t, proc, "latest")
			result := make(chan error, 1)
			go func() {
				if err := proc.handleSessionUpdate([]byte(`{"sessionId":"sess-boundary","update":{
					"sessionUpdate":"current_mode_update","currentModeId":"code"}}`)); err != nil {
					result <- err
					return
				}
				result <- sendCommands(proc, "latest")
			}()
			synctest.Wait()
			if !finishRetirement() {
				t.Error("expected queued updates")
			}
			if err := <-result; err != nil {
				t.Fatal(err)
			}
			if got, ok := proc.LatestAdvertisedCommands(); !ok || len(got) != 1 || got[0].Name != "latest" {
				t.Errorf("commands after retirement = %v, want latest", got)
			}
			if got := proc.CapsSnapshot().ConfigOptions; len(got) != 1 || got[0].CurrentValueID != "code" {
				t.Errorf("options after retirement = %v, want code", got)
			}
			got := drainObservedPrompt(proc, latest)
			if len(got) != 2 || got[0].Title != sessionUpdateCurrentMode || got[1].Type != EventTypeAvailableCommands ||
				got[0].TurnID != "latest" || got[1].TurnID != "latest" {
				t.Errorf("new prompt events = %+v", got)
			}
		})
	})

	t.Run("Should stop a replay batch when the resumed sink closes during translation", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			proc := newElicitationTestProcess(t)
			proc.bindSessionRoute("sess-boundary")
			origin := beginACPTestRun(t, proc, "origin")
			if !proc.WatchAsyncResume("origin", "yes") {
				t.Fatal("missing resume registration")
			}
			proc.endPrompt(origin)
			var snapshots []string
			proc.SetSessionStateHandler(func(p *AgentProcess) {
				commands, ok := p.LatestAdvertisedCommands()
				if !ok || len(commands) != 1 {
					t.Errorf("unexpected command snapshot %v", commands)
					return
				}
				snapshots = append(snapshots, commands[0].Name)
			})
			for _, update := range []string{
				`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"first"}}`,
				`{"sessionUpdate":"slow_update"}`,
				`{"sessionUpdate":"tool_call","toolCallId":"old","title":"old","status":"in_progress"}`,
				`{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"new","description":"new"}]}`,
			} {
				if err := proc.handleSessionUpdate(
					[]byte(`{"sessionId":"sess-boundary","update":` + update + `}`),
				); err != nil {
					t.Fatal(err)
				}
			}
			events, finish, finishReplay := pauseReplay(t, proc)
			first := collectEventsUntilCount(t, events, 1)[0]
			if first.TurnID != "resumed" || first.Text != "first" {
				t.Fatalf("first event=%+v", first)
			}
			if err := proc.handleSessionUpdate([]byte(`{"sessionId":"sess-boundary","update":{
                    "sessionUpdate":"available_commands_update","availableCommands":[{"name":"latest","description":"latest"}]}}`)); err != nil {
				t.Fatal(err)
			}
			finish()
			user := beginACPTestRun(t, proc, "user")
			if len(snapshots) != 0 {
				t.Errorf("queued commands passed the in-flight update: %v", snapshots)
			}
			finishReplay()
			if strings.Join(snapshots, ",") != "new,latest" {
				t.Errorf("got retired command snapshots %v, want new then latest", snapshots)
			}
			proc.endPrompt(user)
			if got := collectEvents(t, user.events); len(got) != 0 {
				t.Fatalf("unexpected events after replacement: %+v", got)
			}
		})
	})
	for _, tc := range []struct {
		name         string
		detachResume bool
	}{
		{name: "Should stop capturing a user prompt that wins late admission"},
		{name: "Should keep buffered tools and overflow out of the next prompt after detach", detachResume: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			proc := newElicitationTestProcess(t)
			proc.bindSessionRoute("sess-boundary")
			origin := beginACPTestRun(t, proc, "origin")
			if !proc.WatchAsyncResume(origin.turnID, "yes") {
				t.Fatal("live probe did not register its handoff")
			}
			proc.endPrompt(origin)
			send := func(update string) {
				t.Helper()
				if err := proc.handleSessionUpdate(
					[]byte(`{"sessionId":"sess-boundary","update":` + update + `}`),
				); err != nil {
					t.Fatal(err)
				}
			}
			var user *activePromptState
			attach := func(ctx context.Context, p *AgentProcess, _ string) error {
				if tc.detachResume {
					_, finish, err := p.ResumeExternalTurn("origin")(ctx, "resumed", "resumed-run", 1)
					if err != nil {
						t.Fatal(err)
					}
					finish()
				}
				user = beginACPTestRun(t, proc, "user")
				send(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"user only"}}`)
				if !tc.detachResume {
					return errors.New("the user owns the slot")
				}
				return nil
			}
			if tc.detachResume {
				send(`{"sessionUpdate":"tool_call","toolCallId":"old","title":"old","status":"in_progress"}`)
				oversized := append(codexThreadIdleUpdate(t, "idle"), strings.Repeat(" ", defaultIngestMaxBytes)...)
				if err := proc.handleSessionUpdate(oversized); !errors.Is(err, ErrIngestSaturated) {
					t.Fatalf("overflow notification returned %v", err)
				}
				proc.SettleAsyncResume(origin.turnID, attach)
			} else {
				proc.SettleAsyncResume(origin.turnID, attach)
				send(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"old"}}`)
			}
			if user == nil {
				t.Fatal("the competing user prompt never started")
			}
			proc.endPrompt(user)
			events := collectEvents(t, user.events)
			if len(events) != 1 || events[0].TurnID != "user" || events[0].Text != "user only" {
				t.Fatalf("expected only the user's own text, got %d events: %+v", len(events), events)
			}
		})
	}
	for _, tc := range []struct {
		name                                        string
		beforeDetach, beforeSettle, steer, noStatus bool
		nextAnswer                                  string
		overflow, oversized                         bool
	}{
		{name: "Should keep a live steer on the original run", steer: true},
		{name: "Should recover with the last answer without losing staged output", beforeDetach: true, beforeSettle: true, nextAnswer: "again"},
		{name: "Should report overflow after draining admitted output", beforeSettle: true, overflow: true},
		{name: "Should report an oversized first notification without any admitted output", beforeSettle: true, oversized: true},
		{name: "Should stage new turn activity before the old sink detaches", beforeDetach: true, beforeSettle: true},
		{name: "Should stage the new turn while the old run drains", beforeSettle: true},
		{name: "Should attach when the adapter starts after prompt cleanup"},
		{name: "Should preserve first content from adapters without status", noStatus: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			proc := newElicitationTestProcess(t)
			proc.bindSessionRoute("sess-boundary")
			old, err := proc.beginPromptState(
				t.Context(),
				"origin",
				"original-run",
				1,
				trace.SpanContext{},
				defaultPromptBufSize,
				func() {},
			)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				proc.endPrompt(old)
				<-old.forwardDone
			}()
			calls := 0
			var resumed <-chan AgentEvent
			wantAnswer := "continue"
			proc.asyncElicitationResolved = func(ctx context.Context, p *AgentProcess, answer string) error {
				calls++
				if answer != wantAnswer {
					t.Fatalf("unexpected recovery answer %q", answer)
				}
				events, finish, err := p.ResumeExternalTurn("origin")(ctx, "resumed", "resumed-run", 1)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(finish)
				resumed = events
				return nil
			}
			if !proc.WatchAsyncResume("origin", "continue") {
				t.Fatal("live probe did not register its handoff")
			}
			send := func(params []byte) {
				t.Helper()
				if err := proc.handleSessionUpdate(params); err != nil {
					t.Fatal(err)
				}
			}
			sendText := func(text string) {
				t.Helper()
				send(
					[]byte(
						`{"sessionId":"sess-boundary","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"` + text + `"}}}`,
					),
				)
			}
			progress := func() {
				if !tc.noStatus {
					send(codexThreadIdleUpdate(t, "active"))
				}
				sendText("first")
				sendText("second")
			}
			if tc.steer {
				progress()
			}
			if !tc.noStatus {
				send(codexThreadIdleUpdate(t, "idle"))
			}
			if tc.beforeDetach {
				progress()
				if tc.nextAnswer != "" {
					wantAnswer = tc.nextAnswer
					if !proc.WatchAsyncResume("origin", wantAnswer) {
						t.Fatal("second answer lost the original handoff")
					}
				}
			}
			if calls != 0 {
				t.Fatal("attached before the original turn ended")
			}
			proc.endPrompt(old)
			if !tc.beforeDetach && tc.beforeSettle && !tc.oversized {
				progress()
			}
			if tc.overflow || tc.oversized {
				update := codexThreadIdleUpdate(t, "active")
				if tc.oversized {
					update = append(update, strings.Repeat(" ", defaultIngestMaxBytes)...)
				} else {
					for i := 3; i < defaultIngestCapacity; i++ {
						sendText("x")
					}
				}
				for _, params := range [][]byte{update, codexThreadIdleUpdate(t, "idle")} {
					if err := proc.handleSessionUpdate(params); !errors.Is(err, ErrIngestSaturated) {
						t.Errorf("overflow notification returned %v, want saturation", err)
					}
				}
			}
			settle := func(ctx context.Context, p *AgentProcess, answer string) error {
				return proc.asyncElicitationResolved(ctx, p, answer)
			}
			proc.SettleAsyncResume("stale-turn", settle)
			if calls != 0 {
				t.Fatal("attached while the original hosted run was still present")
			}
			proc.SettleAsyncResume("origin", settle)
			reserved := calls == 1
			if !tc.beforeSettle && !tc.steer {
				progress()
			}
			proc.SettleAsyncResume("origin", settle)
			switch {
			case tc.steer:
				if calls != 0 || proc.currentPrompt() != nil {
					t.Fatal("live steer created another run")
				}
				resumed = old.events
			case calls != 1 || resumed == nil:
				t.Fatalf("expected one external run, got %d attachments", calls)
			case !tc.overflow && !tc.oversized:
				if current := proc.currentPrompt(); current == nil || current.runID != "resumed-run" {
					t.Fatal("resumed sink lost ownership")
				}
			}
			if reserved != tc.beforeSettle {
				t.Fatalf("used reserved admission = %v, want %v", reserved, tc.beforeSettle)
			}
			wantTurn := "resumed"
			if tc.steer {
				wantTurn = "origin"
			}
			// The ingest gate can combine adjacent chunks. Drain the complete stream
			// to catch duplicate text as well as a missing or misrouted chunk.
			if !tc.steer {
				proc.endPrompt(proc.currentPrompt())
				for _, event := range collectEvents(t, old.events) {
					if event.Type == EventTypeAgentMessage {
						t.Fatalf("the original run received resumed text %q", event.Text)
					}
				}
			}
			var text strings.Builder
			var failed bool
			for _, event := range collectEvents(t, resumed) {
				if failed || event.Type == EventTypeDone {
					t.Fatalf("unexpected terminal sequence in resumed stream: %s", event.Type)
				}
				if event.Type == EventTypeError {
					if event.TurnID != wantTurn || event.Failure == nil ||
						event.Failure.Kind != store.FailureTransport ||
						event.Error != ErrIngestSaturated.Error() {
						t.Fatalf("unexpected resumed failure: %+v", event)
					}
					failed = true
				}
				if event.Type != EventTypeAgentMessage {
					continue
				}
				if event.TurnID != wantTurn {
					t.Fatalf("got %q on %q, want turn %q", event.Text, event.TurnID, wantTurn)
				}
				text.WriteString(event.Text)
			}
			wantText := "firstsecond"
			if tc.overflow {
				wantText += strings.Repeat("x", defaultIngestCapacity-3)
			} else if tc.oversized {
				wantText = ""
			}
			if got := text.String(); got != wantText || failed != (tc.overflow || tc.oversized) {
				t.Fatalf("resumed stream contains %d bytes and failure=%t, want %d bytes and failure=%t",
					len(got), failed, len(wantText), tc.overflow || tc.oversized)
			}
			if proc.idleUpdatesDropped.Load() != 0 {
				t.Fatal("dropped an update at the boundary")
			}
		})
	}
}
