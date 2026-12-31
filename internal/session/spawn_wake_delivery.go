package session

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

// SpawnWakeCoalesceKey names the queue row that merges the results of the children of one creator.
const SpawnWakeCoalesceKey = acp.PromptSyntheticKindSessionChild

// deferredSpawnWake is one wake that the queue of its creator refused before admission.
type deferredSpawnWake struct {
	creatorID string
	info      *Info
	event     SpawnWakeEvent
}

// creatorWakeDisabled reports a child that opted out of these wakes, as most children do. Provenance
// children and early stops decide later, because they can wake the creator without the option.
func (m *Manager) creatorWakeDisabled(ctx context.Context, creatorSessionID string, info *Info, badge Badge) bool {
	lineage := store.NormalizeSessionLineage(info.ID, info.Lineage)
	if lineage.NotifyCreator || provenanceWakeCandidate(info) || EndedEarlyAttention(info, badge) {
		return false
	}
	if reason, ok := spawnWakeReasonForBadge(badge); ok {
		m.logSpawnWakeSuppressed(ctx, creatorSessionID, SpawnWakeEvent{
			ChildSessionID: info.ID, Reason: reason, Badge: badge, WakeEventID: spawnWakeEventID(info, reason),
		}, "wake_creator_disabled", nil)
	}
	return true
}

func (m *Manager) deliverCreatorWake(ctx context.Context, creatorSessionID string, info *Info, event SpawnWakeEvent) {
	err := m.spawnWakeNotifier.WakeSpawnCreator(context.WithoutCancel(ctx), creatorSessionID, event)
	retry := spawnWakeCanRetry(err, info.StopReason == store.StopShutdown) || event.Automatic
	waited := false
	switch {
	case event.EndedEarly:
		// The bridge checks the durable admission ID before each attempt.
		retry = err != nil && !errors.Is(err, ErrSpawnWakeValidation) &&
			(!errors.Is(err, ErrSpawnWakeSessionNotLive) || m.earlyStopCreatorWaiting(ctx, creatorSessionID))
		m.setEarlyStopAlarmPending(info, creatorSessionID, retry)
	case !event.Automatic:
		waited = m.deferSpawnWake(creatorSessionID, info, event, errors.Is(err, ErrSpawnWakeRetryable))
	}
	if err != nil {
		if retry {
			m.releaseSpawnWakeEvent(event.WakeEventID)
		}
		if errors.Is(err, ErrSpawnWakeSessionNotLive) {
			if event.Automatic {
				m.logger.DebugContext(ctx, "session: child wake waits for main", "session_id", info.ID)
				return
			}
			m.logSpawnWakeSuppressed(ctx, creatorSessionID, event, "session_not_live", nil)
			return
		}
		if waited {
			m.logger.DebugContext(ctx, "session: child wake still waits for its creator",
				"wake_event_id", event.WakeEventID, "error", SanitizeSpawnWakeText(err.Error()))
			return
		}
		m.logSpawnWakeSuppressed(ctx, creatorSessionID, event, "delivery_failed", err)
		return
	}
	if event.EndedEarly {
		err = m.coverAlarmedFailure(ctx, creatorSessionID, info)
	} else {
		err = m.recordChildWakeCoverage(ctx, creatorSessionID, event)
	}
	if err != nil {
		if event.EndedEarly {
			// The bridge admits each alarm once, so the next attempt only repeats this record.
			m.setEarlyStopAlarmPending(info, creatorSessionID, true)
		}
		m.releaseSpawnWakeEvent(event.WakeEventID)
		m.logSpawnWakeSuppressed(ctx, creatorSessionID, event, "delivery_failed", err)
		return
	}
	m.childWakePending.Delete(info.ID)
	m.logger.InfoContext(
		ctx,
		"session.spawn_wake.delivered",
		"creator_session_id", creatorSessionID,
		"child_session_id", event.ChildSessionID,
		"wake_event_id", event.WakeEventID,
		jsonReasonFieldReason, event.Reason,
		"badge", event.Badge,
	)
}

// deferSpawnWake keeps a refused wake for the next supervision pass, or drops a settled one. The caller
// holds the reservation of the wake, so an attempt never races its own retry. It reports whether the wake
// already waited.
func (m *Manager) deferSpawnWake(creatorID string, info *Info, event SpawnWakeEvent, refused bool) bool {
	if !refused {
		m.deferredSpawnWakes.Delete(event.WakeEventID)
		return false
	}
	_, waited := m.deferredSpawnWakes.LoadOrStore(event.WakeEventID,
		deferredSpawnWake{creatorID: creatorID, info: info, event: event})
	return waited
}

// retryDeferredSpawnWakes offers each refused wake again. No later event repeats the edge of a child, so
// without this pass a full queue would lose the wake.
func (m *Manager) retryDeferredSpawnWakes(ctx context.Context) {
	m.deferredSpawnWakes.Range(func(_, value any) bool {
		wake, ok := value.(deferredSpawnWake)
		if ok && m.reserveSpawnWakeEvent(wake.event.WakeEventID) {
			m.retryDeferredSpawnWake(ctx, wake)
		}
		return ctx.Err() == nil
	})
}

func (m *Manager) retryDeferredSpawnWake(ctx context.Context, wake deferredSpawnWake) {
	err := m.validateSpawnWake(ctx, wake.creatorID, &acp.PromptSyntheticMeta{
		ChildSessionID: wake.event.ChildSessionID, Reason: string(wake.event.Reason),
		Badge: string(wake.event.Badge), WakeEventID: wake.event.WakeEventID,
	})
	if err != nil {
		if errors.Is(err, errSpawnWakeStale) {
			m.deferredSpawnWakes.Delete(wake.event.WakeEventID)
		}
		m.releaseSpawnWakeEvent(wake.event.WakeEventID)
		m.logger.DebugContext(ctx, "session: child wake retry skipped",
			"wake_event_id", wake.event.WakeEventID, "error", SanitizeSpawnWakeText(err.Error()))
		return
	}
	m.deliverCreatorWake(ctx, wake.creatorID, wake.info, wake.event)
}

func (m *Manager) logSpawnWakeSuppressed(
	ctx context.Context,
	creatorSessionID string,
	event SpawnWakeEvent,
	reason string,
	deliveryErr error,
) {
	attrs := []any{
		"suppression_reason", strings.TrimSpace(reason),
		"creator_session_id", strings.TrimSpace(creatorSessionID),
		"child_session_id", event.ChildSessionID,
		"wake_event_id", event.WakeEventID,
		jsonReasonFieldReason, event.Reason,
		"badge", event.Badge,
		"detail", event.Detail,
	}
	if deliveryErr != nil {
		attrs = append(attrs, "error", SanitizeSpawnWakeText(deliveryErr.Error()))
	}
	level := slog.LevelWarn
	switch reason {
	case spawnWakeCreatorDisabled, spawnWakeMonitorCovers, spawnWakeReplyWatchCovers, "self_wake":
		// The creator opted out, or another delivery already carries the same result.
		level = slog.LevelDebug
	}
	m.logger.Log(ctx, level, "session.spawn_wake.suppressed", attrs...)
}
