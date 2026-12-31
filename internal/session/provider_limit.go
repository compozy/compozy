package session

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
)

const (
	// InputHeldProviderLimit is the public hold reason of a wake that waits for a provider reset.
	InputHeldProviderLimit = "provider_limit"
	// providerLimitCheckInterval bounds one timer step. A timer does not count the time in which the
	// computer sleeps, so a long wait reads the clock again at each step.
	providerLimitCheckInterval = time.Minute
	// A provider can refuse again directly after its own reset time. The added wait starts here and
	// doubles, so a wrong reset time never repeats the same wake in a fast loop.
	providerLimitRepeatDelay    = time.Minute
	providerLimitRepeatMaxDelay = time.Hour
	// providerLimitWakeReadInterval bounds the reads of a wake that can wait for hours.
	providerLimitWakeReadInterval = 5 * time.Second
	maxPromptFailureLogBytes      = 512
	// refusedWakeRetryInfix joins the message id of a refused wake and the turn that retries it.
	refusedWakeRetryInfix = ":retry:"
)

// providerLimitRoute identifies the account and the model that a provider limits. Another model or
// another credential of the same provider can still accept work.
type providerLimitRoute struct {
	profileID  string
	provider   string
	launch     string
	proxyRoute string
	model      string
}

type providerLimit struct {
	since   time.Time
	until   time.Time
	timer   *time.Timer
	waiting map[string]struct{}
}

// providerLimits keeps the routes that a provider refuses until a known time. The state lives in
// memory. After a daemon restart, the next refusal of the provider restores it.
type providerLimits struct {
	mu     sync.Mutex
	closed bool
	routes map[providerLimitRoute]*providerLimit
	// refusals counts the refusals of an open route since its last successful turn.
	refusals map[providerLimitRoute]int
}

// turnProviderRoute returns the route that the turn used, also after a model change during the turn.
func (s *Session) turnProviderRoute(turnID string) providerLimitRoute {
	runtime := s.promptRuntimeForEventTurn(turnID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	proxyRoute := s.providerProxyRouteID
	if s.process != nil {
		proxyRoute = s.process.ProviderRouteIdentity()
	}
	return providerLimitRoute{
		profileID: s.ProfileID, provider: runtime.Provider,
		launch: s.providerRoute.LaunchFingerprint(), proxyRoute: proxyRoute, model: runtime.Model,
	}
}

// nextProviderRoute returns the route of the session's next turn, which a saved runtime selection can
// change. The launch identity of another provider is known only after its start, so it returns false
// for such a selection and the next turn finds out.
func (s *Session) nextProviderRoute() (providerLimitRoute, bool) {
	route := s.turnProviderRoute("")
	selected := s.selectedRuntimeSnapshot()
	if selected == nil {
		return route, true
	}
	if provider := strings.TrimSpace(selected.Provider); provider != "" && provider != route.provider {
		return providerLimitRoute{}, false
	}
	route.model = cmp.Or(strings.TrimSpace(selected.Model), route.model)
	return route, true
}

// settleProviderTurn keeps the limit state of the provider and leaves one log record for a failed turn.
func (m *Manager) settleProviderTurn(
	ctx context.Context, turnState *promptTurnDispatchState, loop *promptPumpLoopState, event acp.AgentEvent,
) {
	if turnState == nil || turnState.session == nil {
		return
	}
	if m.settleProviderQuotaTurn(ctx, turnState, event) {
		return
	}
	route := turnState.session.turnProviderRoute(turnState.turnID)
	var startedAt time.Time
	if loop != nil && loop.activity != nil {
		startedAt = loop.activity.startedAt
	}
	if event.Type == acp.EventTypeDone {
		if !turnState.failed && event.PromptStopReason != acp.PromptStopReasonCancelled {
			m.releaseProviderRoute(route, startedAt)
		}
		return
	}
	if retryAt, limited := providerLimitReset(event); limited && shouldHoldProviderRoute(turnState) {
		m.holdProviderRoute(route, retryAt)
	}
	m.logPromptFailure(ctx, turnState, route.model, startedAt, event)
}

func shouldHoldProviderRoute(turnState *promptTurnDispatchState) bool {
	if turnState == nil || turnState.quotaRefusal == nil || !turnState.quotaRefusal.routed {
		return true
	}
	// On a proxy-routed pool, excluded non-Act owners receive pool ReopensAt on RetryAt for caller
	// visibility only; they must not poison providerLimits for other sessions sharing the proxy route.
	if turnState.quotaRefusal.excluded &&
		((turnState.session != nil && turnState.session.isInternalRole()) ||
			turnState.loopRunID != "" || turnState.managed != nil) {
		return false
	}
	// The quota gate already holds the retry of a subagent wake while the pool waits. Without a waiting pool
	// no gate holds it, and the hold keeps the service from using all its attempts at once.
	input := turnState.quotaInput
	return input == nil || input.syntheticKind != subagentWakeKind ||
		turnState.quotaRefusal.pool.Status != ProviderPoolWaiting
}

// releaseProviderRoutesForPoolChange clears proxy-routed providerLimits entries whose pool is now
// open (with resume enabled) or unrouted, and wakes waiting sessions. Direct routes are untouched.
func (m *Manager) releaseProviderRoutesForPoolChange(providerID string) {
	if m == nil {
		return
	}
	target := compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID))
	limits := &m.providerLimits
	limits.mu.Lock()
	var waiting map[string]struct{}
	for route, limit := range limits.routes {
		if strings.TrimSpace(route.proxyRoute) == "" {
			continue
		}
		if target != "" && compozyconfig.CanonicalProviderName(strings.TrimSpace(route.provider)) != target {
			continue
		}
		state, routed := m.lookupProviderPool(route.provider, route.model)
		if routed && (state.Status != ProviderPoolOpen || !state.ResumeSessions) {
			continue
		}
		if limit.timer != nil {
			limit.timer.Stop()
		}
		// The refusal count stays until a turn succeeds, so a wrong pool state never repeats a wake in a fast loop.
		delete(limits.routes, route)
		if len(limit.waiting) > 0 && waiting == nil {
			waiting = make(map[string]struct{}, len(limit.waiting))
		}
		for sessionID := range limit.waiting {
			waiting[sessionID] = struct{}{}
		}
	}
	limits.mu.Unlock()
	if len(waiting) > 0 {
		m.resumeProviderWakes(waiting)
	}
}

