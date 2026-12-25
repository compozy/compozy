package session

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// caseActivityTimeout bounds the observation that runs while the session holds its persist lock.
const caseActivityTimeout = 2 * time.Second

type CaseTrackingNotifier interface {
	CaseTurnOpen(context.Context, string, string) bool
	OnCaseTurnEnded(context.Context, string, string, string, string, time.Time)
	OnCaseActivity(context.Context, string, *store.SessionLivenessMeta, time.Time)
	OnCaseHandoffRefused(context.Context, store.CaseRefusal)
}

func (m *Manager) recordCaseTurnCompletion(ctx context.Context, sessionID, turnID string) {
	if turnID == "" {
		return
	}
	writer, ok := m.notifier.(CaseTrackingNotifier)
	if !ok || !writer.CaseTurnOpen(ctx, sessionID, turnID) {
		return
	}
	result, err := m.TurnResult(ctx, sessionID, turnID)
	if err != nil {
		m.logger.WarnContext(ctx, "case turn result unavailable", "session_id", sessionID, "error", err)
		return
	}
	if result.Outcome == "" {
		return
	}
	writer.OnCaseTurnEnded(ctx, sessionID, turnID, result.Outcome, result.Error, m.now())
}

func (s *subagentService) recordCaseRefusal(ctx context.Context, req SubagentRequest, id string, cause error) {
	writer, ok := s.runtime.(interface {
		OnCaseHandoffRefused(context.Context, store.CaseRefusal)
	})
	if !ok {
		return
	}
	writer.OnCaseHandoffRefused(
		context.WithoutCancel(ctx),
		store.CaseRefusal{
			ID:        id,
			SessionID: req.Caller.SessionID,
			TurnID:    req.Caller.TurnID,
			AgentName: req.Target.Agent,
			Role:      req.Role,
			Title:     req.Title,
			Error:     cause.Error(),
		},
	)
}

func (m *Manager) recordCaseActivity(session *Session) {
	writer, ok := m.notifier.(CaseTrackingNotifier)
	if !ok {
		return
	}
	info := session.summaryInfo()
	ctx, cancel := context.WithTimeout(context.Background(), caseActivityTimeout)
	defer cancel()
	writer.OnCaseActivity(ctx, info.ID, info.Liveness, m.now())
}

func (r managerSubagentRuntime) OnCaseHandoffRefused(ctx context.Context, refusal store.CaseRefusal) {
	if notifier, ok := r.m.notifier.(CaseTrackingNotifier); ok {
		notifier.OnCaseHandoffRefused(ctx, refusal)
	}
}
