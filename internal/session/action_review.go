package session

import (
	"context"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
)

// ReviewRoute preserves the bound provider and account for an independent review.
func (s *Session) ReviewRoute() config.ResolvedAgent {
	return s.providerRoutingSnapshot()
}

// PublishReviewActivity reports progress only on the turn that requested the review.
func (m *Manager) PublishReviewActivity(ctx context.Context, sessionID, turnID string, reviewing bool) error {
	active, ok := m.Get(sessionID)
	if !ok || turnID == "" || active.CurrentTurnID() != turnID {
		return nil
	}
	kind := "review_complete"
	if reviewing {
		kind = "reviewing"
	}
	now := m.now().UTC()
	event := m.normalizeEvent(active, turnID, acp.AgentEvent{
		Type:      acp.EventTypeRuntimeProgress,
		Timestamp: now,
		Runtime: &acp.RuntimeActivity{
			TurnID:           turnID,
			TurnSource:       string(active.CurrentTurnSource()),
			LastActivityAt:   &now,
			LastActivityKind: kind,
		},
	})
	if err := m.recordEvent(ctx, active, event); err != nil {
		return err
	}
	m.notifyAgentEvent(ctx, active, event)
	return nil
}
