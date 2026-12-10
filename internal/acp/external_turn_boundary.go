package acp

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/compozy/compozy/internal/store"
)

// Timing for the host-synthesized terminal boundary of an adapter-started
// external turn (#2170).
//
// codex-acp 2.x maps the app-server thread/status/changed notification to a
// session_info_update carrying _meta.codex.threadStatus; on ACP v1 the idle
// status is the deterministic end-of-turn report (the v2-only stopReason state
// update is not sent). Once that idle status is seen, wait a short quiet settle
// so trailing tool results / usage updates are admitted before Done.
const (
	externalTurnIdleSettle = time.Second
	// externalTurnQuietFallback covers adapters/versions that do not emit the
	// codex threadStatus idle report. It is deliberately long and requires real
	// turn activity plus no open tool call: a slow first token or a long
	// model reasoning gap must not be mistaken for the end of the turn. The
	// codex target always takes the deterministic idle fast path, so this is
	// only a last-resort safety net.
	externalTurnQuietFallback = 5 * time.Minute
	// externalTurnStartTimeout bounds a resume attachment that never shows any
	// sign of starting (the accept was delivered but codex did not steer a
	// turn). Without it such a sink would pin the session slot and run bind
	// until process/session teardown. The codex "active" status arms the
	// detector within seconds of steering, so this is only for a dead start.
	externalTurnStartTimeout = 2 * time.Minute
	externalTurnBoundaryTick = 50 * time.Millisecond
)

// externalBoundaryConfig tunes the boundary detector. Production uses
// defaultExternalBoundaryConfig; tests shrink the windows for fast, deterministic
// cases.
type externalBoundaryConfig struct {
	settle   time.Duration
	fallback time.Duration
	startup  time.Duration
	tick     time.Duration
	now      func() time.Time
}

func defaultExternalBoundaryConfig() externalBoundaryConfig {
	return externalBoundaryConfig{
		settle:   externalTurnIdleSettle,
		fallback: externalTurnQuietFallback,
		startup:  externalTurnStartTimeout,
		tick:     externalTurnBoundaryTick,
		now:      time.Now,
	}
}

func (c externalBoundaryConfig) normalized() externalBoundaryConfig {
	if c.settle <= 0 {
		c.settle = externalTurnIdleSettle
	}
	if c.fallback <= 0 {
		c.fallback = externalTurnQuietFallback
	}
	if c.startup <= 0 {
		c.startup = externalTurnStartTimeout
	}
	if c.tick <= 0 {
		c.tick = externalTurnBoundaryTick
	}
	if c.now == nil {
		c.now = time.Now
	}
	return c
}

// externalTurnBoundary decides when an adapter-started turn with no client
// session/prompt RPC has ended. It is installed only on external-turn sinks;
// ordinary Prompt turns synthesize Done from the prompt RPC response.
type externalTurnBoundary struct {
	proc   *AgentProcess
	active *activePromptState
	cfg    externalBoundaryConfig

	// runDone closes when the run goroutine exits, so cleanup can join it
	// instead of leaving an untracked goroutine that may still emit.
	runDone chan struct{}

	lastActivityNano atomic.Int64
	// attachedAtNano is the single attachment time used only for the unarmed
	// startup deadline. Ignored/stale updates renew lastActivityNano for the
	// armed quiet window but must not push out the "never started" timeout.
	attachedAtNano atomic.Int64
	// startupClockStarted gates the unarmed startup deadline. It stays false
	// until the host finishes the pre-Accept turn.start hook and calls
	// startStartupClock, so a slow synchronous hook cannot consume the startup
	// budget or close the sink before the adapter is signaled (#2220 review).
	startupClockStarted atomic.Bool
	armed               atomic.Bool
	idleSeen            atomic.Bool
	finished            atomic.Bool
}

func newExternalTurnBoundary(
	proc *AgentProcess,
	active *activePromptState,
	cfg externalBoundaryConfig,
) *externalTurnBoundary {
	cfg = cfg.normalized()
	b := &externalTurnBoundary{proc: proc, active: active, cfg: cfg, runDone: make(chan struct{})}
	b.lastActivityNano.Store(cfg.now().UnixNano())
	b.attachedAtNano.Store(cfg.now().UnixNano())
	return b
}

