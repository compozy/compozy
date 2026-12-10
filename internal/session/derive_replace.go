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
	// readDeriveSnapshot owns the conversation operation through registration.
	// Resume takes the same lock even if the source has no in-memory session.
	live, active := m.Get(spec.sourceID)
	release := func() {}
	if active {
		if err := live.reserveReplacement(); err != nil {
			return nil, err
		}
		release = live.releaseReplacement
	}
	current := deriveSnapshot{meta: snapshot.meta, sourceActive: active}
	if err := m.readDeriveHead(ctx, &current); err != nil {
		release()
		return nil, err
	}
	if current.maxSequence != snapshot.maxSequence || current.generation != snapshot.generation {
		release()
		return nil, ErrDeriveFenceConflict
	}
	return release, nil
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

func (m *Manager) replacementAdmissionInProgress(id string) bool {
	if source, ok := m.Get(id); ok {
		source.mu.RLock()
		defer source.mu.RUnlock()
		return source.replacementReserved
	}
	return false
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

func (m *Manager) sessionReplacements(ctx context.Context) (map[string]string, error) {
	reader, ok := m.creationStore.(store.SessionDerivationStore)
	if !ok {
		return nil, nil
	}
	return reader.SessionReplacements(ctx)
}

func (m *Manager) sessionReplacementSource(ctx context.Context, childID string) (string, error) {
	reader, ok := m.creationStore.(store.SessionDerivationStore)
	if !ok {
		return "", nil
	}
	return reader.SessionReplacementSource(ctx, childID)
}

func (m *Manager) currentSessionReplacement(ctx context.Context, id string) (string, error) {
	reader, ok := m.creationStore.(store.SessionDerivationStore)
	if !ok {
		return "", nil
	}
	return reader.CurrentSessionReplacement(ctx, id)
}

func (m *Manager) refuseReplacedSession(ctx context.Context, id string, deleting bool) error {
	successor, err := m.currentSessionReplacement(ctx, id)
	if err != nil || successor == "" {
		return err
	}
	return &store.SessionReplacedError{SuccessorID: successor, Delete: deleting}
}

// MutateSessionAttachment serializes attachment writes with replacement and computer moves.
func (m *Manager) MutateSessionAttachment(ctx context.Context, id string, mutate func(context.Context) error) error {
	ctx, releaseMove, err := m.guardMove(ctx, id, moveWrite)
	if err != nil {
		return err
	}
	defer releaseMove()
	ctx, unlock, err := m.lockUnreplacedSession(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	return mutate(ctx)
}

func (m *Manager) lockUnreplacedSession(ctx context.Context, id string) (context.Context, func(), error) {
	if ctx == nil {
		return nil, nil, errors.New("session: mutation context is required")
	}
	unlock := func() {}
	if !ownsConversationOperation(ctx, id) {
		var err error
		ctx, unlock, err = m.lockConversationOperation(ctx, id)
		if err != nil {
			return nil, nil, err
		}
	}
	if err := m.refuseReplacedSession(ctx, id, false); err != nil {
		unlock()
		return nil, nil, err
	}
	return ctx, unlock, nil
}

// settleDerivedReplacement stops the source once the child has any required prompt admission.
func (m *Manager) settleDerivedReplacement(ctx context.Context, spec deriveSpec, childID string) {
	if !spec.replaceSource || childID == "" {
		return
	}
	if err := m.stopReplacedSource(context.WithoutCancel(ctx), spec.sourceID, childID); err != nil {
		m.logger.WarnContext(ctx, "session: settle replaced source", "source_session_id", spec.sourceID,
			"child_session_id", childID, "error", err)
	}
}

func (m *Manager) stopReplacedSource(ctx context.Context, sourceID, childID string) error {
	budget := TerminationBudget(m.stopConfig) + defaultLifecycleTimeout
	stopCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	derivations, err := m.derivationStore()
	if err != nil {
		return err
	}
	eligible, err := derivations.ReplacementStopEligible(stopCtx, sourceID, childID)
	if err != nil || !eligible {
		return err
	}
	guard := &stopGuard{
		idleOnly: true, settleUnbound: true, sourceOnly: true,
		check: func(ctx context.Context, info *Info) error {
			replacement, err := m.sessionReplacement(ctx, sourceID)
			if err != nil {
				return err
			}
			if replacement != childID {
				return errStopDeclined
			}
			if info.State == StateStopped && !m.hasPendingStopSettlement(sourceID) {
				return errStopDeclinedEnded
			}
			return nil
		},
	}
	_, err = m.guardedStopWithCauseReceipt(stopCtx, sourceID, CauseUserRequested, "", guard, nil)
	if errors.Is(err, errStopDeclined) || errors.Is(err, ErrSessionNotFound) {
		return nil
	}
	return err
}

// A switch or restoration changes the current successor of every predecessor.
func (m *Manager) publishReplacementSources(ctx context.Context, info *Info, sourceID string) {
	ctx = context.WithoutCancel(ctx)
	seen := make(map[string]bool)
	for sourceID != "" && !seen[sourceID] {
		seen[sourceID] = true
		m.publishSessionCatalogEvent(CatalogEvent{
			Name: CatalogEventNameChanged, Kind: CatalogEventUpserted,
			WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID, SessionID: sourceID,
		})
		predecessor, err := m.sessionReplacementSource(ctx, sourceID)
		if err != nil {
			m.logger.WarnContext(ctx, "session: read preceding replacement", "session_id", sourceID, "error", err)
			return
		}
		sourceID = predecessor
	}
}
