package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

type queuedInput struct {
	origin            json.RawMessage
	syntheticPrompt   *store.SessionInputSyntheticPrompt
	id                string
	promptAdmissionID string
	messageID         string
	idempotencyKey    string
	turnID            string
	eventID           string
	mode              string
	status            string
	text              string
	runtime           store.SessionInputRuntime
	skillInvocations  []commandpkg.Invocation
	mentions          []mention.Mention
	humanIngress      bool
	appIngress        bool
	attachments       []AttachmentMeta
	sessionGeneration int64
	// batch holds the consecutive agent and reply entries claimed to run in this entry's turn.
	batch []queuedInput
}

func queuedInputFromEntry(entry *store.SessionInputQueueEntry) queuedInput {
	return queuedInput{
		id:                entry.ID,
		syntheticPrompt:   entry.SyntheticPrompt,
		origin:            entry.Origin,
		promptAdmissionID: entry.PromptAdmissionID,
		messageID:         entry.MessageID,
		idempotencyKey:    entry.IdempotencyKey,
		turnID:            entry.TurnID,
		eventID:           entry.EventID,
		mode:              entry.Mode,
		status:            entry.Status,
		text:              entry.Text,
		runtime:           entry.Runtime,
		skillInvocations:  append([]commandpkg.Invocation(nil), entry.SkillInvocations...),
		mentions:          storedMentions(entry.MentionsJSON),
		humanIngress:      entry.HumanIngress,
		appIngress:        entry.AppIngress,
		attachments:       attachmentMetaFromStore(entry.Attachments),
		sessionGeneration: entry.SessionGeneration,
	}
}

// maxQueuedInputSelectAttempts bounds peek/claim disagreement retries. Each
// disagreement means the queue changed between the reads; a persistent one
// would otherwise recurse through Release without end.
const maxQueuedInputSelectAttempts = 3

// queuedInputReselectDelay is the first pause before re-selecting after the selection bound; each further
// bounded pass doubles it up to queuedInputReselectMaxDelay, so a queue that keeps changing is picked up
// again even when no turn end or new enqueue follows, without a busy loop.
const (
	queuedInputReselectDelay    = time.Second
	queuedInputReselectMaxDelay = 30 * time.Second
)

func (m *Manager) startNextQueuedInputPrompt(sessionID string) {
	if m.selectNextQueuedInputPrompt(sessionID) {
		m.scheduleQueuedInputReselect(sessionID)
	}
}

// ResumeQueuedInputDispatch wakes queues after daemon admission opens.
func (m *Manager) ResumeQueuedInputDispatch() {
	m.startTrackedPromptTask(func() {
		for _, session := range m.activeSessions() {
			m.startNextQueuedInputPrompt(session.ID)
		}
	})
}

// scheduleQueuedInputReselect re-kicks a queue whose selection stopped at its bound. It keeps retrying with
// bounded backoff while selection still hits the bound (entries pending, session idle) and stops once a
// pass dispatches, finds nothing to start, or the manager shuts down. Any turn end or enqueue also kicks.
func (m *Manager) scheduleQueuedInputReselect(sessionID string) {
	m.startTrackedPromptTask(func() {
		ctx := m.fallbackLifecycleContext()
		for delay := queuedInputReselectDelay; ; delay = min(2*delay, queuedInputReselectMaxDelay) {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if !m.selectNextQueuedInputPrompt(sessionID) {
				return
			}
		}
	})
}

// selectNextQueuedInputPrompt reports whether selection stopped at its bound with the queue still
// changing under it.
func (m *Manager) selectNextQueuedInputPrompt(sessionID string) bool {
	for attempt := 1; attempt <= maxQueuedInputSelectAttempts; attempt++ {
		if !m.tryStartNextQueuedInputPrompt(sessionID, attempt) {
			return false
		}
	}
	return true
}

