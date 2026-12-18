package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
)

// asyncResumeHandoff bridges Accept and the adapter's decision to steer or
// start a turn. The process owns one thread. Concurrent answers to that thread
// share the next run, with the latest answer as the recovery prompt.
type asyncResumeHandoff struct {
	turnID     string
	answer     string
	expiry     *time.Timer
	attach     asyncResumeHandler
	sink       *activePromptState
	delivering bool
	continued  bool
	updates    []json.RawMessage
	size       int
	failure    error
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
		if pending.turnID == turnID && pending.hasOutput() {
			pending.answer = answer
			return true
		}
	}
	p.clearAsyncResumeLocked()
	pending := &asyncResumeHandoff{turnID: turnID, answer: answer}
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

func (p *AgentProcess) clearAsyncResumeLocked() {
	if pending := p.asyncResume; pending != nil {
		pending.expiry.Stop()
		p.asyncResume = nil
	}
}

// startsTurn distinguishes a live steer from the first update of a new run.
// The caller holds promptMu.
func (h *asyncResumeHandoff) startsTurn(owner *activePromptState, status, kind string) bool {
	if status == codexThreadActive && (owner == nil || owner.codexIdle || owner.finishing.Load()) {
		return true
	}
	progress := kind == sessionUpdateAgentMessage || kind == sessionUpdateAgentThought || kind == EventTypeToolCall
	if owner != nil && progress {
		h.continued = true
	}
	return owner == nil && progress && !h.continued
}

// stageAsyncResume holds only the new turn's bound notifications. Never block
// a notification on the old RPC. The SDK waits for earlier notifications
// before it returns that RPC. Use the same memory limits as prompt ingest.
func (p *AgentProcess) stageAsyncResume(
	pending *asyncResumeHandoff, params, raw json.RawMessage, kind string,
) (bool, error) {
	status := ""
	if kind == sessionUpdateSessionInfo {
		status = codexThreadStatusType(raw)
	}
	p.promptMu.Lock()
	if p.asyncResume != pending {
		p.promptMu.Unlock()
		return false, nil
	}
	if pending.failure != nil {
		p.promptMu.Unlock()
		return true, pending.failure
	}
	if !pending.hasOutput() && !pending.delivering {
		if !pending.startsTurn(p.activePrompt, status, kind) {
			p.promptMu.Unlock()
			return false, nil
		}
		// Reject malformed notifications before they can create a run.
		var notification acpsdk.SessionNotification
		if err := json.Unmarshal(params, &notification); err != nil {
			p.promptMu.Unlock()
			return false, fmt.Errorf("acp: decode async resume notification: %w", err)
		}
	}
	if len(pending.updates) >= defaultIngestCapacity || len(params) > defaultIngestMaxBytes-pending.size {
		// Notification errors do not terminate the SDK stream. Preserve the
		// failure even if the first update exceeds the entire byte budget.
		pending.failure = ErrIngestSaturated
		p.promptMu.Unlock()
		p.deliverAsyncResume(pending.turnID, nil)
		return true, ErrIngestSaturated
	}
	pending.updates = append(pending.updates, bytes.Clone(params))
	pending.size += len(params)
	p.promptMu.Unlock()
	p.deliverAsyncResume(pending.turnID, nil)
	return true, nil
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
			p.replayAsyncResume(pending)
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
	p.clearAsyncResumeLocked()
	p.promptMu.Unlock()
	for _, update := range pending.updates {
		if err := p.routeSessionNotification(update, pending); err != nil {
			p.usageLogger().Warn("acp: decode session update after resume failure", "error", err)
		}
	}
	return len(pending.updates) != 0
}

// Keep staging during setup and replay so notifications stay in order.
func (p *AgentProcess) replayAsyncResume(pending *asyncResumeHandoff) {
	for {
		p.promptMu.Lock()
		if p.asyncResume != pending {
			p.promptMu.Unlock()
			return
		}
		sink := pending.sink
		if sink == nil || p.activePrompt != sink || len(pending.updates) == 0 {
			if sink != nil && p.activePrompt == sink && pending.failure != nil {
				sink.failIngest(pending.failure)
			}
			p.clearAsyncResumeLocked()
			p.promptMu.Unlock()
			return
		}
		batch := pending.updates
		pending.updates = nil
		pending.size = 0
		p.promptMu.Unlock()
		for _, update := range batch {
			if p.currentPrompt() != sink {
				return
			}
			if err := p.routeSessionNotification(update, pending); err != nil {
				p.usageLogger().Warn("acp: decode resumed session update", "error", err)
			}
		}
	}
}
