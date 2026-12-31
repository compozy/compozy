package session

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// CancelQuotaWaitResult reports the outcome of an operator Don't continue request.
type CancelQuotaWaitResult struct {
	Canceled       bool
	CanceledReplay bool
	CanceledCount  int
}

func isOperatorQuotaInput(req promptRequest) bool {
	if req.meta.Synthetic != nil {
		return false
	}
	if req.turnSource == TurnSourceSynthetic {
		return false
	}
	if req.appIngress {
		return false
	}
	if req.meta.Origin != nil && req.meta.Origin.Kind != "" && req.meta.Origin.Kind != acp.PromptOriginKindOperator {
		return false
	}
	return req.humanIngress || req.meta.Origin == nil || req.meta.Origin.Kind == acp.PromptOriginKindOperator
}

// handleOperatorAdmittedQuotaWait applies the operator-input rules against pending quota wait rows:
// a new operator message removes any pending continue row and runs immediately, while a pending replay
// row is preserved and granted an operator permit so it runs first followed by the new message in its own turn.
func (m *Manager) handleOperatorAdmittedQuotaWait(
	ctx context.Context,
	target *Session,
	preparation sendPromptPreparation,
	admissionReq store.SessionPromptAdmissionRequest,
) (SendPromptResult, bool, error) {
	if m == nil || m.inputQueue == nil || target == nil || !isOperatorQuotaInput(preparation.request) {
		return SendPromptResult{}, false, nil
	}
	hasReplay, err := m.prepareOperatorQuotaWaitAction(ctx, target)
	if err != nil || !hasReplay {
		return SendPromptResult{}, false, err
	}
	admissionReq.Mode = string(BusyInputModeQueue)
	result, err := m.enqueueAdmittedBusyPrompt(ctx, target, preparation.request.supersede, admissionReq)
	if err != nil {
		return SendPromptResult{}, true, err
	}
	m.grantOperatorQuotaPermit(ctx, target.ID)
	m.startNextQueuedInputPromptWithContext(ctx, target.ID)
	return result, true, nil
}

func (m *Manager) handleOperatorPreparedQuotaWait(
	ctx context.Context,
	target *Session,
	req promptRequest,
) (SendPromptResult, bool, error) {
	if m == nil || m.inputQueue == nil || target == nil || !isOperatorQuotaInput(req) {
		return SendPromptResult{}, false, nil
	}
	hasReplay, err := m.prepareOperatorQuotaWaitAction(ctx, target)
	if err != nil || !hasReplay {
		return SendPromptResult{}, false, err
	}
	result, err := m.enqueueBusyPrompt(ctx, target, req)
	if err != nil {
		return SendPromptResult{}, true, err
	}
	m.grantOperatorQuotaPermit(ctx, target.ID)
	m.startNextQueuedInputPromptWithContext(ctx, target.ID)
	return result, true, nil
}

func (m *Manager) prepareOperatorQuotaWaitAction(ctx context.Context, target *Session) (bool, error) {
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, target.ID)
	if err != nil {
		return false, err
	}
	if len(waits) == 0 {
		m.quotaWaitTrack.resetProgress(target.ID)
		return false, nil
	}
	var hasContinue, hasReplay bool
	for i := range waits {
		if waits[i].QuotaWait == nil {
			continue
		}
		switch waits[i].QuotaWait.Mode {
		case store.SessionInputQuotaWaitModeContinue:
			hasContinue = true
		case store.SessionInputQuotaWaitModeReplay:
			hasReplay = true
		}
	}
	if hasContinue {
		canceled, cancelErr := m.inputQueue.CancelQuotaWaits(ctx, target.ID, store.SessionInputQuotaWaitModeContinue)
		if cancelErr != nil {
			return false, cancelErr
		}
		for i := range canceled {
			m.logCanceledQuotaWait(ctx, target, &canceled[i], "operator_input")
		}
		if !hasReplay {
			m.unregisterQuotaGateSession(target.ID)
			m.resumeQuotaWaitLifetimesForCanceled(ctx, target, canceled)
			m.quotaWaitTrack.resetProgress(target.ID)
			m.refreshQuotaWaitSession(ctx, target)
		}
	}
	return hasReplay, nil
}