// providerLimitReset returns the time at which the provider accepts work again after this refusal.
func providerLimitReset(event acp.AgentEvent) (time.Time, bool) {
	if event.Type != acp.EventTypeError || event.ProviderError == nil ||
		event.ProviderError.Code != acp.ProviderErrorRateLimited || event.ProviderError.RetryAt == nil {
		return time.Time{}, false
	}
	return *event.ProviderError.RetryAt, true
}

func (m *Manager) logPromptFailure(
	ctx context.Context,
	turnState *promptTurnDispatchState,
	model string,
	startedAt time.Time,
	event acp.AgentEvent,
) {
	level := slog.LevelWarn
	summary := event.Error
	attrs := []any{"turn_id", turnState.turnID, sessionModelConfigKey, model}
	if event.Failure != nil {
		if event.Failure.Kind == store.FailureCanceled {
			level = slog.LevelInfo
		}
		attrs = append(attrs, "failure_kind", event.Failure.Kind)
		summary = firstTrimmedNonEmpty(event.Failure.Summary, summary)
	}
	if event.ProviderError != nil {
		attrs = append(attrs, "provider_code", event.ProviderError.Code)
		if event.ProviderError.RetryAt != nil {
			attrs = append(attrs, "retry_at", event.ProviderError.RetryAt.Format(time.RFC3339))
		}
	}
	if !startedAt.IsZero() {
		attrs = append(attrs, "duration_ms", m.now().Sub(startedAt).Milliseconds())
	}
	attrs = append(attrs, "error", diagnostics.RedactAndBound(summary, maxPromptFailureLogBytes))
	m.sessionLogger(turnState.session).Log(ctx, level, "session.prompt.failed", attrs...)
}

// holdProviderRoute records a refusal. A later reset wins, so a short delay never shortens a known one.
// The first refusal can name a reset that is already over. It holds nothing, but it counts, so the next
// refusal waits.
func (m *Manager) holdProviderRoute(route providerLimitRoute, retryAt time.Time) {
	now := m.now()
	limits := &m.providerLimits
	limits.mu.Lock()
	defer limits.mu.Unlock()
	if limits.closed {
		return
	}
	if limit, held := limits.routes[route]; held {
		if retryAt.After(limit.until) {
			limit.until = retryAt
		}
		return
	}
	if limits.routes == nil {
		limits.routes = make(map[providerLimitRoute]*providerLimit)
		limits.refusals = make(map[providerLimitRoute]int)
	}
	limits.refusals[route]++
	if repeated := now.Add(providerLimitRepeatWait(limits.refusals[route])); repeated.After(retryAt) {
		retryAt = repeated
	}
	if !retryAt.After(now) {
		return
	}
	limit := &providerLimit{since: now, until: retryAt, waiting: make(map[string]struct{})}
	limits.routes[route] = limit
	limit.timer = time.AfterFunc(min(retryAt.Sub(now), providerLimitCheckInterval), func() {
		m.checkProviderRoute(route)
	})
}

