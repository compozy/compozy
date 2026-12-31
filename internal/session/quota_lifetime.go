package session

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// shiftWorkerTTLForQuotaWait applies the incremental worker TTL shift for one quota wait
// segment at the end of the wait (before replay starts), persisting the accounted duration
// so failed reopens, dispatch retries, and cancellations never double-shift or add work time.
func (m *Manager) shiftWorkerTTLForQuotaWait(
	ctx context.Context,
	target *Session,
	waitStartedAt time.Time,
	segmentStartedAt time.Time,
	endedAt time.Time,
) time.Duration {
	if m == nil || target == nil || waitStartedAt.IsZero() {
		return 0
	}
	waitStarted := waitStartedAt.UTC()
	segStarted := waitStarted
	if !segmentStartedAt.IsZero() {
		segStarted = segmentStartedAt.UTC()
	}
	if endedAt.IsZero() {
		endedAt = m.now().UTC()
	} else {
		endedAt = endedAt.UTC()
	}
	desiredSeg := max(endedAt.Sub(segStarted), time.Duration(0))
	m.clearQuotaWaitTTLPause(target.ID)

	target.mu.Lock()
	delta, persist := applyQuotaWaitTTLDispatchShiftLocked(target, waitStarted, segStarted, desiredSeg)
	target.mu.Unlock()

	m.finishQuotaWaitTTLShift(ctx, target, delta, persist)
	return delta
}

func (m *Manager) clearQuotaWaitTTLPause(sessionID string) time.Time {
	m.quotaWaitTrack.mu.Lock()
	defer m.quotaWaitTrack.mu.Unlock()
	track := m.quotaWaitTrack.sessions[sessionID]
	if track == nil {
		return time.Time{}
	}
	pausedAt := track.ttlPausedAt
	track.ttlPausedAt = time.Time{}
	return pausedAt
}

func applyQuotaWaitTTLDispatchShiftLocked(
	target *Session,
	waitStarted time.Time,
	segStarted time.Time,
	desiredSeg time.Duration,
) (time.Duration, bool) {
	acct := target.quotaWaitTTL
	delta := desiredSeg
	newTotal := desiredSeg
	if acct != nil && acct.WaitStartedAt.Equal(waitStarted) {
		if acct.SegmentStartedAt.Equal(segStarted) {
			if desiredSeg <= acct.SegmentShifted {
				return 0, false
			}
			delta = desiredSeg - acct.SegmentShifted
		}
		newTotal = acct.TotalShifted + delta
	}
	if delta <= 0 {
		return 0, false
	}
	if target.Lineage == nil || target.Lineage.TTLExpiresAt == nil {
		return delta, false
	}
	shifted := target.Lineage.TTLExpiresAt.UTC().Add(delta)
	target.Lineage.TTLExpiresAt = &shifted
	target.quotaWaitTTL = &store.SessionQuotaWaitTTL{
		WaitStartedAt:    waitStarted,
		SegmentStartedAt: segStarted,
		SegmentShifted:   desiredSeg,
		TotalShifted:     newTotal,
	}
	return delta, true
}

func applyQuotaWaitTTLCancelShiftLocked(
	target *Session,
	pausedAt time.Time,
	waited time.Duration,
	now time.Time,
) (time.Duration, bool) {
	waitStarted := pausedAt.UTC()
	desiredTotal := waited
	if waitStarted.IsZero() {
		if desiredTotal <= 0 {
			return 0, false
		}
		inferred := now.Add(-desiredTotal)
		waitStarted = inferred
		if acct := target.quotaWaitTTL; acct != nil && !inferred.Before(acct.WaitStartedAt) &&
			inferred.Sub(acct.WaitStartedAt) < time.Second {
			waitStarted = acct.WaitStartedAt
		}
	} else if desiredTotal <= 0 {
		desiredTotal = max(now.Sub(waitStarted), time.Duration(0))
	}
	delta := desiredTotal
	if acct := target.quotaWaitTTL; acct != nil && acct.WaitStartedAt.Equal(waitStarted) {
		if desiredTotal <= acct.TotalShifted {
			return 0, false
		}
		delta = desiredTotal - acct.TotalShifted
	}
	if delta <= 0 {
		return 0, false
	}
	if target.Lineage == nil || target.Lineage.TTLExpiresAt == nil {
		return delta, false
	}
	shifted := target.Lineage.TTLExpiresAt.UTC().Add(delta)
	target.Lineage.TTLExpiresAt = &shifted
	target.quotaWaitTTL = &store.SessionQuotaWaitTTL{
		WaitStartedAt:    waitStarted,
		SegmentStartedAt: waitStarted,
		SegmentShifted:   desiredTotal,
		TotalShifted:     desiredTotal,
	}
	return delta, true
}

func (m *Manager) finishQuotaWaitTTLShift(
	ctx context.Context,
	target *Session,
	delta time.Duration,
	persist bool,
) {
	if persist {
		m.persistShiftedWorkerTTL(ctx, target)
	}
	if delta > 0 {
		if svc := m.subagentService(); svc != nil {
			if resumer, ok := svc.(interface{ ResumeTurnTimeout(string, time.Duration) }); ok {
				resumer.ResumeTurnTimeout(target.ID, delta)
			}
		}
	}
}

func (m *Manager) persistShiftedWorkerTTL(ctx context.Context, target *Session) {
	if err := m.persistSessionMetadataOnly(target); err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: persist shifted worker TTL failed", "error", err)
		return
	}
	if m.sessionCatalog == nil {
		return
	}
	info := target.Info()
	if err := m.sessionCatalog.RegisterSession(ctx, new(sessionCatalogInfoFromRuntime(info))); err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: persist shifted worker TTL catalog failed", "error", err)
	}
}

func (m *Manager) pauseQuotaWaitLifetimes(_ context.Context, target *Session, pausedAt time.Time) {
	if m == nil || target == nil {
		return
	}
	m.quotaWaitTrack.mu.Lock()
	track := m.quotaWaitTrack.getOrCreateLocked(target.ID)
	if track.ttlPausedAt.IsZero() {
		track.ttlPausedAt = pausedAt.UTC()
	}
	m.quotaWaitTrack.mu.Unlock()
	if svc := m.subagentService(); svc != nil {
		if pauser, ok := svc.(interface{ PauseTurnTimeout(string, time.Time) }); ok {
			pauser.PauseTurnTimeout(target.ID, pausedAt.UTC())
		}
	}
}

func (m *Manager) resumeQuotaWaitLifetimes(ctx context.Context, target *Session, waited time.Duration) {
	if m == nil || target == nil {
		return
	}
	now := m.now().UTC()
	pausedAt := m.clearQuotaWaitTTLPause(target.ID)

	target.mu.Lock()
	delta, persist := applyQuotaWaitTTLCancelShiftLocked(target, pausedAt, waited, now)
	target.mu.Unlock()

	m.finishQuotaWaitTTLShift(ctx, target, delta, persist)
}