// CancelQuotaWait implements the operator "Don't continue" action.
// Cancellation is atomic against queue claim, so a race with resume resolves cleanly to one winner.
func (m *Manager) CancelQuotaWait(ctx context.Context, sessionID string) (CancelQuotaWaitResult, error) {
	if m == nil {
		return CancelQuotaWaitResult{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return CancelQuotaWaitResult{}, errors.New("session: cancel quota wait context is required")
	}
	targetID := strings.TrimSpace(sessionID)
	if targetID == "" {
		return CancelQuotaWaitResult{}, errors.New("session: session id is required")
	}
	target, live := m.Get(targetID)
	if !live {
		if _, err := m.readMetaWithContext(ctx, targetID); err != nil {
			return CancelQuotaWaitResult{}, err
		}
	}
	var canceled []store.SessionInputQueueEntry
	if m.inputQueue != nil {
		var err error
		canceled, err = m.inputQueue.CancelQuotaWaits(ctx, targetID, "")
		if err != nil {
			return CancelQuotaWaitResult{}, err
		}
	}
	wasResumeOff := m.quotaWaitTrack.hasResumeOffWait(targetID)
	if len(canceled) == 0 && !wasResumeOff {
		return CancelQuotaWaitResult{}, nil
	}
	m.unregisterQuotaGateSession(targetID)
	m.quotaWaitTrack.clearSession(targetID)
	if live && target != nil {
		m.resumeQuotaWaitLifetimesForCanceled(ctx, target, canceled)
	}
	result := CancelQuotaWaitResult{
		Canceled:      true,
		CanceledCount: len(canceled),
	}
	for i := range canceled {
		entry := &canceled[i]
		m.logCanceledQuotaWait(ctx, target, entry, "operator_canceled")
		if entry.QuotaWait != nil && entry.QuotaWait.Mode == store.SessionInputQuotaWaitModeReplay {
			result.CanceledReplay = true
			m.emitQuotaReplayNotSentMarker(ctx, target, targetID, entry)
		}
	}
	if live && target != nil {
		m.refreshQuotaWaitSession(ctx, target)
	} else {
		if meta, err := m.readMetaWithContext(ctx, targetID); err == nil {
			m.publishSessionCatalogEvent(
				sessionCatalogEventFromInfo(CatalogEventUpserted, m.sessionInfoFromMeta(ctx, &meta)),
			)
		}
	}
	return result, nil
}

// checkSilentQuotaTurn detects a stalled turn whose routed pool is strictly waiting (never unknown),
// with no running tool and no open permission/question, after 2 minutes without progress.
// It persists the wait row FIRST and then cancels the turn so a crash between steps never loses the turn.
func (m *Manager) checkSilentQuotaTurn(
	ctx context.Context,
	target *Session,
	state *SupervisionState,
	now time.Time,
) {
	if m == nil || m.inputQueue == nil || target == nil || target.isInternalRole() {
		return
	}
	turnID, fallbackMessage, eligible := m.silentQuotaTurnCandidate(target, state, now)
	if !eligible {
		return
	}
	pool, key, routed := m.quotaPoolForActiveTurn(target, turnID)
	if !routed || pool.Status != ProviderPoolWaiting || !pool.ResumeSessions {
		return
	}
	quotaExists, err := m.hasQuotaWaitForSourceTurn(ctx, target.ID, turnID)
	if err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: check quota wait for silent turn failed",
			"turn_id", turnID, "error", err)
		return
	}
	if quotaExists {
		return
	}
	activeTurn, hasTurn := m.quotaWaitTrack.activeTurn(target.ID)
	if hasTurn && activeTurn.turnID == turnID &&
		(activeTurn.excluded || m.quotaInputExcludedOwner(ctx, activeTurn.input)) {
		return
	}
	inputSnap, fallbackSource, wait := silentQuotaTurnWaitPayload(activeTurn, hasTurn, turnID, key, now)
	// Write the durable wait row FIRST before canceling the turn (crash-safe ordering).
	entry, created, err := m.enqueueQuotaWaitForInput(ctx, target.ID, inputSnap, fallbackMessage, fallbackSource, wait)
	if err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: silent quota wait enqueue failed",
			"turn_id", turnID, "error", err)
		return
	}
	m.quotaWaitTrack.markSilentCancel(target.ID, turnID)
	m.pauseQuotaWaitLifetimes(ctx, target, wait.WaitStartedAt)
	m.registerQuotaGateWait(target.ID, key, wait.WaitStartedAt, time.Time{}, false, false, entry.ID)
	if created {
		m.emitQuotaWaitStartedMarker(ctx, target, turnID, key, wait.Mode, pool.ReopensAt)
	}
	m.logQuotaWaitStarted(ctx, target, key, wait.Mode, wait.Attempt, pool.ReopensAt, entry.ID)
	if _, err := m.CancelPromptWithCause(ctx, target.ID, PromptCancelQuotaWait); err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: silent quota turn cancel failed",
			"turn_id", turnID, "error", err)
	}
	m.refreshQuotaWaitSession(ctx, target)
}

