package acp

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"go.opentelemetry.io/otel/trace"
)

// externalTurnEventBuffer sizes the event channel for a provider-started turn
// that Compozy attaches to without sending a session/prompt. The session pump
// consumes the channel continuously; the ingest gate carries the larger
// backlog, so the default prompt buffer is sufficient.
const externalTurnEventBuffer = defaultPromptBufSize

// BeginExternalTurn publishes an active prompt sink for a turn the provider
// starts on the bound ACP session on its own. Today this is the Codex async
// clarify reply: after the operator answers a request_user_input_async card,
// codex-acp steers a new Codex turn inside its app-server from the elicitation
// response instead of continuing the original prompt turn.
//
// It mirrors Driver.Prompt's sink lifecycle (beginPromptForRun plus the ingest
// forwarder) but never sends a session/prompt request — the resumed turn is
// already running adapter-side. Without this sink, emitPromptEvent drops the
// resumed turn's session/update events (so they never reach the transcript)
// and the hosted MCP bind has no run identity for its terminal tools.
//
// The returned channel carries translated AgentEvents exactly like a Prompt
// turn's channel. The caller owns consumption and must invoke the returned
// finish once the terminal event has been processed (or on abandonment).
// Finish is idempotent, tears the sink down, and closes the channel.
func (p *AgentProcess) BeginExternalTurn(
	ctx context.Context,
	turnID string,
	runID string,
	generation int64,
) (<-chan AgentEvent, func(), error) {
	return p.beginExternalTurn(ctx, turnID, runID, generation, defaultExternalBoundaryConfig())
}

// ActivePromptTurnID reports the turn id of the process's currently published
// prompt sink, or "" when no prompt/external turn is active. The session layer
// uses it to distinguish an async answer that joins a live turn via turn/steer
// from one that starts a new turn after the session went idle.
func (p *AgentProcess) ActivePromptTurnID() string {
	id, _ := p.ActivePromptState()
	return id
}

// ActivePromptState reports the current sink's turn id and whether it is no
// longer a safe owner for a newly accepted async answer. The second value is
// true when terminal admission has already closed (the terminal event
// committed but the sink may not yet be detached) OR when runPrompt has
// received the session/prompt response and is only draining trailing updates
// (finishing): Driver.Steer rejects injections in that window too, and the
// sink is detached immediately afterwards, so a continuation steered into it
// would lose events and run binding (#2220 Greptile P1).
func (p *AgentProcess) ActivePromptState() (string, bool) {
	if p == nil {
		return "", false
	}
	p.promptMu.RLock()
	active := p.activePrompt
	p.promptMu.RUnlock()
	if active == nil {
		return "", false
	}
	active.sendMu.Lock()
	closed := active.closed
	active.sendMu.Unlock()
	terminal := closed || active.finishing.Load()
	return active.turnID, terminal
}

// StartExternalTurnStartupClock anchors the unarmed startup deadline for the
// active external sink of turnID. The session calls it once the pre-Accept
// turn.start hook has completed, so the hook's duration does not consume the
// adapter's start budget. A no-op when the turn no longer owns the process or
// has no boundary.
func (p *AgentProcess) StartExternalTurnStartupClock(turnID string) {
	if p == nil {
		return
	}
	p.promptMu.RLock()
	active := p.activePrompt
	p.promptMu.RUnlock()
	if active == nil || active.turnID != turnID {
		return
	}
	if boundary := active.externalBoundary.Load(); boundary != nil {
		boundary.startStartupClock()
	}
}

// beginExternalTurn is BeginExternalTurn with tunable boundary timing; tests
// use it to keep the terminal-boundary cases fast and deterministic.
func (p *AgentProcess) beginExternalTurn(
	ctx context.Context,
	turnID string,
	runID string,
	generation int64,
	cfg externalBoundaryConfig,
) (<-chan AgentEvent, func(), error) {
	if p == nil {
		return nil, nil, errors.New("acp: agent process is required")
	}
	if ctx == nil {
		return nil, nil, errors.New("acp: context is required")
	}
	if err := ctx.Err(); err != nil {
		// Do not publish a sink for a context that is already canceled: the
		// boundary would only detach it immediately and the caller would see a
		// successful open followed by an empty closed stream (#2220 review).
		return nil, nil, fmt.Errorf("acp: begin external turn: %w", err)
	}
	promptCtx, cancel := context.WithCancel(ctx)
	active, err := p.beginPromptForRun(
		promptCtx,
		turnID,
		runID,
		generation,
		trace.SpanContextFromContext(ctx),
		externalTurnEventBuffer,
		cancel,
	)
	if err != nil {
		cancel()
		return nil, nil, fmt.Errorf("acp: begin external turn: %w", err)
	}
	boundary := newExternalTurnBoundary(p, active, cfg)
	active.externalBoundary.Store(boundary)
	go boundary.run(promptCtx)
	var finishOnce sync.Once
	finish := func() {
		finishOnce.Do(func() {
			// The pump has exited by the time finish runs, so its consumer is
			// gone; release a forwarder blocked on a full channel before joining
			// it. This must not be tied to endPrompt's early detached signal,
			// which fires while the pump is still draining.
			active.abandonForwarder()
			p.endPrompt(active)
			cancel()
			// Join the boundary goroutine so cleanup cannot return while it
			// may still emit a terminal event (#2220). endPrompt/cancel release
			// its select, so this cannot block.
			<-boundary.runDone
			// Join the forwarder too: abandon releases a blocked send, and its
			// defer closes events before forwardDone, so after this the returned
			// stream is fully closed (#2220 review).
			if active.forwardDone != nil {
				<-active.forwardDone
			}
		})
	}
	return active.events, finish, nil
}
