package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// asyncResumeHandoff bridges Accept and the adapter's decision to steer or
// start a turn. The process owns one thread. Concurrent answers to that thread
// share the next run, with the latest answer as the recovery prompt.
type asyncResumeHandoff struct {
	turnID     string
	originRun  string
	ready      chan struct{}
	answer     string
	expiry     *time.Timer
	attach     asyncResumeHandler
	sink       *activePromptState
	delivering bool
	continued  bool
	updates    []stagedSessionUpdate
	size       int
	failure    error
	order      sessionStateOrder
}

type stagedSessionUpdate struct {
	params json.RawMessage
	state  bool
}

func (h *asyncResumeHandoff) hasOutput() bool {
	return len(h.updates) > 0 || h.failure != nil
}

// WatchAsyncResume registers the answer on the exact sink the session probed.
// A false result makes admission retry before it returns Accept to the adapter.
func (p *AgentProcess) WatchAsyncResume(turnID, answer string) bool {
	p.promptMu.Lock()
	defer p.promptMu.Unlock()
	active := p.activePrompt
	if active == nil || active.turnID != turnID {
		return false
	}
	active.sendMu.Lock()
	defer active.sendMu.Unlock()
	if active.closed || active.finishing.Load() {
		return false
	}
	if pending := p.asyncResume; pending != nil {
		if pending.delivering {
			return false
		}
		if pending.hasOutput() {
			if pending.turnID != turnID {
				return false
			}
			pending.answer = answer
			return true
		}
	}
	p.clearAsyncResumeLocked()
	pending := &asyncResumeHandoff{
		turnID: turnID, originRun: active.runID, answer: answer, ready: make(chan struct{}),
	}
	p.asyncResume = pending
	startup := defaultExternalBoundaryConfig().startup
	if boundary := active.externalBoundary.Load(); boundary != nil {
		startup = boundary.cfg.startup
	}
	pending.expiry = time.AfterFunc(startup, func() {
		p.promptMu.Lock()
		defer p.promptMu.Unlock()
		if p.asyncResume == pending && !pending.hasOutput() && !pending.delivering {
			p.clearAsyncResumeLocked()
		}
	})
	return true
}

// A replay in progress owns its in-flight update and the entire tail.
// Otherwise the caller drains the retired state after it releases promptMu.
func (p *AgentProcess) clearAsyncResumeLocked() *asyncResumeHandoff {
	pending := p.asyncResume
	if pending != nil {
		pending.expiry.Stop()
		if pending.sink == nil {
			close(pending.ready)
		}
		p.asyncResume = nil
		if pending.order.done != nil || len(pending.updates) == 0 {
			return nil
		}
		pending.order = p.orderSessionStateLocked()
	}
	return pending
}

// AwaitAsyncResume waits only for a confirmed new turn on this exact run.
// A live steer keeps its existing binding. An abandoned transfer must not
// send a waiting terminal call to an unrelated prompt.
func (p *AgentProcess) AwaitAsyncResume(ctx context.Context, originRun string) (string, int64, bool) {
	p.promptMu.RLock()
	pending := p.asyncResume
	if originRun == "" || pending == nil ||
		(!pending.delivering && (pending.originRun != originRun || !pending.hasOutput())) {
		// Replay may have completed since the hosted server read its bind.
		active := p.activePrompt
		p.promptMu.RUnlock()
		return active.completedResume(ctx, originRun)
	}
	p.promptMu.RUnlock()

	select {
	case <-ctx.Done():
		return "", 0, true
	case <-pending.ready:
	}
	p.promptMu.RLock()
	defer p.promptMu.RUnlock()
	sink := pending.sink
	if sink == nil || sink != p.activePrompt || pending.failure != nil || ctx.Err() != nil ||
		sink.promptContext.Err() != nil {
		return "", 0, true
	}
	// BindRun can expose the successor before the manager finishes publishing it.
	// Accept only either endpoint of this transfer.
	if originRun != pending.originRun && originRun != sink.runID {
		return "", 0, true
	}
	return sink.runID, sink.generation, true
}

// A live successor already owns its binding. Reject either endpoint of
// a canceled transfer until the hosted server can detach the old binding.
func (a *activePromptState) completedResume(ctx context.Context, originRun string) (string, int64, bool) {
	if a == nil || a.resumedFrom == "" || (a.resumedFrom != originRun && a.runID != originRun) {
		return "", 0, false
	}
	if ctx.Err() != nil || a.promptContext.Err() != nil {
		return "", 0, true
	}
	if a.resumedFrom == originRun {
		return a.runID, a.generation, true
	}
	return "", 0, false
}

