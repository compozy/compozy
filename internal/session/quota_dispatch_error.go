package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	quotaWaitEndedReasonAttemptLimit = "attempt_limit"
	quotaWaitWaitingMessagePrefix    = "The queued message still waits. "
	quotaWaitAttemptLimitSummary     = "Stopped automatic resume after repeated quota refusals."
)

type quotaDispatchFailure struct {
	session       *Session
	target        string
	entry         *queuedInput
	attemptTurnID string
	key           quotaGateKey
	reopensAt     *time.Time
	now           time.Time
	waitStartedAt time.Time
	attempt       int
	redactedCause string
}

// handleQuotaWaitDispatchError handles pre-turn dispatch errors for durable quota wait rows.
// Replay rows are never marked failed (Safety Invariant 14); shutdown cancellation returns the
// row without counting an attempt; other failures count as one resume attempt with repeat backoff
// or end at quotaGateMaxRefusals using the same exhaustion behavior as a fifth refusal.
func (m *Manager) handleQuotaWaitDispatchError(
	session *Session,
	target string,
	entry *queuedInput,
	reqTurnID string,
	cause error,
) bool {
	if entry == nil || entry.quotaWait == nil {
		return false
	}
	if m.isShutdownQuotaDispatchCancel(session, cause) {
		m.releaseQuotaWaitForShutdown(session, target, entry)
		return true
	}
	if m.inputQueue == nil {
		return true
	}
	ctx := m.fallbackLifecycleContext()
	if !m.quotaWaitDispatchRowStillOwned(ctx, session, target, entry.id) {
		m.unregisterQuotaGateSession(target)
		return true
	}
	m.quotaReopen.clear(target)
	claimQuotaWaitExitReconcile(session)
	if entry.quotaWait.LimitFallback != nil &&
		(errors.Is(cause, errLimitRouteChanged) || errors.Is(cause, ErrRuntimeSelectionConflict)) {
		m.unregisterQuotaGateSession(target)
		if m.releaseQueuedInput(session, target, entry.id, entry.attemptCount) {
			m.registerLimitWait(ctx, target, entry.quotaWait, entry.id, false)
		}
		return true
	}

	now := m.now().UTC()
	prev := entry.quotaWait
	waitStartedAt := prev.WaitStartedAt
	if waitStartedAt.IsZero() {
		waitStartedAt = now
	}
	key := makeQuotaGateKey(prev.RouteID, prev.Provider, prev.Model)
	pool, _ := m.lookupProviderPool(key.provider, key.model)
	failure := &quotaDispatchFailure{
		session:       session,
		target:        target,
		entry:         entry,
		attemptTurnID: m.quotaDispatchAttemptTurnID(reqTurnID, entry.turnID, prev.SourceTurnID),
		key:           key,
		reopensAt:     pool.ReopensAt,
		now:           now,
		waitStartedAt: waitStartedAt,
		attempt:       max(prev.Attempt, 0) + 1,
		redactedCause: diagnostics.RedactAndBound(cause.Error(), m.queueFailureSummaryBytes),
	}

	if failure.attempt >= quotaGateMaxRefusals {
		m.exhaustQuotaWaitOnDispatchError(ctx, failure)
		return true
	}
	m.requeueQuotaWaitOnDispatchError(ctx, failure)
	return true
}

