package session

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/store"
)

const (
	defaultSilentQuotaTurnThreshold  = 2 * time.Minute
	maxCompletedQuotaTurnsPerSession = 16
)

// QuotaWaitInfo summarizes a session's provider-quota wait for session payloads and UI state.
type QuotaWaitInfo struct {
	AllLimited      bool           `json:"all_limited,omitzero"`
	NextSelectionAt *time.Time     `json:"next_selection_at,omitempty"`
	Provider        string         `json:"provider"`
	Since           time.Time      `json:"since"`
	Until           *time.Time     `json:"until,omitempty"`
	Attempt         int            `json:"attempt"`
	State           QuotaWaitState `json:"state"`
	MessageWaiting  bool           `json:"message_waiting"`
}

// Clone returns an isolated copy of QuotaWaitInfo.
func (q *QuotaWaitInfo) Clone() *QuotaWaitInfo {
	if q == nil {
		return nil
	}
	cloned := *q
	cloned.NextSelectionAt = cloneTimePtr(q.NextSelectionAt)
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
	if a.AllLimited != b.AllLimited || (a.NextSelectionAt == nil) != (b.NextSelectionAt == nil) ||
		a.NextSelectionAt != nil && !a.NextSelectionAt.Equal(*b.NextSelectionAt) {
		return false
	}
	if a.Provider != b.Provider || !a.Since.Equal(b.Since) || a.Attempt != b.Attempt ||
		a.State != b.State || a.MessageWaiting != b.MessageWaiting {
		return false
	}
	if (a.Until == nil) != (b.Until == nil) {
		return false
	}
	return a.Until == nil || a.Until.Equal(*b.Until)
}

type quotaTurnInputSnapshot struct {
	modelOverride          bool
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
	refused                *store.SessionInputRefusedBatch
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
	attempt           int
	waitStartedAt     time.Time
	key               quotaGateKey
	until             *time.Time
	resumeOffWaiting  bool
	silentCancelTurns map[string]bool
	completedTurns    map[string]struct{}
	completedOrder    []string
	ttlWaitStartedAt  time.Time
	ttlPausedAt       time.Time
	activeTurn        *quotaActiveTurnSnapshot
	refusedTurnID     string
	silentWaitTurnID  string
	// silentWait is the wait that the last silent check planned. It names the turn and its route.
	silentWait *store.SessionInputQuotaWait
	// replacedTurnID names the turn whose end wrote a continuation in place of the silent wait.
	replacedTurnID string
	// limitTurnID names the turn whose silent check ended automatic resume at the attempt limit.
	limitTurnID string
	// startedTurnID names the turn that already has the marker of a started wait.
	startedTurnID string
}

type quotaWaitTracker struct {
	// rowMu orders the claim and the rollback of a silent wait against the refusal and the settlement of the
	// same turn. Take it before Session.mu and mu.
	rowMu                sync.Mutex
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
	t.markSilentCancelState(sessionID, turnID, false)
}

func (t *quotaWaitTracker) markSilentCancelState(sessionID, turnID string, exhausted bool) {
	id := strings.TrimSpace(turnID)
	if id == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.getOrCreateLocked(sessionID)
	if track.silentCancelTurns == nil {
		track.silentCancelTurns = make(map[string]bool)
	}
	track.silentCancelTurns[id] = exhausted
}

func (t *quotaWaitTracker) isSilentCancel(sessionID, turnID string) bool {
	ok, _ := t.silentCancelState(sessionID, turnID)
	return ok
}

func (t *quotaWaitTracker) silentCancelState(sessionID, turnID string) (bool, bool) {
	id := strings.TrimSpace(turnID)
	if id == "" {
		return false, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	if track == nil {
		return false, false
	}
	exhausted, ok := track.silentCancelTurns[id]
	return ok, exhausted
}

func (t *quotaWaitTracker) clearSilentCancel(sessionID, turnID string) {
	id := strings.TrimSpace(turnID)
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	if track == nil {
		return
	}
	if id == "" {
		track.silentCancelTurns = nil
		return
	}
	delete(track.silentCancelTurns, id)
}

func (t *quotaWaitTracker) markTurnCompleted(sessionID, turnID string) {
	id := strings.TrimSpace(turnID)
	if id == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.getOrCreateLocked(sessionID)
	if track.completedTurns == nil {
		track.completedTurns = make(map[string]struct{})
	}
	if _, exists := track.completedTurns[id]; exists {
		return
	}
	track.completedTurns[id] = struct{}{}
	track.completedOrder = append(track.completedOrder, id)
	if len(track.completedOrder) > maxCompletedQuotaTurnsPerSession {
		evict := track.completedOrder[0]
		track.completedOrder = track.completedOrder[1:]
		delete(track.completedTurns, evict)
	}
}

func (t *quotaWaitTracker) isTurnCompleted(sessionID, turnID string) bool {
	id := strings.TrimSpace(turnID)
	if id == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	if track == nil {
		return false
	}
	_, ok := track.completedTurns[id]
	return ok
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

func (t *quotaWaitTracker) hasResumeOffWait(sessionID string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	track := t.sessions[sessionID]
	return track != nil && track.resumeOffWaiting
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

// refreshQuotaWaitSession reads one time at a time, so an older read cannot replace a newer one.
func (m *Manager) refreshQuotaWaitSession(ctx context.Context, target *Session) {
	if m == nil || target == nil {
		return
	}
	target.quotaWaitRefreshMu.Lock()
	wait, _, waitErr := m.QuotaWaitForSession(ctx, target.ID)
	var state *SupervisionState
	if m.workSignals.hasExternalSources() {
		state = m.workSignals.Inspect(ctx, target.ID, m.now().UTC())
	}
	target.mu.Lock()
	if waitErr == nil {
		target.quotaWait = wait.Clone()
	}
	if state != nil {
		target.installSupervisionLocked(state)
	}
	target.mu.Unlock()
	target.quotaWaitRefreshMu.Unlock()
	m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, target.Info()))
}

func (m *Manager) prepareQueuedQuotaWaitDispatch(
	ctx context.Context,
	target string,
	entry *queuedInput,
	req *promptRequest,
) {
	if entry == nil || entry.quotaWait == nil || req == nil {
		return
	}
	continuing := m.continuingQuotaWaitInfo(entry)
	m.quotaGateSetContinuing(target, continuing)
	if live, ok := m.Get(target); ok {
		m.refreshQuotaWaitSession(ctx, live)
	}
	req.setQuotaWait(entry.quotaWait.Clone())
	switch entry.quotaWait.Mode {
	case store.SessionInputQuotaWaitModeReplay:
		// Replay sends the original prompt without adding a second user_message event.
		req.inputRecorded = true
	case store.SessionInputQuotaWaitModeContinue:
		prompt := m.buildQuotaContinuePrompt(ctx, target)
		if entry.quotaWait.LimitFallback != nil {
			prompt = quotaSwitchHeader + strings.TrimPrefix(prompt, quotaContinuePromptHeader)
		}
		req.message = prompt
		req.authoredMessage = prompt
	}
}