// tryStartNextQueuedInputPrompt reports whether selection must retry because
// the claimed entry differed from the peeked one.
func (m *Manager) tryStartNextQueuedInputPrompt(sessionID string, attempt int) bool {
	target, session, selected, ok := m.peekNextQueuedInputPrompt(sessionID)
	if !ok {
		return false
	}
	// The claim is the durable admission boundary for queued turns. A failed
	// live Done projection must be repaired *before* that transaction reads
	// totals; submitPromptRequest's later check is too late to unclaim a row.
	if !selected.HumanIngress || selected.AppIngress {
		if err := m.ensureDailyBudgetObserverReady(m.fallbackLifecycleContext(), target); err != nil {
			m.sessionLogger(session).Warn("session: budget receipt recovery deferred queued claim",
				"entry_id", selected.ID, "error", err)
			// Keep the queued row untouched and retry with bounded backoff.
			return true
		}
	}
	if selected.OwnerKind == managedInputOwnerGoal {
		m.startManagedInputPrompt(session, managedInputFromQueueEntry(&selected))
		return false
	}
	defer m.trackPromptAdmission(target)()
	claimCtx := m.fallbackLifecycleContext()
	if err := m.checkNewWorkAdmission(claimCtx); err != nil {
		return false
	}
	dispatchCtx, unlock := m.lockSubagentInputDispatch(claimCtx, &selected)
	defer unlock()
	var entry store.SessionInputQueueEntry
	var claimed bool
	claim := func(ctx context.Context) error {
		var err error
		entry, claimed, err = m.inputQueue.ClaimSelected(ctx, target, selected.ID)
		return err
	}
	var err error
	if selected.HumanIngress && !selected.AppIngress {
		err = claim(claimCtx)
	} else {
		err = m.withDailyBudgetAdmission(claimCtx, target, claim)
	}
	if err != nil {
		m.sessionLogger(session).Warn("session: claim queued input failed", "error", err)
		return errors.Is(err, store.ErrSessionInputSelectionChanged) ||
			errors.Is(err, store.ErrDailyBudgetRecoveryPending)
	}
	ok = claimed
	m.applyQueuedInputInstancePause(claimCtx, session, entry.PausedInstance)
	if !ok {
		// A newly committed budget pause changes the eligible queue head: the
		// agent-authored input stays held, but operator ingress may now pass.
		// Re-select within the existing bounded loop.
		if entry.PausedInstance != nil {
			return true
		}
		next, found, peekErr := m.inputQueue.PeekNext(m.fallbackLifecycleContext(), target)
		return peekErr == nil && found && next.ID != selected.ID
	}
	if entry.ID != selected.ID {
		if releaseErr := m.inputQueue.Release(m.fallbackLifecycleContext(), target, entry.ID); releaseErr != nil {
			m.sessionLogger(session).Warn(
				"session: release reordered queued input failed",
				"entry_id", entry.ID,
				"error", releaseErr,
			)
			return false
		}
		if attempt == maxQueuedInputSelectAttempts {
			m.sessionLogger(session).Warn(
				"session: queued input selection kept changing; retrying shortly",
				"peeked_entry_id", selected.ID, "claimed_entry_id", entry.ID, "attempts", attempt,
			)
		}
		return true
	}
	head := queuedInputFromEntry(&entry)
	head.batch = m.claimQueuedInputBatch(session, target, &entry)
	m.dispatchQueuedInput(dispatchCtx, unlock, target, session, head)
	return false
}

func (m *Manager) peekNextQueuedInputPrompt(
	sessionID string,
) (string, *Session, store.SessionInputQueueEntry, bool) {
	if m == nil || m.inputQueue == nil {
		return "", nil, store.SessionInputQueueEntry{}, false
	}
	if _, held := m.restartInputsHeld.Load(sessionID); held {
		return "", nil, store.SessionInputQueueEntry{}, false
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return "", nil, store.SessionInputQueueEntry{}, false
	}
	session, err := m.lookupPromptSession(m.fallbackLifecycleContext(), target)
	if err != nil || session.IsPrompting() || session.Info().State != StateActive {
		return "", nil, store.SessionInputQueueEntry{}, false
	}
	entry, ok, err := m.inputQueue.PeekNext(m.fallbackLifecycleContext(), target)
	if err != nil {
		m.sessionLogger(session).Warn("session: peek queued input failed", "error", err)
		return "", nil, store.SessionInputQueueEntry{}, false
	}
	return target, session, entry, ok
}

