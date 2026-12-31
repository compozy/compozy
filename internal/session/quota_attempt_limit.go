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
// that could not start has the marker on its own turn ID, and the wait row of turnID names that attempt. A queued
// row at the limit gives the same fact.
func (m *Manager) quotaAttemptLimitEnded(
	ctx context.Context, sessionID, turnID string, query turnEventQuery,
) (bool, error) {
	seen := make(map[string]struct{})
	for current := strings.TrimSpace(turnID); current != ""; {
		if _, repeated := seen[current]; repeated {
			break
		}
		seen[current] = struct{}{}
		limited, err := anyTurnEvent(
			current, []string{eventspkg.TranscriptMarkerCreated}, query, isQuotaAttemptLimitMarker,
		)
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
		if quotaEntryAtAttemptLimit(&entry) {
			return true, nil
		}
		current = strings.TrimSpace(entry.TurnID)
	}
	return false, nil
}

// quotaEntryAtAttemptLimit reports whether automatic resume stopped for entry. A person who continues starts it
// again, so a dispatching entry is not at the limit.
func quotaEntryAtAttemptLimit(entry *store.SessionInputQueueEntry) bool {
	return entry.Status == store.SessionInputQueueStatusQueued && entry.QuotaWait != nil &&
		entry.QuotaWait.Attempt >= quotaGateMaxRefusals
}

// inputsKeptForPerson counts the entries that run only after a person continues the session. entries are in
// dispatch order. Selection stops at a replay that reached the attempt limit, so the entries behind it wait too.
func inputsKeptForPerson(entries []store.SessionInputQueueEntry) int {
	kept := 0
	for i := range entries {
		if !quotaEntryAtAttemptLimit(&entries[i]) {
			continue
		}
		if isQuotaReplay(&entries[i]) {
			return kept + len(entries) - i
		}
		kept++
	}
	return kept
}

// keptInputs applies inputsKeptForPerson to a session that a person did not continue. The caller reads entries
// first, because the permit of a person stays until the kept message starts.
func (m *Manager) keptInputs(sessionID string, entries []store.SessionInputQueueEntry) int {
	kept := inputsKeptForPerson(entries)
	if kept > 0 && m.quotaGateContinuedByPerson(sessionID) {
		return 0
	}
	return kept
}

// keptInputCount reads the whole queue only when the session has a wait at the attempt limit.
func (m *Manager) keptInputCount(ctx context.Context, sessionID string) (int, error) {
	if m.inputQueue == nil {
		return 0, nil
	}
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, sessionID)
	if err != nil {
		return 0, fmt.Errorf("session: read quota waits at the attempt limit: %w", err)
	}
	if inputsKeptForPerson(waits) == 0 {
		return 0, nil
	}
	entries, err := m.inputQueue.List(ctx, sessionID)
	return m.keptInputs(sessionID, entries), err
}

// quotaLimitFailedTurn reports whether turnID ended at the attempt limit without a result. A turn that completed
// with output gave its result before the stop, as settleSilentQuotaWait decides for the live turn.
func (m *Manager) quotaLimitFailedTurn(
	ctx context.Context, sessionID, turnID string, completed bool, query turnEventQuery,
) (bool, error) {
	limited, err := m.quotaAttemptLimitEnded(ctx, sessionID, turnID, query)
	if err != nil || !limited || !completed {
		return limited, err
	}
	output, err := turnHasOutput(turnID, query)
	return err == nil && !output, err
}

// turnHasOutput reports whether the agent sent output in turnID. The types are those of observeQuotaTurnEvent.
func turnHasOutput(turnID string, query turnEventQuery) (bool, error) {
	output, err := anyTurnEvent(turnID, []string{
		acp.EventTypeAgentMessage, acp.EventTypeThought, acp.EventTypePlan,
		acp.EventTypeToolCall, acp.EventTypeToolResult,
	}, query, func(*acp.AgentEvent) bool { return true })
	if err != nil {
		return false, fmt.Errorf("session: read output of turn %q: %w", turnID, err)
	}
	return output, nil
}

// anyTurnEvent reports whether an event of turnID matches. It reads the newest events first.
func anyTurnEvent(
	turnID string, types []string, query turnEventQuery, matches func(*acp.AgentEvent) bool,
) (bool, error) {
	page := store.EventQuery{TurnID: turnID, Types: types, TopLevelOnly: true, Limit: quotaAttemptLimitPageSize}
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
	failed, err := m.quotaLimitFailedTurn(ctx, sessionID, turn.ID, turn.State == extensionTurnCompleted, query)
	if failed {
		turn.State = extensionTurnFailed
	}
	return err
}

// applyReplyAttemptLimit changes a result without an answer at the attempt limit to failed.
func (m *Manager) applyReplyAttemptLimit(
	ctx context.Context, sessionID, turnID string, result TurnResult,
) (TurnResult, error) {
	completed := result.Outcome == store.ReplyOutcomeCompleted
	if result.Outcome == "" || result.Outcome == store.ReplyOutcomeFailed || (completed && result.Text != "") {
		return result, nil
	}
	failed, err := m.quotaLimitFailedTurn(ctx, sessionID, turnID, completed, m.turnEvents(ctx, sessionID))
	if failed {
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
	failed, err := r.m.quotaLimitFailedTurn(ctx, child, result.TurnID, result.Completed, r.m.turnEvents(ctx, child))
	if err != nil {
		return subagentTurnResult{}, err
	}
	if !failed {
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
