package session

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// QuotaWaitState reports the lifecycle state of a session's provider-quota wait.
type QuotaWaitState string

const (
	QuotaWaitStateWaiting       QuotaWaitState = "waiting"
	QuotaWaitStateResumeOff     QuotaWaitState = "resume_off"
	QuotaWaitStateContinuing    QuotaWaitState = "continuing"
	QuotaWaitStateAttemptsEnded QuotaWaitState = "attempts_ended"
)

// IsActiveWait reports whether q represents a session actively waiting for or continuing on quota.
// attempts_ended keeps the payload visible while the row stays without marking the session Waiting.
func (q *QuotaWaitInfo) IsActiveWait() bool {
	return q != nil && q.State != QuotaWaitStateAttemptsEnded
}

func quotaWaitUserTurnID(prev *store.SessionInputQuotaWait, turnID string) string {
	if prev != nil {
		if id := cmp.Or(strings.TrimSpace(prev.UserTurnID), strings.TrimSpace(prev.SourceTurnID)); id != "" {
			return id
		}
	}
	return strings.TrimSpace(turnID)
}

func isOperatorPromptOriginJSON(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return true
	}
	var origin acp.PromptOriginMeta
	if err := json.Unmarshal(raw, &origin); err != nil {
		return true
	}
	return origin.Kind == "" || origin.Kind == acp.PromptOriginKindOperator
}

func quotaWaitEntryHoldsOperatorMessage(entry *store.SessionInputQueueEntry) bool {
	if entry == nil || entry.QuotaWait == nil || entry.QuotaWait.Mode != store.SessionInputQuotaWaitModeReplay {
		return false
	}
	if entry.OwnerKind == store.SessionInputOwnerSynthetic ||
		entry.SyntheticPrompt != nil ||
		entry.OriginClass == store.SessionInputOriginClassSynthetic ||
		entry.AppIngress {
		return false
	}
	return isOperatorPromptOriginJSON(entry.Origin)
}

func quotaWaitQueuedInputHoldsOperatorMessage(entry *queuedInput) bool {
	if entry == nil || entry.quotaWait == nil || entry.quotaWait.Mode != store.SessionInputQuotaWaitModeReplay {
		return false
	}
	if entry.syntheticPrompt != nil ||
		entry.originClass == store.SessionInputOriginClassSynthetic ||
		entry.appIngress {
		return false
	}
	return isOperatorPromptOriginJSON(entry.origin)
}

func (m *Manager) quotaWaitUntilFor(w *store.SessionInputQuotaWait) (*time.Time, ProviderPoolState, bool) {
	if w == nil {
		return nil, ProviderPoolState{}, false
	}
	var until *time.Time
	pool, routed := m.lookupProviderPool(w.Provider, w.Model)
	if routed && pool.ReopensAt != nil {
		until = cloneTimePtr(pool.ReopensAt)
	}
	if w.NotBefore != nil && (until == nil || w.NotBefore.After(*until)) {
		until = cloneTimePtr(w.NotBefore)
	}
	return until, pool, routed
}

func (m *Manager) continuingQuotaWaitInfo(entry *queuedInput) *QuotaWaitInfo {
	if entry == nil || entry.quotaWait == nil {
		return nil
	}
	w := entry.quotaWait
	until, _, _ := m.quotaWaitUntilFor(w)
	return &QuotaWaitInfo{
		Provider:       w.Provider,
		Since:          w.WaitStartedAt.UTC(),
		Until:          until,
		Attempt:        w.Attempt,
		State:          QuotaWaitStateContinuing,
		MessageWaiting: quotaWaitQueuedInputHoldsOperatorMessage(entry),
	}
}

// QuotaWaitFromSupervision extracts active quota wait metadata from supervision work signals.
func QuotaWaitFromSupervision(state *SupervisionState) *QuotaWaitInfo {
	if state == nil {
		return nil
	}
	for i := range state.WorkSignals {
		if state.WorkSignals[i].Kind == WorkSignalProviderQuota && state.WorkSignals[i].QuotaWait != nil {
			return state.WorkSignals[i].QuotaWait.Clone()
		}
	}
	return nil
}

