package session

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// beginExclusivePromptSetupForRequest claims a turn and starts its tool set under the session lock.
func (s *Session) beginExclusivePromptSetupForRequest(
	req promptRequest,
	cancel context.CancelFunc,
) (*AgentProcess, error) {
	return s.beginPromptSetupAfter(req, cancel, "")
}

// A late answer can claim an idle slot only until another turn claims it.
func (s *Session) canResumeAfterLocked(predecessor string) bool {
	return s.currentTurnID == predecessor || (s.currentTurnID == "" && s.lastReleasedTurnID == predecessor)
}

// beginPromptSetupAfter retires the predecessor and publishes the new owner
// under one lock. A stale handoff must never displace a newer user prompt.
func (s *Session) beginPromptSetupAfter(
	req promptRequest,
	cancel context.CancelFunc,
	predecessor string,
) (*AgentProcess, error) {
	if s == nil {
		return nil, errors.New("session: session is required")
	}

	turnID := strings.TrimSpace(req.turnID)
	turnSource := normalizeTurnSource(req.turnSource)
	if turnID == "" || turnSource == "" || cancel == nil {
		return nil, errors.New("session: prompt setup ownership is incomplete")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := checkStopActor(s.State, s.stopActor, s.pendingStopActor, req.refuseIfStoppedBy); err != nil {
		return nil, err
	}
	if s.sideDeleteReserved {
		return nil, ErrSessionNotActive
	}
	wasPrompting := s.isPromptingLocked()
	if predecessor != "" {
		if !s.canResumeAfterLocked(predecessor) {
			return nil, ErrPromptInProgress
		}
		s.clearPromptStateLocked(predecessor)
	}
	proc, err := s.beginExclusivePromptSetupLocked()
	if err != nil {
		s.publishPromptOwnershipEdgeLocked(wasPrompting)
		return nil, err
	}
	s.currentTurnID = turnID
	s.openToolCalls = make(map[string]bool)
	s.currentTurnSource = turnSource
	s.currentPromptMessage = strings.TrimSpace(req.authoredMessage)
	s.currentPromptDelivery = req.delivery
	s.currentPromptMeta = req.meta.Normalize()
	s.currentTurnHop.init(s.currentPromptMeta)
	s.currentSkillInvocations = cloneSkillInvocations(req.skillInvocations)
	s.currentPromptCancel = cancel
	s.currentPromptCancelTurn = ""
	s.promptCancelRequested = false
	if s.currentPromptDone == nil {
		s.currentPromptDone = make(chan struct{})
	}
	s.publishPromptOwnershipEdgeLocked(wasPrompting)
	return proc, nil
}

// CurrentTurnSource reports the provenance of the currently active prompt turn.
func (s *Session) CurrentTurnSource() TurnSource {
	if s == nil {
		return ""
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentTurnSource
}

// CurrentTurnID reports the active prompt turn identifier.
func (s *Session) CurrentTurnID() string {
	if s == nil {
		return ""
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentTurnID
}

// CurrentPromptMeta reports the normalized metadata for the currently active prompt turn.
func (s *Session) CurrentPromptMeta() acp.PromptMeta {
	if s == nil {
		return acp.PromptMeta{}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentPromptMeta.Normalize()
}

// CurrentPromptMessage reports the authored text of the active prompt turn.
func (s *Session) CurrentPromptMessage() string {
	if s == nil {
		return ""
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentPromptMessage
}

// IsPrompting reports whether the session currently has prompt setup or turn
// execution in flight.
func (s *Session) IsPrompting() bool {
	if s == nil {
		return false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isPromptingLocked()
}

func (s *Session) isPromptingLocked() bool {
	return s.turnStopPending || s.promptSetupCount > 0 || s.currentTurnSource != "" || s.currentTurnID != ""
}

// turnAwaitsAgentLocked reports a turn in flight that waits on the agent, not on the
// operator's answer to a pending permission or clarify request. The caller holds s.mu.
func (s *Session) turnAwaitsAgentLocked() bool {
	if !s.isPromptingLocked() {
		return false
	}
	return !HasBlockingInteraction(s.PendingInteractions)
}

// HasBlockingInteraction reports whether an operator decision prevents the turn from continuing.
func HasBlockingInteraction(interactions []store.PendingInteraction) bool {
	for _, interaction := range interactions {
		if interaction.Kind != store.PendingInteractionKindClarify ||
			interaction.Payload.Mode != toolspkg.ClarifyModeNonblocking {
			return true
		}
	}
	return false
}

func (s *Session) isCurrentPromptAgentWaiting() bool {
	if s == nil {
		return false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.promptSetupCount > 0 || s.currentTurnSource == "" || s.currentTurnID == "" {
		return false
	}
	return s.Liveness != nil &&
		s.Liveness.Activity != nil &&
		strings.TrimSpace(s.Liveness.Activity.LastActivityKind) == runtimeActivityKindAgentWaiting
}

func (s *Session) setCurrentTurnID(turnID string) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.currentTurnID = strings.TrimSpace(turnID)
	s.currentPromptCancelTurn = ""
	if s.currentTurnID != "" && s.currentPromptDone == nil {
		s.currentPromptDone = make(chan struct{})
	}
}

func (s *Session) currentPromptCompletion() <-chan struct{} {
	if s == nil {
		return nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentPromptDone
}

// asyncSlotSnapshot captures prompt and setup completion under one lock.
// A replacement turn must never supply the completion channel for its predecessor.
func (s *Session) asyncSlotSnapshot() (done <-chan struct{}, setupCount int, setupDone <-chan struct{}) {
	if s == nil {
		return nil, 0, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentPromptDone, s.promptSetupCount, s.promptSetupDone
}

func (s *Session) setCurrentTurnSource(source TurnSource) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.currentTurnSource = normalizeTurnSource(source)
}

func (s *Session) setCurrentPromptMeta(meta acp.PromptMeta) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.currentPromptMeta = meta.Normalize()
	s.currentTurnHop.recordMeta(s.currentPromptMeta)
}

func (s *Session) setCurrentPromptMessage(message string) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.currentPromptMessage = strings.TrimSpace(message)
}

func (s *Session) setCurrentPromptCancel(cancel context.CancelFunc) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.currentPromptCancel = cancel
	s.promptCancelRequested = false
}

func (s *Session) cancelCurrentPrompt() bool {
	if s == nil {
		return false
	}

	s.mu.RLock()
	cancel := s.currentPromptCancel
	s.mu.RUnlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

func (s *Session) promptCancellationRequested(turnID string) bool {
	if s == nil {
		return false
	}

	target := strings.TrimSpace(turnID)
	if target == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentPromptCancelTurn == target
}

func (s *Session) clearCurrentTurnSource() {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.currentTurnSource = ""
}

// CurrentPromptDelivery reports the active prompt's context-delivery policy.
func (s *Session) CurrentPromptDelivery() PromptDelivery {
	if s == nil {
		return PromptDeliveryNormal
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentPromptDelivery
}

func (s *Session) setCurrentPromptDelivery(delivery PromptDelivery) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.currentPromptDelivery = delivery
}

// CurrentOperatorInstruction reads the active operator message and its origin under one lock.
func (s *Session) CurrentOperatorInstruction() string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	meta := s.currentPromptMeta.Normalize()
	if s.currentTurnID == "" || s.currentTurnSource != TurnSourceUser || !isOperatorPromptMeta(meta) ||
		(meta.Origin != nil && meta.Origin.Kind != acp.PromptOriginKindOperator) {
		return ""
	}
	return s.currentPromptMessage
}
