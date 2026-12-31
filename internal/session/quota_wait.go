package session

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const defaultSilentQuotaTurnThreshold = 2 * time.Minute

// QuotaWaitInfo summarizes a session's active provider-quota wait for session payloads and UI state.
type QuotaWaitInfo struct {
	Provider string     `json:"provider"`
	Since    time.Time  `json:"since"`
	Until    *time.Time `json:"until,omitempty"`
	Attempt  int        `json:"attempt"`
}

// Clone returns an isolated copy of QuotaWaitInfo.
func (q *QuotaWaitInfo) Clone() *QuotaWaitInfo {
	if q == nil {
		return nil
	}
	cloned := *q
	if q.Until != nil {
		until := *q.Until
		cloned.Until = &until
	}
	return &cloned
}

func quotaWaitInfoEqual(a, b *QuotaWaitInfo) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Provider != b.Provider || !a.Since.Equal(b.Since) || a.Attempt != b.Attempt {
		return false
	}
	if (a.Until == nil) != (b.Until == nil) {
		return false
	}
	return a.Until == nil || a.Until.Equal(*b.Until)
}

type quotaTurnInputSnapshot struct {
	text                   string
	authoredText           string
	runtime                store.SessionInputRuntime
	skillInvocations       []commandpkg.Invocation
	mentions               []mention.Mention
	browserAnnotationsJSON string
	humanIngress           bool
	appIngress             bool
	attachments            []store.SessionInputAttachment
	origin                 json.RawMessage
	turnSource             TurnSource
	delivery               PromptDelivery
	synthetic              *acp.PromptSyntheticMeta
	syntheticKind          string
	taskRunID              string
	priority               int
	messageID              string
}

type quotaActiveTurnSnapshot struct {
	turnID       string
	input        *quotaTurnInputSnapshot
	quotaWait    *store.SessionInputQuotaWait
	workObserved bool
	excluded     bool
}

type quotaSessionTrack struct {
	attempt          int
	waitStartedAt    time.Time
	key              quotaGateKey
	until            *time.Time
	resumeOffWaiting bool
	silentCancelTurn string
	ttlPausedAt      time.Time
	activeTurn       *quotaActiveTurnSnapshot
}

type quotaWaitTracker struct {
	mu                   sync.Mutex
	sessions             map[string]*quotaSessionTrack
	silentCheckThreshold time.Duration
}

func (t *quotaWaitTracker) silentThreshold() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.silentCheckThreshold > 0 {
		return t.silentCheckThreshold
	}
	return defaultSilentQuotaTurnThreshold
}

func (t *quotaWaitTracker) getOrCreateLocked(sessionID string) *quotaSessionTrack {
	if t.sessions == nil {
		t.sessions = make(map[string]*quotaSessionTrack)
	}
	track := t.sessions[sessionID]
	if track == nil {
		track = &quotaSessionTrack{}
		t.sessions[sessionID] = track
	}
	return track
}

func (t *quotaWaitTracker) beginTurn(target *Session, turnState *promptTurnDispatchState) {
	if target == nil || turnState == nil || strings.TrimSpace(turnState.turnID) == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.getOrCreateLocked(target.ID)
	track.activeTurn = &quotaActiveTurnSnapshot{
		turnID:       strings.TrimSpace(turnState.turnID),
		input:        turnState.quotaInput,
		quotaWait:    turnState.quotaWait.Clone(),
		workObserved: turnState.recovery != nil && turnState.recovery.workObserved,
		excluded:     target.isInternalRole() || turnState.loopRunID != "" || turnState.managed != nil,
	}
}

func (t *quotaWaitTracker) markTurnWork(sessionID, turnID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if track := t.sessions[sessionID]; track != nil && track.activeTurn != nil &&
		(turnID == "" || track.activeTurn.turnID == turnID) {
		track.activeTurn.workObserved = true
	}
}

