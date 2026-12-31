package session

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

// queuedSyntheticAgeNotice separates a wake that waits from one that a promotion pass finds just after its admission.
const queuedSyntheticAgeNotice = time.Minute

// promoteLongTurnQueuedInputs delivers queued messages from other sessions and child/monitor wakes, into a
// target whose turn has outlived session.messaging.queue_promote_after, as injected steering. A long Goal or
// orchestration turn may never reach "after the turn", so without this the message would wait for
// as long as the turn runs. Promotion keeps each entry's identity, so its reply watch still binds to
// the turn that consumes it. It never runs while operator input waits and never interrupts the turn:
// an injection the provider refuses degrades back to after-turn delivery.
func (m *Manager) promoteLongTurnQueuedInputs(ctx context.Context, session *Session) {
	if m == nil || m.inputQueue == nil || session == nil {
		return
	}
	// One pass runs at a time, but a request that arrives while a pass runs is never dropped: that pass
	// listed the queue before the new entry was admitted, so it runs again once it ends.
	session.inputPromotionRerun.Store(true)
	if !session.inputPromotionActive.CompareAndSwap(false, true) {
		return
	}
	for {
		session.inputPromotionRerun.Store(false)
		m.promoteLongTurnQueuedInputsOnce(ctx, session)
		if session.inputPromotionRerun.Load() {
			continue
		}
		session.inputPromotionActive.Store(false)
		// A request that raced the release saw the pass still active and returned; take it over.
		if !session.inputPromotionRerun.Load() || !session.inputPromotionActive.CompareAndSwap(false, true) {
			return
		}
	}
}

func (m *Manager) promoteLongTurnQueuedInputsOnce(ctx context.Context, session *Session) {
	after := m.messagingConfig().QueuePromoteAfter
	if after <= 0 {
		return
	}
	turnID, startedAt, ok := session.activeTurnStart()
	if !ok || m.now().Sub(startedAt) < after {
		return
	}
	entries, err := m.inputQueue.List(ctx, session.ID)
	if err != nil {
		m.sessionLogger(session).Warn("session: list queued input for promotion failed", "error", err)
		return
	}
	m.logOldestQueuedSyntheticAge(ctx, session, entries)
	if _, ok := m.injectedSteerer(session.processHandle()); !ok {
		return
	}
	if operatorInputWaits(entries) {
		// Operator input is ahead; promoting past it would let another session cut the line.
		return
	}
	// Injection runs on the live binding: an entry that asked for another runtime waits for its own turn.
	live := session.runtimeBindingSnapshot().selection
	liveRuntime := storeRuntimeSelection(&live)
	for index := range entries {
		entry := &entries[index]
		if !promotableQueuedInput(entry) || m.earlyStopWakeBlocked(ctx, session.ID, entry.SyntheticPrompt) {
			continue
		}
		// Runtime-less wakes use the live binding, including provider-applied defaults.
		if runtimeSelectionFromStore(entry.Runtime) != nil && !sameSessionInputRuntime(entry.Runtime, liveRuntime) {
			m.sessionLogger(session).DebugContext(ctx, "session: skip queued input promotion",
				"entry_id", entry.ID, "reason", "runtime_mismatch")
			continue
		}
		if declined, ok := session.promotionDeclined.Load(entry.ID); ok && declined == turnID {
			continue
		}
		delivery, promoted := m.promoteQueuedInput(ctx, session, entry, turnID)
		if promoted && delivery != store.SteerDeliveryInjected {
			// A pending or refused injection settles first; the next pass continues.
			return
		}
	}
}

func (m *Manager) logOldestQueuedSyntheticAge(
	ctx context.Context, session *Session, entries []store.SessionInputQueueEntry,
) {
	var oldest *store.SessionInputQueueEntry
	for index := range entries {
		entry := &entries[index]
		if entry.OwnerKind == store.SessionInputOwnerSynthetic && entry.Status == store.SessionInputQueueStatusQueued &&
			(oldest == nil || entry.EnqueuedAt.Before(oldest.EnqueuedAt)) {
			oldest = entry
		}
	}
	if oldest == nil {
		return
	}
	age := max(m.now().Sub(oldest.EnqueuedAt), 0)
	level := slog.LevelDebug
	if age >= queuedSyntheticAgeNotice {
		level = slog.LevelInfo
	}
	m.sessionLogger(session).Log(ctx, level, "session.input_queue.synthetic_age",
		"entry_id", oldest.ID, "oldest_queued_synthetic_age_ms", age.Milliseconds())
}

func promotableQueuedInput(entry *store.SessionInputQueueEntry) bool {
	eligible := entry.OwnerKind == "" && entry.OriginClass == store.SessionInputOriginClassAgent
	if entry.OwnerKind == store.SessionInputOwnerSynthetic {
		eligible = entry.SyntheticPrompt.CoalescedWakes() > 0
		if entry.SyntheticPrompt != nil {
			meta, err := syntheticPromptMeta(entry.SyntheticPrompt)
			eligible = eligible || err == nil && meta != nil &&
				(meta.Kind == acp.PromptSyntheticKindSessionReply ||
					isSpawnWakeMeta(meta) && meta.Kind != SpawnWakeKindChildSettled)
		}
	}
	if !eligible || entry.Mode != store.SessionInputQueueModeQueue || entry.SteerDelivery != "" ||
		entry.Status != store.SessionInputQueueStatusQueued ||
		len(entry.SkillInvocations) > 0 ||
		hasStoredMentions(entry.MentionsJSON) {
		return false
	}
	origin, err := decodePromptOrigin(entry.Origin)
	return err == nil && (origin == nil || !origin.AfterTurnOnly)
}