func (m *Manager) dispatchQueuedInput(
	dispatchCtx context.Context,
	unlock func(),
	target string,
	session *Session,
	entry queuedInput,
) {
	req, err := m.newQueuedInputPromptRequest(target, entry)
	if err != nil {
		unlock()
		m.handleQueuedInputDispatchError(session, target, entry, req, err)
		return
	}
	if service := m.ReplyWatches(); service != nil {
		service.OnSteerResolved(m.fallbackLifecycleContext(), target, entry.messageID)
		for index := range entry.batch {
			service.OnSteerResolved(m.fallbackLifecycleContext(), target, entry.batch[index].messageID)
		}
	}
	if req.meta.Synthetic != nil && req.meta.Synthetic.Kind == subagentWakeKind {
		if service := m.subagentService(); service != nil {
			if err := service.OnWakeDispatched(dispatchCtx, target, entry.messageID); err != nil {
				unlock()
				m.handleQueuedInputDispatchError(session, target, entry, req, err)
				return
			}
		}
	}
	// Freeze the claimed batch, then release the parent lock before submission: failed
	// provider setup can synchronously publish a turn-settled lifecycle edge.
	unlock()
	dropped := map[string]struct{}{}
	req.batchDropped = func(entryID string) { dropped[entryID] = struct{}{} }
	req.queuedLinks = m.queuedTurnLinks.linksFor(entry)
	events, err := m.submitPromptRequest(m.fallbackLifecycleContext(), req)
	entry.batch = withoutDroppedQueuedInputs(entry.batch, dropped)
	if err != nil {
		m.handleQueuedInputDispatchError(session, target, entry, req, err)
		return
	}
	m.queuedTurnLinks.forget(entry)
	m.acceptQueuedInputDispatch(session, target, entry, req)
	m.startTrackedPromptTask(func() {
		canceled, failed := m.drainSubagentInputEvents(events)
		if req.meta.Synthetic != nil && req.meta.Synthetic.Kind == subagentWakeKind {
			if service := m.subagentService(); service != nil {
				if failed {
					m.logSubagentError(service.OnWakeFailed(m.fallbackLifecycleContext(), target, entry.messageID))
				} else {
					m.logSubagentError(
						service.OnWakeTurnSettled(m.fallbackLifecycleContext(), target, entry.messageID, canceled),
					)
				}
			}
		}
	})
}

// withoutDroppedQueuedInputs keeps the batched entries the head's turn actually carries.
func withoutDroppedQueuedInputs(batch []queuedInput, dropped map[string]struct{}) []queuedInput {
	if len(dropped) == 0 {
		return batch
	}
	kept := make([]queuedInput, 0, len(batch))
	for index := range batch {
		if _, gone := dropped[batch[index].id]; !gone {
			kept = append(kept, batch[index])
		}
	}
	return kept
}