func (t *quotaWaitTracker) endTurn(sessionID, turnID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if track := t.sessions[sessionID]; track != nil && track.activeTurn != nil &&
		(turnID == "" || track.activeTurn.turnID == turnID) {
		track.activeTurn = nil
	}
}

func (t *quotaWaitTracker) activeTurn(sessionID string) (quotaActiveTurnSnapshot, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	if track == nil || track.activeTurn == nil {
		return quotaActiveTurnSnapshot{}, false
	}
	cp := *track.activeTurn
	cp.quotaWait = cp.quotaWait.Clone()
	return cp, true
}

func (t *quotaWaitTracker) resetProgress(sessionID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if track := t.sessions[sessionID]; track != nil {
		track.attempt = 0
		track.waitStartedAt = time.Time{}
		track.resumeOffWaiting = false
	}
}

func (t *quotaWaitTracker) markSilentCancel(sessionID, turnID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.getOrCreateLocked(sessionID)
	track.silentCancelTurn = strings.TrimSpace(turnID)
}

func (t *quotaWaitTracker) isSilentCancel(sessionID, turnID string) bool {
	if strings.TrimSpace(turnID) == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	return track != nil && track.silentCancelTurn == strings.TrimSpace(turnID)
}

func (t *quotaWaitTracker) clearSilentCancel(sessionID, turnID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if track := t.sessions[sessionID]; track != nil && (turnID == "" || track.silentCancelTurn == turnID) {
		track.silentCancelTurn = ""
	}
}

func (t *quotaWaitTracker) recordResumeOffWait(sessionID string, key quotaGateKey, since time.Time, until *time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.getOrCreateLocked(sessionID)
	track.key = key
	if track.waitStartedAt.IsZero() {
		track.waitStartedAt = since.UTC()
	}
	track.until = cloneTimePtr(until)
	track.resumeOffWaiting = true
}

func (t *quotaWaitTracker) clearSession(sessionID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.sessions, sessionID)
}

func (t *quotaWaitTracker) resumeOffSnapshot(sessionID string) (quotaGateKey, time.Time, *time.Time, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	if track == nil || !track.resumeOffWaiting {
		return quotaGateKey{}, time.Time{}, nil, false
	}
	return track.key, track.waitStartedAt, cloneTimePtr(track.until), true
}

func cloneTimePtr(value *time.Time) *time.Time {
	if value == nil || value.IsZero() {
		return nil
	}
	copied := value.UTC()
	return &copied
}

func (m *Manager) prepareQueuedQuotaWaitDispatch(
	ctx context.Context,
	target string,
	entry *queuedInput,
	req *promptRequest,
) {
	if entry == nil {
		return
	}
	m.quotaGateOnDispatched(target, entry.id)
	if entry.quotaWait == nil || req == nil {
		return
	}
	req.quotaWait = entry.quotaWait.Clone()
	switch entry.quotaWait.Mode {
	case store.SessionInputQuotaWaitModeReplay:
		// Replay sends the original prompt without adding a second user_message event.
		req.inputRecorded = true
	case store.SessionInputQuotaWaitModeContinue:
		prompt := m.buildQuotaContinuePrompt(ctx, target)
		req.message = prompt
		req.authoredMessage = prompt
	}
}

