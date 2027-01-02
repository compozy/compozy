package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

const SessionPresenceLeaseTTL = 15 * time.Second

var (
	ErrSessionPresenceLeaseNotFound = errors.New("session: presence lease not found")
	ErrSessionPresenceLeaseMismatch = errors.New("session: presence lease belongs to another session")
)

type sessionPresenceKey struct {
	sessionID string
	leaseID   string
}

type sessionPresenceLease struct {
	expiresAt time.Time
}

// SessionPresence acquires, renews, or releases one opaque per-client lease.
func (m *Manager) SessionPresence(
	ctx context.Context,
	sessionID string,
	leaseID string,
	visible bool,
) (string, error) {
	if m == nil {
		return "", errors.New("session: manager is required")
	}
	if ctx == nil {
		return "", errors.New("session: presence context is required")
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return "", errors.New("session: presence session id is required")
	}
	if m.attentionStore == nil {
		return "", errors.New("session: attention store is required")
	}
	if _, err := m.attentionStore.GetSessionAttention(ctx, target); err != nil {
		return "", err
	}
	now := m.now().UTC()
	lease := strings.TrimSpace(leaseID)
	if !visible {
		if err := m.releasePresenceLease(target, lease, now); err != nil {
			return "", err
		}
		return lease, nil
	}
	resultID, commit, err := m.commitVisiblePresence(ctx, target, lease, now)
	if err != nil {
		return "", err
	}
	m.publishAttentionCommit(ctx, target, commit)
	// Seeing a session that came back from Later acknowledges the reminder.
	m.clearLaterReturn(ctx, target)
	return resultID, nil
}

// commitVisiblePresence holds the attention lock of its session from the lease to the seen receipt. So a
// settle of the same session observes both or none, and a slow write never delays another session.
func (m *Manager) commitVisiblePresence(
	ctx context.Context,
	sessionID string,
	leaseID string,
	now time.Time,
) (string, store.SessionAttentionCommit, error) {
	unlock, err := m.lockAttentionCommit(ctx, sessionID)
	if err != nil {
		return "", store.SessionAttentionCommit{}, fmt.Errorf("session: mark visible session seen: %w", err)
	}
	defer unlock()
	key, restore, err := m.acquirePresenceLease(sessionID, leaseID, now)
	if err != nil {
		return "", store.SessionAttentionCommit{}, err
	}
	commit, err := m.commitAttentionLocked(sessionID, func() (store.SessionAttentionCommit, error) {
		return m.attentionStore.MarkSessionSeen(ctx, sessionID, now)
	})
	if err != nil {
		restore()
		return "", store.SessionAttentionCommit{}, fmt.Errorf("session: mark visible session seen: %w", err)
	}
	return key.leaseID, commit, nil
}

// acquirePresenceLease adds or renews one lease. The returned function takes the change back, unless the
// client released the lease in the meantime.
func (m *Manager) acquirePresenceLease(
	sessionID string,
	leaseID string,
	now time.Time,
) (sessionPresenceKey, func(), error) {
	m.presenceMu.Lock()
	defer m.presenceMu.Unlock()
	m.pruneExpiredPresenceLeasesLocked(now)
	key := sessionPresenceKey{sessionID: sessionID, leaseID: leaseID}
	previous, existed := m.presenceLeases[key]
	if leaseID == "" {
		generated, err := m.newPresenceLeaseID()
		if err != nil {
			return sessionPresenceKey{}, nil, err
		}
		key.leaseID = strings.TrimSpace(generated)
		if key.leaseID == "" {
			return sessionPresenceKey{}, nil, errors.New("session: generated presence lease id is empty")
		}
	} else if !existed {
		return sessionPresenceKey{}, nil, m.classifyPresenceLeaseMissLocked(sessionID, leaseID)
	}
	m.presenceLeases[key] = sessionPresenceLease{expiresAt: now.Add(SessionPresenceLeaseTTL)}
	return key, func() {
		m.presenceMu.Lock()
		defer m.presenceMu.Unlock()
		if _, held := m.presenceLeases[key]; !held {
			return
		}
		if existed {
			m.presenceLeases[key] = previous
			return
		}
		delete(m.presenceLeases, key)
	}, nil
}

