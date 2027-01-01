package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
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

func (outcome ShutdownOutcome) wakeDetail() string {
	if outcome.Refusal != "" {
		return "Daemon shutdown stopped this child. Continuation refused: " + outcome.Refusal + "."
	}
	return "Daemon shutdown stopped this child. No turn required continuation."
}

func (m *Manager) prepareSpawnWakeEvent(
	ctx context.Context, info *Info, badge Badge, reason SpawnWakeReason, shutdown, automatic bool, shutdownID string,
) (SpawnWakeEvent, error) {
	if shutdown && automatic {
		outcome, err := ReadShutdownOutcome(ctx, m, info.ID)
		if err != nil {
			return SpawnWakeEvent{}, err
		}
		if outcome.Refusal == "" {
			return SpawnWakeEvent{}, errChildStopReceiptMissing
		}
		stopped := *info
		stopped.StopDetail = outcome.wakeDetail()
		info = &stopped
	} else if shutdown && shutdownID == "" {
		return SpawnWakeEvent{}, errChildStopReceiptMissing
	}
	event := SpawnWakeEvent{
		ChildSessionID: strings.TrimSpace(info.ID), ChildAgentName: strings.TrimSpace(info.AgentName),
		Reason: reason, Badge: badge, Detail: spawnWakeDetail(info, badge), WakeEventID: spawnWakeEventID(info, reason),
	}.Normalize()
	if shutdown && !automatic {
		event.WakeEventID = shutdownID
	}
	return event, event.Validate()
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
	current, err := m.StoredStatus(ctx, info.ID)
	if err != nil || current.State != StateStopped || current.StopReason != store.StopShutdown ||
		current.ArchivedAt != nil || current.Lineage == nil || !current.Lineage.NotifyCreator ||
		current.Lineage.ParentSessionID != info.Lineage.ParentSessionID {
		return err
	}
	outcome, err := ReadShutdownOutcome(ctx, m, info.ID)
	if err != nil || outcome.StopID == "" || outcome.Pending || outcome.Continued {
		return err
	}
	wakeID := shutdownWakePrefix(info.ID) + outcome.StopID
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
		stopped := *current
		stopped.StopDetail = outcome.wakeDetail()
		m.dispatchChildWake(ctx, &stopped, BadgeStopped, settledTurn{}, childWakeEnrollment{shutdownID: wakeID})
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

func shutdownWakePrefix(id string) string {
	return "session-wake:" + id + ":shutdown:"
}

func (m *Manager) validateShutdownWake(ctx context.Context, id, wakeID string) error {
	current, err := m.StoredStatus(ctx, id)
	if errors.Is(err, ErrSessionNotFound) {
		return fmt.Errorf("%w: child no longer exists", errSpawnWakeStale)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errSpawnWakeLookup, err)
	}
	if current.State != StateStopped || current.StopReason != store.StopShutdown || current.ArchivedAt != nil {
		return fmt.Errorf("%w: child advanced", errSpawnWakeStale)
	}
	outcome, err := ReadShutdownOutcome(ctx, m, id)
	if err != nil {
		return fmt.Errorf("%w: %w", errSpawnWakeLookup, err)
	}
	if outcome.StopID == "" || outcome.Pending || outcome.Continued || shutdownWakePrefix(id)+outcome.StopID != wakeID {
		return fmt.Errorf("%w: shutdown receipt changed", errSpawnWakeStale)
	}
	return nil
}