// providerLimitRepeatWait is zero for the first hold after a success and then doubles up to its bound.
func providerLimitRepeatWait(refusals int) time.Duration {
	if refusals <= 1 {
		return 0
	}
	delay := providerLimitRepeatDelay
	for range refusals - 2 {
		if delay >= providerLimitRepeatMaxDelay {
			break
		}
		delay *= 2
	}
	return min(delay, providerLimitRepeatMaxDelay)
}

// checkProviderRoute opens the route when its reset time is over and starts the wakes that waited for it.
func (m *Manager) checkProviderRoute(route providerLimitRoute) {
	limits := &m.providerLimits
	limits.mu.Lock()
	limit, held := limits.routes[route]
	if !held {
		limits.mu.Unlock()
		return
	}
	if remaining := limit.until.Sub(m.now()); remaining > 0 {
		limit.timer.Reset(min(remaining, providerLimitCheckInterval))
		limits.mu.Unlock()
		return
	}
	delete(limits.routes, route)
	limits.mu.Unlock()
	m.resumeProviderWakes(limit.waiting)
}

// releaseProviderRoute opens the route after a successful turn. A turn that started before the refusal
// does not prove that the provider accepts new work.
func (m *Manager) releaseProviderRoute(route providerLimitRoute, startedAt time.Time) {
	limits := &m.providerLimits
	limits.mu.Lock()
	limit, held := limits.routes[route]
	if held && startedAt.Before(limit.since) {
		limits.mu.Unlock()
		return
	}
	delete(limits.refusals, route)
	if !held {
		limits.mu.Unlock()
		return
	}
	limit.timer.Stop()
	delete(limits.routes, route)
	limits.mu.Unlock()
	m.resumeProviderWakes(limit.waiting)
}

func (m *Manager) resumeProviderWakes(waiting map[string]struct{}) {
	for sessionID := range waiting {
		m.startTrackedPromptTask(func() { m.startNextQueuedInputPrompt(sessionID) })
	}
}

func (m *Manager) closeProviderLimits() {
	limits := &m.providerLimits
	limits.mu.Lock()
	defer limits.mu.Unlock()
	limits.closed = true
	for _, limit := range limits.routes {
		limit.timer.Stop()
	}
	limits.routes, limits.refusals = nil, nil
}

func (s *Session) isInternalRole() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Lineage != nil && IsInternalSpawnRole(s.Lineage.SpawnRole)
}

// sessionProviderLimit returns the reset time while the provider refuses the session's route. A
// daemon-owned role session is never limited here, because its caller needs the refusal to continue
// with the next configured route.
func (m *Manager) sessionProviderLimit(session *Session) (time.Time, bool) {
	if session.isInternalRole() {
		return time.Time{}, false
	}
	route, allowProxy, known := nextProviderRouteForLimits(session)
	if !known {
		return time.Time{}, false
	}
	limits := &m.providerLimits
	limits.mu.Lock()
	defer limits.mu.Unlock()
	if m != nil && m.providerProxy != nil && allowProxy {
		route.proxyRoute = m.currentProviderProxyRouteID(route.provider)
	}
	limit, held := limits.routes[route]
	if !held || !limit.until.After(m.now()) {
		return time.Time{}, false
	}
	return limit.until, true
}

// awaitProviderReset registers a session whose wakes wait for the provider. It returns false when the
// route opened in the meantime, so the caller must select again.
func (m *Manager) awaitProviderReset(session *Session) bool {
	route, allowProxy, known := nextProviderRouteForLimits(session)
	if !known {
		return false
	}
	limits := &m.providerLimits
	limits.mu.Lock()
	defer limits.mu.Unlock()
	if m != nil && m.providerProxy != nil && allowProxy {
		route.proxyRoute = m.currentProviderProxyRouteID(route.provider)
	}
	limit, held := limits.routes[route]
	if !held {
		return false
	}
	limit.waiting[session.ID] = struct{}{}
	return true
}

func nextProviderRouteForLimits(session *Session) (providerLimitRoute, bool, bool) {
	route, known := session.nextProviderRoute()
	if !known {
		return providerLimitRoute{}, false, false
	}
	return route, providerAuthModeAllowsProxy(session.effectiveProviderAuthModeForRoute()), true
}

// wakeReadInterval returns the longest pause between two reads of a queued wake.
func (m *Manager) wakeReadInterval(session *Session) time.Duration {
	if _, limited := m.sessionProviderLimit(session); limited {
		return providerLimitWakeReadInterval
	}
	return syntheticPromptWaitMaxInterval
}

