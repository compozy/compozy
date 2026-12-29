package acp

import "context"

// Prompt-sink ownership and teardown for an active prompt/external-turn state.
// Split out of agent_process_prompt.go to keep production sources within the
// repository's 500-line size limit.

func (p *AgentProcess) publishPromptLocked(ctx context.Context, active *activePromptState) *asyncResumeHandoff {
	var retired *asyncResumeHandoff
	if pending := p.asyncResume; pending != nil && pending.sink != active {
		retired = p.clearAsyncResumeLocked()
	}
	p.activePrompt = active
	p.threadUnused = false
	go p.forwardIngestEvents(context.WithoutCancel(ctx), active)
	return retired
}

func (p *AgentProcess) markThreadCreated() {
	p.promptMu.Lock()
	p.threadUnused = true
	p.promptMu.Unlock()
}

// ThreadUnused reports that this process created its provider thread and sent no prompt to it.
// A provider can keep no record of such a thread, so another process cannot load it.
func (p *AgentProcess) ThreadUnused() bool {
	if p == nil {
		return false
	}
	p.promptMu.RLock()
	defer p.promptMu.RUnlock()
	return p.threadUnused
}

func (p *AgentProcess) endPrompt(active *activePromptState) {
	if active == nil {
		return
	}
	active.cancelClarifications()

	var retired *asyncResumeHandoff
	detached := false
	p.promptMu.Lock()
	if p.activePrompt == active {
		if pending := p.asyncResume; pending != nil && pending.sink == active {
			retired = p.clearAsyncResumeLocked()
		}
		p.activePrompt = nil
		detached = true
	}
	p.promptMu.Unlock()
	if detached {
		close(active.detached)
	}

	active.sendMu.Lock()
	active.closeAdmissionLocked()
	active.sendMu.Unlock()
	p.drainAsyncResume(retired)
	if detached {
		p.deliverAsyncResume(active.turnID, nil)
	}
}

// closeAdmissionLocked marks the sink closed and closes the ingest admission
// gate. The caller must hold active.sendMu. Close(nil) keeps events already
// admitted in the gate so the pump can still drain them; it only rejects new
// admissions. Closing under the terminal commit lock closes the window in which
// a producer could slip an event in after the terminal event was queued but
// before the gate closed (#2220 review).
func (a *activePromptState) closeAdmissionLocked() {
	if a == nil || a.closed {
		return
	}
	a.closed = true
	if a.ingest != nil {
		a.ingest.Close(nil)
	}
}

// abandonForwarder releases the ingest forwarder when its event consumer has
// permanently stopped reading. It is invoked by the external-turn finish
// handle after the session pump has exited, so a blocked send on a full channel
// cannot leak the goroutine. It is deliberately separate from endPrompt's
// detached signal: the boundary calls endPrompt immediately after admitting
// the terminal event while the pump is still draining, and closing detached
// there must not discard the trailing Done.
func (a *activePromptState) abandonForwarder() {
	if a == nil {
		return
	}
	a.abandonOnce.Do(func() {
		close(a.abandoned)
	})
}

func (p *AgentProcess) currentPrompt() *activePromptState {
	p.promptMu.RLock()
	defer p.promptMu.RUnlock()
	return p.activePrompt
}

func (p *AgentProcess) cancelCurrentPrompt() bool {
	p.promptMu.RLock()
	active := p.activePrompt
	p.promptMu.RUnlock()
	if active == nil || active.cancel == nil {
		return false
	}
	active.cancel()
	return true
}

// AbandonForwarderFunc returns a closure that releases the current prompt's
// ingest forwarder when its event consumer has permanently stopped reading.
// The closure captures the active state, so it stays valid after endPrompt
// detaches p.activePrompt. It is nil-safe and idempotent.
func (p *AgentProcess) AbandonForwarderFunc() func() {
	if p == nil {
		return func() {}
	}
	p.promptMu.RLock()
	active := p.activePrompt
	p.promptMu.RUnlock()
	if active == nil {
		return func() {}
	}
	return active.abandonForwarder
}
