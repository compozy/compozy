package session

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// shiftWorkerTTLForQuotaWait applies the incremental worker TTL shift for one quota wait
// segment at the end of the wait (dispatch admission, cancellation, or rollback), persisting
// the accounted duration so failed reopens, retries, restarts, and cancellations never
// double-shift a segment or add execution time between repeated waits.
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
	delta, persist := applyQuotaWaitTTLShiftLocked(target, waitStarted, segStarted, desiredSeg)
	target.mu.Unlock()

	m.finishQuotaWaitTTLShift(ctx, target, delta, persist)
	return delta
}

func (m *Manager) clearQuotaWaitTTLPause(sessionID string) (waitStarted, segStarted time.Time) {
	m.quotaWaitTrack.mu.Lock()
	defer m.quotaWaitTrack.mu.Unlock()
	track := m.quotaWaitTrack.sessions[sessionID]
	if track == nil {
		return time.Time{}, time.Time{}
	}
	waitStarted = track.ttlWaitStartedAt
	segStarted = track.ttlPausedAt
	track.ttlWaitStartedAt = time.Time{}
	track.ttlPausedAt = time.Time{}
	return waitStarted, segStarted
}

func applyQuotaWaitTTLShiftLocked(
	target *Session,
	waitStarted time.Time,
	segStarted time.Time,
	desiredSeg time.Duration,
) (time.Duration, bool) {
	acct := target.quotaWaitTTL
	delta := desiredSeg
	newTotal := desiredSeg
	if acct != nil && acct.WaitStartedAt.Equal(waitStarted) {
		switch {
		case segStarted.Before(acct.SegmentStartedAt):
			return 0, false
		case acct.SegmentStartedAt.Equal(segStarted):
			if desiredSeg <= acct.SegmentShifted {
				return 0, false
			}
			delta = desiredSeg - acct.SegmentShifted
			newTotal = acct.TotalShifted + delta
		default:
			newTotal = acct.TotalShifted + delta
		}
	}
	if delta <= 0 {
		return 0, false
	}
	target.quotaWaitTTL = &store.SessionQuotaWaitTTL{
		WaitStartedAt:    waitStarted,
		SegmentStartedAt: segStarted,
		SegmentShifted:   desiredSeg,
		TotalShifted:     newTotal,
	}
	if target.Lineage == nil || target.Lineage.TTLExpiresAt == nil {
		return delta, false
	}
	shifted := target.Lineage.TTLExpiresAt.UTC().Add(delta)
	target.Lineage.TTLExpiresAt = &shifted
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

func (m *Manager) pauseQuotaWaitLifetimes(
	_ context.Context,
	target *Session,
	waitStartedAt time.Time,
	segmentStartedAt time.Time,
) {
	if m == nil || target == nil {
		return
	}
	waitStarted := waitStartedAt.UTC()
	segStarted := segmentStartedAt.UTC()
	if segStarted.IsZero() {
		segStarted = waitStarted
	}
	if waitStarted.IsZero() {
		waitStarted = segStarted
	}
	if segStarted.IsZero() {
		return
	}
	m.quotaWaitTrack.mu.Lock()
	track := m.quotaWaitTrack.getOrCreateLocked(target.ID)
	if track.ttlPausedAt.IsZero() ||
		!track.ttlWaitStartedAt.Equal(waitStarted) ||
		segStarted.After(track.ttlPausedAt) {
		track.ttlWaitStartedAt = waitStarted
		track.ttlPausedAt = segStarted
	}
	pausedAt := track.ttlPausedAt
	m.quotaWaitTrack.mu.Unlock()
	if svc := m.subagentService(); svc != nil {
		if pauser, ok := svc.(interface{ PauseTurnTimeout(string, time.Time) }); ok {
			pauser.PauseTurnTimeout(target.ID, pausedAt)
		}
	}
}

func (m *Manager) resumeQuotaWaitLifetimes(ctx context.Context, target *Session) {
	if m == nil || target == nil {
		return
	}
	waitStarted, segStarted := m.clearQuotaWaitTTLPause(target.ID)
	if waitStarted.IsZero() && segStarted.IsZero() {
		return
	}
	if waitStarted.IsZero() {
		waitStarted = segStarted
	}
	m.shiftWorkerTTLForQuotaWait(ctx, target, waitStarted, segStarted, m.now().UTC())
}