// recheckProviderWakes selects again for a session whose wakes waited for a provider when its runtime
// selection changes, because the new route can accept work now.
func (m *Manager) recheckProviderWakes(session *Session) {
	waited := false
	limits := &m.providerLimits
	limits.mu.Lock()
	for _, limit := range limits.routes {
		if _, waiting := limit.waiting[session.ID]; waiting {
			delete(limit.waiting, session.ID)
			waited = true
		}
	}
	limits.mu.Unlock()
	if waited {
		m.resumeProviderWakes(map[string]struct{}{session.ID: {}})
	}
}

// waitsForProviderReset reports a wake that the daemon wrote. Human input, messages from other
// sessions, commands and Goal prompts always run, so their author sees the refusal at once.
func waitsForProviderReset(entry *store.SessionInputQueueEntry) bool {
	return entry.OwnerKind == store.SessionInputOwnerSynthetic && wakeWaitsForProviderReset(entry.SyntheticPrompt)
}

func wakeWaitsForProviderReset(prompt *store.SessionInputSyntheticPrompt) bool {
	return prompt != nil && !promptDeliveryFromQueue(prompt.Delivery).isCommand()
}

// showProviderHolds marks the queued wakes that wait for the provider. A pause of the agent keeps its
// own reason.
func (m *Manager) showProviderHolds(session *Session, entries []store.SessionInputQueueEntry, inputs []PendingInput) {
	until, limited := m.sessionProviderLimit(session)
	if !limited {
		return
	}
	for index := range entries {
		if inputs[index].Held || entries[index].Status != store.SessionInputQueueStatusQueued ||
			!waitsForProviderReset(&entries[index]) {
			continue
		}
		inputs[index].Held = true
		inputs[index].HeldReason = InputHeldProviderLimit
		inputs[index].HeldUntil = new(until)
	}
}

// requeueRefusedWakes returns the wakes of a turn that the provider refused before any work. Their
// rows are already sent, so each wake gets a new row, which waits for the reset. The reset can already be
// over or the session can have another runtime now, and then the wake runs at once. The subagent service
// retries its own wakes. A proposal pick is bound to its row, and the refused turn already closed its case
// attempt, so a new row would do the work outside the case.
func (m *Manager) requeueRefusedWakes(session *Session, target string, head queuedInput) {
	if session.isInternalRole() || head.quotaWait != nil {
		return
	}
	ctx := m.fallbackLifecycleContext()
	if m.inputQueue != nil && head.turnID != "" {
		if exists, err := m.inputQueue.HasQuotaWaitForSourceTurn(ctx, target, head.turnID); err == nil && exists {
			return
		}
	}
	generation, err := m.currentInputGeneration(ctx, target)
	if err != nil {
		m.sessionLogger(session).WarnContext(ctx, "session: requeue refused wake failed", "error", err)
		return
	}
	for _, entry := range append([]queuedInput{head}, head.batch...) {
		kind := queuedSyntheticKind(entry.syntheticPrompt)
		if entry.sessionGeneration != generation || !wakeWaitsForProviderReset(entry.syntheticPrompt) ||
			kind == subagentWakeKind || kind == acp.PromptSyntheticKindAutomationAct ||
			strings.HasPrefix(entry.messageID, pickMessagePrefix) {
			continue
		}
		if err := m.requeueRefusedWake(ctx, target, entry); err != nil {
			m.sessionLogger(session).WarnContext(ctx,
				"session: requeue refused wake failed", "entry_id", entry.id, "error", err)
		}
	}
	m.startNextQueuedInputPrompt(target)
}

func (m *Manager) requeueRefusedWake(ctx context.Context, target string, entry queuedInput) error {
	if queuedSyntheticKind(entry.syntheticPrompt) == approvalResultKind {
		repo, ok := m.inputQueueStore.(interface {
			RetryRefusedApprovalWake(context.Context, string, string, string) (bool, error)
		})
		if !ok {
			return errors.New("session: approval wake store is unavailable")
		}
		changed, err := repo.RetryRefusedApprovalWake(ctx, target, entry.messageID, entry.id)
		if changed {
			m.NotifyApprovalWake()
		}
		return err
	}
	turnID, err := m.newPromptTurnID()
	if err != nil {
		return err
	}
	// The sent row keeps the message id, because it is the admission ledger of the wake.
	messageID, _, _ := strings.Cut(entry.messageID, refusedWakeRetryInfix)
	if messageID != "" {
		messageID += refusedWakeRetryInfix + turnID
	}
	_, err = m.inputQueue.EnqueueSynthetic(ctx, inputqueue.InputRequest{
		MessageID: messageID, Priority: entry.priority, SessionID: target, Text: entry.text,
		Generation: entry.sessionGeneration, Runtime: entry.runtime,
	}, turnID, entry.syntheticPrompt, entry.taskRunID)
	return err
}
