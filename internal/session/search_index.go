package session

import "context"

// SearchIndexNotifier keeps the text search equal to the stored conversations. Callers hold session
// locks, so an implementation returns in a short time and never calls the Manager.
type SearchIndexNotifier interface {
	// MarkPending reports that the stored messages of a session changed.
	MarkPending(ctx context.Context, sessionID string)
	// Remove deletes the indexed text before the source text goes away. After an error the text can
	// appear again only when the daemon restarts before the repair.
	Remove(ctx context.Context, sessionID string) error
}

// SetSearchIndexNotifier connects the text search. A nil notifier leaves sessions without it.
func (m *Manager) SetSearchIndexNotifier(notifier SearchIndexNotifier) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.searchIndex = notifier
}

func (m *Manager) searchIndexNotifier() SearchIndexNotifier {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.searchIndex
}

func (m *Manager) markSearchPending(ctx context.Context, sessionID string) {
	if notifier := m.searchIndexNotifier(); notifier != nil {
		notifier.MarkPending(ctx, sessionID)
	}
}

// removeFromSearch never stops the caller: a user can always delete text, also when search is broken.
func (m *Manager) removeFromSearch(ctx context.Context, sessionID string) {
	notifier := m.searchIndexNotifier()
	if notifier == nil {
		return
	}
	if err := notifier.Remove(ctx, sessionID); err != nil {
		m.logger.Warn("session: remove indexed text", "session_id", sessionID, "error", err)
	}
}
