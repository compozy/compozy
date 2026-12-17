package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) prepareEarlyStopAlarm(
	ctx context.Context, creator string, info *Info, event *SpawnWakeEvent,
) bool {
	if err := m.checkEarlyStopQueue(ctx, info.ID); err != nil {
		m.setEarlyStopAlarmPending(info, creator, errors.Is(err, errSpawnWakeLookup))
		m.releaseSpawnWakeEvent(event.WakeEventID)
		m.logSpawnWakeSuppressed(ctx, creator, *event, "early_stop_queue", err)
		return false
	}
	if m.spawnWakeCovered(creator, info, event.Badge) {
		m.setEarlyStopAlarmPending(info, creator, false)
		m.logSpawnWakeSuppressed(ctx, creator, *event, "session_monitor_covers", nil)
		return false
	}
	// A shutdown-stopped provenance parent can resume independently. Retain
	// the alarm and revalidate it on supervision without starting that parent.
	if provenanceWakeCandidate(info) && m.earlyStopCreatorWaiting(ctx, creator) {
		m.setEarlyStopAlarmPending(info, creator, true)
		m.releaseSpawnWakeEvent(event.WakeEventID)
		return false
	}
	event.EndedEarly = true
	event.FinalAnswer = sanitizeSpawnWakeAnswer(m.endedEarlyAnswer(ctx, info))
	return true
}

func (m *Manager) earlyStopCreatorWaiting(ctx context.Context, creator string) bool {
	if parent, ok := m.Get(creator); ok {
		return parent.Info().State == StateStarting
	}
	parent, err := m.StoredStatus(ctx, creator)
	if err != nil {
		return !errors.Is(err, ErrSessionNotFound)
	}
	return parent.State == StateStopped && parent.StopReason == store.StopShutdown &&
		parent.ArchivedAt == nil && parent.ReplacedBySessionID == ""
}

// The alarm belongs to one marked settlement. A late notifier result must
// neither replace a newer retry nor restore an alarm that the user dismissed.
func (m *Manager) setEarlyStopAlarmPending(info *Info, creator string, pending bool) {
	child, ok := m.Get(info.ID)
	if !ok {
		return
	}
	child.mu.Lock()
	defer child.mu.Unlock()
	turn := info.EndedEarlyTurnID
	if turn == "" || child.EndedEarlyTurnID != turn || child.TranscriptEpoch != info.TranscriptEpoch ||
		store.NormalizeSessionLineage(child.ID, child.Lineage).ParentSessionID != creator ||
		(child.currentTurnID != "" && child.currentTurnID != turn) ||
		(child.earlyStopRetry.TurnID != "" && child.earlyStopRetry.TurnID != turn) {
		return
	}
	var retry store.SessionEarlyStopRetry
	if pending {
		retry = store.SessionEarlyStopRetry{
			TurnID: turn, TranscriptEpoch: info.TranscriptEpoch, CreatorID: creator, AlarmPending: true,
		}
	}
	child.setEarlyStopRetryLocked(retry)
}
