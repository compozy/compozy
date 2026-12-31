package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"time"

	"github.com/compozy/compozy/internal/store"
)

func (s *Session) beginPromptSetup() error {
	if s == nil {
		return errors.New("session: session is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.rotationSuperseded {
		return store.ErrSessionSuperseded
	}
	if s.State != StateActive {
		return fmt.Errorf("%w: %s", ErrSessionNotActive, s.ID)
	}
	if s.replacedBySessionID != "" {
		return &store.SessionReplacedError{SuccessorID: s.replacedBySessionID}
	}
	if s.conversationRewindReserved || s.replacementReserved || s.sideDeleteReserved {
		return fmt.Errorf("%w: %s", ErrSessionNotActive, s.ID)
	}
	if s.worktreeForkReserved || s.worktreeBindingReserved || s.turnStopPending {
		return ErrPromptInProgress
	}
	if s.process == nil {
		return errors.New("session: agent process is not available")
	}
	if s.promptSetupDone == nil {
		s.promptSetupDone = closedSignalChan()
	}
	if s.promptSetupCount == 0 {
		s.promptSetupDone = make(chan struct{})
	}
	wasPrompting := s.isPromptingLocked()
	s.promptSetupCount++
	s.publishPromptOwnershipEdgeLocked(wasPrompting)
	return nil
}

func (s *Session) beginExclusivePromptSetup() (*AgentProcess, error) {
	if s == nil {
		return nil, errors.New("session: session is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	wasPrompting := s.isPromptingLocked()
	proc, err := s.beginExclusivePromptSetupLocked()
	s.publishPromptOwnershipEdgeLocked(wasPrompting)
	return proc, err
}

func (s *Session) beginExclusivePromptSetupLocked() (*AgentProcess, error) {
	if s.rotationSuperseded {
		return nil, store.ErrSessionSuperseded
	}
	if s.worktreeTransition != nil && s.worktreeTransition.Pending {
		return nil, ErrRecoveryPersistence
	}
	if s.State != StateActive {
		return nil, fmt.Errorf("%w: %s", ErrSessionNotActive, s.ID)
	}
	if s.replacedBySessionID != "" {
		return nil, &store.SessionReplacedError{SuccessorID: s.replacedBySessionID}
	}
	if s.conversationRewindReserved || s.replacementReserved || s.sideDeleteReserved {
		return nil, fmt.Errorf("%w: %s", ErrSessionNotActive, s.ID)
	}
	if s.worktreeForkReserved || s.worktreeBindingReserved || s.turnStopPending {
		return nil, ErrPromptInProgress
	}
	if s.promptSetupCount > 0 || s.currentTurnSource != "" {
		return nil, ErrPromptInProgress
	}
	if s.promptSetupDone == nil {
		s.promptSetupDone = closedSignalChan()
	}
	if s.promptSetupCount == 0 {
		s.promptSetupDone = make(chan struct{})
	}
	s.promptSetupCount++
	return s.process, nil
}

func (s *Session) reserveConversationRewind() error {
	return s.reserveConversationRewindWithStop("")
}

func (s *Session) reserveConversationRewindWithStop(expected string) error {
	if s == nil {
		return errors.New("session: session is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.State != StateActive {
		return fmt.Errorf("%w: %s", ErrSessionNotActive, s.ID)
	}
	if expected != "" && s.currentTurnID != expected {
		return ErrConversationRewindFenceConflict
	}
	if s.turnStopPending || s.replacementReserved || s.conversationRewindReserved || s.worktreeForkReserved ||
		s.worktreeBindingReserved ||
		s.promptSetupCount > 0 ||
		expected == "" && (s.currentTurnSource != "" || s.currentTurnID != "") {
		return fmt.Errorf("%w: %s", ErrConversationRewindBusy, s.ID)
	}
	if expected == "" && s.process != nil && s.process.HasPendingPermission() {
		return fmt.Errorf("%w: %s", ErrConversationRewindBusy, s.ID)
	}
	s.conversationRewindReserved = true
	return nil
}

func (s *Session) releaseConversationRewind() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.conversationRewindReserved = false
	s.mu.Unlock()
}

func (s *Session) finishPromptSetup() {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.promptSetupCount == 0 {
		return
	}
	s.promptSetupCount--
	if s.promptSetupCount == 0 {
		s.publishPromptOwnershipEdgeLocked(true)
		close(s.promptSetupDone)
	}
}

func (s *Session) prepareStop(now time.Time, cause StopCause, detail string) (bool, <-chan struct{}, error) {
	return s.prepareStopWithIdleGuard(now, cause, detail, false, stopActorForRequest(context.Background(), cause))
}

func (s *Session) activeStopActor() string {
	if s == nil {
		return stopActorDaemon
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cmp.Or(s.pendingStopActor, stopActorDaemon)
}

func (s *Session) prepareStopWithIdleGuard(
	now time.Time, cause StopCause, detail string, idleOnly bool, actor string,
) (bool, <-chan struct{}, error) {
	if s == nil {
		return false, nil, errors.New("session: session is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if idleOnly && s.isPromptingLocked() {
		return false, nil, store.ErrSubagentArchiveRequiresSettled
	}

	if s.promptSetupDone == nil {
		s.promptSetupDone = closedSignalChan()
	}
	if cause == CauseInactivity {
		if s.replacedBySessionID != "" ||
			(s.State == StateActive && (s.supervisionStopAt.IsZero() || now.Before(s.supervisionStopAt))) {
			return false, nil, errSupervisionActivityResumed
		}
	}
	if s.worktreeBindingReserved {
		return false, nil, ErrPromptInProgress
	}
	cause = s.resolveSpawnTTLStopCauseLocked(cause)

	switch s.State {
	case StateStopped:
		s.markStopInitiatedLocked(cause)
		s.applyStopCauseLocked(cause, detail)
		return false, s.promptSetupDone, nil
	case StateStopping:
		s.markStopInitiatedLocked(cause)
		s.applyStopCauseLocked(cause, detail)
		return false, s.promptSetupDone, nil
	case StateStarting, StateActive:
		if !canTransition(s.State, StateStopping) {
			return false, nil, fmt.Errorf("%w: %s -> %s", ErrInvalidStateTransition, s.State, StateStopping)
		}
		s.markStopInitiatedLocked(cause)
		s.applyStopCauseLocked(cause, detail)
		s.pendingStopActor = actor
		s.State = StateStopping
		if s.agentStart.cancel != nil {
			s.agentStart.cancel()
		}
		s.stopStartedAt = now
		if !now.IsZero() {
			s.UpdatedAt = now
		}
		return true, s.promptSetupDone, nil
	default:
		return false, nil, fmt.Errorf("%w: %s -> %s", ErrInvalidStateTransition, s.State, StateStopping)
	}
}

func (s *Session) markStopInitiatedLocked(cause StopCause) {
	if cause != CauseProcessExited &&
		cause != CauseQuotaWait &&
		(cause != CauseFailed || !s.fatalPromptFailure) {
		s.stopInitiated = true
	}
}

func (s *Session) markFatalPromptFailure() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.fatalPromptFailure = true
	s.mu.Unlock()
}

func (s *Session) hasFatalPromptFailure() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.fatalPromptFailure
}

// resolveSpawnTTLStopCauseLocked classifies an expired child at the same
// lifecycle lock that transitions it to stopping. This prevents a new prompt
// from being admitted between a reaper snapshot and the stop decision.
func (s *Session) resolveSpawnTTLStopCauseLocked(cause StopCause) StopCause {
	if cause != CauseSpawnTTLExpired {
		return cause
	}
	if s.promptSetupCount > 0 || s.currentTurnSource != "" || s.currentTurnID != "" {
		return CauseTimeout
	}
	return CauseCompleted
}

func (s *Session) setStopCause(cause StopCause) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.applyStopCauseLocked(cause, "")
}

// reclassifyDaemonShutdownExit replaces an unrequested process exit with the daemon's shutdown
// cause. It also reports true for a session the daemon already stopped with that cause or with a
// shutdown stop, whose agent died from the same signal, and for a session already reclassified, so a
// retried finalization keeps it.
func (s *Session) reclassifyDaemonShutdownExit(cause StopCause, detail string) bool {
	if s == nil {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// A shutdown stop is an interruption whichever label the daemon gives its own stop.
	if s.daemonShutdownExit || s.stopCause == cause || s.stopCause == CauseShutdown {
		s.daemonShutdownExit = true
		return true
	}
	if s.stopCause != CauseProcessExited {
		return false
	}
	s.stopCause = cause
	s.stopDetail = strings.TrimSpace(detail)
	s.daemonShutdownExit = true
	return true
}

func (s *Session) stopCauseDetail() (StopCause, string) {
	if s == nil {
		return CauseNone, ""
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.stopCause, s.stopDetail
}

func (s *Session) userStopRequested() bool {
	cause, _ := s.stopCauseDetail()
	return cause == CauseUserRequested
}

func (s *Session) stopWasRequested() bool {
	if s == nil {
		return false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	switch s.stopCause {
	case CauseFailed, CauseUserRequested, CauseShutdown, CauseHookDenied, CauseTimeout, CauseClearConversation,
		CauseConversationRewind:
		return true
	default:
		return false
	}
}

func (s *Session) setStopClassification(reason store.StopReason, detail string) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopReason = reason
	s.stopDetail = strings.TrimSpace(detail)
}

// StoppingDeadline derives the fixed stop episode budget without renewing it on reads.
func (s *Session) StoppingDeadline(cooperativeGrace time.Duration) time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.State != StateStopping || s.stopStartedAt.IsZero() {
		return time.Time{}
	}
	return s.stopStartedAt.Add(cooperativeGrace + stopForcedGrace + stopKillGrace)
}