func (m *Manager) releasePresenceLease(sessionID string, leaseID string, now time.Time) error {
	if leaseID == "" {
		return errors.New("session: presence lease id is required for release")
	}
	m.presenceMu.Lock()
	defer m.presenceMu.Unlock()
	m.pruneExpiredPresenceLeasesLocked(now)
	key := sessionPresenceKey{sessionID: sessionID, leaseID: leaseID}
	if _, exists := m.presenceLeases[key]; !exists {
		return m.classifyPresenceLeaseMissLocked(sessionID, leaseID)
	}
	delete(m.presenceLeases, key)
	return nil
}

func (m *Manager) classifyPresenceLeaseMissLocked(sessionID string, leaseID string) error {
	for key := range m.presenceLeases {
		if key.leaseID == leaseID && key.sessionID != sessionID {
			return fmt.Errorf("%w: %s", ErrSessionPresenceLeaseMismatch, leaseID)
		}
	}
	return fmt.Errorf("%w: %s", ErrSessionPresenceLeaseNotFound, leaseID)
}

func (m *Manager) pruneExpiredPresenceLeasesLocked(now time.Time) {
	for key, lease := range m.presenceLeases {
		if !lease.expiresAt.After(now) {
			delete(m.presenceLeases, key)
		}
	}
}

// SessionWatched reports whether a client shows the session on a screen now.
func (m *Manager) SessionWatched(sessionID string) bool {
	m.presenceMu.Lock()
	defer m.presenceMu.Unlock()
	return m.hasLivePresenceLocked(sessionID, m.now().UTC())
}

func (m *Manager) hasLivePresenceLocked(sessionID string, now time.Time) bool {
	m.pruneExpiredPresenceLeasesLocked(now)
	for key := range m.presenceLeases {
		if key.sessionID == sessionID {
			return true
		}
	}
	return false
}

// settleSessionAttention persists the settled attention state without publishing an intermediate badge.
func (m *Manager) settleSessionAttention(
	ctx context.Context,
	sessionID string,
	at time.Time,
) error {
	if m.attentionStore == nil {
		return nil
	}
	if at.IsZero() {
		at = m.now().UTC()
	}
	if service := m.subagentService(); service != nil {
		summaries, err := service.Summaries(ctx, []string{sessionID})
		if err != nil {
			return err
		}
		if summaries[sessionID].Live > 0 {
			return nil
		}
	}
	unlock, err := m.lockAttentionCommit(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("session: settle attention for %q: %w", sessionID, err)
	}
	defer unlock()
	m.presenceMu.Lock()
	seen := m.hasLivePresenceLocked(sessionID, at)
	m.presenceMu.Unlock()
	if child, ok := m.Get(sessionID); ok {
		info := child.Info()
		if info != nil && info.Lineage != nil && info.Lineage.SpawnRole == store.SubagentSpawnRole {
			seen = true
		}
	}
	_, err = m.commitAttentionLocked(sessionID, func() (store.SessionAttentionCommit, error) {
		return m.attentionStore.MarkSessionSettled(ctx, sessionID, seen, at)
	})
	if err != nil {
		return fmt.Errorf("session: settle attention for %q: %w", sessionID, err)
	}
	return nil
}

// MarkNoticeSeen records an explicit receipt independently of session presence.
func (m *Manager) MarkNoticeSeen(ctx context.Context, sessionID, noticeID string) error {
	repo, ok := m.attentionStore.(interface {
		MarkNoticeSeen(context.Context, string, string) error
	})
	if !ok {
		return errors.New("session: the notice store is unavailable")
	}
	return repo.MarkNoticeSeen(ctx, sessionID, noticeID)
}
