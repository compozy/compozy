package session

import (
	"errors"
	"fmt"
	"strings"

	"time"

	"github.com/compozy/compozy/internal/acp"

	"github.com/compozy/compozy/internal/store"
)

func (s *Session) setFailure(failure *store.SessionFailure) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.failure = store.CloneSessionFailure(failure)
}

func (s *Session) activate(now time.Time, preserveStopReason bool) error {
	if err := s.transition(StateActive, now); err != nil {
		return err
	}
	if !preserveStopReason {
		s.clearStopClassification()
	}
	return nil
}

func (s *Session) beginStopping(now time.Time) error {
	return s.transition(StateStopping, now)
}

func (s *Session) markStopped(now time.Time) error {
	return s.transition(StateStopped, now)
}

func (s *Session) markStartFailed(now time.Time) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.State != StateStopped {
		s.recordStopLocked(s.pendingStopActor)
		s.pendingStopActor = ""
	}
	s.State = StateStopped
	if !now.IsZero() {
		s.UpdatedAt = now
	}
}

func (s *Session) clearStopClassification() {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopCause = CauseNone
	if s.stopReason == store.StopAgentCrashed {
		return
	}
	s.stopReason = ""
	s.stopDetail = ""
	s.failure = nil
}

func (s *Session) transition(next State, now time.Time) error {
	if s == nil {
		return errors.New("session: session is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.State == next {
		if !now.IsZero() {
			s.UpdatedAt = now
		}
		return nil
	}

	if !canTransition(s.State, next) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidStateTransition, s.State, next)
	}

	if s.State == StateStarting {
		s.agentStart.activatedAt = now
	}
	s.State = next
	if next == StateStopped {
		s.recordStopLocked(s.pendingStopActor)
		s.pendingStopActor = ""
		s.stopVerificationFailed = false
	}
	if !now.IsZero() {
		s.UpdatedAt = now
	}
	return nil
}

func (s *Session) applyStopCauseLocked(cause StopCause, detail string) {
	if cause == CauseNone {
		return
	}

	if s.stopCause == CauseNone {
		s.stopCause = cause
		s.stopDetail = strings.TrimSpace(detail)
		return
	}

	if s.stopCause == cause && strings.TrimSpace(detail) != "" {
		s.stopDetail = strings.TrimSpace(detail)
	}
}

func normalizeSessionType(sessionType Type) Type {
	switch Type(strings.TrimSpace(string(sessionType))) {
	case SessionTypeTriage:
		return SessionTypeTriage
	case SessionTypeSystem:
		return SessionTypeSystem
	case SessionTypeCoordinator:
		return SessionTypeCoordinator
	case SessionTypeSpawned:
		return SessionTypeSpawned
	default:
		return SessionTypeUser
	}
}

func canTransition(current State, next State) bool {
	switch current {
	case StateStarting:
		return next == StateActive || next == StateStopping
	case StateActive:
		return next == StateStopping
	case StateStopping:
		return next == StateStopped
	default:
		return false
	}
}

func cloneCaps(caps acp.Caps) acp.Caps {
	return acp.CloneCaps(caps)
}

func stringPointer(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return new(value)
}

func stopReasonPointer(value store.StopReason) *store.StopReason {
	if strings.TrimSpace(string(value)) == "" {
		return nil
	}
	return new(value)
}

func sessionMetaStopReason(meta *store.SessionMeta) store.StopReason {
	if meta.StopReason == nil {
		return ""
	}
	return *meta.StopReason
}

func closedSignalChan() chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

func (s *Session) pendingStopState() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.stopStatePending
}

func (s *Session) setPendingStopState(pending bool, failed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopStatePending = pending
	if failed {
		// The process exited, but stop settlement still needs a retry.
		s.State = StateStopping
	}
}