func resumeProgress(kind string) bool {
	return kind == sessionUpdateAgentMessage || kind == sessionUpdateAgentThought || kind == EventTypeToolCall
}

// Select the owner before decoding the payload or observing approval metadata.
// The captured handoff can become a live sink, but a different prompt cannot
// inherit its events.
type sessionUpdateTarget struct {
	sink    *activePromptState
	handoff *asyncResumeHandoff
	stage   bool
}

func (p *AgentProcess) captureSessionTarget(update *boundSessionUpdate) sessionUpdateTarget {
	p.promptMu.RLock()
	defer p.promptMu.RUnlock()
	active, pending := p.activePrompt, p.asyncResume
	return sessionUpdateTarget{
		sink: active, handoff: pending,
		stage: pending != nil && pending.shouldStage(active, update.raw.Update, update.kind),
	}
}

// Stage notifications for a new turn without blocking the origin RPC.
// The SDK waits for earlier notifications before it returns that RPC.
func (p *AgentProcess) routeBoundSessionUpdate(target sessionUpdateTarget, update *boundSessionUpdate) error {
	if err := p.observeBoundSessionState(update); err != nil {
		return err
	}
	active, pending := target.sink, target.handoff
	state := persistentSessionUpdate(update.kind)
	if pending == nil && !state {
		return p.handleBoundSessionUpdate(active, update)
	}
	p.promptMu.Lock()
	if target.stage && p.asyncResume == pending {
		return p.stageResumeLocked(pending, update)
	}
	if target.stage {
		// Replay finished during observation. Only its live successor
		// can own the event. Retired state still belongs to the session.
		active = pending.deliveredSink(p.activePrompt)
		if active == nil && !state {
			p.promptMu.Unlock()
			return nil
		}
	} else if pending != nil && active != nil && resumeProgress(update.kind) {
		pending.continued = true
	}
	var order sessionStateOrder
	if state {
		order = p.orderSessionStateLocked()
	}
	p.promptMu.Unlock()
	if state {
		defer close(order.done)
		order.wait()
	}
	return p.handleBoundSessionUpdate(active, update)
}

// The process can retire the queue before it detaches the sink. Only a
// successful drain clears the replay flag. The caller holds promptMu.
func (h *asyncResumeHandoff) deliveredSink(current *activePromptState) *activePromptState {
	sink := h.sink
	if sink == nil || sink != current || sink.promptContext.Err() != nil ||
		sink.externalBoundary.Load().replaying.Load() {
		return nil
	}
	return sink
}

// stageResumeLocked takes ownership of promptMu and releases it before delivery.
func (p *AgentProcess) stageResumeLocked(pending *asyncResumeHandoff, update *boundSessionUpdate) error {
	params, kind := update.params, update.kind
	if !pending.hasOutput() && !pending.delivering {
		// Reject malformed notifications before they can create a run.
		if _, err := update.decode(); err != nil {
			p.promptMu.Unlock()
			return fmt.Errorf("acp: decode async resume notification: %w", err)
		}
	}
	if pending.failure != nil || len(pending.updates) >= defaultIngestCapacity ||
		len(params) > defaultIngestMaxBytes-pending.size {
		return p.saturateResumeLocked(pending, params, kind)
	}
	pending.updates = append(
		pending.updates,
		stagedSessionUpdate{params: bytes.Clone(params), state: persistentSessionUpdate(kind)},
	)
	pending.size += len(params)
	p.promptMu.Unlock()
	p.deliverAsyncResume(pending.turnID, nil)
	return nil
}

// Saturation closes turn admission. Apply session state in order while
// the origin RPC can still receive notifications.
func (p *AgentProcess) saturateResumeLocked(h *asyncResumeHandoff, params json.RawMessage, kind string) error {
	first := h.failure == nil
	h.failure = ErrIngestSaturated
	var state []json.RawMessage
	if first && h.order.done == nil {
		// No consumer owns this batch yet. Leave the admitted turn content
		// for normal replay, including its terminal saturation failure.
		kept := h.updates[:0]
		for _, update := range h.updates {
			if update.state {
				state = append(state, update.params)
				h.size -= len(update.params)
			} else {
				kept = append(kept, update)
			}
		}
		clear(h.updates[len(kept):])
		h.updates = kept
	}
	if persistentSessionUpdate(kind) {
		state = append(state, params)
	}
	var order sessionStateOrder
	if len(state) != 0 {
		order = p.orderSessionStateLocked()
	}
	p.promptMu.Unlock()
	if order.done != nil {
		p.drainSaturatedState(order, h, state)
	}
	if first {
		p.deliverAsyncResume(h.turnID, nil)
	}
	return ErrIngestSaturated
}

