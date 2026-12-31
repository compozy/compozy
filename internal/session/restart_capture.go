package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// PrepareDaemonShutdown records intent before brokers or subprocesses can settle an interrupted turn.
// Agent exits finalized from here on take the daemon's shutdown classification.
func (m *Manager) PrepareDaemonShutdown(ctx context.Context, restart bool) error {
	m.markDaemonShutdown(restart)
	var errs []error
	infos, err := m.ListAll(ctx)
	if err != nil {
		return err
	}
	for _, info := range infos {
		active, ok := m.Get(info.ID)
		if ok && active.IsPrompting() && active.promptCancellationRequested(active.CurrentTurnID()) {
			// The user already canceled this turn; it is not interrupted work to continue.
			m.skipDaemonShutdownResume(ctx, active, active.CurrentTurnID())
			continue
		}
		if !ok || !active.IsPrompting() {
			if !restart && info.StopReason == store.StopShutdown {
				errs = append(errs, m.cancelPendingRestart(ctx, info.ID))
			}
			continue
		}
		meta := active.Meta()
		turnID := active.CurrentTurnID()
		if err := m.captureRestartInterruption(ctx, &meta, daemonShutdownCaptureReason(restart)); err != nil {
			errs = append(errs, err)
		}
		if active.promptCancellationRequested(turnID) {
			m.skipDaemonShutdownResume(ctx, active, turnID)
		}
	}
	return errors.Join(errs...)
}

func (m *Manager) cancelPendingRestart(ctx context.Context, id string) error {
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return err
	}
	checkpoint, pending, err := m.pendingRestartCheckpoint(ctx, &meta)
	if err != nil || !pending {
		return err
	}
	checkpoint.Reason = "daemon_stopped_by_user"
	return m.appendRestartEvent(ctx, &meta, restartSkippedEvent, checkpoint, "Stopped by user.")
}

// CaptureRestartInterruptions runs before pending-interaction expiration and history repair. A session
// that cannot be captured does not hide the sessions after it.
func (m *Manager) CaptureRestartInterruptions(ctx context.Context, infos []*Info) error {
	var errs []error
	for _, info := range infos {
		if info.StopReason != store.StopShutdown {
			continue
		}
		if err := m.captureStoppedSession(ctx, info.ID); err != nil {
			errs = append(errs, fmt.Errorf("session: capture restart interruption for %s: %w", info.ID, err))
		}
		if ctx.Err() != nil {
			break
		}
	}
	return errors.Join(errs...)
}

func (m *Manager) captureStoppedSession(ctx context.Context, id string) error {
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return err
	}
	return m.captureRestartInterruption(ctx, &meta, "")
}

func (m *Manager) captureRestartInterruption(ctx context.Context, meta *store.SessionMeta, reason string) error {
	checkpoint, found, err := m.latestRestartBoundary(ctx, meta)
	if err != nil || !found {
		return err
	}
	interrupted, err := m.restartEventExists(ctx, meta.ID, checkpoint.TurnID, restartInterruptedEvent)
	if err != nil {
		return err
	}
	if interrupted {
		if reason != "" {
			checkpoint.Reason = reason
			return m.appendRestartEvent(ctx, meta, restartSkippedEvent, checkpoint, "Stopped by user.")
		}
		return nil
	}
	quotaOwned, err := m.hasQuotaWaitForSourceTurn(ctx, meta.ID, checkpoint.TurnID)
	if err != nil {
		return err
	}
	if quotaOwned {
		return nil
	}
	terminal, err := m.restartTurnTerminal(ctx, meta.ID, checkpoint.TurnID)
	if err != nil || terminal {
		return err
	}
	checkpoint.Reason = reason
	if reason == "" && PromptDelivery(checkpoint.Delivery).isCommand() {
		checkpoint.Reason = "maintenance_command"
	}
	if m.attentionStore != nil && checkpoint.Reason == "" {
		interactions, err := m.PendingInteractions(ctx, meta.ID, []string{
			store.PendingInteractionStatusPending, store.PendingInteractionStatusOrphaned,
		})
		if err != nil {
			return err
		}
		if HasBlockingInteraction(interactions) {
			checkpoint.Reason = "pending_interaction"
		}
	}
	return m.appendRestartEvent(ctx, meta, restartInterruptedEvent, checkpoint, "Interrupted by CompozyOS restart.")
}

// HasPendingRestart reports unsettled restart work without scanning the complete transcript.
func (m *Manager) HasPendingRestart(ctx context.Context, id string) (bool, error) {
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return false, err
	}
	_, pending, err := m.pendingRestartCheckpoint(ctx, &meta)
	return pending, err
}

// RestartInterruptionSettled reports whether the stored events hold no interruption that waits for
// recovery. It reads no metadata, so the answer stays true while the session files do not change.
func (m *Manager) RestartInterruptionSettled(ctx context.Context, id string) (bool, error) {
	rows, err := m.Events(ctx, id, store.EventQuery{Type: restartInterruptedEvent, Limit: 1,
		Archive: store.EventArchiveUnarchived})
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return true, nil
	}
	for _, eventType := range []string{restartResumedEvent, restartSkippedEvent} {
		settled, err := m.restartEventExists(ctx, id, rows[0].TurnID, eventType)
		if err != nil || settled {
			return settled, err
		}
	}
	return false, nil
}