func (m *Manager) requeueQuotaWaitOnDispatchError(ctx context.Context, failure *quotaDispatchFailure) {
	prev := failure.entry.quotaWait
	delay := m.quotaGate.repeatWaitFor(failure.attempt)
	var notBefore *time.Time
	var notBeforeVal time.Time
	if delay > 0 {
		notBeforeVal = failure.now.Add(delay)
		notBefore = &notBeforeVal
	}
	nextWait := &store.SessionInputQuotaWait{
		LimitFallback: prev.LimitFallback.Clone(),
		Mode:          prev.Mode,
		SourceTurnID:  failure.attemptTurnID,
		UserTurnID:    quotaWaitUserTurnID(prev, prev.SourceTurnID),
		Provider:      prev.Provider,
		Model:         prev.Model,
		RouteID:       prev.RouteID,
		WaitStartedAt: failure.waitStartedAt,
		RefusedAt:     failure.now,
		Attempt:       failure.attempt,
		NotBefore:     notBefore,
	}
	keptEntryID := m.replaceQuotaWaitRowForDispatchError(
		ctx, failure.session, failure.target, failure.entry, nextWait, failure.now,
	)
	if keptEntryID == "" {
		m.unregisterQuotaGateSession(failure.target)
		return
	}
	m.commitQuotaAttempt(failure.target, failure.attempt, failure.waitStartedAt, failure.key, failure.reopensAt)
	if nextWait.LimitFallback != nil {
		m.unregisterQuotaGateSession(failure.target)
		m.registerLimitWait(ctx, failure.target, nextWait, keptEntryID, false)
	} else {
		m.requeueQuotaGateAfterDispatchFailure(
			failure.target,
			failure.key,
			failure.waitStartedAt,
			notBeforeVal,
			keptEntryID,
		)
	}
	m.emitQuotaDispatchFailureMarker(
		ctx, failure.session, failure.attemptTurnID, failure.entry, keptEntryID,
		store.SessionInputQueueStatusQueued, quotaWaitWaitingMessagePrefix+failure.redactedCause,
	)
	m.sessionLogger(failure.session).WarnContext(
		ctx,
		"session: quota wait dispatch failed; requeued with backoff",
		"entry_id", keptEntryID,
		quotaEvidenceModeKey, prev.Mode,
		quotaEvidenceAttemptKey, failure.attempt,
		"error", failure.redactedCause,
	)
	m.refreshQuotaWaitSessionByID(ctx, failure.target)
}

func (m *Manager) isShutdownQuotaDispatchCancel(session *Session, cause error) bool {
	if errors.Is(cause, ErrDaemonShuttingDown) {
		return true
	}
	if m.daemonShuttingDown() || m.fallbackLifecycleContext().Err() != nil || m.quotaGateClosed() {
		return true
	}
	if session != nil {
		info := session.Info()
		if isDaemonShutdownStop(info.StopReason, info.StopActor, info.StopDetail) {
			return true
		}
	}
	return false
}

func (m *Manager) releaseQuotaWaitForShutdown(session *Session, target string, entry *queuedInput) {
	m.unregisterQuotaGateSession(target)
	if m.inputQueue == nil {
		return
	}
	if err := m.retryLifecycleStoreWrite(func(ctx context.Context) error {
		return m.inputQueue.Release(ctx, target, entry.id)
	}); err != nil && !errors.Is(err, store.ErrSessionInputQueueEntryNotFound) {
		m.sessionLogger(session).Warn(
			"session: release quota wait input on shutdown failed",
			"entry_id", entry.id, "error", err,
		)
	}
}

func (m *Manager) quotaWaitDispatchRowStillOwned(
	ctx context.Context,
	session *Session,
	target string,
	entryID string,
) bool {
	if stored, err := m.inputQueue.Get(ctx, target, entryID); err == nil &&
		stored.Status != store.SessionInputQueueStatusDispatching {
		return false
	}
	if session != nil && session.Info().State != StateActive && !isUnrequestedProcessExit(session) {
		return false
	}
	return true
}