func (m *Manager) promoteQueuedInput(
	ctx context.Context,
	session *Session,
	entry *store.SessionInputQueueEntry,
	turnID string,
) (store.SteerDeliveryMode, bool) {
	entryID := entry.ID
	staged, promoted, err := m.inputQueue.PromoteQueuedAgentToSteer(ctx, session.ID, entryID, turnID)
	if err != nil {
		m.sessionLogger(session).Warn("session: promote queued input failed", "entry_id", entryID, "error", err)
		return "", false
	}
	if !promoted {
		return "", false
	}
	// The same input.pre_submit review an ordinary dispatch applies, only once the promotion is staged: a
	// refusal returns the message to the queue for that dispatch to settle, and a rewrite is what the
	// provider receives.
	turnSource := TurnSourceUser
	if entry.OwnerKind == store.SessionInputOwnerSynthetic {
		turnSource = TurnSourceSynthetic
	}
	message, err := m.dispatchInputPreSubmit(
		ctx,
		session,
		turnID,
		turnSource,
		staged.Text,
		attachmentMetaFromStore(staged.Attachments),
		storedMentions(staged.MentionsJSON),
	)
	if err != nil {
		session.promotionDeclined.Store(entryID, turnID)
		_, revertErr := m.revertPromotedQueuedInput(ctx, session, entryID)
		m.sessionLogger(session).Warn("session: input hook declined queued input promotion",
			"entry_id", entryID, "error", err, "revert_error", revertErr)
		return "", false
	}
	providerText := ""
	if message != staged.Text {
		providerText = message
	}
	session.promotedSteers.Store(entryID, struct{}{})
	err = m.activateSteeringInputText(ctx, session, &staged, providerText)
	// A pending injection keeps its completion watch, even when its resolution could not be saved, and
	// that watch returns a rejected promotion to the queue.
	watched := staged.SteerDelivery == store.SteerDeliveryPendingInjection &&
		(err == nil || errors.Is(err, errSteerDeliveredUnresolved))
	if !watched {
		session.promotedSteers.Delete(entryID)
	}
	if errors.Is(err, errSpawnWakeStale) && !errors.Is(err, errSpawnWakeInputPending) {
		meta, decodeErr := syntheticPromptMeta(staged.SyntheticPrompt)
		if decodeErr == nil {
			m.handleQueuedInputDispatchError(session, session.ID, queuedInputFromEntry(&staged),
				promptRequest{turnID: turnID, meta: acp.PromptMeta{Synthetic: meta}}, err)
			return "", false
		}
	}
	if err == nil && staged.SteerDelivery != store.SteerDeliveryInterruptFallback {
		return staged.SteerDelivery, true
	}
	if errors.Is(err, errSteerDeliveredUnresolved) {
		// The provider already holds the message: returning it to the queue would deliver it twice.
		m.sessionLogger(session).Error("session: promoted queued input delivered but not resolved",
			"entry_id", entryID, "error", err, "steer_delivery", staged.SteerDelivery)
		return staged.SteerDelivery, true
	}
	// Never drop, cancel, or interrupt with the message: a failed or fallen-back injection returns it to
	// plain after-turn delivery, releasing the sender's queued-steer slot.
	reverted, revertErr := m.revertPromotedQueuedInput(ctx, session, entryID)
	m.sessionLogger(session).Warn(
		"session: promoted queued input not injected; deferring to after the turn",
		"entry_id", entryID, "error", err, "steer_delivery", staged.SteerDelivery,
		"reverted", reverted, "revert_error", revertErr,
	)
	return "", true
}

// revertPromotedQueuedInput returns a staged promotion to after-turn delivery. The staged row was hidden
// from ordinary dispatch, so a turn that ended meanwhile skipped it; dispatch restarts once it is back.
func (m *Manager) revertPromotedQueuedInput(ctx context.Context, session *Session, entryID string) (bool, error) {
	reverted, err := m.inputQueue.RevertPromotedAgent(context.WithoutCancel(ctx), session.ID, entryID)
	if err == nil && reverted {
		m.startNextQueuedInputPrompt(session.ID)
	}
	return reverted, err
}

// schedulePromoteLongTurnQueuedInputs runs one promotion pass outside the caller's lock order.
func (m *Manager) schedulePromoteLongTurnQueuedInputs(session *Session) {
	if m == nil || session == nil || m.messagingConfig().QueuePromoteAfter <= 0 {
		return
	}
	m.startTrackedPromptTask(func() {
		m.promoteLongTurnQueuedInputs(m.fallbackLifecycleContext(), session)
	})
}

// activeTurnStart reports the live turn and when its runtime activity started.
func (s *Session) activeTurnStart() (string, time.Time, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	startedAt, ok := s.activeTurnStartLocked()
	if !ok {
		return "", time.Time{}, false
	}
	return s.currentTurnID, startedAt, true
}

func (s *Session) activeTurnStartLocked() (time.Time, bool) {
	if s.currentTurnID == "" || s.Liveness == nil || s.Liveness.Activity == nil {
		return time.Time{}, false
	}
	activity := s.Liveness.Activity
	if activity.TurnID != s.currentTurnID || activity.TurnStartedAt == nil || activity.TurnStartedAt.IsZero() {
		return time.Time{}, false
	}
	return activity.TurnStartedAt.UTC(), true
}
