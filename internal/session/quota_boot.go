package session

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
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
			until, pool, routed := m.quotaWaitUntilFor(w)
			state := QuotaWaitStateWaiting
			switch {
			case w.Attempt >= quotaGateMaxRefusals || m.quotaGateIsReopenPaused(targetID):
				state = QuotaWaitStateAttemptsEnded
				until = nil
			case m.quotaGateHasContinuingPermit(targetID):
				state = QuotaWaitStateContinuing
			case (routed && !pool.ResumeSessions) || m.quotaGateIsKeepOnly(targetID):
				state = QuotaWaitStateResumeOff
			}
			return &QuotaWaitInfo{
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

func (m *Manager) hasPendingQuotaWait(ctx context.Context, sessionID string) (bool, error) {
	if m == nil || m.inputQueue == nil || strings.TrimSpace(sessionID) == "" {
		return false, nil
	}
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, sessionID)
	if err != nil {
		return false, err
	}
	for i := range waits {
		if waits[i].QuotaWait != nil && waits[i].QuotaWait.Attempt < quotaGateMaxRefusals {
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

// recoverQuotaWaitSessionsForBoot registers stopped sessions with pending quota wait rows at the
// release gate without starting provider processes until permits arrive.
func (m *Manager) recoverQuotaWaitSessionsForBoot(ctx context.Context) {
	if m == nil || m.inputQueue == nil {
		return
	}
	stoppedIDs, err := m.inputQueue.ListStoppedQuotaWaitSessionIDs(ctx)
	if err != nil {
		m.logger.WarnContext(ctx, "session: list stopped quota wait sessions failed", "error", err)
		return
	}
	providersToNotify := make(map[string]struct{})
	for _, sessionID := range stoppedIDs {
		if ctx.Err() != nil {
			return
		}
		provider := m.recoverShutdownQuotaWaitSession(ctx, sessionID)
		if provider != "" {
			providersToNotify[provider] = struct{}{}
		}
	}
	for provider := range providersToNotify {
		m.ProviderPoolChanged(provider)
	}
}

func (m *Manager) recoverShutdownQuotaWaitSession(ctx context.Context, sessionID string) string {
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, sessionID)
	if err != nil || len(waits) == 0 {
		return ""
	}
	meta, err := m.readMetaWithContext(ctx, sessionID)
	if err != nil {
		return ""
	}
	autoContinue := true
	var keepOnly bool
	if workspace, wsErr := m.resolveResumeWorkspace(ctx, &meta); wsErr != nil {
		m.logger.WarnContext(ctx, "session: resolve workspace for quota wait boot recovery failed",
			"session_id", sessionID, "workspace_id", meta.WorkspaceID, "error", wsErr)
		keepOnly = true
	} else {
		autoContinue = workspace.Config.Session.Restart.AutoContinue
		keepOnly = !autoContinue
	}
	if !autoContinue {
		canceled, cancelErr := m.inputQueue.CancelQuotaWaits(ctx, sessionID, store.SessionInputQuotaWaitModeContinue)
		if cancelErr != nil {
			m.logger.WarnContext(ctx, "session: cancel continue quota wait at boot failed",
				"session_id", sessionID, "error", cancelErr)
		}
		for i := range canceled {
			m.logCanceledQuotaWait(ctx, nil, &canceled[i], "automatic resume off")
		}
		waits, err = m.inputQueue.PendingQuotaWaits(ctx, sessionID)
		if err != nil || len(waits) == 0 {
			return ""
		}
	}
	wait := waits[0].QuotaWait
	if wait == nil {
		return ""
	}
	if wait.Attempt >= quotaGateMaxRefusals {
		m.unregisterQuotaGateSession(sessionID)
		return ""
	}
	key := makeQuotaGateKey(wait.RouteID, wait.Provider, wait.Model)
	var notBefore time.Time
	if wait.NotBefore != nil {
		notBefore = wait.NotBefore.UTC()
	}
	entryIDs := make([]string, 0, len(waits))
	for i := range waits {
		if waits[i].ID != "" {
			entryIDs = append(entryIDs, waits[i].ID)
		}
	}
	m.registerQuotaGateWait(sessionID, key, wait.WaitStartedAt, notBefore, keepOnly, true, entryIDs...)
	if keepOnly {
		return ""
	}
	return key.provider
}

// reopenStoppedQuotaWaitSession reopens a stopped session when the release gate grants a permit.
// Quota wait reopens do not consume the restart attempt limit.
func (m *Manager) reopenStoppedQuotaWaitSession(ctx context.Context, sessionID string) bool {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	if _, live := m.Get(sessionID); live {
		m.clearQuotaReopenFailures(sessionID)
		return true
	}
	meta, err := m.readMetaWithContext(ctx, sessionID)
	if err != nil {
		m.handleQuotaReopenFailure(ctx, sessionID, "read_meta", err)
		return false
	}
	if State(meta.State) != StateStopped {
		m.unregisterQuotaGateSession(sessionID)
		return false
	}
	if err := m.requireSessionUnarchived(ctx, meta.WorkspaceID, sessionID); err != nil {
		if errors.Is(err, ErrSessionArchived) {
			m.unregisterQuotaGateSession(sessionID)
			return false
		}
		m.handleQuotaReopenFailure(ctx, sessionID, "check_archived", err)
		return false
	}
	hasWait, waitErr := m.hasPendingQuotaWait(ctx, sessionID)
	if waitErr != nil {
		m.handleQuotaReopenFailure(ctx, sessionID, "pending_wait", waitErr)
		return false
	}
	if !hasWait {
		m.unregisterQuotaGateSession(sessionID)
		return false
	}
	// Pause worker TTL check during quota reopen by shifting expired TTL forward for the wait duration.
	m.shiftShutdownWorkerTTLForQuotaWait(ctx, &meta)
	if _, err := m.Resume(ctx, sessionID); err != nil {
		m.handleQuotaReopenFailure(ctx, sessionID, sessionStartActionResume, err)
		return false
	}
	m.clearQuotaReopenFailures(sessionID)
	return true
}

func (m *Manager) shiftShutdownWorkerTTLForQuotaWait(ctx context.Context, meta *store.SessionMeta) {
	if m == nil || meta == nil || meta.Lineage == nil || meta.Lineage.TTLExpiresAt == nil {
		return
	}
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, meta.ID)
	if err != nil || len(waits) == 0 || waits[0].QuotaWait == nil {
		return
	}
	waited := max(m.now().UTC().Sub(waits[0].QuotaWait.WaitStartedAt), time.Duration(0))
	if waited <= 0 {
		return
	}
	shifted := meta.Lineage.TTLExpiresAt.UTC().Add(waited)
	meta.Lineage.TTLExpiresAt = &shifted
	stored, readErr := m.readMetaWithContext(ctx, meta.ID)
	if readErr != nil || stored.Lineage == nil {
		return
	}
	stored.Lineage.TTLExpiresAt = &shifted
	metaPath := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, meta.ID))
	if persistErr := m.persistSessionIdentitySnapshot(
		ctx, metaPath, &stored, sessionInfoFromMeta(&stored),
	); persistErr != nil {
		m.logger.WarnContext(ctx, "session: persist shifted shutdown worker TTL failed",
			"session_id", meta.ID, "error", persistErr)
	}
}