func (m *Manager) silentQuotaTurnCandidate(
	target *Session,
	state *SupervisionState,
	now time.Time,
) (string, string, bool) {
	if state != nil && slices.ContainsFunc(state.WorkSignals, func(s WorkSignal) bool {
		return s.Kind == WorkSignalToolRunning
	}) {
		return "", "", false
	}
	target.mu.RLock()
	active := target.State == StateActive && target.replacedBySessionID == ""
	turnID := strings.TrimSpace(target.currentTurnID)
	openTools := len(target.openToolCalls)
	blocked := target.PendingPermissionCount > 0 || target.PendingClarifyCount > 0 ||
		target.PendingCredentialCount > 0 || HasBlockingInteraction(target.PendingInteractions)
	progressAt := target.supervisionProgressAt
	if turnStartedAt, ok := target.activeTurnStartLocked(); ok && turnStartedAt.After(progressAt) {
		progressAt = turnStartedAt
	}
	fallbackMessage := target.currentPromptMessage
	target.mu.RUnlock()
	if !active || turnID == "" || openTools > 0 || blocked {
		return "", "", false
	}
	if progressAt.IsZero() || now.Sub(progressAt) < m.quotaWaitTrack.silentThreshold() {
		return "", "", false
	}
	return turnID, fallbackMessage, true
}

func silentQuotaTurnWaitPayload(
	activeTurn quotaActiveTurnSnapshot,
	hasTurn bool,
	turnID string,
	key quotaGateKey,
	now time.Time,
) (*quotaTurnInputSnapshot, TurnSource, *store.SessionInputQuotaWait) {
	mode := store.SessionInputQuotaWaitModeReplay
	var inputSnap *quotaTurnInputSnapshot
	var fallbackSource TurnSource
	var prevQuotaWait *store.SessionInputQuotaWait
	if hasTurn && activeTurn.turnID == turnID {
		inputSnap = activeTurn.input
		if inputSnap != nil {
			fallbackSource = inputSnap.turnSource
		}
		if activeTurn.workObserved || (activeTurn.quotaWait != nil &&
			activeTurn.quotaWait.Mode == store.SessionInputQuotaWaitModeContinue) {
			mode = store.SessionInputQuotaWaitModeContinue
		}
		prevQuotaWait = activeTurn.quotaWait
	}
	wait := &store.SessionInputQuotaWait{
		Mode:          mode,
		SourceTurnID:  turnID,
		UserTurnID:    quotaWaitUserTurnID(prevQuotaWait, turnID),
		Provider:      key.provider,
		Model:         key.model,
		RouteID:       key.routeID,
		WaitStartedAt: now.UTC(),
		RefusedAt:     now.UTC(),
		Attempt:       1,
	}
	return inputSnap, fallbackSource, wait
}

// CancelStoppedSessionQuotaWaits removes pending quota wait rows for an already-stopped session
// when an operator stop arrives before the pool reopens.
func (m *Manager) CancelStoppedSessionQuotaWaits(ctx context.Context, sessionID string) error {
	return m.cancelQuotaWaitsForLifecycle(ctx, sessionID, "session_stopped")
}

// cancelQuotaWaitsForLifecycle removes quota wait rows before a stop, archive, or delete transition.
// Daemon shutdown never calls this, so shutdown preserves wait rows for boot recovery.
func (m *Manager) cancelQuotaWaitsForLifecycle(ctx context.Context, sessionID, reason string) error {
	_, err := m.cancelQuotaWaitsForLifecycleEntries(ctx, sessionID, reason)
	return err
}

func (m *Manager) cancelQuotaWaitsForLifecycleEntries(
	ctx context.Context,
	sessionID string,
	reason string,
) ([]store.SessionInputQueueEntry, error) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return nil, nil
	}
	targetID := strings.TrimSpace(sessionID)
	var canceled []store.SessionInputQueueEntry
	if m.inputQueue != nil {
		var err error
		canceled, err = m.inputQueue.CancelLifecycleQuotaWaits(ctx, targetID)
		if err != nil {
			m.logger.WarnContext(ctx, "session: cancel quota wait rows for lifecycle failed",
				"session_id", targetID, "reason", reason, "error", err)
			return nil, fmt.Errorf("session: cancel quota wait rows for %q (%s): %w", targetID, reason, err)
		}
	}
	m.unregisterQuotaGateSession(targetID)
	m.quotaWaitTrack.clearSession(targetID)
	target, _ := m.Get(targetID)
	for i := range canceled {
		m.logCanceledQuotaWait(ctx, target, &canceled[i], reason)
	}
	return canceled, nil
}

