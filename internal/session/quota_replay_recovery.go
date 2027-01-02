package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// A silent turn can produce output after the queue saves its replay. The daemon
// can stop before the turn replaces that row or cancels its restored followers.
func (m *Manager) recoveredQuotaWaits(ctx context.Context, id string) ([]store.SessionInputQueueEntry, error) {
	if m.inputQueue == nil {
		return nil, nil
	}
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, id)
	if err != nil {
		return nil, err
	}
	changed := false
	for i := range waits {
		row := &waits[i]
		if row.Status != store.SessionInputQueueStatusQueued || !isQuotaReplay(row) {
			continue
		}
		updated, err := m.reconcileQuotaReplay(ctx, row)
		if err != nil {
			return nil, fmt.Errorf("session: recover quota replay for turn %q: %w", row.QuotaWait.SourceTurnID, err)
		}
		changed = changed || updated
	}
	if changed {
		return m.inputQueue.PendingQuotaWaits(ctx, id)
	}
	return waits, nil
}

func (m *Manager) reconcileQuotaReplay(ctx context.Context, row *store.SessionInputQueueEntry) (bool, error) {
	wait := row.QuotaWait.Clone()
	ledger, err := m.replyTurnEvents(ctx, row.SessionID, store.EventQuery{
		TurnID: wait.SourceTurnID, Forward: true, TopLevelOnly: true, Limit: 200,
	})
	if err != nil {
		return false, err
	}
	if ledger.decodeErr != nil {
		return false, ledger.decodeErr
	}
	worked, unconfirmed, err := quotaReplayProgress(ledger.events)
	if err != nil || !worked {
		return false, err
	}
	if !unconfirmed && replyTurnOutcome(ledger.events).Outcome == store.ReplyOutcomeCompleted {
		_, err := m.inputQueue.CancelQuotaWaitForSourceTurn(ctx, row.SessionID, wait.SourceTurnID)
		return true, err
	}
	wait.Mode, wait.Attempt = store.SessionInputQuotaWaitModeContinue, 1
	wait.UnconfirmedWrite = unconfirmed
	snapshot := &quotaTurnInputSnapshot{runtime: row.Runtime}
	insert, err := m.buildContinueQuotaWaitInsert(row.SessionID, row.SessionGeneration, snapshot, wait, m.now().UTC())
	if err != nil {
		return false, err
	}
	// The transaction preserves the entry ID and removes the followers of the original message.
	insert.ReplaceQueuedWait = true
	_, _, err = m.inputQueue.EnqueueQuotaWait(ctx, insert)
	return true, err
}

func quotaReplayProgress(events []store.SessionEvent) (worked, unconfirmed bool, err error) {
	pending := make(map[string]bool)
	for _, row := range events {
		worked = worked || isProviderWorkEvent(row.Type)
		if row.Type != acp.EventTypeToolCall && row.Type != acp.EventTypeToolResult {
			continue
		}
		event, err := transcript.UnmarshalAgentEvent(row.Content)
		if err != nil {
			return false, false, err
		}
		id := strings.TrimSpace(event.ToolCallID)
		if row.Type == acp.EventTypeToolResult {
			if id != "" && event.ToolStatus() != "in_progress" && event.ToolStatus() != "pending" {
				delete(pending, id)
			}
			continue
		}
		// Without proof of a read, only a matching result rules out an unfinished write.
		switch event.ToolKind() {
		case "read", "search", "think", "fetch":
		default:
			pending[id] = true
		}
	}
	return worked, len(pending) > 0, nil
}

// Automatic resume can be off while an operator still needs to resolve an unknown write.
func (m *Manager) cancelBootContinuations(
	ctx context.Context, id string, waits []store.SessionInputQueueEntry,
) ([]store.SessionInputQueueEntry, error) {
	held := false
	for i := range waits {
		if wait := waits[i].QuotaWait; wait != nil && wait.UnconfirmedWrite {
			held = true
			break
		}
	}
	if !held {
		return m.inputQueue.CancelQuotaWaits(ctx, id, store.SessionInputQuotaWaitModeContinue)
	}
	var canceled []store.SessionInputQueueEntry
	for i := range waits {
		wait := waits[i].QuotaWait
		if wait == nil || wait.Mode != store.SessionInputQuotaWaitModeContinue || wait.UnconfirmedWrite {
			continue
		}
		ok, err := m.inputQueue.CancelQuotaWaitForSourceTurn(ctx, id, wait.SourceTurnID)
		if err != nil {
			return nil, err
		}
		if ok {
			canceled = append(canceled, waits[i])
		}
	}
	return canceled, nil
}