// QuotaWorkSignals projects active quota waits (and resume_sessions=false pool waits)
// as WorkSignalProviderQuota rather than WorkSignalHeldInput. Exhausted rows (attempts_ended)
// do not emit WorkSignalProviderQuota so badge, waiting_on, and attention stay unchanged.
func (m *Manager) QuotaWorkSignals(ctx context.Context, sessionID string) ([]WorkSignal, error) {
	wait, ok, err := m.QuotaWaitForSession(ctx, sessionID)
	if err != nil || !ok || !wait.IsActiveWait() {
		return nil, err
	}
	return []WorkSignal{{
		Kind:  WorkSignalProviderQuota,
		Since: wait.Since,
		Ref:   wait.Provider,
		// The registry treats a signal without a validity limit as an unknown source.
		ValidUntil:     m.now().UTC().Add(2 * m.supervision.ActivityHeartbeatInterval),
		OutsideRuntime: true,
		QuotaWait:      wait.Clone(),
	}}, nil
}

// QuotaWaitForSession returns the current quota wait summary for a session, combining durable wait rows,
// continuing release permits, and live provider pool state.
func (m *Manager) QuotaWaitForSession(ctx context.Context, sessionID string) (*QuotaWaitInfo, bool, error) {
	if m == nil {
		return nil, false, nil
	}
	targetID := strings.TrimSpace(sessionID)
	if targetID == "" {
		return nil, false, nil
	}
	if m.inputQueue != nil {
		waits, err := m.inputQueue.PendingQuotaWaits(ctx, targetID)
		if err != nil {
			return nil, false, err
		}
		for i := range waits {
			w := waits[i].QuotaWait
			if w == nil {
				continue
			}
			state, until := m.quotaWaitStateFor(targetID, w)
			var next *time.Time
			if limitSelectionPending(w) && !w.UnconfirmedWrite {
				next = cloneTimePtr(&w.LimitFallback.NextSelectionAt)
				until = cloneTimePtr(next)
				state = QuotaWaitStateWaiting
			}
			return &QuotaWaitInfo{
				AllLimited: limitSelectionPending(w) && !w.UnconfirmedWrite, NextSelectionAt: next,
				Provider:       w.Provider,
				Since:          w.WaitStartedAt.UTC(),
				Until:          until,
				Attempt:        w.Attempt,
				State:          state,
				MessageWaiting: quotaWaitEntryHoldsOperatorMessage(&waits[i]),
			}, true, nil
		}
	}
	if continuing, ok := m.quotaGateContinuingInfo(targetID); ok && continuing != nil {
		return continuing, true, nil
	}
	if key, since, cachedUntil, ok := m.quotaWaitTrack.resumeOffSnapshot(targetID); ok {
		pool, routed := m.lookupProviderPool(key.provider, key.model)
		if routed && pool.Status == ProviderPoolWaiting {
			until := cloneTimePtr(pool.ReopensAt)
			if until == nil {
				until = cachedUntil
			}
			return &QuotaWaitInfo{
				Provider:       key.provider,
				Since:          since.UTC(),
				Until:          until,
				Attempt:        0,
				State:          QuotaWaitStateResumeOff,
				MessageWaiting: false,
			}, true, nil
		}
		m.quotaWaitTrack.resetProgress(targetID)
	}
	return nil, false, nil
}

// quotaWaitStateFor returns the state of one wait row and the time when its quota returns. A session that holds
// a release permit continues, also when automatic resume is off.
func (m *Manager) quotaWaitStateFor(
	sessionID string, w *store.SessionInputQuotaWait,
) (QuotaWaitState, *time.Time) {
	until, pool, routed := m.quotaWaitUntilFor(w)
	switch {
	case w.UnconfirmedWrite:
		return QuotaWaitStateResumeOff, nil
	case w.Attempt >= quotaGateMaxRefusals || m.quotaGateIsReopenPaused(sessionID):
		return QuotaWaitStateAttemptsEnded, nil
	case m.quotaGateHasContinuingPermit(sessionID):
		return QuotaWaitStateContinuing, until
	case (routed && !pool.ResumeSessions) || m.quotaGateIsKeepOnly(sessionID):
		return QuotaWaitStateResumeOff, until
	default:
		return QuotaWaitStateWaiting, until
	}
}