// startStartupClock opens the unarmed startup-deadline window and anchors it at
// the current time. The host calls this only after the pre-Accept turn.start
// hook has finished: the sink must exist before the hook, but a slow hook is
// not part of the adapter's start budget and must not trip the timeout.
func (b *externalTurnBoundary) startStartupClock() {
	if b == nil {
		return
	}
	b.attachedAtNano.Store(b.cfg.now().UnixNano())
	b.startupClockStarted.Store(true)
}

// noteEvent records an admitted event for the quiet window and the idle state
// machine. Every event renews the quiet timer.
//
// The codex thread status is the authoritative end-of-turn signal. An idle
// status observed before the resume turn has produced any progress is treated
// as a stale status left by the originating turn and ignored. An "active"
// status proves the steered turn is running and arms the detector. Real
// content/tool progress arms as well; a new tool call/content after a confirmed
// idle invalidates it (more work), while a tool result is merely the
// completion of an outstanding call and does not invalidate a terminal idle.
func (b *externalTurnBoundary) noteEvent(event AgentEvent) {
	if b == nil {
		return
	}
	b.lastActivityNano.Store(b.cfg.now().UnixNano())
	if status := codexThreadStatusType(event.Raw); status != "" {
		switch status {
		case "idle":
			if b.armed.Load() {
				b.idleSeen.Store(true)
			}
		case "active":
			b.armed.Store(true)
			b.idleSeen.Store(false)
		}
		return
	}
	if !isExternalTurnProgressEvent(event.Type) {
		return
	}
	b.armed.Store(true)
	if event.Type != EventTypeToolResult {
		b.idleSeen.Store(false)
	}
}

func isExternalTurnProgressEvent(t string) bool {
	switch t {
	case EventTypeAgentMessage, EventTypeThought, EventTypeToolCall, EventTypeToolResult,
		EventTypePlan, EventTypePermission, EventTypeClarify:
		return true
	default:
		return false
	}
}

// signalIdle records a deterministic provider idle report from the inbound
// handler before the event is admitted. It honors the same armed gate as
// noteEvent so a stale idle cannot arm the terminal state early.
//
// Recording idleSeen and restarting the quiet clock happen together under
// active.sendMu, the same lock complete() rechecks under. Otherwise an idle
// report arriving after a long quiet gap could set idleSeen and let the next
// tick emit Done before the idle update's own admission renewed activity,
// cutting the settle window short and dropping trailing tool results (#2220).
func (b *externalTurnBoundary) signalIdle() {
	if b == nil || b.active == nil {
		return
	}
	b.active.sendMu.Lock()
	defer b.active.sendMu.Unlock()
	if !b.armed.Load() {
		return
	}
	b.idleSeen.Store(true)
	b.lastActivityNano.Store(b.cfg.now().UnixNano())
}

func (b *externalTurnBoundary) run(ctx context.Context) {
	defer close(b.runDone)
	ticker := time.NewTicker(b.cfg.tick)
	defer ticker.Stop()
	// A boundary built without a process (unit tests) has no exit signal.
	var processExited <-chan struct{}
	if b.proc != nil {
		processExited = b.proc.Done()
	}
	for {
		select {
		case <-ctx.Done():
			// Execution/setup cancellation must close the producer gate so the
			// forwarder drains already accepted events and then closes the source;
			// otherwise a persistence pump that survives execution cancellation
			// (manager-owned lifecycle) would wait on an open channel forever.
			// endPrompt closes the ingest gate with Close(nil), which retains
			// queued events for drain and is idempotent with normal completion
			// teardown (#2220).
			if b.proc != nil {
				b.proc.endPrompt(b.active)
			}
			return
		case <-b.active.detached:
			return
		case <-processExited:
			// The adapter process died mid-resume: no prompt RPC will return
			// and the ingest gate is not closed by process exit alone. Inject a
			// terminal failure on this sink so the pump enters recovery/final
			// cleanup instead of waiting for the multi-minute timeout (#2220).
			b.completeProcessExit()
			return
		case <-ticker.C:
			if b.evaluate(b.cfg.now()) && b.complete() {
				return
			}
		}
	}
}

