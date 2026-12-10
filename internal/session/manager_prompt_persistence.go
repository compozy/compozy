package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) promptPersistenceFailure(
	session *Session,
	turnID string,
	err error,
) (*store.SessionFailure, string) {
	kind := store.FailureTransport
	if store.IsStorageUnavailable(err) {
		kind = store.FailurePrompt
		err = fmt.Errorf("session storage failed: %w", err)
	}
	failure := sessionFailureFromError(
		fmt.Errorf("prompt event persistence failed: %w", err),
		kind,
	)
	summary := failureSummary(failure, "prompt event persistence failed")
	m.sessionLogger(session).Error(
		"session: prompt event persistence failed",
		"turn_id", turnID,
		"error", summary,
	)
	return failure, summary
}

func (m *Manager) recordPromptTokenUsageProjection(
	ctx context.Context,
	session *Session,
	recorder EventRecorder,
	event acp.AgentEvent,
) {
	if event.Usage == nil || strings.TrimSpace(event.Usage.TurnID) == "" {
		return
	}
	// The canonical AgentEvent, including usage, is already committed. This
	// rebuildable projection is attempted once and must never replay the event.
	usage := store.TokenUsage{
		TurnID:             event.Usage.TurnID,
		InputTokens:        event.Usage.InputTokens,
		OutputTokens:       event.Usage.OutputTokens,
		TotalTokens:        event.Usage.TotalTokens,
		ThoughtTokens:      event.Usage.ThoughtTokens,
		CacheReadTokens:    event.Usage.CacheReadTokens,
		CacheWriteTokens:   event.Usage.CacheWriteTokens,
		ContextUsed:        event.Usage.ContextUsed,
		ContextSize:        event.Usage.ContextSize,
		CostAmount:         event.Usage.CostAmount,
		ReportedCostAmount: event.Usage.ReportedCostAmount,
		CostCurrency:       event.Usage.CostCurrency,
		Timestamp:          event.Usage.Timestamp,
	}
	if err := recorder.RecordTokenUsage(ctx, usage); err != nil {
		failure := sessionFailureFromError(err, store.FailureTransport)
		m.sessionLogger(session).Warn(
			"session: record rebuildable prompt token usage projection failed",
			"turn_id", usage.TurnID,
			"error", failureSummary(failure, "token usage projection failed"),
		)
	}
}