func (m *Manager) observeQuotaTurnEvent(
	ctx context.Context,
	target *Session,
	turnState *promptTurnDispatchState,
	event *acp.AgentEvent,
) (suppressFailureMarker bool) {
	if m == nil || target == nil || event == nil {
		return false
	}
	switch event.Type {
	case acp.EventTypeAgentMessage, acp.EventTypeThought, acp.EventTypePlan,
		acp.EventTypeToolCall, acp.EventTypeToolResult:
		if turnState != nil {
			m.quotaWaitTrack.markTurnWork(target.ID, turnState.turnID)
			if !turnState.quotaProgressObserved {
				turnState.quotaProgressObserved = true
				m.quotaWaitTrack.resetProgress(target.ID)
				m.quotaGateOnFirstOutput(target.ID)
			}
		}
		return false
	case acp.EventTypeError:
		if !isProviderQuotaRefusal(*event) {
			return false
		}
		pool, _, routed := m.quotaPoolForTurn(turnState)
		if !routed {
			return false
		}
		if pool.ReopensAt != nil && event.ProviderError != nil && event.ProviderError.RetryAt == nil {
			cloned := *event.ProviderError
			cloned.RetryAt = cloneTimePtr(pool.ReopensAt)
			event.ProviderError = &cloned
		}
		if m.quotaWaitExcludedOwner(ctx, turnState) || pool.Status != ProviderPoolWaiting || !pool.ResumeSessions {
			return false
		}
		return true
	default:
		return false
	}
}

func isProviderQuotaRefusal(event acp.AgentEvent) bool {
	return event.Type == acp.EventTypeError &&
		event.ProviderError != nil &&
		event.ProviderError.Code == acp.ProviderErrorRateLimited
}

func (m *Manager) quotaPoolForTurn(turnState *promptTurnDispatchState) (ProviderPoolState, quotaGateKey, bool) {
	if m == nil || turnState == nil || turnState.session == nil {
		return ProviderPoolState{}, quotaGateKey{}, false
	}
	return m.quotaPoolForActiveTurn(turnState.session, turnState.turnID)
}

func (m *Manager) quotaWaitExcludedOwner(ctx context.Context, turnState *promptTurnDispatchState) bool {
	if turnState == nil || turnState.session == nil {
		return true
	}
	if turnState.session.isInternalRole() || turnState.loopRunID != "" || turnState.managed != nil {
		return true
	}
	return m.quotaInputExcludedOwner(ctx, turnState.quotaInput)
}

func (m *Manager) quotaInputExcludedOwner(ctx context.Context, input *quotaTurnInputSnapshot) bool {
	if input == nil {
		return false
	}
	if input.syntheticKind == acp.PromptSyntheticKindAutomationAct {
		return true
	}
	if input.synthetic == nil {
		return false
	}
	runID := cmp.Or(strings.TrimSpace(input.taskRunID), strings.TrimSpace(input.synthetic.TaskRunID))
	if runID == "" {
		return false
	}
	if repo, ok := m.inputQueueStore.(interface {
		GetActQueueOwner(context.Context, string) (string, string, string, bool, error)
	}); ok {
		_, _, _, found, err := repo.GetActQueueOwner(ctx, runID)
		return err == nil && found
	}
	return false
}

// settleProviderQuotaTurn applies the quota-wait refusal decision and returns true when the turn
// entered quota wait or hit the quota wait attempt limit, replacing the legacy rate-limit hold.
func (m *Manager) settleProviderQuotaTurn(
	ctx context.Context,
	turnState *promptTurnDispatchState,
	event acp.AgentEvent,
) bool {
	if m == nil || turnState == nil || turnState.session == nil {
		return false
	}
	target := turnState.session
	if event.Type == acp.EventTypeDone {
		if m.quotaWaitTrack.isSilentCancel(target.ID, turnState.turnID) {
			turnState.quotaWaitEntered = true
			m.quotaWaitTrack.clearSilentCancel(target.ID, turnState.turnID)
			return true
		}
		if !turnState.failed && event.PromptStopReason != acp.PromptStopReasonCancelled {
			m.onQuotaTurnSucceeded(ctx, turnState)
		}
		return false
	}
	if !isProviderQuotaRefusal(event) {
		return false
	}
	pool, key, routed := m.quotaPoolForTurn(turnState)
	if !routed {
		return false
	}
	// Any rate-limit refusal on a routed pool stops an active release and revokes unused permits
	// immediately, even before the next proxy poll flips the pool state back to waiting.
	m.quotaGateOnRefusal(key, target.ID)
	if m.quotaWaitExcludedOwner(ctx, turnState) || pool.Status != ProviderPoolWaiting {
		return false
	}
	now := m.now().UTC()
	if !pool.ResumeSessions {
		m.quotaWaitTrack.recordResumeOffWait(target.ID, key, now, pool.ReopensAt)
		m.refreshQuotaWaitSession(ctx, target)
		return false
	}
	return m.enterQuotaWaitOnRefusal(ctx, turnState, key, pool, now)
}

