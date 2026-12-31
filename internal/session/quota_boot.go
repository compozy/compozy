package session

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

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

// QuotaWorkSignals projects pending quota wait rows (and resume_sessions=false pool waits)
// as WorkSignalProviderQuota rather than WorkSignalHeldInput.
func (m *Manager) QuotaWorkSignals(ctx context.Context, sessionID string) ([]WorkSignal, error) {
	wait, ok, err := m.QuotaWaitForSession(ctx, sessionID)
	if err != nil || !ok || wait == nil {
		return nil, err
	}
	return []WorkSignal{{
		Kind:           WorkSignalProviderQuota,
		Since:          wait.Since,
		Ref:            wait.Provider,
		OutsideRuntime: true,
		QuotaWait:      wait.Clone(),
	}}, nil
}

// QuotaWaitForSession returns the current quota wait summary for a session, combining durable wait rows
// with live provider pool reopen timestamps. Exhausted rows (attempt >= 5) clear the waiting state.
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
			if w == nil || w.Attempt >= quotaGateMaxRefusals {
				continue
			}
			var until *time.Time
			if pool, routed := m.lookupProviderPool(w.Provider, w.Model); routed && pool.ReopensAt != nil {
				until = cloneTimePtr(pool.ReopensAt)
			}
			if w.NotBefore != nil && (until == nil || w.NotBefore.After(*until)) {
				until = cloneTimePtr(w.NotBefore)
			}
			return &QuotaWaitInfo{
				Provider: w.Provider,
				Since:    w.WaitStartedAt.UTC(),
				Until:    until,
				Attempt:  w.Attempt,
			}, true, nil
		}
	}
	if key, since, cachedUntil, ok := m.quotaWaitTrack.resumeOffSnapshot(targetID); ok {
		pool, routed := m.lookupProviderPool(key.provider, key.model)
		if routed && pool.Status == ProviderPoolWaiting {
			until := cloneTimePtr(pool.ReopensAt)
			if until == nil {
				until = cachedUntil
			}
			return &QuotaWaitInfo{
				Provider: key.provider,
				Since:    since.UTC(),
				Until:    until,
				Attempt:  0,
			}, true, nil
		}
		m.quotaWaitTrack.clearSession(targetID)
	}
	return nil, false, nil
}

func (m *Manager) hasPendingQuotaWait(ctx context.Context, sessionID string) bool {
	if m == nil || m.inputQueue == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, sessionID)
	if err != nil {
		return false
	}
	for i := range waits {
		if waits[i].QuotaWait != nil && waits[i].QuotaWait.Attempt < quotaGateMaxRefusals {
			return true
		}
	}
	return false
}

func (m *Manager) hasQuotaWaitForSourceTurn(ctx context.Context, sessionID, turnID string) bool {
	if m == nil || m.inputQueue == nil || strings.TrimSpace(sessionID) == "" || strings.TrimSpace(turnID) == "" {
		return false
	}
	exists, err := m.inputQueue.HasQuotaWaitForSourceTurn(ctx, sessionID, turnID)
	return err == nil && exists
}