func (m *Manager) logCanceledQuotaWait(
	ctx context.Context,
	target *Session,
	entry *store.SessionInputQueueEntry,
	reason string,
) {
	if entry == nil || entry.QuotaWait == nil {
		return
	}
	w := entry.QuotaWait
	key := makeQuotaGateKey(w.RouteID, w.Provider, w.Model)
	if target != nil {
		m.logQuotaWaitEnded(ctx, target, key, w.Mode, w.Attempt, reason)
		return
	}
	m.logger.InfoContext(ctx, "session.quota_wait.ended",
		"session_id", entry.SessionID, runtimeChangedEvidenceProviderKey, key.provider, "model", key.model,
		quotaEvidenceModeKey, w.Mode, quotaEvidenceAttemptKey, w.Attempt, "reason", reason,
	)
}

func (m *Manager) emitQuotaReplayNotSentMarker(
	ctx context.Context,
	target *Session,
	sessionID string,
	entry *store.SessionInputQueueEntry,
) {
	if entry == nil {
		return
	}
	turnID := ""
	if entry.QuotaWait != nil {
		turnID = entry.QuotaWait.SourceTurnID
	}
	if turnID == "" {
		var err error
		turnID, err = m.newPromptTurnID()
		if err != nil {
			return
		}
	}
	evidence := map[string]any{
		"entry_id":             entry.ID,
		"message_id":           entry.MessageID,
		"authored_text":        entry.Text,
		quotaEvidenceStatusKey: "not_sent",
	}
	if entry.QuotaWait != nil {
		evidence["source_turn_id"] = entry.QuotaWait.SourceTurnID
		evidence[runtimeChangedEvidenceProviderKey] = entry.QuotaWait.Provider
		if userTurnID := cmp.Or(
			strings.TrimSpace(entry.QuotaWait.UserTurnID),
			strings.TrimSpace(entry.QuotaWait.SourceTurnID),
		); userTurnID != "" {
			evidence["user_turn_id"] = userTurnID
		}
	}
	if target != nil {
		m.emitTranscriptMarker(ctx, target, turnID, transcript.MarkerPromptNotSent, "Not sent", evidence)
		return
	}
	marker, err := transcript.NewMarker(transcript.MarkerPromptNotSent, "Not sent", m.now().UTC(), evidence)
	if err != nil {
		return
	}
	ev, err := marker.AgentEvent(sessionID, turnID)
	if err != nil {
		return
	}
	meta, err := m.readMetaWithContext(ctx, sessionID)
	if err != nil {
		m.logger.WarnContext(ctx, "session: read meta for quota replay not sent marker failed",
			"session_id", sessionID, "turn_id", turnID, "error", err)
		return
	}
	evID := ""
	if entryID := strings.TrimSpace(entry.ID); entryID != "" {
		evID = "quota-not-sent:" + entryID
	} else {
		var idErr error
		evID, idErr = store.NewID("ev")
		if idErr != nil {
			return
		}
	}
	ev = transcript.RedactAgentEvent(ev.WithEventID(evID))
	payload, marshalErr := json.Marshal(ev)
	if marshalErr != nil {
		return
	}
	persisted, inserted, appendErr := m.appendDurableSessionEvent(ctx, sessionID, store.SessionEvent{
		ID:        evID,
		SessionID: sessionID,
		TurnID:    turnID,
		Type:      ev.Type,
		AgentName: meta.AgentName,
		Content:   string(payload),
		Timestamp: ev.Timestamp,
	})
	if appendErr != nil {
		m.logger.WarnContext(ctx, "session: persist quota replay not sent marker failed",
			"session_id", sessionID, "turn_id", turnID, "error", appendErr)
		return
	}
	if inserted {
		m.publishSessionEventByID(ctx, sessionID, persisted)
	}
}

func (m *Manager) resumeQuotaWaitLifetimesForCanceled(
	ctx context.Context,
	target *Session,
	canceled []store.SessionInputQueueEntry,
) {
	if target == nil || len(canceled) == 0 {
		return
	}
	var earliest time.Time
	for i := range canceled {
		if canceled[i].QuotaWait != nil && !canceled[i].QuotaWait.WaitStartedAt.IsZero() {
			if earliest.IsZero() || canceled[i].QuotaWait.WaitStartedAt.Before(earliest) {
				earliest = canceled[i].QuotaWait.WaitStartedAt
			}
		}
	}
	if earliest.IsZero() {
		return
	}
	waited := max(m.now().UTC().Sub(earliest), time.Duration(0))
	m.resumeQuotaWaitLifetimes(ctx, target, waited)
}
