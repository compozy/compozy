package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// PrepareDaemonShutdown records intent before brokers or subprocesses can settle an interrupted turn.
// Agent exits finalized from here on take the daemon's shutdown classification.
func (m *Manager) PrepareDaemonShutdown(ctx context.Context, restart bool) error {
	m.markDaemonShutdown(restart)
	active := m.activeSessions()
	errs := make([]error, len(active))
	var workers errgroup.Group
	workers.SetLimit(restartResumeConcurrency)
	for index, session := range active {
		if ctx.Err() != nil {
			break
		}
		if !session.IsPrompting() {
			continue
		}
		workers.Go(func() error {
			turnID := session.CurrentTurnID()
			if !session.promptCancellationRequested(turnID) {
				meta := session.Meta()
				errs[index] = m.captureRestartInterruption(ctx, &meta, daemonShutdownCaptureReason(restart))
			}
			if session.promptCancellationRequested(turnID) {
				m.skipDaemonShutdownResume(ctx, session, turnID)
			}
			return nil
		})
	}
	if err := workers.Wait(); err != nil {
		return err
	}
	return errors.Join(append(errs, ctx.Err())...)
}

// CaptureRestartInterruptions runs before pending-interaction expiration and history repair. A session
// that cannot be captured does not hide the sessions after it.
func (m *Manager) CaptureRestartInterruptions(ctx context.Context, infos []*Info) error {
	var errs []error
	for _, info := range infos {
		if !isDaemonShutdownStop(info.StopReason, info.StopActor, info.StopDetail) {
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
	stop := sessionMetaStopReason(&meta)
	if !isDaemonShutdownStop(stop, meta.StopActor, meta.StopDetail) {
		return nil
	}
	awaitingRetry, err := m.reconcileRestartDispatch(ctx, &meta)
	if err != nil || awaitingRetry {
		return err
	}
	// A pause prevents dispatch, but the report must include a checkpoint that survived a crash.
	checkpoint, pending, err := m.unsettledRestartCheckpoint(ctx, &meta)
	if err != nil {
		return err
	}
	forced := stop == store.StopUserCanceled
	if !pending {
		if err := m.captureRestartInterruption(ctx, &meta, daemonShutdownCaptureReason(!forced)); err != nil {
			return err
		}
		checkpoint, pending, err = m.unsettledRestartCheckpoint(ctx, &meta)
	}
	if err != nil || !pending || (!forced && checkpoint.Reason == restartUserStopReason) {
		return err
	}
	if forced && checkpoint.Reason != restartPendingInteractionReason {
		checkpoint.Reason = restartUserStopReason
	}
	// Resolve only a candidate with a durable turn. The upgrade batch handles idle sessions.
	if _, err := m.checkedInterruption(ctx, id, false); err != nil {
		return err
	}
	// Repair a crash between the durable checkpoint and the catalog update before qualification.
	if err := m.projectRestartEvent(ctx, &meta, restartInterruptedEvent, checkpoint); err != nil {
		return err
	}
	m.reserveBootTurn(ctx, &meta, checkpoint)
	return nil
}

func (m *Manager) reserveBootTurn(
	ctx context.Context,
	meta *store.SessionMeta,
	checkpoint store.SessionRestartCheckpoint,
) {
	// Child owners decide when to resume, but their parents still need the interruption record.
	if !m.bootProcessesCheckpoint(meta, checkpoint) ||
		!restartResumeOwns(normalizeSessionType(Type(meta.SessionType)), meta.Lineage) {
		return
	}
	// Leave manual admission available when recovery already requires operator input.
	// A stopped parent can still reopen before its child enters the pool.
	reason, err := m.restartSkipReason(ctx, meta, checkpoint)
	if err != nil || reason == "" || reason == restartParentStoppedReason {
		m.reserveRestartInput(meta.ID)
	}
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
		if reason != "" && m.daemonShuttingDown() {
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
	terminal, err := m.restartTurnTerminal(ctx, meta, checkpoint.TurnID)
	if err != nil || terminal {
		return err
	}
	if !m.daemonShuttingDown() {
		checkpoint.InterruptedAt, err = m.crashInterruptionTime(ctx, meta.ID, checkpoint.TurnID)
		if err != nil {
			return err
		}
	}
	checkpoint.Reason = reason
	if reason == "" && PromptDelivery(checkpoint.Delivery).isCommand() {
		checkpoint.Reason = restartMaintenanceCommandReason
	}
	if m.attentionStore != nil && (checkpoint.Reason == "" || reason == restartUserStopReason) {
		interactions, err := m.PendingInteractions(ctx, meta.ID, []string{
			store.PendingInteractionStatusPending, store.PendingInteractionStatusOrphaned,
		})
		if err != nil {
			return err
		}
		if restartBlockingQuestion(interactions, checkpoint.TurnID) != "" {
			checkpoint.Reason = restartPendingInteractionReason
		}
	}
	return m.appendRestartEvent(ctx, meta, restartInterruptedEvent, checkpoint, "Interrupted by CompozyOS restart.")
}

// A permission belongs to the lost provider turn. Only a blocking question can wait for an answer.
func restartBlockingQuestion(interactions []store.PendingInteraction, turnID string) string {
	for i := range interactions {
		p := &interactions[i]
		if p.Kind == store.PendingInteractionKindClarify && p.Payload.Mode != toolspkg.ClarifyModeNonblocking &&
			(p.TurnID == "" || p.TurnID == turnID || p.TurnID == "clarify:"+p.ProviderRequestID) {
			return p.InteractionID
		}
	}
	return ""
}

// HasPendingRestart reports unsettled restart work without scanning the complete transcript.
func (m *Manager) HasPendingRestart(ctx context.Context, id string) (bool, error) {
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return false, err
	}
	_, pending, err := m.unsettledRestartCheckpoint(ctx, &meta)
	return pending, err
}

// RestartInterruptionSettled reports whether boot can skip recovery of this turn.
// Queue recovery owns a committed claim until dispatch or cancellation.
func (m *Manager) RestartInterruptionSettled(ctx context.Context, id string) (bool, error) {
	rows, err := m.Events(ctx, id, store.EventQuery{Type: restartInterruptedEvent, Limit: 1,
		Archive: store.EventArchiveUnarchived})
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return true, nil
	}
	return m.restartOutcomeRecorded(ctx, id, rows[0].TurnID)
}

// A release without a ledger only has the last durable activity of this turn.
func (m *Manager) crashInterruptionTime(ctx context.Context, id, turn string) (time.Time, error) {
	if !m.restartBoot.crashAt.IsZero() {
		return m.restartBoot.crashAt, nil
	}
	rows, err := m.Events(ctx, id, store.EventQuery{
		TurnID: turn, Limit: 1, Archive: store.EventArchiveUnarchived,
	})
	if err != nil || len(rows) == 0 {
		return time.Time{}, err
	}
	return rows[0].Timestamp, nil
}
