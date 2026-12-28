package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) durableSessionInfoForLifecycleTransition(
	ctx context.Context,
	sessionID string,
) (*Info, error) {
	if m == nil || m.sessionCatalog == nil {
		return nil, fmt.Errorf("session: read lifecycle attention snapshot: %w", ErrSessionNotFound)
	}
	rows, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true},
		ID:        strings.TrimSpace(sessionID),
		Archive:   store.SessionArchiveInclude,
		Limit:     1,
	})
	if err != nil {
		return nil, fmt.Errorf("session: read lifecycle attention snapshot: %w", err)
	}
	for index := range rows {
		if strings.TrimSpace(rows[index].ID) == strings.TrimSpace(sessionID) {
			return InfoFromCatalog(&rows[index]), nil
		}
	}
	return nil, fmt.Errorf("%w: lifecycle attention snapshot not found for %q", ErrSessionNotFound, sessionID)
}

func (m *Manager) publishLifecycleAttentionTransition(
	ctx context.Context,
	before *Info,
	after *Info,
) {
	m.publishLifecycleAttentionTransitionWake(ctx, before, after, settledTurn{})
}

// publishLifecycleAttentionTransitionWake publishes the canonical attention edge
// and dispatches the spawn wake that matches how turn ended. A canceled child turn
// still emits its catalog event, wait-badge edge, and attention hooks, but does not
// wake its creator. A failed turn wakes the creator with a "failed" reason.
func (m *Manager) publishLifecycleAttentionTransitionWake(
	ctx context.Context,
	before *Info,
	after *Info,
	turn settledTurn,
) {
	if after == nil {
		return
	}
	m.recordCaseTurnCompletion(ctx, after.ID, turn.id)
	// Native-work settlement may write parent attention; finish it before taking the publication lock.
	m.publishSubagentLifecycleEdge(ctx, before, after)
	// Lock contention cannot discard a committed edge; manager shutdown cancels the wait.
	lockCtx := m.attentionReconciliation.ctx
	if lockCtx == nil {
		lockCtx = context.WithoutCancel(ctx)
	}
	unlock, err := m.lockAttentionCommit(lockCtx, after.ID)
	if err != nil {
		m.logger.WarnContext(ctx, "session: lock lifecycle attention publication failed",
			"session_id", after.ID, "error", err)
		return
	}
	var beforeCopy Info
	if before != nil {
		beforeCopy = *before
	}
	afterCopy := *after
	m.attentionCommitMu.Lock()
	previous, published := m.attentionPublished[after.ID]
	m.attentionCommitMu.Unlock()
	if published {
		applyAttentionToInfo(&beforeCopy, previous)
	}
	if active, ok := m.Get(after.ID); ok {
		applyAttentionToInfo(&afterCopy, attentionProjectionFromInfo(active.Info()))
	}
	wake := m.publishLifecycleAttentionTransitionWakeLocked(ctx, &beforeCopy, &afterCopy, turn)
	unlock()
	if wake != nil {
		wake()
	}
}

// workSignalCounts keeps a log line short: a supervisor can hold one signal for each of its children.
func workSignalCounts(state *SupervisionState) map[WorkSignalKind]int {
	counts := make(map[WorkSignalKind]int)
	if state == nil {
		return counts
	}
	for index := range state.WorkSignals {
		counts[state.WorkSignals[index].Kind]++
	}
	return counts
}

// publishLifecycleAttentionTransitionWakeLocked leaves creator delivery outside the session lock.
func (m *Manager) publishLifecycleAttentionTransitionWakeLocked(
	ctx context.Context, before, after *Info, turn settledTurn,
) func() {
	m.rememberPublishedAttention(after)
	m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, after))
	from, to := BadgeForInfo(before), BadgeForInfo(after)
	if from == to {
		if provenanceWakeCandidate(after) && after.State == StateStopped && before.State != StateStopped {
			return func() { m.retryChildSettleWake(ctx, after) }
		}
		if turn.id == "" || turn.canceled() || turn.stopping || !settledTurnBadge(after, to) {
			return nil
		}
		if turn.failed() {
			return func() { m.dispatchSettledTurnWake(ctx, after, to, turn) }
		}
		return func() { m.retryChildSettleWakeForTurn(ctx, after, turn.id) }
	}
	if from == BadgeWaiting || to == BadgeWaiting {
		m.logger.InfoContext(ctx, "waiting_transition", "component", "session", "session_id", after.ID,
			"from", from, "to", to, "signals", workSignalCounts(after.Supervision))
	}
	at := m.now().UTC()
	if after.AttentionChangedAt != nil {
		at = after.AttentionChangedAt.UTC()
	}
	event := AttentionEvent{
		SessionID:   strings.TrimSpace(after.ID),
		ProfileID:   strings.TrimSpace(after.ProfileID),
		WorkspaceID: strings.TrimSpace(after.WorkspaceID),
		From:        from,
		To:          to,
		Class:       ClassForBadge(to),
		At:          at,
	}
	m.publishWaitBadgeEdge(after, to)
	if m.shouldPublishOperatorAttentionEvent(ctx, after) {
		m.publishSessionCatalogEvent(sessionAttentionCatalogEvent(event))
	}
	m.dispatchSessionAttentionChanged(ctx, after, event)
	if (turn.canceled() || turn.stopping) && settledTurnBadge(after, to) {
		return nil
	}
	return func() { m.dispatchSettledTurnWake(ctx, after, to, turn) }
}