func (p *AgentProcess) drainSaturatedState(order sessionStateOrder, h *asyncResumeHandoff, state []json.RawMessage) {
	defer close(order.done)
	order.wait()
	for _, update := range state {
		p.applyResumeUpdate(h, update)
	}
}

func (h *asyncResumeHandoff) shouldStage(active *activePromptState, raw json.RawMessage, kind string) bool {
	// User echoes have no turn event or persistent state to replay.
	if kind == sessionUpdateUserMessage {
		return false
	}
	if h.hasOutput() || h.delivering {
		return true
	}
	if kind == sessionUpdateSessionInfo && codexThreadStatusType(raw) == codexThreadActive {
		return active == nil || active.codexIdle || active.finishing.Load()
	}
	return active == nil && resumeProgress(kind) && !h.continued
}

type asyncResumeHandler func(context.Context, *AgentProcess, string) error

// SettleAsyncResume gives buffered output priority while the completed turn
// still owns the session. Late updates must use the same predecessor check.
func (p *AgentProcess) SettleAsyncResume(turnID string, attach asyncResumeHandler) {
	p.deliverAsyncResume(turnID, attach)
}

// A non-nil handler marks the session settlement boundary. Only the pump
// can wait for detach. A notification must never block the RPC it precedes.
func (p *AgentProcess) deliverAsyncResume(turnID string, attach asyncResumeHandler) {
	p.promptMu.Lock()
	pending := p.asyncResume
	if pending == nil || pending.turnID != turnID || pending.delivering {
		p.promptMu.Unlock()
		return
	}
	if attach != nil {
		pending.attach = attach
	}
	owner := p.activePrompt
	if pending.attach == nil || !pending.hasOutput() || (owner != nil && (attach == nil || owner.turnID != turnID)) {
		p.promptMu.Unlock()
		return
	}
	pending.delivering = true
	p.promptMu.Unlock()

	if ctx := p.processCtx; ctx != nil {
		if owner != nil {
			select {
			case <-owner.detached:
			case <-ctx.Done():
			}
		}
		if ctx.Err() == nil && p.notifyAsyncElicitationResolved(ctx, pending.answer, pending.attach) {
			p.promptMu.Lock()
			if p.asyncResume != pending {
				p.promptMu.Unlock()
				return
			}
			pending.order = p.orderSessionStateLocked()
			if pending.sink == nil {
				p.clearAsyncResumeLocked()
			} else if boundary := pending.sink.externalBoundary.Load(); !boundary.startupClockStarted.Load() {
				// The attach callback has returned, including any turn.start hook.
				boundary.startStartupClock()
			}
			p.promptMu.Unlock()
			p.drainAsyncResume(pending)
			return
		}
	}
	p.AbortAsyncResume(turnID)
}

// AbortAsyncResume retires a failed handoff without opening a replacement
// run. Bound-session changes still apply even when no turn can own the text.
func (p *AgentProcess) AbortAsyncResume(turnID string) bool {
	p.promptMu.Lock()
	pending := p.asyncResume
	if pending == nil || pending.turnID != turnID || pending.sink != nil {
		p.promptMu.Unlock()
		return false
	}
	retired := p.clearAsyncResumeLocked()
	p.promptMu.Unlock()
	p.drainAsyncResume(retired)
	return retired != nil
}

// Keep one consumer through detach. A retired batch can update the session
// but cannot send turn content to a replacement prompt.
func (p *AgentProcess) drainAsyncResume(pending *asyncResumeHandoff) {
	if pending == nil {
		return
	}
	defer close(pending.order.done)
	pending.order.wait()
	for {
		p.promptMu.Lock()
		if len(pending.updates) == 0 {
			if p.asyncResume == pending {
				if sink := pending.sink; sink != nil && p.activePrompt == sink {
					if pending.failure != nil {
						sink.failIngest(pending.failure)
					} else {
						sink.externalBoundary.Load().replaying.Store(false)
					}
				}
				p.clearAsyncResumeLocked()
			}
			p.promptMu.Unlock()
			return
		}
		update := pending.updates[0].params
		pending.updates[0] = stagedSessionUpdate{}
		pending.updates = pending.updates[1:]
		pending.size -= len(update)
		p.promptMu.Unlock()
		p.applyResumeUpdate(pending, update)
	}
}

func (p *AgentProcess) applyResumeUpdate(pending *asyncResumeHandoff, update json.RawMessage) {
	if err := p.routeSessionNotification(update, pending); err != nil {
		p.usageLogger().Warn("acp: decode resumed session update", "error", err)
	}
}