func (m *Manager) exhaustQuotaWaitOnDispatchError(ctx context.Context, failure *quotaDispatchFailure) {
	prev := failure.entry.quotaWait
	m.unregisterQuotaGateSession(failure.target)
	m.commitQuotaAttempt(failure.target, failure.attempt, failure.waitStartedAt, failure.key, failure.reopensAt)

	if prev.Mode == store.SessionInputQuotaWaitModeContinue {
		m.retireDispatchingQuotaWaitRow(ctx, failure.session, failure.target, failure.entry.id)
		if _, cancelErr := m.inputQueue.CancelQuotaWaits(
			ctx, failure.target, store.SessionInputQuotaWaitModeContinue,
		); cancelErr != nil {
			m.sessionLogger(failure.session).WarnContext(
				ctx, "session: cancel exhausted continue quota wait failed",
				"turn_id", failure.attemptTurnID, "error", cancelErr,
			)
		}
		m.emitQuotaDispatchFailureMarker(
			ctx, failure.session, failure.attemptTurnID, failure.entry, failure.entry.id,
			store.SessionInputQueueStatusCanceled, failure.redactedCause,
		)
	} else {
		nextWait := &store.SessionInputQuotaWait{
			LimitFallback: prev.LimitFallback.Clone(),
			Mode:          prev.Mode,
			SourceTurnID:  failure.attemptTurnID,
			UserTurnID:    quotaWaitUserTurnID(prev, prev.SourceTurnID),
			Provider:      prev.Provider,
			Model:         prev.Model,
			RouteID:       prev.RouteID,
			WaitStartedAt: failure.waitStartedAt,
			RefusedAt:     failure.now,
			Attempt:       failure.attempt,
		}
		keptEntryID := m.replaceQuotaWaitRowForDispatchError(
			ctx, failure.session, failure.target, failure.entry, nextWait, failure.now,
		)
		if keptEntryID == "" {
			return
		}
		m.emitQuotaDispatchFailureMarker(
			ctx, failure.session, failure.attemptTurnID, failure.entry, keptEntryID,
			store.SessionInputQueueStatusQueued, quotaWaitWaitingMessagePrefix+failure.redactedCause,
		)
	}

	if failure.session != nil {
		m.setEndedEarly(ctx, failure.session, failure.attemptTurnID)
	}
	m.logQuotaWaitEnded(ctx, failure.session, failure.key, prev.Mode, failure.attempt, quotaWaitEndedReasonAttemptLimit)
	m.emitTranscriptMarker(
		ctx, failure.session, failure.attemptTurnID, transcript.MarkerProviderQuotaWait,
		quotaWaitAttemptLimitSummary,
		map[string]any{
			runtimeChangedEvidenceProviderKey: failure.key.provider,
			quotaEvidenceModeKey:              prev.Mode,
			quotaEvidenceAttemptKey:           failure.attempt,
			quotaEvidenceReasonKey:            quotaWaitEndedReasonAttemptLimit,
		},
	)
	m.refreshQuotaWaitSessionByID(ctx, failure.target)
	if prev.Mode == store.SessionInputQuotaWaitModeContinue {
		m.startNextQueuedInputPrompt(failure.target)
	}
}

func (m *Manager) replaceQuotaWaitRowForDispatchError(
	ctx context.Context,
	session *Session,
	target string,
	entry *queuedInput,
	nextWait *store.SessionInputQuotaWait,
	now time.Time,
) string {
	insert, err := m.buildQuotaWaitRetryInsert(target, entry, nextWait, now)
	if err != nil {
		m.sessionLogger(session).WarnContext(
			ctx, "session: build quota wait retry row failed", "entry_id", entry.id, "error", err,
		)
		m.releaseQueuedInput(session, target, entry.id, entry.attemptCount)
		return entry.id
	}
	var inserted store.SessionInputQueueEntry
	replaceErr := m.retryLifecycleStoreWrite(func(writeCtx context.Context) error {
		var err error
		inserted, err = m.inputQueue.ReplaceDispatchingQuotaWait(writeCtx, target, entry.id, &insert)
		return err
	})
	if errors.Is(replaceErr, store.ErrSessionInputQueueEntryNotFound) {
		return ""
	}
	if replaceErr != nil {
		m.sessionLogger(session).WarnContext(
			ctx, "session: replace dispatching quota wait row failed", "entry_id", entry.id, "error", replaceErr,
		)
		m.releaseQueuedInput(session, target, entry.id, entry.attemptCount)
		return entry.id
	}
	return inserted.ID
}

func (m *Manager) retireDispatchingQuotaWaitRow(
	ctx context.Context,
	session *Session,
	target string,
	entryID string,
) {
	err := m.retryLifecycleStoreWrite(func(writeCtx context.Context) error {
		_, replaceErr := m.inputQueue.ReplaceDispatchingQuotaWait(writeCtx, target, entryID, nil)
		return replaceErr
	})
	if err != nil && !errors.Is(err, store.ErrSessionInputQueueEntryNotFound) {
		m.sessionLogger(session).WarnContext(
			ctx, "session: retire exhausted dispatching quota wait row failed", "entry_id", entryID, "error", err,
		)
	}
}