// recoverQuotaWaitSessionsForBoot registers shutdown-stopped sessions with pending quota wait rows
// at the release gate without starting provider processes until permits arrive.
func (m *Manager) recoverQuotaWaitSessionsForBoot(ctx context.Context) {
	if m == nil || m.inputQueue == nil {
		return
	}
	shutdownIDs, err := m.inputQueue.ListShutdownStoppedQuotaWaitSessionIDs(ctx)
	if err != nil {
		m.logger.WarnContext(ctx, "session: list shutdown quota wait sessions failed", "error", err)
		return
	}
	providersToNotify := make(map[string]struct{})
	for _, sessionID := range shutdownIDs {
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
	if workspace, wsErr := m.resolveResumeWorkspace(ctx, &meta); wsErr == nil {
		autoContinue = workspace.Config.Session.Restart.AutoContinue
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
	key := makeQuotaGateKey(wait.RouteID, wait.Provider, wait.Model)
	var notBefore time.Time
	if wait.NotBefore != nil {
		notBefore = wait.NotBefore.UTC()
	}
	keepOnly := !autoContinue || wait.Attempt >= quotaGateMaxRefusals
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

// reopenShutdownQuotaWaitSession reopens a shutdown-stopped session when the release gate grants a permit.
// Quota wait reopens do not consume the restart attempt limit.
func (m *Manager) reopenShutdownQuotaWaitSession(ctx context.Context, sessionID string) bool {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	if _, live := m.Get(sessionID); live {
		return true
	}
	meta, err := m.readMetaWithContext(ctx, sessionID)
	if err != nil {
		return false
	}
	if info, statusErr := m.StoredStatus(ctx, sessionID); statusErr == nil && info != nil && info.ArchivedAt != nil {
		m.unregisterQuotaGateSession(sessionID)
		return false
	}
	if State(meta.State) != StateStopped || sessionMetaStopReason(&meta) != store.StopShutdown {
		m.unregisterQuotaGateSession(sessionID)
		return false
	}
	if !m.hasPendingQuotaWait(ctx, sessionID) {
		m.unregisterQuotaGateSession(sessionID)
		return false
	}
	// Pause worker TTL check during quota reopen by shifting expired TTL forward for the wait duration.
	m.shiftShutdownWorkerTTLForQuotaWait(ctx, &meta)
	if _, err := m.Resume(ctx, sessionID); err != nil {
		m.logger.WarnContext(ctx, "session: reopen shutdown quota wait session failed",
			"session_id", sessionID, "error", err)
		return false
	}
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
	_ = m.persistSessionIdentitySnapshot(ctx, metaPath, &stored, sessionInfoFromMeta(&stored))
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

func (m *Manager) advanceQuotaAttempt(
	sessionID string,
	turnState *promptTurnDispatchState,
	key quotaGateKey,
	until *time.Time,
	now time.Time,
) (int, time.Time) {
	m.quotaWaitTrack.mu.Lock()
	defer m.quotaWaitTrack.mu.Unlock()
	track := m.quotaWaitTrack.getOrCreateLocked(sessionID)
	var attempt int
	var waitStartedAt time.Time
	if turnState != nil && turnState.quotaWait != nil && !turnState.quotaProgressObserved {
		attempt = turnState.quotaWait.Attempt + 1
		waitStartedAt = turnState.quotaWait.WaitStartedAt
	} else if track.attempt > 0 && (turnState == nil || !turnState.quotaProgressObserved) {
		attempt = track.attempt + 1
		waitStartedAt = track.waitStartedAt
	} else {
		attempt = 1
		waitStartedAt = now
	}
	if waitStartedAt.IsZero() {
		waitStartedAt = now
	}
	track.attempt = attempt
	track.waitStartedAt = waitStartedAt
	track.key = key
	track.until = cloneTimePtr(until)
	track.resumeOffWaiting = false
	return attempt, waitStartedAt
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
	if m.inputQueue != nil && turnState.turnID != "" {
		// Crash window: if silent-turn wrote a wait row right before the turn completed with a result, remove it.
		_, _ = m.inputQueue.CancelQuotaWaitForSourceTurn(ctx, target.ID, turnState.turnID)
	}
	m.quotaWaitTrack.resetProgress(target.ID)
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
			"provider":    wait.Provider,
			"mode":        wait.Mode,
			"duration_ms": waited.Milliseconds(),
			"status":      "resumed",
		},
	)
	key := makeQuotaGateKey(wait.RouteID, wait.Provider, wait.Model)
	m.logQuotaWaitResumed(ctx, target, key, wait.Mode, wait.Attempt, waited)
	m.logQuotaWaitEnded(ctx, target, key, wait.Mode, wait.Attempt, "resumed")
}
