package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) storedTranscriptEpoch(ctx context.Context, sessionID string) (int64, error) {
	if m == nil {
		return 0, nil
	}
	if m.transcriptEpochStore == nil {
		if active, ok := m.Get(sessionID); ok {
			active.mu.RLock()
			defer active.mu.RUnlock()
			return active.TranscriptEpoch, nil
		}
		return 0, nil
	}
	epoch, err := m.transcriptEpochStore.SessionTranscriptEpoch(ctx, sessionID)
	if errors.Is(err, store.ErrSessionNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("session: read transcript epoch for %q: %w", sessionID, err)
	}
	return epoch, nil
}

func (m *Manager) nextTranscriptEpoch(ctx context.Context, session *Session, sessionID string) (int64, error) {
	current, err := m.storedTranscriptEpoch(ctx, sessionID)
	if err != nil {
		return 0, err
	}
	if session != nil {
		current = max(current, session.Info().TranscriptEpoch)
	}
	return current + 1, nil
}

func (m *Manager) ensureTranscriptEpoch(
	ctx context.Context,
	session *Session,
	sessionID string,
	target int64,
) (int64, error) {
	// The history commit precedes epoch persistence, even when persistence needs recovery.
	if m != nil {
		defer m.historyCache.Forget(sessionID)
	}
	if m != nil && m.transcriptEpochStore != nil {
		epoch, err := m.transcriptEpochStore.EnsureSessionTranscriptEpoch(ctx, store.SessionTranscriptEpochUpdate{
			SessionID: sessionID,
			Minimum:   target,
		})
		if err != nil {
			return 0, fmt.Errorf("session: ensure transcript epoch for %q: %w", sessionID, err)
		}
		if session != nil {
			session.setTranscriptEpoch(epoch)
		}
		return epoch, nil
	}
	if session != nil {
		session.setTranscriptEpoch(target)
	}
	return target, nil
}

func (s *Session) setTranscriptEpoch(epoch int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.TranscriptEpoch = epoch
	s.mu.Unlock()
}
