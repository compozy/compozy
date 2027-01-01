package session

import (
	"context"
	"errors"
	"strings"
)

// ErrPromptNotActive reports that no authoritative prompt run is published for the session.
var ErrPromptNotActive = errors.New("session: prompt is not active")

// ManagedRunID returns the run that the daemon bound to this prompt.
func ManagedRunID(ctx context.Context) string {
	id, ok := ctx.Value(instanceManagedRunKey{}).(string)
	if !ok {
		return ""
	}
	return id
}

// ActivePromptRun returns the complete identity of the session's active prompt.
func (m *Manager) ActivePromptRun(ctx context.Context, sessionID string) (PromptRunIdentity, error) {
	if ctx == nil {
		return PromptRunIdentity{}, errors.New("session: active prompt context is required")
	}
	if err := ctx.Err(); err != nil {
		return PromptRunIdentity{}, err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return PromptRunIdentity{}, errors.New("session: session id is required")
	}
	m.mu.RLock()
	identity, ok := m.activePromptRuns[target]
	m.mu.RUnlock()
	if !ok {
		return PromptRunIdentity{}, ErrPromptNotActive
	}
	return identity, nil
}

// SetPromptRunObserver reports when an identity becomes active or retires, including failed turns.
// The observer runs after the manager releases its lock.
func (m *Manager) SetPromptRunObserver(observer func(sessionID, runID string, active bool)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.promptRunObserver = observer
}

func (m *Manager) publishOrReplaceActivePromptRun(session *Session, state *promptTurnDispatchState) error {
	identity, err := promptRunIdentity(session, state)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if m.activePromptRuns == nil {
		m.activePromptRuns = make(map[string]PromptRunIdentity)
	}
	current, exists := m.activePromptRuns[identity.SessionID]
	if exists && current.RunID != identity.RunID {
		m.mu.Unlock()
		return ErrPromptInProgress
	}
	m.activePromptRuns[identity.SessionID] = identity
	m.signalPromptActivityLocked()
	observe := m.promptRunObserver
	m.mu.Unlock()
	if observe != nil && !exists {
		observe(identity.SessionID, identity.RunID, true)
	}
	return nil
}

// ErrAsyncResumeGenerationChanged marks that the session runtime generation
// advanced while an async-clarify resume attachment was being published.
var ErrAsyncResumeGenerationChanged = errors.New(
	"session: async clarify resume runtime generation changed before publication",
)

// publishAsyncResumeRunIfCurrent publishes the resume run only when its sampled
// RuntimeGeneration still matches the session's committed generation. The
// generation read and the map insertion happen while holding the session read
// lock, which blocks completeRuntimeTransitionLocked's write increment, so a
// runtime transition cannot interleave between the check and publication. Lock
// order is m.mu -> session.mu, matching publishOrReplaceActivePromptRun.
func (m *Manager) publishAsyncResumeRunIfCurrent(session *Session, state *promptTurnDispatchState) error {
	identity, err := promptRunIdentity(session, state)
	if err != nil {
		return err
	}
	m.mu.Lock()
	session.mu.RLock()
	currentGeneration := session.RuntimeGeneration
	if currentGeneration != state.generation {
		session.mu.RUnlock()
		m.mu.Unlock()
		return ErrAsyncResumeGenerationChanged
	}
	// Test coordination point: still holding session.mu RLock, so a runtime
	// transition cannot commit between the check and the insertion below.
	if m.asyncResumePublishBarrier != nil {
		m.asyncResumePublishBarrier()
	}
	if m.activePromptRuns == nil {
		m.activePromptRuns = make(map[string]PromptRunIdentity)
	}
	current, exists := m.activePromptRuns[identity.SessionID]
	if exists && current.RunID != identity.RunID {
		session.mu.RUnlock()
		m.mu.Unlock()
		return ErrPromptInProgress
	}
	m.activePromptRuns[identity.SessionID] = identity
	m.signalPromptActivityLocked()
	observe := m.promptRunObserver
	session.mu.RUnlock()
	m.mu.Unlock()
	if observe != nil && !exists {
		observe(identity.SessionID, identity.RunID, true)
	}
	return nil
}

func (m *Manager) clearActivePromptRunForState(session *Session, state *promptTurnDispatchState) {
	identity, err := promptRunIdentity(session, state)
	if err == nil {
		m.clearActivePromptRun(session, identity)
	}
}

func (m *Manager) clearActivePromptRun(session *Session, identity PromptRunIdentity) {
	// Retire the route in the same order as clarification commits and delivery.
	session.interactionLifecycleMu.Lock()
	m.mu.Lock()
	current, ok := m.activePromptRuns[identity.SessionID]
	retired := ok && current.RunID == identity.RunID && current.Generation == identity.Generation
	if retired {
		delete(m.activePromptRuns, identity.SessionID)
		m.signalPromptActivityLocked()
	}
	observe := m.promptRunObserver
	m.mu.Unlock()
	session.interactionLifecycleMu.Unlock()
	if retired && observe != nil {
		observe(identity.SessionID, identity.RunID, false)
	}
}

func (m *Manager) activePromptRunSnapshot(sessionID string) (PromptRunIdentity, bool) {
	m.mu.RLock()
	identity, ok := m.activePromptRuns[strings.TrimSpace(sessionID)]
	m.mu.RUnlock()
	return identity, ok
}

func promptRunIdentity(session *Session, state *promptTurnDispatchState) (PromptRunIdentity, error) {
	if session == nil || state == nil {
		return PromptRunIdentity{}, errors.New("session: prompt run identity is unavailable")
	}
	info := session.Info()
	identity := PromptRunIdentity{
		TurnID:      state.turnID,
		WorkspaceID: strings.TrimSpace(info.WorkspaceID),
		ProfileID:   strings.TrimSpace(info.ProfileID),
		SessionID:   strings.TrimSpace(info.ID),
		RunID:       strings.TrimSpace(state.runID),
		LoopRunID:   state.loopRunID,
		Generation:  state.generation,
	}
	if state.turnTrace != nil {
		identity.StartedAt = state.turnTrace.start.UTC()
	} else if turnID, startedAt, ok := session.activeTurnStart(); ok && turnID == state.turnID {
		identity.StartedAt = startedAt
	}
	if state.managed != nil {
		identity.LoopRunID = state.managed.submission.Owner.LoopRunID
	}
	if identity.ProfileID == "" || identity.SessionID == "" ||
		identity.RunID == "" || identity.Generation <= 0 {
		return PromptRunIdentity{}, errors.New("session: prompt run identity is incomplete")
	}
	return identity, nil
}

// PromptActivity returns the current number of active turns and a wake signal for the daemon.
// The signal coalesces changes. A fresh count under the same lock is authoritative.
func (m *Manager) PromptActivity() (int, <-chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.promptActivity == nil {
		m.promptActivity = make(chan struct{}, 1)
	}
	return len(m.activePromptRuns), m.promptActivity
}

func (m *Manager) signalPromptActivityLocked() {
	select {
	case m.promptActivity <- struct{}{}:
	default:
	}
}