// completeProcessExit finalizes the boundary when its subprocess exits. It is
// fenced like complete: the finished CAS makes it idempotent against a
// concurrent normal Done, and the error is emitted to this boundary's own sink.
func (b *externalTurnBoundary) completeProcessExit() bool {
	if b == nil || b.active == nil || b.proc == nil {
		return false
	}
	active := b.active
	if !b.finished.CompareAndSwap(false, true) {
		return true
	}

	summary := "ACP subprocess exited during active prompt"
	active.sendMu.Lock()
	if !active.closed {
		b.proc.emitEventLocked(active, AgentEvent{
			Type:      EventTypeError,
			SessionID: b.proc.SessionID,
			TurnID:    active.turnID,
			Timestamp: b.cfg.now().UTC(),
			Error:     summary,
			Failure: &store.SessionFailure{
				Kind:    store.FailureProcess,
				Summary: summary,
			},
		})
	}
	// Same terminal-commit lock ordering as complete(): close admission before
	// releasing sendMu so a producer cannot queue behind the process-exit error.
	active.closeAdmissionLocked()
	active.sendMu.Unlock()

	b.proc.endPrompt(active)
	return true
}

// evaluate reports whether the terminal boundary has been reached.
//
// The idle branch treats the codex idle status as authoritative once the turn
// is armed and the settle window elapsed. It deliberately does not block on
// outstanding tool projections: codex-acp v1 silently clears unmatched tool
// calls at turn/completed instead of emitting results, so waiting on them
// could leak the run slot forever. The settle/quiet window still lets trailing
// results land first.
//
// The fallback branch is for adapters without the idle report: it needs real
// activity, no open tool call, and the long quiet window.
// externalSettleReason identifies which terminal branch the boundary reached.
type externalSettleReason int

const (
	settleNone externalSettleReason = iota
	// settleIdle is an authoritative codex idle after activity and settle.
	settleIdle
	// settleStartupTimeout is an attachment that never armed: the steer was
	// dropped or never started. It is reported as a timeout, not a clean turn.
	settleStartupTimeout
	// settleFallback is the long quiet window without an idle report.
	settleFallback
)

func (b *externalTurnBoundary) evaluate(now time.Time) bool {
	if b == nil || b.finished.Load() {
		return false
	}

	return b.settleReason(now, b.active.openToolCallCount()) != settleNone
}

// settleReason reports why the terminal boundary is reached for the given
// open-tool count. openTools must be read under active.sendMu when the caller
// is about to commit, so the decision and the tool projection cannot diverge.
func (b *externalTurnBoundary) settleReason(now time.Time, openTools int) externalSettleReason {
	last := time.Unix(0, b.lastActivityNano.Load())
	quiet := now.Sub(last)
	if b.idleSeen.Load() && b.armed.Load() && quiet >= b.cfg.settle {
		return settleIdle
	}
	if b.startupClockStarted.Load() && !b.armed.Load() &&
		now.Sub(time.Unix(0, b.attachedAtNano.Load())) >= b.cfg.startup {
		// Nothing ever started (steer failed or was dropped): release the slot
		// instead of pinning it until session teardown. The deadline is anchored
		// at attachment, not the last ignored update, so stale idle/metadata
		// events cannot keep pushing it out.
		return settleStartupTimeout
	}
	if b.armed.Load() && !b.idleSeen.Load() && openTools == 0 && quiet >= b.cfg.fallback {
		return settleFallback
	}
	return settleNone
}

// complete injects the terminal event into the boundary's OWN sink, then tears
// the sink down exactly as runPrompt does after its Done. It returns false when
// the settle decision was invalidated by progress admitted in the evaluate→
// commit gap, so the loop re-evaluates; the session goroutine's finish is
// idempotent and re-enters endPrompt.
//
// The re-check and the emission happen under the sink's sendMu, the same lock
// under which admitted events call noteEvent, so a message/active status that
// renews activity cannot be overtaken by the terminal event. The event is sent
// to the captured active rather than re-resolving p.activePrompt, so a stale
// commit for turn A can never deliver A's Done to a newer turn B (#2220).
func (b *externalTurnBoundary) complete() bool {
	if b == nil || b.active == nil {
		return false
	}

	active := b.active
	active.sendMu.Lock()
	if b.finished.Load() {
		active.sendMu.Unlock()
		return true
	}
	reason := b.settleReason(b.cfg.now(), active.openToolCallCountLocked())
	if reason == settleNone {
		active.sendMu.Unlock()
		return false
	}
	if !b.finished.CompareAndSwap(false, true) {
		active.sendMu.Unlock()
		return true
	}
	if !active.closed {
		if reason == settleStartupTimeout {
			b.proc.emitEventLocked(active, b.startupTimeoutEvent(b.cfg.now()))
		} else {
			b.proc.emitEventLocked(active, b.terminalDoneEvent(b.cfg.now()))
		}
	}
	// Close admission while still holding sendMu, so no producer can admit an
	// event after the terminal event is queued and before the gate closes. The
	// gate preserves events already admitted for draining.
	active.closeAdmissionLocked()
	active.sendMu.Unlock()

	// Detach outside sendMu because endPrompt takes it. Its promptMu ownership
	// check only clears p.activePrompt when it still equals this sink, so a
	// newer turn attached in between is left intact. endPrompt's gate close is
	// idempotent here (already closed above).
	b.proc.endPrompt(active)
	return true
}

