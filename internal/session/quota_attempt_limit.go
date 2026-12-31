package session

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// quotaAttemptLimitError is the error of a turn that ended without an answer at the attempt limit.
const quotaAttemptLimitError = "automatic resume stopped at the attempt limit because the provider account had no quota"

const quotaAttemptLimitPageSize = 100

type turnEventQuery func(store.EventQuery) ([]store.SessionEvent, error)

// quotaAttemptLimitEnded reports whether automatic resume stopped at the attempt limit after turnID. CompozyOS
// stops a silent turn without an error event, so the stored marker is the only evidence of that end. An attempt
// that could not start has the marker on its own turn ID, and the wait row of turnID names that attempt.
func (m *Manager) quotaAttemptLimitEnded(
	ctx context.Context, sessionID, turnID string, query turnEventQuery,
) (bool, error) {
	seen := make(map[string]struct{})
	for current := strings.TrimSpace(turnID); current != ""; {
		if _, repeated := seen[current]; repeated {
			break
		}
		seen[current] = struct{}{}
		limited, err := anyTurnEvent(current, eventspkg.TranscriptMarkerCreated, query, isQuotaAttemptLimitMarker)
		if err != nil {
			return false, fmt.Errorf("session: read quota attempt limit of turn %q: %w", current, err)
		}
		if limited || m.inputQueue == nil {
			return limited, nil
		}
		entry, found, err := m.inputQueue.QuotaWaitForSourceTurn(ctx, sessionID, current)
		if err != nil {
			return false, fmt.Errorf("session: read quota attempt after turn %q: %w", current, err)
		}
		if !found || entry.Status == store.SessionInputQueueStatusSent {
			break
		}
		current = strings.TrimSpace(entry.TurnID)
	}
	return false, nil
}

// anyTurnEvent reports whether an event of turnID matches. It reads the newest events first.
func anyTurnEvent(
	turnID, eventType string, query turnEventQuery, matches func(*acp.AgentEvent) bool,
) (bool, error) {
	page := store.EventQuery{TurnID: turnID, Type: eventType, TopLevelOnly: true, Limit: quotaAttemptLimitPageSize}
	for {
		rows, err := query(page)
		if err != nil {
			return false, err
		}
		for i := range rows {
			event, err := transcript.UnmarshalAgentEvent(rows[i].Content)
			if err != nil {
				return false, err
			}
			if matches(&event) {
				return true, nil
			}
		}
		if len(rows) < page.Limit {
			return false, nil
		}
		page.BeforeSequence = rows[0].Sequence
	}
}

func isQuotaAttemptLimitMarker(event *acp.AgentEvent) bool {
	if event.Title != transcript.MarkerProviderQuotaWait {
		return false
	}
	marker, ok := transcript.ParseMarker(event.Raw)
	return ok && marker.Evidence[quotaEvidenceReasonKey] == quotaWaitEndedReasonAttemptLimit
}

// applyExtensionAttemptLimit changes a turn that ended without an answer at the attempt limit to failed.
func (m *Manager) applyExtensionAttemptLimit(
	ctx context.Context, sessionID string, turn *ExtensionSessionTurn, query turnEventQuery,
) error {
	if turn.State == extensionTurnFailed {
		return nil
	}
	limited, err := m.quotaAttemptLimitEnded(ctx, sessionID, turn.ID, query)
	if err != nil || !limited {
		return err
	}
	if turn.State == extensionTurnCompleted {
		answered, err := anyTurnEvent(turn.ID, acp.EventTypeAgentMessage, query, func(event *acp.AgentEvent) bool {
			return strings.TrimSpace(event.Text) != ""
		})
		if err != nil {
			return fmt.Errorf("session: read answer of turn %q: %w", turn.ID, err)
		}
		if answered {
			return nil
		}
	}
	turn.State = extensionTurnFailed
	return nil
}

// applyReplyAttemptLimit changes a result without an answer at the attempt limit to failed.
func (m *Manager) applyReplyAttemptLimit(
	ctx context.Context, sessionID, turnID string, result TurnResult,
) (TurnResult, error) {
	answered := result.Outcome == store.ReplyOutcomeCompleted && result.Text != ""
	if result.Outcome == "" || result.Outcome == store.ReplyOutcomeFailed || answered {
		return result, nil
	}
	limited, err := m.quotaAttemptLimitEnded(ctx, sessionID, turnID, m.turnEvents(ctx, sessionID))
	if limited {
		result.Outcome, result.Error = store.ReplyOutcomeFailed, quotaAttemptLimitError
	}
	return result, err
}

// withAttemptLimit gives the result of a child the error of a turn that ended without an answer at the attempt
// limit. The last attempts of such a turn send no output, so its partial text comes from an earlier attempt.
func (r managerSubagentRuntime) withAttemptLimit(
	ctx context.Context, child string, result subagentTurnResult,
) (subagentTurnResult, error) {
	if result.TurnID == "" || result.Error != "" || (result.Completed && result.Text != "") {
		return result, nil
	}
	limited, err := r.m.quotaAttemptLimitEnded(ctx, child, result.TurnID, r.m.turnEvents(ctx, child))
	if err != nil {
		return subagentTurnResult{}, err
	}
	if !limited {
		return result, nil
	}
	result.AttemptLimit, result.Error = true, quotaAttemptLimitError
	if result.Text == "" {
		if result.Text, err = r.m.textBeforeQuotaWait(ctx, child, result.TurnID); err != nil {
			return subagentTurnResult{}, err
		}
	}
	return result, nil
}

func (m *Manager) turnEvents(ctx context.Context, sessionID string) turnEventQuery {
	return func(query store.EventQuery) ([]store.SessionEvent, error) {
		return m.Events(ctx, sessionID, query)
	}
}

// textBeforeQuotaWait returns the last text that the earlier attempts of turnID sent before their quota waits.
func (m *Manager) textBeforeQuotaWait(ctx context.Context, sessionID, turnID string) (string, error) {
	visited := []string{turnID}
	for current := turnID; ; visited = append(visited, current) {
		refused, err := m.refusedInputsOf(ctx, sessionID, current)
		if err != nil {
			return "", err
		}
		// A restored follower names a turn that answered another message.
		source := slices.IndexFunc(refused, func(input refusedInput) bool { return input.messageID == "" })
		if source < 0 || refused[source].turnID == "" || slices.Contains(visited, refused[source].turnID) {
			return "", nil
		}
		current = refused[source].turnID
		result, err := m.TurnResult(ctx, sessionID, current)
		if err != nil {
			return "", fmt.Errorf("session: read text of turn %q before its quota wait: %w", current, err)
		}
		if result.Text != "" {
			return result.Text, nil
		}
	}
}
