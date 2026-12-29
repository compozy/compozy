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
	usage := projectTokenUsage(event.Usage.TurnID, event.Usage, event.IsTokenUsageSnapshot())
	if err := recorder.RecordTokenUsage(ctx, usage); err != nil {
		failure := sessionFailureFromError(err, store.FailureTransport)
		m.sessionLogger(session).Warn(
			"session: record rebuildable prompt token usage projection failed",
			"turn_id", usage.TurnID,
			"error", failureSummary(failure, "token usage projection failed"),
		)
	}
}

// Use the same count semantics for the saved projection and the context history.
func projectTokenUsage(turnID string, usage *acp.TokenUsage, replaceTokenCounts bool) store.TokenUsage {
	return store.TokenUsage{
		ReplaceTokenCounts: replaceTokenCounts,
		TurnID:             turnID,
		InputTokens:        usage.InputTokens,
		OutputTokens:       usage.OutputTokens,
		TotalTokens:        usage.TotalTokens,
		ThoughtTokens:      usage.ThoughtTokens,
		CacheReadTokens:    usage.CacheReadTokens,
		CacheWriteTokens:   usage.CacheWriteTokens,
		ContextUsed:        usage.ContextUsed,
		ContextSize:        usage.ContextSize,
		CostAmount:         usage.CostAmount,
		ReportedCostAmount: usage.ReportedCostAmount,
		CostCurrency:       usage.CostCurrency,
		Timestamp:          usage.Timestamp,
	}
}