func (m *Manager) enterQuotaWaitOnRefusal(
	ctx context.Context,
	turnState *promptTurnDispatchState,
	key quotaGateKey,
	pool ProviderPoolState,
	now time.Time,
) bool {
	target := turnState.session
	m.quotaGateOnRefusal(key, target.ID)

	attempt, waitStartedAt := m.advanceQuotaAttempt(target.ID, turnState, key, pool.ReopensAt, now)
	mode := quotaWaitModeForTurn(turnState)

	if attempt >= quotaGateMaxRefusals {
		turnState.quotaWaitExhausted = true
		if mode == store.SessionInputQuotaWaitModeContinue {
			if m.inputQueue != nil {
				_, _ = m.inputQueue.CancelQuotaWaits(ctx, target.ID, store.SessionInputQuotaWaitModeContinue)
			}
			m.unregisterQuotaGateSession(target.ID)
		} else {
			wait := &store.SessionInputQuotaWait{
				Mode:          mode,
				SourceTurnID:  turnState.turnID,
				Provider:      key.provider,
				Model:         key.model,
				RouteID:       key.routeID,
				WaitStartedAt: waitStartedAt,
				RefusedAt:     now,
				Attempt:       attempt,
			}
			entry, _, _ := m.enqueueQuotaWaitForTurn(ctx, turnState, wait)
			m.registerQuotaGateWait(target.ID, key, waitStartedAt, time.Time{}, true, false, entry.ID)
		}
		m.logQuotaWaitEnded(ctx, target, key, mode, attempt, "attempt_limit")
		m.emitTranscriptMarker(
			ctx, target, turnState.turnID, transcript.MarkerProviderQuotaWait,
			"Stopped automatic resume after repeated quota refusals.",
			map[string]any{
				"provider": key.provider,
				"mode":     mode,
				"attempt":  attempt,
				"reason":   "attempt_limit",
			},
		)
		m.refreshQuotaWaitSession(ctx, target)
		return true
	}

	var notBefore *time.Time
	var notBeforeVal time.Time
	if delay := providerLimitRepeatWait(attempt); delay > 0 {
		notBeforeVal = now.Add(delay)
		notBefore = &notBeforeVal
	}
	wait := &store.SessionInputQuotaWait{
		Mode:          mode,
		SourceTurnID:  turnState.turnID,
		Provider:      key.provider,
		Model:         key.model,
		RouteID:       key.routeID,
		WaitStartedAt: waitStartedAt,
		RefusedAt:     now,
		Attempt:       attempt,
		NotBefore:     notBefore,
	}
	entry, created, err := m.enqueueQuotaWaitForTurn(ctx, turnState, wait)
	if err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: persist quota wait row failed",
			"turn_id", turnState.turnID, "error", err)
		return false
	}
	turnState.quotaWaitEntered = true
	m.pauseQuotaWaitLifetimes(ctx, target, waitStartedAt)
	m.registerQuotaGateWait(target.ID, key, waitStartedAt, notBeforeVal, false, false, entry.ID)
	if created && attempt == 1 {
		m.emitQuotaWaitStartedMarker(ctx, target, turnState.turnID, key, mode, pool.ReopensAt)
	}
	m.logQuotaWaitStarted(ctx, target, key, mode, attempt, pool.ReopensAt, entry.ID)
	m.refreshQuotaWaitSession(ctx, target)
	return true
}
