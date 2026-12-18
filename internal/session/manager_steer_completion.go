package session

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// watchSteerCompletion settles a pending injection once the provider reports its outcome. unresolved marks
// a pending steer whose resolution could not be saved at injection time; the watch saves it first, so the
// outcome still settles without sending the guidance again.
func (m *Manager) watchSteerCompletion(
	session *Session, entryID string, completion <-chan error, unresolved bool,
) {
	m.startTrackedPromptTask(func() {
		deliveryErr, open := <-completion
		_, promoted := session.promotedSteers.LoadAndDelete(entryID)
		if !open {
			deliveryErr = errors.New("session: steer completed without a result")
		}
		delivery := store.SteerDeliveryInjected
		if deliveryErr != nil {
			session.forgetCreatorSteerInput(entryID)
			delivery = store.SteerDeliveryInterruptFallback
		}
		ctx := m.fallbackLifecycleContext()
		defer func() {
			if service := m.ReplyWatches(); service != nil {
				service.OnSteerResolved(ctx, session.ID, "")
			}
		}()
		resolved, changed, err := m.settleSteerCompletion(ctx, session, entryID, delivery, unresolved, promoted)
		if err != nil {
			m.sessionLogger(session).
				Error("session: settle steer completion failed", "entry_id", entryID, "error", err)
			return
		}
		if !changed {
			return
		}
		if err := m.recordAcceptedSteerInput(ctx, session, &resolved); err != nil {
			m.sessionLogger(session).
				Error("session: persist confirmed guidance failed", "entry_id", entryID, "error", err)
		}
		m.emitSteerMarker(ctx, session, &resolved)
		if deliveryErr == nil {
			return
		}
		m.sessionLogger(session).Warn("session: pending steer failed; falling back",
			"entry_id", entryID, "error", deliveryErr)
		if promoted {
			m.startNextQueuedInputPrompt(session.ID)
			return
		}
		if err := m.activateSteerFallback(ctx, session, &resolved); err != nil {
			m.sessionLogger(session).
				Error("session: activate pending steer fallback failed", "entry_id", entryID, "error", err)
		}
	})
}

// settleSteerCompletion retains the lease and provider outcome while storage recovers. Each attempt
// serializes with Stop, but logging and backoff happen without the session lock.
func (m *Manager) settleSteerCompletion(
	ctx context.Context, session *Session, entryID string, delivery store.SteerDeliveryMode, unresolved, promoted bool,
) (store.SessionInputQueueEntry, bool, error) {
	for delay := queuedInputSentRetryDelay; ; delay = min(2*delay, queuedInputSentRetryMaxDelay) {
		// Serialize the delivery decision with prepareStop's lifecycle transition.
		session.mu.Lock()
		if session.State != StateActive {
			session.mu.Unlock()
			return store.SessionInputQueueEntry{}, false, m.inputQueue.CancelPendingSteer(ctx, session.ID, entryID)
		}
		var (
			resolved store.SessionInputQueueEntry
			changed  bool
			err      error
		)
		if unresolved {
			resolved, err = m.resolveAcceptedSteer(ctx, session.ID, entryID, store.SteerDeliveryPendingInjection)
			unresolved = err != nil
			if err == nil && resolved.SupersededBy != "" {
				session.settlePendingTurnHopResetLocked(resolved.TargetTurnID, resolved.EventID, delivery)
				session.mu.Unlock()
				return resolved, false, nil
			}
		}
		if err == nil {
			resolved, changed, err = m.settleInjectionLocked(ctx, session, entryID, delivery, promoted)
		}
		if err == nil {
			session.settlePendingTurnHopResetLocked(resolved.TargetTurnID, resolved.EventID, delivery)
			if changed {
				session.steerDelivery = resolved.SteerDelivery
			}
		}
		session.mu.Unlock()
		if err == nil {
			return resolved, changed, nil
		}
		m.sessionLogger(session).Warn("session: settle steer completion failed; retrying",
			"entry_id", entryID, "error", err)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return store.SessionInputQueueEntry{}, false, ctx.Err()
		case <-timer.C:
		}
	}
}

// A rejected promotion returns directly to the original queue. Only a requested
// steer can fall back to an interrupt or wait for a tool boundary.
func (m *Manager) settleInjectionLocked(
	ctx context.Context, session *Session, id string, delivery store.SteerDeliveryMode, promoted bool,
) (store.SessionInputQueueEntry, bool, error) {
	if delivery == store.SteerDeliveryInterruptFallback {
		pending, err := m.inputQueue.Get(ctx, session.ID, id)
		if err != nil {
			return store.SessionInputQueueEntry{}, false, err
		}
		if promoted {
			changed, err := m.inputQueue.RevertPromotedAgent(ctx, session.ID, id)
			// Preserve the rejected turn identity for its transcript marker.
			pending.SteerDelivery = delivery
			pending.Status = store.SessionInputQueueStatusQueued
			pending.Mode = store.SessionInputQueueModeQueue
			pending.Delivery = store.SessionInputDeliveryAfterTurn
			return pending, changed, err
		}
		delivery = m.boundarySteerDeliveryLocked(session, &pending)
	}
	return m.inputQueue.SettlePendingSteer(ctx, session.ID, id, delivery)
}
