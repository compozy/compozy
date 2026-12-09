package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) reserveDerivedSource(ctx context.Context, spec deriveSpec, snapshot *deriveSnapshot) (func(), error) {
	if !spec.replaceSource {
		return func() {}, nil
	}
	replacement, err := m.sessionReplacement(ctx, spec.sourceID)
	if err != nil {
		return nil, err
	}
	if replacement != "" {
		return nil, deriveErr(ErrSessionNotDerivable, "The source session was already replaced.")
	}
	if snapshot.sourceTurnInProgress {
		return nil, ErrDeriveTurnInProgress
	}
	if live, ok := m.Get(spec.sourceID); ok {
		if err := live.reserveReplacement(); err != nil {
			return nil, err
		}
		release := live.releaseReplacement
		current := deriveSnapshot{meta: snapshot.meta, sourceActive: true}
		if err := m.readDeriveHead(ctx, &current); err != nil {
			release()
			return nil, err
		}
		if current.maxSequence != snapshot.maxSequence {
			release()
			return nil, ErrDeriveFenceConflict
		}
		return release, nil
	}
	return func() {}, nil
}

func (s *Session) reserveReplacement() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.replacedBySessionID != "" {
		return deriveErr(ErrSessionNotDerivable, "The source session was already replaced.")
	}
	if s.isPromptingLocked() || len(s.PendingInteractions) != 0 {
		return ErrDeriveTurnInProgress
	}
	if s.State == StateStarting || s.replacementReserved || s.conversationRewindReserved ||
		s.worktreeForkReserved || s.worktreeBindingReserved {
		return ErrDeriveSourceBusy
	}
	s.replacementReserved = true
	return nil
}

func (s *Session) releaseReplacement() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replacementReserved = false
}

func (m *Manager) sessionReplacement(ctx context.Context, id string) (string, error) {
	reader, ok := m.creationStore.(store.SessionDerivationStore)
	if !ok {
		return "", nil
	}
	return reader.SessionReplacement(ctx, id)
}

// stopReplacedSource runs after the transaction and outside the conversation lock.
// Repeat it on receipt replay to settle a stop that failed after commit.
func (m *Manager) stopReplacedSource(ctx context.Context, sourceID, childID string) error {
	if childID == "" {
		return nil
	}
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), TerminationBudget(m.stopConfig)+defaultLifecycleTimeout)
	defer cancel()
	replacement, err := m.sessionReplacement(stopCtx, sourceID)
	if err != nil || replacement != childID {
		return err
	}
	err = m.Stop(stopCtx, sourceID)
	if errors.Is(err, ErrSessionNotFound) {
		return nil
	}
	return err
}
