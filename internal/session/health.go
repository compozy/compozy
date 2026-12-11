package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/heartbeat"
	loggerpkg "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/store"
)

// HealthRecoveryResult summarizes one metadata-only restart recovery pass.
type HealthRecoveryResult struct {
	RefreshedActive int
	Recomputed      int
	MarkedStale     int64
}

type sessionHealthInput struct {
	activePrompt  bool
	attachable    bool
	bindOnWake    bool
	touchPresence bool
	activityAt    time.Time
	lastError     string
}

// TouchSessionPresence records an idle metadata-only presence touch for an attachable session.
func (m *Manager) TouchSessionPresence(ctx context.Context, id string) (heartbeat.SessionHealth, error) {
	if m == nil {
		return heartbeat.SessionHealth{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return heartbeat.SessionHealth{}, errors.New("session: health context is required")
	}
	session, err := m.lookup(id)
	if err != nil {
		return heartbeat.SessionHealth{}, err
	}
	return m.persistSessionPresence(ctx, session, m.now())
}

// GetSessionHealth returns a route-ready metadata-only health read model.
func (m *Manager) GetSessionHealth(ctx context.Context, id string) (heartbeat.SessionHealth, error) {
	if m == nil {
		return heartbeat.SessionHealth{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return heartbeat.SessionHealth{}, errors.New("session: health context is required")
	}

	target := strings.TrimSpace(id)
	if target == "" {
		return heartbeat.SessionHealth{}, errors.New("session: session id is required")
	}

	if session, ok := m.Get(target); ok {
		return m.persistSessionPresence(ctx, session, m.now())
	}

	existing, err := m.storedSessionHealth(ctx, target)
	if err != nil {
		return heartbeat.SessionHealth{}, err
	}
	meta, err := m.reconcileInactiveSession(ctx, target)
	if err != nil {
		if !errors.Is(err, ErrSessionNotFound) {
			return heartbeat.SessionHealth{}, err
		}
		// The session directory is gone. A residual catalog row is still
		// readable, so its health comes from the catalog row instead of the
		// missing metadata file.
		orphan, profileID, orphanErr := m.orphanedSessionHealth(ctx, target, existing)
		if orphanErr != nil {
			return heartbeat.SessionHealth{}, orphanErr
		}
		return m.storeSessionHealth(ctx, existing, orphan, profileID)
	}
	health := m.sessionHealthFromInfo(sessionInfoFromMeta(&meta), existing, m.now(), sessionHealthInput{})
	return m.storeSessionHealth(ctx, existing, health, meta.ProfileID)
}

// orphanedSessionHealth derives the health of a catalog row whose session
// directory is gone. The row has no process and no runtime, so it reads as
// detached and never as wake-eligible.
func (m *Manager) orphanedSessionHealth(
	ctx context.Context,
	target string,
	existing heartbeat.SessionHealth,
) (heartbeat.SessionHealth, string, error) {
	if m.sessionCatalog == nil {
		return heartbeat.SessionHealth{}, "", fmt.Errorf("%w: %s", ErrSessionNotFound, target)
	}
	durable, err := m.durableSessionInfoForLifecycleTransition(ctx, target)
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return heartbeat.SessionHealth{}, "", fmt.Errorf("%w: %s", ErrSessionNotFound, target)
		}
		return heartbeat.SessionHealth{}, "", fmt.Errorf("session: read orphaned catalog row %q: %w", target, err)
	}
	if durable == nil || durable.State != StateOrphaned {
		return heartbeat.SessionHealth{}, "", fmt.Errorf("%w: %s", ErrSessionNotFound, target)
	}
	return m.sessionHealthFromInfo(durable, existing, m.now(), sessionHealthInput{}), durable.ProfileID, nil
}

// ListSessionHealth refreshes active rows, marks stale rows, and returns persisted health.
func (m *Manager) ListSessionHealth(
	ctx context.Context,
	query heartbeat.SessionHealthListQuery,
) ([]heartbeat.SessionHealth, error) {
	if m == nil {
		return nil, errors.New("session: manager is required")
	}
	if ctx == nil {
		return nil, errors.New("session: health context is required")
	}
	if err := query.Validate(); err != nil {
		return nil, err
	}
	if _, err := m.refreshActiveSessionHealth(ctx); err != nil {
		return nil, err
	}
	if err := m.markStaleSessionHealth(ctx, m.now()); err != nil {
		return nil, err
	}
	if m.sessionHealthStore == nil {
		return m.listInMemorySessionHealth(query), nil
	}
	rows, err := m.sessionHealthStore.ListSessionHealth(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("session: list session health: %w", err)
	}
	return rows, nil
}