func (m *Manager) hasPendingQuotaWait(ctx context.Context, sessionID string) (bool, error) {
	if m == nil || m.inputQueue == nil || strings.TrimSpace(sessionID) == "" {
		return false, nil
	}
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, sessionID)
	if err != nil {
		return false, err
	}
	for i := range waits {
		if wait := waits[i].QuotaWait; wait != nil && !wait.UnconfirmedWrite && wait.Attempt < quotaGateMaxRefusals {
			return true, nil
		}
	}
	return false, nil
}

func (m *Manager) hasQuotaWaitForSourceTurn(ctx context.Context, sessionID, turnID string) (bool, error) {
	if m == nil || m.inputQueue == nil || strings.TrimSpace(sessionID) == "" || strings.TrimSpace(turnID) == "" {
		return false, nil
	}
	return m.inputQueue.HasQuotaWaitForSourceTurn(ctx, sessionID, turnID)
}

func quotaWaitModeForTurn(turnState *promptTurnDispatchState) string {
	if turnState != nil && turnState.quotaWait != nil &&
		turnState.quotaWait.Mode == store.SessionInputQuotaWaitModeContinue {
		return store.SessionInputQuotaWaitModeContinue
	}
	if turnState.didProviderWork() {
		return store.SessionInputQuotaWaitModeContinue
	}
	return store.SessionInputQuotaWaitModeReplay
}

func (m *Manager) onQuotaTurnSucceeded(ctx context.Context, turnState *promptTurnDispatchState) {
	if m == nil || turnState == nil || turnState.session == nil {
		return
	}
	target := turnState.session
	m.quotaWaitTrack.markTurnCompleted(target.ID, turnState.turnID)
	m.quotaReopen.clear(target.ID)
	m.clearQuotaReopenFailures(target.ID)
	var canceled bool
	if m.inputQueue != nil && turnState.turnID != "" {
		// Crash window: if silent-turn wrote a wait row right before the turn completed with a result, remove it.
		var err error
		if canceled, err = m.inputQueue.CancelQuotaWaitForSourceTurn(ctx, target.ID, turnState.turnID); err != nil {
			m.sessionLogger(target).WarnContext(ctx, "session: cancel quota wait after turn completion failed",
				"turn_id", turnState.turnID, "error", err)
		}
	}
	m.quotaWaitTrack.resetProgress(target.ID)
	if canceled {
		m.unregisterQuotaGateSession(target.ID)
		m.resumeQuotaWaitLifetimes(ctx, target)
		m.refreshQuotaWaitSession(ctx, target)
	}
	if turnState.quotaWait == nil {
		return
	}
	wait := turnState.quotaWait
	if wait.LimitFallback != nil {
		return
	}
	now := m.now().UTC()
	waited := max(now.Sub(wait.WaitStartedAt), time.Duration(0))
	summary := fmt.Sprintf("Waited %s for quota, then continued", formatQuotaWaitDuration(waited))
	m.emitTranscriptMarker(
		ctx, target, turnState.turnID, transcript.MarkerProviderQuotaWait,
		summary,
		map[string]any{
			runtimeChangedEvidenceProviderKey: wait.Provider,
			quotaEvidenceModeKey:              wait.Mode,
			"duration_ms":                     waited.Milliseconds(),
			quotaEvidenceStatusKey:            "resumed",
		},
	)
	key := makeQuotaGateKey(wait.RouteID, wait.Provider, wait.Model)
	m.logQuotaWaitResumed(ctx, target, key, wait.Mode, wait.Attempt, waited)
	m.logQuotaWaitEnded(ctx, target, key, wait.Mode, wait.Attempt, "resumed")
}
