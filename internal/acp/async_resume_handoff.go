package acp

import (
	"bytes"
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
	settled    bool
	delivering bool
	continued  bool
	updates    []json.RawMessage
	size       int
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
	if pending := p.asyncResume; pending != nil && pending.turnID == turnID && len(pending.updates) != 0 {
		return true
	}
	p.clearAsyncResumeLocked()
	pending := &asyncResumeHandoff{turnID: turnID, answer: answer}
	p.asyncResume = pending
	pending.expiry = time.AfterFunc(externalTurnStartTimeout, func() {
		p.promptMu.Lock()
		defer p.promptMu.Unlock()
		if p.asyncResume == pending && len(pending.updates) == 0 && !pending.delivering {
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

// stageAsyncResume holds only the new turn's bound notifications. Never block
// a notification on the old RPC. The SDK waits for earlier notifications
// before it returns that RPC. Use the same memory limits as prompt ingest.
func (p *AgentProcess) stageAsyncResume(params, raw json.RawMessage, kind string) (bool, error) {
	p.promptMu.RLock()
	pending := p.asyncResume
	p.promptMu.RUnlock()
	if pending == nil {
		return false, nil
	}
	status := ""
	if kind == sessionUpdateSessionInfo {
		status = codexThreadStatusType(raw)
	}
	p.promptMu.Lock()
	if p.asyncResume != pending {
		p.promptMu.Unlock()
		return false, nil
	}
	if len(pending.updates) == 0 && !pending.delivering {
		owner := p.activePrompt
		progress := kind == sessionUpdateAgentMessage || kind == sessionUpdateAgentThought || kind == EventTypeToolCall
		next := status == codexThreadActive && (owner == nil || owner.codexIdle || owner.finishing.Load())
		startAfterDetach := owner == nil && progress && !pending.continued
		if !next && !startAfterDetach {
			if owner != nil && progress {
				pending.continued = true
			}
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
		p.promptMu.Unlock()
		return false, ErrIngestSaturated
	}
	pending.updates = append(pending.updates, bytes.Clone(params))
	pending.size += len(params)
	p.promptMu.Unlock()
	p.deliverAsyncResume(pending.turnID)
	return true, nil
}

// SettleAsyncResume releases the session side of the handoff only after the
// old hosted binding and exclusive prompt slot have both been released.
func (p *AgentProcess) SettleAsyncResume(turnID string) {
	p.promptMu.Lock()
	pending := p.asyncResume
	if pending == nil || pending.turnID != turnID {
		p.promptMu.Unlock()
		return
	}
	pending.settled = true
	p.promptMu.Unlock()
	p.deliverAsyncResume(turnID)
}

// The last of sink detach, prompt settlement, and new-turn activity owns
// attachment. Keep staging during setup and replay so updates stay in order.
func (p *AgentProcess) deliverAsyncResume(turnID string) {
	p.promptMu.Lock()
	pending := p.asyncResume
	if pending == nil || pending.turnID != turnID || !pending.settled ||
		pending.delivering || len(pending.updates) == 0 || p.activePrompt != nil {
		p.promptMu.Unlock()
		return
	}
	pending.delivering = true
	p.promptMu.Unlock()

	if p.processCtx != nil && p.processCtx.Err() == nil {
		p.notifyAsyncElicitationResolved(p.processCtx, pending.answer)
	}
	for {
		p.promptMu.Lock()
		if p.asyncResume != pending {
			p.promptMu.Unlock()
			return
		}
		if p.activePrompt == nil || len(pending.updates) == 0 {
			p.clearAsyncResumeLocked()
			p.promptMu.Unlock()
			return
		}
		batch := pending.updates
		pending.updates = nil
		pending.size = 0
		p.promptMu.Unlock()
		for _, update := range batch {
			if err := p.routeSessionNotification(update, true); err != nil {
				p.usageLogger().Warn("acp: decode resumed session update", "error", err)
			}
		}
	}
}