// RecoverSessionHealth recomputes persisted rows after daemon restart before wake decisions run. A row
// that cannot be recovered does not stop the pass: one warning counts these sessions and names a sample.
func (m *Manager) RecoverSessionHealth(ctx context.Context) (HealthRecoveryResult, error) {
	if m == nil {
		return HealthRecoveryResult{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return HealthRecoveryResult{}, errors.New("session: health recovery context is required")
	}

	refreshed, err := m.refreshActiveSessionHealth(ctx)
	if err != nil {
		return HealthRecoveryResult{}, err
	}
	result := HealthRecoveryResult{RefreshedActive: refreshed}
	if m.sessionHealthStore == nil {
		return result, nil
	}

	rows, err := m.sessionHealthStore.ListSessionHealthRecoveryInputs(ctx, 0)
	if err != nil {
		return HealthRecoveryResult{}, fmt.Errorf("session: list health recovery inputs: %w", err)
	}
	now := m.now()
	var failures loggerpkg.FailureSummary
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return HealthRecoveryResult{}, fmt.Errorf("session: health recovery canceled: %w", err)
		}
		if strings.TrimSpace(row.SessionID) == "" {
			continue
		}
		if _, ok := m.Get(row.SessionID); ok {
			continue
		}
		next, profileID, err := m.recoveredSessionHealth(ctx, row, now)
		if err != nil {
			failures.Add(row.SessionID, err)
			continue
		}
		if sessionHealthEqual(row, next) {
			continue
		}
		if _, err := m.storeSessionHealth(ctx, row, next, profileID); err != nil {
			if ctx.Err() != nil || store.IsStorageUnavailable(err) {
				return HealthRecoveryResult{}, err
			}
			failures.Add(row.SessionID, err)
			continue
		}
		result.Recomputed++
	}
	if failures.Count > 0 {
		m.logger.WarnContext(ctx, "session: health recovery skipped sessions",
			"skipped_count", failures.Count, "samples", failures.Samples)
	}

	marked, err := m.markStaleSessionHealthCount(ctx, now)
	if err != nil {
		return HealthRecoveryResult{}, err
	}
	result.MarkedStale = marked
	return result, nil
}

// recoveredSessionHealth computes the health of an inactive session from its metadata. A session
// without metadata is stale.
func (m *Manager) recoveredSessionHealth(
	ctx context.Context,
	row heartbeat.SessionHealth,
	now time.Time,
) (heartbeat.SessionHealth, string, error) {
	meta, err := m.reconcileInactiveSession(ctx, row.SessionID)
	if errors.Is(err, ErrSessionNotFound) {
		return staleRecoveredSessionHealth(row, now), "", nil
	}
	if err != nil {
		return heartbeat.SessionHealth{}, "", fmt.Errorf("session: read health recovery metadata: %w", err)
	}
	return m.sessionHealthFromInfo(sessionInfoFromMeta(&meta), row, now, sessionHealthInput{}), meta.ProfileID, nil
}

func (m *Manager) persistSessionPresence(
	ctx context.Context,
	session *Session,
	at time.Time,
) (heartbeat.SessionHealth, error) {
	prompting := session != nil && session.IsPrompting()
	return m.persistSessionHealthForSession(ctx, session, at, sessionHealthInput{
		activePrompt:  prompting,
		attachable:    sessionAttachableAt(session, at),
		touchPresence: !prompting,
	})
}

func (m *Manager) persistSessionIdlePresence(
	ctx context.Context,
	session *Session,
	at time.Time,
) (heartbeat.SessionHealth, error) {
	return m.persistSessionHealthForSession(ctx, session, at, sessionHealthInput{
		activePrompt:  false,
		attachable:    sessionAttachableAt(session, at),
		touchPresence: true,
		activityAt:    at,
	})
}

func (m *Manager) persistSessionPromptActivity(
	ctx context.Context,
	session *Session,
	activityAt time.Time,
) (heartbeat.SessionHealth, error) {
	if activityAt.IsZero() {
		activityAt = m.now()
	}
	return m.persistSessionHealthForSession(ctx, session, activityAt, sessionHealthInput{
		activePrompt: true,
		attachable:   sessionAttachableAt(session, activityAt),
		activityAt:   activityAt,
	})
}

func (m *Manager) persistSessionStoppedHealth(
	ctx context.Context,
	session *Session,
	at time.Time,
) (heartbeat.SessionHealth, error) {
	if at.IsZero() {
		at = m.now()
	}
	return m.persistSessionHealthForSession(ctx, session, at, sessionHealthInput{
		activePrompt: false,
		attachable:   false,
	})
}

func (m *Manager) persistSessionHealthForSession(
	ctx context.Context,
	session *Session,
	at time.Time,
	input sessionHealthInput,
) (heartbeat.SessionHealth, error) {
	if session == nil {
		return heartbeat.SessionHealth{}, errors.New("session: session is required")
	}
	if ctx == nil {
		return heartbeat.SessionHealth{}, errors.New("session: health context is required")
	}
	existing, err := m.storedSessionHealth(ctx, session.ID)
	if err != nil {
		return heartbeat.SessionHealth{}, err
	}
	info := session.summaryInfo()
	if m.instanceCeiling != nil && info.Type == SessionTypeUser && info.RuntimeStatus == RuntimeStatusUnbound &&
		info.RuntimeTransition == RuntimeTransitionNone && info.RuntimeGeneration == 0 && AttachableForInfo(info, at) {
		instance, err := m.instanceCeiling(ctx, info.ID, "")
		if err != nil {
			return heartbeat.SessionHealth{}, err
		}
		input.bindOnWake = instance != nil && instance.ActiveMain
	}
	health := m.sessionHealthFromInfo(info, existing, at, input)
	return m.storeSessionHealth(ctx, existing, health, info.ProfileID)
}
