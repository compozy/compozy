package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

type queuedInput struct {
	origin                 json.RawMessage
	syntheticPrompt        *store.SessionInputSyntheticPrompt
	quotaWait              *store.SessionInputQuotaWait
	id                     string
	promptAdmissionID      string
	messageID              string
	idempotencyKey         string
	turnID                 string
	eventID                string
	mode                   string
	status                 string
	text                   string
	runtime                store.SessionInputRuntime
	skillInvocations       []commandpkg.Invocation
	mentions               []mention.Mention
	browserAnnotationsJSON string
	humanIngress           bool
	appIngress             bool
	ownerKind              string
	originClass            string
	enqueuedAt             time.Time
	attachments            []AttachmentMeta
	sessionGeneration      int64
	priority               int
	taskRunID              string
	// attemptCount identifies this lease of the row, because each claim increments it.
	attemptCount int
	// batch holds the consecutive agent and reply entries claimed to run in this entry's turn.
	batch []queuedInput
}

func queuedInputFromEntry(entry *store.SessionInputQueueEntry) queuedInput {
	return queuedInput{
		id: entry.ID, syntheticPrompt: entry.SyntheticPrompt, quotaWait: entry.QuotaWait,
		origin: entry.Origin, promptAdmissionID: entry.PromptAdmissionID, messageID: entry.MessageID,
		idempotencyKey: entry.IdempotencyKey, turnID: entry.TurnID, eventID: entry.EventID,
		mode: entry.Mode, status: entry.Status, text: entry.Text, runtime: entry.Runtime,
		skillInvocations: append([]commandpkg.Invocation(nil), entry.SkillInvocations...),
		mentions:         storedMentions(entry.MentionsJSON), browserAnnotationsJSON: entry.BrowserAnnotationsJSON,
		humanIngress: entry.HumanIngress, appIngress: entry.AppIngress, ownerKind: entry.OwnerKind,
		originClass: entry.OriginClass, enqueuedAt: entry.EnqueuedAt,
		attachments: attachmentMetaFromStore(entry.Attachments), sessionGeneration: entry.SessionGeneration,
		priority: entry.Priority, taskRunID: entry.TaskRunID, attemptCount: entry.AttemptCount,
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

// tryStartNextQueuedInputPrompt reports whether selection must retry a deferred
// claim, a store failure or a change between the queue snapshot and the claim.
func (m *Manager) tryStartNextQueuedInputPrompt(ctx context.Context, sessionID string, attempt int) bool {
	ctx, releaseMove, gateErr := m.guardMove(ctx, sessionID, moveQueuedTurn)
	if gateErr != nil {
		if !errors.Is(gateErr, ErrPromptInProgress) {
			return false
		}
		// Retry a writer blocked by move admission only when a queued turn exists.
		_, _, _, pending, peekErr := m.peekNextQueuedInputPrompt(sessionID)
		return pending || queueStoreRetryable(ctx, peekErr)
	}
	defer releaseMove()
	target, session, selected, ok, err := m.peekNextQueuedInputPrompt(sessionID)
	if !ok {
		return queueStoreRetryable(ctx, err)
	}
	deferred, ready, retry := m.selectUnblockedInput(ctx, session, &selected)
	if !ready {
		return retry
	}
	if m.deferQueuedInputForBudget(session, &selected) {
		return true
	}
	if selected.OwnerKind == managedInputOwnerGoal {
		m.startManagedInputPrompt(session, managedInputFromQueueEntry(&selected))
		return false
	}
	defer m.trackPromptAdmission(target)()
	if err := admission.CheckRuntime(ctx, m.workAdmission); err != nil {
		return false
	}
	dispatchCtx, unlock := m.lockSubagentInputDispatch(ctx, &selected)
	defer unlock()
	entry, claimed, err := m.claimSelectedQueuedInput(ctx, session, target, &selected, deferred)
	if err != nil {
		m.sessionLogger(session).Warn("session: claim queued input failed", "error", err)
		return queueStoreRetryable(ctx, err)
	}
	if !claimed {
		// A newly committed budget pause changes the eligible queue head: the
		// agent-authored input stays held, but operator ingress may now pass.
		// Re-select within the existing bounded loop.
		if entry.PausedInstance != nil {
			return true
		}
		next, found, peekErr := m.inputQueue.PeekNext(m.fallbackLifecycleContext(), target, deferred...)
		return queueStoreRetryable(ctx, peekErr) || (found && next.ID != selected.ID)
	}
	if entry.ID != selected.ID {
		return m.handleChangedQueuedInputClaim(session, target, selected.ID, &entry, attempt)
	}
	if !m.checkClaimedQuotaGate(session, target, &entry) {
		return false
	}
	head := queuedInputFromEntry(&entry)
	if entry.QuotaWait == nil {
		head.batch = m.claimQueuedInputBatch(session, target, &entry)
	}
	m.dispatchQueuedInput(dispatchCtx, unlock, target, session, head)
	return false
}

func (m *Manager) deferQueuedInputForBudget(
	session *Session,
	selected *store.SessionInputQueueEntry,
) bool {
	// Repair a failed Done projection before the claim transaction reads
	// the totals. The later check in submitPromptRequest cannot undo a claim.
	if !selected.HumanIngress || selected.AppIngress {
		if err := m.ensureDailyBudgetObserverReady(m.fallbackLifecycleContext(), session.ID); err != nil {
			m.sessionLogger(session).Warn("session: budget receipt recovery deferred queued claim",
				"entry_id", selected.ID, "error", err)
			// Keep the queued row untouched and retry with bounded backoff.
			return true
		}
	}
	return false
}

// peekNextQueuedInputPrompt returns the queue head of a session that can start input now. The error
// reports only a failed queue read.
func (m *Manager) peekNextQueuedInputPrompt(
	sessionID string,
) (string, *Session, store.SessionInputQueueEntry, bool, error) {
	if m == nil || m.inputQueue == nil {
		return "", nil, store.SessionInputQueueEntry{}, false, nil
	}
	if _, held := m.restartInputsHeld.Load(sessionID); held {
		return "", nil, store.SessionInputQueueEntry{}, false, nil
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return "", nil, store.SessionInputQueueEntry{}, false, nil
	}
	session, err := m.lookupPromptSession(m.fallbackLifecycleContext(), target)
	if err != nil || session.IsPrompting() || session.Info().State != StateActive {
		return "", nil, store.SessionInputQueueEntry{}, false, nil
	}
	if proc := session.processHandle(); proc != nil && isProcessDone(proc) {
		return "", nil, store.SessionInputQueueEntry{}, false, nil
	}
	entry, ok, err := m.inputQueue.PeekNext(m.fallbackLifecycleContext(), target)
	if err != nil {
		m.sessionLogger(session).Warn("session: peek queued input failed", "error", err)
		return "", nil, store.SessionInputQueueEntry{}, false, err
	}
	return target, session, entry, ok, nil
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
	// The line reads the session status, so it must not run under the parent lock.
	req.message = m.withCaseTaskLine(m.fallbackLifecycleContext(), target, &entry, req.message)
	if !m.admitQueuedInputQuotaGate(session, target, &entry) {
		return
	}
	m.prepareQueuedQuotaWaitDispatch(m.fallbackLifecycleContext(), target, &entry, &req)
	dropped := map[string]struct{}{}
	if len(entry.batch) > 0 {
		req.setBatch(&queuedPromptBatch{entries: entry.batch, dropped: dropped})
	}
	req.queuedLinks = m.queuedTurnLinks.linksFor(entry)
	// Each receipt of the batch carries this time, so no receipt can start the turn after its first tool call.
	sentAt := m.now()
	events, err := m.submitPromptRequest(m.fallbackLifecycleContext(), req)
	entry.batch = withoutDroppedQueuedInputs(entry.batch, dropped)
	if err != nil {
		m.handleQueuedInputDispatchError(session, target, entry, req, err)
		return
	}
	m.queuedTurnLinks.forget(entry)
	m.acceptQueuedInputDispatch(session, target, entry, req, sentAt)
	m.startTrackedPromptTask(func() {
		canceled, failed, limited := m.drainSubagentInputEvents(events)
		if meta := req.meta.Synthetic; meta != nil && meta.Kind == subagentWakeKind {
			if service := m.subagentService(); service != nil {
				if failed {
					m.logSubagentError("wake_failed", target, meta.SubagentIDs,
						service.OnWakeFailed(m.fallbackLifecycleContext(), target, entry.messageID))
				} else {
					m.logSubagentError("wake_turn_settled", target, meta.SubagentIDs,
						service.OnWakeTurnSettled(m.fallbackLifecycleContext(), target, entry.messageID, canceled),
					)
				}
			}
		}
		if limited {
			m.requeueRefusedWakes(session, target, entry)
		}
	})
}

func (m *Manager) newQueuedInputPromptRequest(
	target string,
	entry queuedInput,
) (promptRequest, error) {
	req := promptRequest{
		target:                 target,
		message:                entry.text,
		authoredMessage:        entry.text,
		messageID:              entry.messageID,
		idempotencyKey:         entry.idempotencyKey,
		eventID:                entry.eventID,
		turnSource:             TurnSourceUser,
		meta:                   acp.PromptMeta{TurnSource: string(TurnSourceUser)},
		runtime:                runtimeSelectionFromStore(entry.runtime),
		skillInvocations:       append([]commandpkg.Invocation(nil), entry.skillInvocations...),
		mentions:               cloneMentions(entry.mentions),
		browserAnnotationsJSON: entry.browserAnnotationsJSON,
		humanIngress:           entry.humanIngress,
		appIngress:             entry.appIngress,
		attachments:            cloneAttachmentMeta(entry.attachments),
		queueEntryID:           entry.id,
	}
	origin, err := decodePromptOrigin(entry.origin)
	if err != nil {
		return req, err
	}
	req.meta.Origin = originWithMessageID(origin, req.messageID)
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
	m.quotaGateOnDispatchFailed(target, entry.id)
	// Batched entries never started: they return to the queue whatever failed, and a follower that
	// fails on its own is retried as the next head and settled there.
	m.releaseQueuedInputBatch(session, target, entry.batch)
	if m.deferActInput(session, target, &entry, cause) {
		return
	}
	retryLookup := errors.Is(cause, errSpawnWakeLookup) || errors.Is(cause, store.ErrDailyBudgetRecoveryPending)
	waitForChild := errors.Is(cause, errSpawnWakeInputPending)
	if errors.Is(cause, ErrPromptInProgress) || errors.Is(cause, ErrSessionNotActive) || retryLookup || waitForChild {
		m.releaseQueuedInput(session, target, entry.id, entry.attemptCount)
		if errors.Is(cause, ErrSessionNotActive) && entry.quotaWait != nil && isUnrequestedProcessExit(session) {
			if _, live := m.Get(target); !live {
				m.reconcileQuotaWaitAfterStoppedFinalization(m.fallbackLifecycleContext(), session)
			}
		}
		if retryLookup {
			m.sessionLogger(session).Warn("session: retry child wake lookup", "entry_id", entry.id, "error", cause)
		}
		if retryLookup || waitForChild {
			m.scheduleQueuedInputReselect(target)
		}
		return
	}
	if m.handleQuotaWaitDispatchError(session, target, &entry, req.turnID, cause) {
		return
	}
	if waitsForProvider(&entry, cause) {
		m.holdQueuedInputForProvider(session, target, &entry, cause)
		return
	}
	ctx := m.fallbackLifecycleContext()
	summary := diagnostics.RedactAndBound(cause.Error(), m.queueFailureSummaryBytes)
	if err := m.inputQueue.MarkFailed(ctx, target, entry.id, summary); err != nil {
		m.sessionLogger(session).Warn("session: mark queued input failed", "entry_id", entry.id, "error", err)
	}
	if service := m.ReplyWatches(); service != nil {
		service.OnSteerResolved(ctx, target, entry.messageID)
		for index := range entry.batch {
			service.OnSteerResolved(ctx, target, entry.batch[index].messageID)
		}
	}
	if meta := req.meta.Synthetic; meta != nil && meta.Kind == subagentWakeKind {
		if service := m.subagentService(); service != nil {
			wakeErr := service.OnWakeFailed(ctx, target, entry.messageID)
			m.logSubagentError("wake_failed", target, meta.SubagentIDs, wakeErr)
		}
	}
	marker := m.queuedInputFailureMarker(ctx, target, req.meta.Synthetic, cause)
	if entry.syntheticPrompt != nil {
		m.notifyActTurnSettled(ctx, PromptRunIdentity{SessionID: target, TurnID: entry.turnID}, summary)
	}
	m.emitQueuedInputFailure(ctx, session, &entry, req.turnID, marker, cause)
	m.startNextQueuedInputPrompt(target)
}

func (m *Manager) queuedInputFailureMarker(
	ctx context.Context, target string, meta *acp.PromptSyntheticMeta, cause error,
) string {
	if !errors.Is(cause, errSpawnWakeStale) || meta == nil {
		return "Queued input failed before dispatch."
	}
	m.logSpawnWakeSuppressed(ctx, target, SpawnWakeEvent{
		ChildSessionID: meta.ChildSessionID, WakeEventID: meta.WakeEventID,
		Reason: SpawnWakeReason(meta.Reason), Badge: Badge(meta.Badge),
	}, "stale", nil)
	return "Stale child wake discarded before dispatch."
}

func (m *Manager) acceptQueuedInputDispatch(
	session *Session,
	target string,
	entry queuedInput,
	req promptRequest,
	sentAt time.Time,
) {
	m.acceptQueuedInputEntry(session, target, entry, req.turnID, sentAt)
	for index := range entry.batch {
		m.acceptQueuedInputEntry(session, target, entry.batch[index], req.turnID, sentAt)
	}
}

func (m *Manager) acceptQueuedInputEntry(
	session *Session, target string, entry queuedInput, turnID string, sentAt time.Time,
) {
	if err := m.markQueuedInputSent(target, entry.id, turnID, sentAt); err != nil {
		// The turn already started with this input, so the entry must not become failed: a failed row
		// invites a retry that duplicates the turn. The receipt is retried in the background instead.
		m.sessionLogger(session).Warn(
			"session: mark queued input sent failed after dispatch; retrying", "entry_id", entry.id, "error", err,
		)
		m.retryQueuedInputSent(session, target, entry, turnID, sentAt)
		return
	}
	m.emitQueuedInputAccepted(session, entry, turnID)
}

func (m *Manager) emitQueuedInputAccepted(session *Session, entry queuedInput, turnID string) {
	if entry.syntheticPrompt != nil &&
		(strings.HasPrefix(entry.messageID, "approval:") || strings.HasPrefix(entry.messageID, store.OperationWakePrefix)) {
		m.NotifyApprovalWake()
	}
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

func (m *Manager) markQueuedInputSent(target, entryID, turnID string, sentAt time.Time) error {
	var err error
	ctx := m.fallbackLifecycleContext()
	for range queuedInputSentAttempts {
		if err = m.inputQueue.MarkSentInTurn(ctx, target, entryID, turnID, sentAt); err == nil {
			return nil
		}
	}
	return err
}

// retryQueuedInputSent keeps retrying the idempotent sent receipt of a started entry with bounded backoff
// until it lands, so the row stops holding a cap slot, blocking promotions, and reading as sending. It
// gives up after the first failed attempt once the consuming turn settled, or on shutdown; boot recovery
// settles a row still dispatching then.
func (m *Manager) retryQueuedInputSent(
	session *Session, target string, entry queuedInput, turnID string, sentAt time.Time,
) {
	m.startTrackedPromptTask(func() {
		ctx := m.fallbackLifecycleContext()
		for delay := queuedInputSentRetryDelay; ; delay = min(2*delay, queuedInputSentRetryMaxDelay) {
			if !waitForQueuedInputRetry(ctx, delay) {
				return
			}
			err := m.inputQueue.MarkSentInTurn(ctx, target, entry.id, turnID, sentAt)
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