func (m *Manager) pauseQuotaWaitLifetimes(_ context.Context, target *Session, pausedAt time.Time) {
	if m == nil || target == nil {
		return
	}
	m.quotaWaitTrack.mu.Lock()
	track := m.quotaWaitTrack.getOrCreateLocked(target.ID)
	if track.ttlPausedAt.IsZero() {
		track.ttlPausedAt = pausedAt.UTC()
	}
	m.quotaWaitTrack.mu.Unlock()
	if svc := m.subagentService(); svc != nil {
		if pauser, ok := svc.(interface{ PauseTurnTimeout(string, time.Time) }); ok {
			pauser.PauseTurnTimeout(target.ID, pausedAt.UTC())
		}
	}
}

func (m *Manager) resumeQuotaWaitLifetimes(ctx context.Context, target *Session, waited time.Duration) {
	if m == nil || target == nil {
		return
	}
	m.quotaWaitTrack.mu.Lock()
	if track := m.quotaWaitTrack.sessions[target.ID]; track != nil {
		if waited <= 0 && !track.ttlPausedAt.IsZero() {
			waited = max(m.now().UTC().Sub(track.ttlPausedAt), time.Duration(0))
		}
		track.ttlPausedAt = time.Time{}
	}
	m.quotaWaitTrack.mu.Unlock()
	if waited <= 0 {
		return
	}
	var changed bool
	target.mu.Lock()
	if target.Lineage != nil && target.Lineage.TTLExpiresAt != nil {
		shifted := target.Lineage.TTLExpiresAt.UTC().Add(waited)
		target.Lineage.TTLExpiresAt = &shifted
		changed = true
	}
	target.mu.Unlock()
	if changed {
		if err := m.persistSessionMetadataOnly(target); err != nil {
			m.sessionLogger(target).WarnContext(ctx, "session: persist shifted worker TTL failed", "error", err)
		}
	}
	if svc := m.subagentService(); svc != nil {
		if resumer, ok := svc.(interface{ ResumeTurnTimeout(string, time.Duration) }); ok {
			resumer.ResumeTurnTimeout(target.ID, waited)
		}
	}
}

func quotaWaitModeForTurn(turnState *promptTurnDispatchState) string {
	if turnState != nil && turnState.quotaWait != nil &&
		turnState.quotaWait.Mode == store.SessionInputQuotaWaitModeContinue {
		return store.SessionInputQuotaWaitModeContinue
	}
	if turnState != nil && turnState.recovery != nil && turnState.recovery.workObserved {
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
		if turnState.quotaWait == nil {
			m.resumeQuotaWaitLifetimes(ctx, target, 0)
		}
		m.refreshQuotaWaitSession(ctx, target)
	}
	if turnState.quotaWait == nil {
		return
	}
	wait := turnState.quotaWait
	now := m.now().UTC()
	waited := max(now.Sub(wait.WaitStartedAt), time.Duration(0))
	m.resumeQuotaWaitLifetimes(ctx, target, waited)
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