// terminalDoneEvent builds the synthetic terminal event for this turn,
// carrying merged usage when available and otherwise the missing-evidence
// marker so budget accounting treats it like a prompt RPC completion.
func (b *externalTurnBoundary) terminalDoneEvent(now time.Time) AgentEvent {
	done := AgentEvent{
		Type:             EventTypeDone,
		SessionID:        b.proc.SessionID,
		TurnID:           b.active.turnID,
		Timestamp:        now.UTC(),
		StopReason:       string(acpsdk.StopReasonEndTurn),
		PromptStopReason: PromptStopReasonEndTurn,
	}
	if usage := b.active.snapshotUsage(); !usage.IsZero() {
		done.Usage = &usage
	} else {
		done = done.WithDailyBudgetUsageEvidence(false, true)
	}
	return done
}

// startupTimeoutEvent classifies an attachment that never showed any sign of
// starting as a timeout rather than a clean end_turn, so downstream records
// failure evidence and does not dispatch a successful TurnEnd (#2220). It is
// neither auto-recovered nor fatal in the session layer, so the slot is still
// released without stopping the session.
func (b *externalTurnBoundary) startupTimeoutEvent(now time.Time) AgentEvent {
	summary := "external turn did not start within the attachment timeout"
	return AgentEvent{
		Type:      EventTypeError,
		SessionID: b.proc.SessionID,
		TurnID:    b.active.turnID,
		Timestamp: now.UTC(),
		Error:     summary,
		Failure: &store.SessionFailure{
			Kind:    store.FailureTimeout,
			Summary: summary,
		},
	}
}

// openToolCallCount returns tool calls that have not yet received a result.
// seenToolCalls is guarded by active.sendMu, the same lock every projection
// update takes.
func (a *activePromptState) openToolCallCount() int {
	if a == nil {
		return 0
	}
	a.sendMu.Lock()
	defer a.sendMu.Unlock()
	return a.openToolCallCountLocked()
}

// openToolCallCountLocked is openToolCallCount for callers already holding
// sendMu.
func (a *activePromptState) openToolCallCountLocked() int {
	if a == nil {
		return 0
	}
	open := 0
	for _, projection := range a.seenToolCalls {
		if !projection.hasResult {
			open++
		}
	}
	return open
}

// codexThreadStatusType extracts the codex app-server thread status type
// ("idle", "active", "systemError", ...) from a session_info_update update
// payload. The shape is produced by codex-acp's
// createCodexSessionInfoUpdate({ threadStatus }) on every protocol version.
func codexThreadStatusType(rawUpdate json.RawMessage) string {
	var envelope struct {
		Meta *struct {
			Codex *struct {
				ThreadStatus *struct {
					Type string `json:"type"`
				} `json:"threadStatus"`
			} `json:"codex"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(rawUpdate, &envelope); err != nil || envelope.Meta == nil ||
		envelope.Meta.Codex == nil || envelope.Meta.Codex.ThreadStatus == nil {
		return ""
	}
	return strings.TrimSpace(envelope.Meta.Codex.ThreadStatus.Type)
}

// observeCodexThreadStatus feeds a codex thread status update to the active
// external-turn boundary, if any. Ordinary prompt turns have no boundary and
// ignore it; their termination already comes from the prompt RPC response.
func (p *AgentProcess) observeCodexThreadStatus(rawUpdate json.RawMessage) {
	if codexThreadStatusType(rawUpdate) != "idle" {
		return
	}
	p.promptMu.RLock()
	active := p.activePrompt
	p.promptMu.RUnlock()
	if active != nil {
		if boundary := active.externalBoundary.Load(); boundary != nil {
			boundary.signalIdle()
		}
	}
}
