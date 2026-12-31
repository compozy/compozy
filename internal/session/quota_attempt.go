package session

import (
	"time"

	"github.com/compozy/compozy/internal/store"
)

type quotaWaitSchedule struct {
	attempt       int
	waitStartedAt time.Time
	notBefore     time.Time
	exhausted     bool
}

func (m *Manager) computeQuotaWaitSchedule(
	sessionID string,
	prevWait *store.SessionInputQuotaWait,
	progressObserved bool,
	now time.Time,
) quotaWaitSchedule {
	attempt, waitStartedAt := m.peekQuotaAttemptForState(sessionID, prevWait, progressObserved, now)
	schedule := quotaWaitSchedule{
		attempt:       attempt,
		waitStartedAt: waitStartedAt,
		exhausted:     attempt >= quotaGateMaxRefusals,
	}
	if !schedule.exhausted {
		if delay := m.quotaGate.repeatWaitFor(attempt); delay > 0 {
			schedule.notBefore = now.Add(delay)
		}
	}
	return schedule
}

func (m *Manager) peekQuotaAttempt(
	sessionID string,
	turnState *promptTurnDispatchState,
	now time.Time,
) (int, time.Time) {
	if turnState == nil {
		return m.peekQuotaAttemptForState(sessionID, nil, false, now)
	}
	return m.peekQuotaAttemptForState(sessionID, turnState.quotaWait, turnState.quotaProgressObserved, now)
}

func (m *Manager) peekQuotaAttemptForState(
	sessionID string,
	prevWait *store.SessionInputQuotaWait,
	progressObserved bool,
	now time.Time,
) (int, time.Time) {
	m.quotaWaitTrack.mu.Lock()
	defer m.quotaWaitTrack.mu.Unlock()
	track := m.quotaWaitTrack.sessions[sessionID]
	var attempt int
	var waitStartedAt time.Time
	switch {
	case prevWait != nil && !progressObserved:
		attempt = prevWait.Attempt + 1
		waitStartedAt = prevWait.WaitStartedAt
	case track != nil && track.attempt > 0 && !progressObserved:
		attempt = track.attempt + 1
		waitStartedAt = track.waitStartedAt
	default:
		attempt = 1
		waitStartedAt = now
	}
	if waitStartedAt.IsZero() {
		waitStartedAt = now
	}
	return attempt, waitStartedAt
}

func (m *Manager) commitQuotaAttempt(
	sessionID string,
	attempt int,
	waitStartedAt time.Time,
	key quotaGateKey,
	until *time.Time,
) {
	m.quotaWaitTrack.mu.Lock()
	defer m.quotaWaitTrack.mu.Unlock()
	track := m.quotaWaitTrack.getOrCreateLocked(sessionID)
	track.attempt = attempt
	track.waitStartedAt = waitStartedAt
	track.key = key
	track.until = cloneTimePtr(until)
	track.resumeOffWaiting = false
}