func (m *Manager) newQueuedInputPromptRequest(
	target string,
	entry queuedInput,
) (promptRequest, error) {
	req := promptRequest{
		target:           target,
		message:          entry.text,
		authoredMessage:  entry.text,
		messageID:        entry.messageID,
		idempotencyKey:   entry.idempotencyKey,
		eventID:          entry.eventID,
		turnSource:       TurnSourceUser,
		meta:             acp.PromptMeta{TurnSource: string(TurnSourceUser)},
		runtime:          runtimeSelectionFromStore(entry.runtime),
		skillInvocations: append([]commandpkg.Invocation(nil), entry.skillInvocations...),
		mentions:         cloneMentions(entry.mentions),
		humanIngress:     entry.humanIngress,
		appIngress:       entry.appIngress,
		attachments:      cloneAttachmentMeta(entry.attachments),
		batch:            entry.batch,
	}
	origin, err := decodePromptOrigin(entry.origin)
	if err != nil {
		return req, err
	}
	req.meta.Origin = origin
	turnID := strings.TrimSpace(entry.turnID)
	if turnID == "" {
		var err error
		turnID, err = m.newPromptTurnID()
		if err != nil {
			return req, err
		}
	}
	req.turnID = turnID
	if entry.syntheticPrompt != nil {
		req.delivery = promptDeliveryFromQueue(entry.syntheticPrompt.Delivery)
		req.turnSource = TurnSourceSynthetic
		req.meta = acp.PromptMeta{TurnSource: acp.PromptTurnSourceSynthetic}
		var err error
		if req.meta.Synthetic, err = syntheticPromptMeta(entry.syntheticPrompt); err != nil {
			return req, fmt.Errorf("session: decode synthetic input metadata: %w", err)
		}
		req.meta, err = normalizePromptMeta(TurnSourceSynthetic, req.meta, promptSubmissionPathSynthetic)
		if err != nil {
			return req, err
		}
		req.runID = entry.syntheticPrompt.RunID
		return req, nil
	}
	req.runID, err = m.newPromptRunID()
	if err != nil {
		return req, err
	}
	return req, nil
}

func (m *Manager) handleQueuedInputDispatchError(
	session *Session,
	target string,
	entry queuedInput,
	req promptRequest,
	cause error,
) {
	// Batched entries never started: they return to the queue whatever failed, and a follower that
	// fails on its own is retried as the next head and settled there.
	m.releaseQueuedInputBatch(session, target, entry.batch)
	if errors.Is(cause, ErrPromptInProgress) || errors.Is(cause, ErrSessionNotActive) ||
		errors.Is(cause, store.ErrDailyBudgetRecoveryPending) ||
		errors.Is(cause, errSpawnWakeLookup) {
		if err := m.inputQueue.Release(m.fallbackLifecycleContext(), target, entry.id); err != nil {
			m.sessionLogger(session).Warn("session: release queued input failed", "entry_id", entry.id, "error", err)
		}
		if errors.Is(cause, errSpawnWakeLookup) || errors.Is(cause, store.ErrDailyBudgetRecoveryPending) {
			m.sessionLogger(session).Warn("session: retry child wake lookup", "entry_id", entry.id, "error", cause)
			m.scheduleQueuedInputReselect(target)
		}
		return
	}
	if err := m.inputQueue.MarkFailed(m.fallbackLifecycleContext(), target, entry.id, cause.Error()); err != nil {
		m.sessionLogger(session).Warn("session: mark queued input failed", "entry_id", entry.id, "error", err)
	}
	if service := m.ReplyWatches(); service != nil {
		service.OnSteerResolved(m.fallbackLifecycleContext(), target, entry.messageID)
		for index := range entry.batch {
			service.OnSteerResolved(m.fallbackLifecycleContext(), target, entry.batch[index].messageID)
		}
	}
	if req.meta.Synthetic != nil && req.meta.Synthetic.Kind == subagentWakeKind {
		if service := m.subagentService(); service != nil {
			m.logSubagentError(service.OnWakeFailed(m.fallbackLifecycleContext(), target, entry.messageID))
		}
	}
	marker := "Queued input failed before dispatch."
	if errors.Is(cause, errSpawnWakeStale) && req.meta.Synthetic != nil {
		meta := req.meta.Synthetic
		m.logSpawnWakeSuppressed(m.fallbackLifecycleContext(), target, SpawnWakeEvent{
			ChildSessionID: meta.ChildSessionID, WakeEventID: meta.WakeEventID,
			Reason: SpawnWakeReason(meta.Reason), Badge: Badge(meta.Badge),
		}, "stale", nil)
		marker = "Stale child wake discarded before dispatch."
	}
	m.emitTranscriptMarker(
		m.fallbackLifecycleContext(),
		session,
		req.turnID,
		transcript.MarkerPromptDropped,
		marker,
		queueEntryEvidence(entry.id, entry.sessionGeneration, entry.status, entry.mode, 0),
	)
	m.startNextQueuedInputPrompt(target)
}