func (m *Manager) buildQuotaWaitRetryInsert(
	sessionID string,
	entry *queuedInput,
	nextWait *store.SessionInputQuotaWait,
	now time.Time,
) (store.SessionInputQueueInsert, error) {
	runtimeCopy := entry.runtime
	enqueuedAt := now.UTC()
	if nextWait.Mode == store.SessionInputQuotaWaitModeReplay && !nextWait.WaitStartedAt.IsZero() {
		enqueuedAt = nextWait.WaitStartedAt.UTC()
	}
	var mentionsJSON string
	if len(entry.mentions) > 0 {
		encoded, err := json.Marshal(entry.mentions)
		if err != nil {
			return store.SessionInputQueueInsert{}, fmt.Errorf("session: encode quota wait mentions: %w", err)
		}
		mentionsJSON = string(encoded)
	}
	turnID, err := m.newPromptTurnID()
	if err != nil {
		return store.SessionInputQueueInsert{}, err
	}
	insert := store.SessionInputQueueInsert{
		Priority:               entry.priority,
		SessionID:              sessionID,
		MessageID:              store.QuotaWaitMessageID(nextWait.SourceTurnID),
		TurnID:                 turnID,
		Mode:                   store.SessionInputQueueModeQueue,
		Delivery:               store.SessionInputDeliveryAfterTurn,
		Text:                   entry.text,
		Runtime:                &runtimeCopy,
		SkillInvocations:       append([]commandpkg.Invocation(nil), entry.skillInvocations...),
		MentionsJSON:           mentionsJSON,
		BrowserAnnotationsJSON: entry.browserAnnotationsJSON,
		HumanIngress:           entry.humanIngress,
		AppIngress:             entry.appIngress,
		Origin:                 append(json.RawMessage(nil), entry.origin...),
		Attachments:            storeAttachments(entry.attachments),
		SessionGeneration:      entry.sessionGeneration,
		TaskRunID:              entry.taskRunID,
		QuotaWait:              nextWait.Clone(),
		Now:                    enqueuedAt,
	}
	if entry.originClass == store.SessionInputOriginClassHuman {
		insert.OriginClass = store.SessionInputOriginClassHuman
	}
	if entry.syntheticPrompt != nil {
		synthetic := entry.syntheticPrompt.Clone()
		if nextWait.Mode == store.SessionInputQuotaWaitModeContinue {
			runID, runErr := m.newPromptRunID()
			if runErr != nil {
				return store.SessionInputQueueInsert{}, runErr
			}
			synthetic.RunID = runID
			if nextWait.LimitFallback != nil {
				insert.Text = quotaSwitchHeader
			} else {
				insert.Text = quotaContinuePromptHeader
			}
		}
		insert.OwnerKind = store.SessionInputOwnerSynthetic
		insert.OriginClass = store.SessionInputOriginClassSynthetic
		insert.SyntheticPrompt = synthetic
	}
	return insert, nil
}

func (m *Manager) quotaDispatchAttemptTurnID(reqTurnID, entryTurnID, prevSourceTurnID string) string {
	prev := strings.TrimSpace(prevSourceTurnID)
	if id := strings.TrimSpace(reqTurnID); id != "" && id != prev {
		return id
	}
	if id := strings.TrimSpace(entryTurnID); id != "" && id != prev {
		return id
	}
	if id, err := m.newPromptTurnID(); err == nil && strings.TrimSpace(id) != "" {
		return id
	}
	return fmt.Sprintf("%s:retry:%d", prev, m.now().UTC().UnixNano())
}

func (m *Manager) emitQuotaDispatchFailureMarker(
	ctx context.Context,
	session *Session,
	turnID string,
	entry *queuedInput,
	evidenceEntryID string,
	status string,
	summary string,
) {
	if session == nil {
		return
	}
	m.emitTranscriptMarker(
		ctx, session, turnID, transcript.MarkerProviderFailure,
		summary,
		queueEntryEvidence(evidenceEntryID, entry.sessionGeneration, status, entry.mode, 0),
	)
}
