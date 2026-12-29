package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func spawnWakeCanRetry(err error, shutdown bool) bool {
	// Shutdown recovery checks SyntheticWakeAdmitted durably before redispatching any failed delivery.
	return shutdown || errors.Is(err, ErrSpawnWakeRetryable)
}

func (m *Manager) spawnShutdownWakeState(info *Info, badge Badge) (shutdown, deferred bool) {
	shutdown = badge == BadgeStopped && info.StopReason == store.StopShutdown
	if !shutdown {
		return false, false
	}
	// The durable stop event owns this wake. Boot derives it after finalization;
	// querying history here would wait on the finalization invoking this callback.
	m.mu.RLock()
	_, deferred = m.finalizing[info.ID]
	m.mu.RUnlock()
	return shutdown, deferred
}

func (m *Manager) prepareSpawnWakeEvent(
	ctx context.Context, info *Info, badge Badge, reason SpawnWakeReason, shutdown bool,
) (SpawnWakeEvent, error) {
	event := SpawnWakeEvent{
		ChildSessionID: strings.TrimSpace(info.ID), ChildAgentName: strings.TrimSpace(info.AgentName),
		Reason: reason, Badge: badge, Detail: spawnWakeDetail(info, badge), WakeEventID: spawnWakeEventID(info, reason),
	}.Normalize()
	if shutdown {
		id, err := m.spawnShutdownWakeID(ctx, info.ID)
		if err != nil {
			return event, err
		}
		if id == "" {
			return event, errChildStopReceiptMissing
		}
		event.WakeEventID = id
		event.Detail = "Daemon shutdown stopped this child. Inspect its current status before intervening."
	}
	return event, event.Validate()
}

func (m *Manager) spawnShutdownWakeID(ctx context.Context, id string) (string, error) {
	rows, err := m.Events(ctx, id, store.EventQuery{Type: EventTypeSessionStopped, Limit: 1,
		Archive: store.EventArchiveUnarchived})
	if err != nil || len(rows) == 0 {
		return "", err
	}
	event, err := transcript.UnmarshalAgentEvent(rows[0].Content)
	if err != nil || event.StopReason != string(store.StopShutdown) {
		return "", err
	}
	return fmt.Sprintf("session-wake:%s:shutdown:%s", id, rows[0].ID), nil
}

func (m *Manager) recoverSpawnShutdownWakes(ctx context.Context, infos []*Info) error {
	started, count := time.Now(), 0
	defer func() { m.logRestartPhase(ctx, "recoverSpawnShutdownWakes", started, count) }()
	if m.spawnWakeNotifier == nil {
		return nil
	}
	filter, withheld := restartFilter(ctx), 0
	parents := make(map[string]bool)
	for _, info := range infos {
		if info == nil || info.StopReason != store.StopShutdown || info.Lineage == nil ||
			!info.Lineage.NotifyCreator || info.Type == SessionTypeTriage || info.ArchivedAt != nil ||
			(info.Lineage.TTLExpiresAt != nil && !info.Lineage.TTLExpiresAt.After(m.now())) {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if filter.blocks(ctx, info.Lineage.ParentSessionID) {
			if !filter.moved[info.Lineage.ParentSessionID] {
				withheld++
			}
			continue
		}
		// The stop event owns this notification even if the worker has resumed.
		// Its durable admission ID prevents duplicate delivery across restarts.
		count++
		if err := m.recoverSpawnShutdownWake(ctx, info, parents); err != nil && ctx.Err() == nil {
			m.logger.WarnContext(ctx, "session: shutdown wake recovery unavailable", "session_id", info.ID,
				"parent_session_id", info.Lineage.ParentSessionID, "error", err)
		}
	}
	if withheld > 0 {
		m.logger.WarnContext(ctx, "session: shutdown wake recovery withheld", "children", withheld,
			"reason", "parent_recovery_incomplete")
	}
	return ctx.Err()
}

func (m *Manager) recoverSpawnShutdownWake(ctx context.Context, info *Info, parents map[string]bool) error {
	wakeID, err := m.spawnShutdownWakeID(ctx, info.ID)
	if err != nil || wakeID == "" {
		return err
	}
	parentID := info.Lineage.ParentSessionID
	admitted, err := m.SyntheticWakeAdmitted(ctx, parentID, wakeID)
	if err != nil {
		return fmt.Errorf("read shutdown wake admission: %w", err)
	}
	if admitted {
		return nil
	}
	ready, found := parents[parentID]
	if !found {
		ready, err = m.prepareShutdownWakeParent(ctx, parentID)
		if err != nil {
			return err
		}
		parents[parentID] = ready
	}
	if ready {
		stopped := *info
		stopped.State, stopped.StopReason = StateStopped, store.StopShutdown
		m.dispatchSpawnWake(ctx, &stopped, BadgeStopped)
	}
	return nil
}

func (m *Manager) prepareShutdownWakeParent(ctx context.Context, parentID string) (bool, error) {
	parent, err := m.StoredStatus(ctx, parentID)
	if errors.Is(err, ErrSessionNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read shutdown wake parent: %w", err)
	}
	if parent.State != StateActive {
		if parent.State != StateStopped || parent.StopReason != store.StopShutdown {
			return false, nil
		}
		if err := m.resumeRestartWaitingSession(ctx, parentID); err != nil {
			return false, fmt.Errorf("resume shutdown wake parent: %w", err)
		}
	}
	return true, nil
}