func (m *Manager) acceptQueuedInputDispatch(
	session *Session,
	target string,
	entry queuedInput,
	req promptRequest,
) {
	m.acceptQueuedInputEntry(session, target, entry, req.turnID)
	for index := range entry.batch {
		m.acceptQueuedInputEntry(session, target, entry.batch[index], req.turnID)
	}
}

func (m *Manager) acceptQueuedInputEntry(session *Session, target string, entry queuedInput, turnID string) {
	if err := m.markQueuedInputSent(target, entry.id, turnID); err != nil {
		// The turn already started with this input, so the entry must not become failed: a failed row
		// invites a retry that duplicates the turn. The receipt is retried in the background instead.
		m.sessionLogger(session).Warn(
			"session: mark queued input sent failed after dispatch; retrying", "entry_id", entry.id, "error", err,
		)
		m.retryQueuedInputSent(session, target, entry, turnID)
		return
	}
	m.emitQueuedInputAccepted(session, entry, turnID)
}

func (m *Manager) emitQueuedInputAccepted(session *Session, entry queuedInput, turnID string) {
	evidence := queueEntryEvidence(entry.id, entry.sessionGeneration, entry.status, entry.mode, 0)
	evidence["message_id"] = entry.messageID
	evidence["authored_text"] = entry.text
	evidence["input_event_id"] = entry.eventID
	evidence["target_turn_id"] = turnID
	m.emitTranscriptMarker(
		m.fallbackLifecycleContext(),
		session,
		turnID,
		transcript.MarkerPromptAccepted,
		"Queued input accepted for dispatch.",
		evidence,
	)
}

// queuedInputSentAttempts bounds the synchronous retries of the idempotent sent receipt.
const queuedInputSentAttempts = 3

// queuedInputSentRetryDelay and queuedInputSentRetryMaxDelay pace the background sent-receipt retry.
const (
	queuedInputSentRetryDelay    = 100 * time.Millisecond
	queuedInputSentRetryMaxDelay = 5 * time.Second
)

func (m *Manager) markQueuedInputSent(target, entryID, turnID string) error {
	var err error
	for range queuedInputSentAttempts {
		if err = m.inputQueue.MarkSentInTurn(m.fallbackLifecycleContext(), target, entryID, turnID); err == nil {
			return nil
		}
	}
	return err
}

// retryQueuedInputSent keeps retrying the idempotent sent receipt of a started entry with bounded backoff
// until it lands, so the row stops holding a cap slot, blocking promotions, and reading as sending. It
// gives up after the first failed attempt once the consuming turn settled, or on shutdown; boot recovery
// settles a row still dispatching then.
func (m *Manager) retryQueuedInputSent(session *Session, target string, entry queuedInput, turnID string) {
	m.startTrackedPromptTask(func() {
		ctx := m.fallbackLifecycleContext()
		for delay := queuedInputSentRetryDelay; ; delay = min(2*delay, queuedInputSentRetryMaxDelay) {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			err := m.inputQueue.MarkSentInTurn(ctx, target, entry.id, turnID)
			if err == nil {
				m.emitQueuedInputAccepted(session, entry, turnID)
				m.startNextQueuedInputPrompt(target)
				return
			}
			if session.CurrentTurnID() != turnID {
				m.sessionLogger(session).Error(
					"session: mark queued input sent failed after its turn settled; boot recovery settles it",
					"entry_id", entry.id, "error", err,
				)
				return
			}
		}
	})
}
