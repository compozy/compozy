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
	m.requeueQuotaGateAfterDispatchFailure(
		failure.target,
		failure.key,
		failure.waitStartedAt,
		notBeforeVal,
		keptEntryID,
	)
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
	if failure.session != nil {
		m.refreshQuotaWaitSession(ctx, failure.session)
	}
}

func (m *Manager) isShutdownQuotaDispatchCancel(session *Session, cause error) bool {
	if errors.Is(cause, ErrDaemonShuttingDown) {
		return true
	}
	if !errors.Is(cause, context.Canceled) {
		return false
	}
	if m.daemonShuttingDown() || m.fallbackLifecycleContext().Err() != nil || m.quotaGateClosed() {
		return true
	}
	return session != nil && session.Info().StopReason == store.StopShutdown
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
	if session != nil && session.Info().State != StateActive {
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
			"reason":                          quotaWaitEndedReasonAttemptLimit,
		},
	)
	if failure.session != nil {
		m.refreshQuotaWaitSession(ctx, failure.session)
	}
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
	inserted, _, err := m.inputQueue.EnqueueQuotaWait(ctx, insert)
	if err != nil {
		m.sessionLogger(session).WarnContext(
			ctx, "session: persist quota wait retry row failed", "entry_id", entry.id, "error", err,
		)
		m.releaseQueuedInput(session, target, entry.id, entry.attemptCount)
		return entry.id
	}
	releaseErr := m.retryLifecycleStoreWrite(func(writeCtx context.Context) error {
		return m.inputQueue.Release(writeCtx, target, entry.id)
	})
	if errors.Is(releaseErr, store.ErrSessionInputQueueEntryNotFound) {
		// The original dispatching row was already canceled concurrently (for example by stop/archive);
		// roll back the replacement row so a stopped session never resumes.
		if rollbackErr := m.retryLifecycleStoreWrite(func(writeCtx context.Context) error {
			_, cancelErr := m.inputQueue.Cancel(writeCtx, target, inserted.ID)
			return cancelErr
		}); rollbackErr != nil && !errors.Is(rollbackErr, store.ErrSessionInputQueueEntryNotFound) {
			m.sessionLogger(session).WarnContext(
				ctx, "session: rollback orphaned quota wait retry row failed",
				"entry_id", inserted.ID, "error", rollbackErr,
			)
		}
		return ""
	}
	if releaseErr != nil {
		m.sessionLogger(session).WarnContext(
			ctx, "session: release replaced quota wait row failed", "entry_id", entry.id, "error", releaseErr,
		)
		return inserted.ID
	}
	if cancelErr := m.retryLifecycleStoreWrite(func(writeCtx context.Context) error {
		_, err := m.inputQueue.Cancel(writeCtx, target, entry.id)
		return err
	}); cancelErr != nil && !errors.Is(cancelErr, store.ErrSessionInputQueueEntryNotFound) {
		m.sessionLogger(session).WarnContext(
			ctx, "session: cancel replaced quota wait row failed", "entry_id", entry.id, "error", cancelErr,
		)
	}
	return inserted.ID
}

func (m *Manager) retireDispatchingQuotaWaitRow(
	ctx context.Context,
	session *Session,
	target string,
	entryID string,
) {
	releaseErr := m.retryLifecycleStoreWrite(func(writeCtx context.Context) error {
		return m.inputQueue.Release(writeCtx, target, entryID)
	})
	if releaseErr != nil {
		if !errors.Is(releaseErr, store.ErrSessionInputQueueEntryNotFound) {
			m.sessionLogger(session).WarnContext(
				ctx, "session: release exhausted quota wait row failed", "entry_id", entryID, "error", releaseErr,
			)
		}
		return
	}
	if cancelErr := m.retryLifecycleStoreWrite(func(writeCtx context.Context) error {
		_, err := m.inputQueue.Cancel(writeCtx, target, entryID)
		return err
	}); cancelErr != nil && !errors.Is(cancelErr, store.ErrSessionInputQueueEntryNotFound) {
		m.sessionLogger(session).WarnContext(
			ctx, "session: cancel exhausted quota wait row failed", "entry_id", entryID, "error", cancelErr,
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
		if encoded, err := json.Marshal(entry.mentions); err == nil {
			mentionsJSON = string(encoded)
		}
	}
	insert := store.SessionInputQueueInsert{
		Priority:               entry.priority,
		SessionID:              sessionID,
		MessageID:              store.QuotaWaitMessageID(nextWait.SourceTurnID),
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
		turnID, err := m.newPromptTurnID()
		if err != nil {
			return store.SessionInputQueueInsert{}, err
		}
		synthetic := entry.syntheticPrompt.Clone()
		if nextWait.Mode == store.SessionInputQuotaWaitModeContinue {
			runID, runErr := m.newPromptRunID()
			if runErr != nil {
				return store.SessionInputQueueInsert{}, runErr
			}
			synthetic.RunID = runID
			insert.Text = quotaContinuePromptHeader
		}
		insert.OwnerKind = store.SessionInputOwnerSynthetic
		insert.OriginClass = store.SessionInputOriginClassSynthetic
		insert.TurnID = turnID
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
