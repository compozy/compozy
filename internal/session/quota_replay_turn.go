package session

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// refusedInputTurn is the turn that answers an input after the provider refused earlier turns of it.
type refusedInputTurn struct {
	// turnID is the last turn that sent the input to the provider.
	turnID string
	// waiting reports that a queue row sends the input again without a person.
	waiting bool
	// pendingTurnID is the turn that the waiting row reserved. A queued follower has none.
	pendingTurnID string
}

// answers reports whether turnID sent the input or is about to send it.
func (r refusedInputTurn) answers(turnID string) bool {
	return turnID != "" && (r.turnID == turnID || (r.waiting && r.pendingTurnID == turnID))
}

// replayedTurn returns the last turn that sent the input of turnID to the provider.
// A quota replay sends the input of a refused turn in a new turn and records no second input event.
// The wait row is thus the only durable link: its message ID names the refused turn, and its turn ID
// names the replay. Without a sent replay, the result is turnID.
func (m *Manager) replayedTurn(ctx context.Context, sessionID, turnID string) (string, error) {
	// A continuation records its own input event, so it does not extend the chain.
	replay, err := m.followRefusedTurn(ctx, sessionID, turnID, false,
		func(ctx context.Context, current string) (store.SessionInputQueueEntry, bool, error) {
			return m.inputQueue.QuotaWaitForSourceTurn(ctx, sessionID, current)
		})
	if err != nil {
		return "", err
	}
	return replay.turnID, nil
}

// messageAnswerTurn follows one message from the turn that consumed it to the turn that answers it now.
// A refused batch returns each follower to the queue in its own row, which inputs holds. The wait row
// carries every other message of the refused turn. A continuation finishes the work of that turn.
func (m *Manager) messageAnswerTurn(
	ctx context.Context, sessionID, turnID, messageID string, inputs []store.SessionInputQueueEntry,
) (refusedInputTurn, error) {
	return m.followRefusedTurn(ctx, sessionID, turnID, true,
		func(ctx context.Context, current string) (store.SessionInputQueueEntry, bool, error) {
			if messageID != "" {
				for i := range inputs {
					if inputs[i].RestoredTurnID == current && inputs[i].OriginalMessageID() == messageID {
						return inputs[i], true, nil
					}
				}
			}
			return m.inputQueue.QuotaWaitForSourceTurn(ctx, sessionID, current)
		})
}

// followRefusedTurn walks from a refused turn to the last turn that sent its input. next returns the row
// that carries the input again after current.
func (m *Manager) followRefusedTurn(
	ctx context.Context, sessionID, turnID string, continued bool,
	next func(ctx context.Context, current string) (store.SessionInputQueueEntry, bool, error),
) (refusedInputTurn, error) {
	result := refusedInputTurn{turnID: strings.TrimSpace(turnID)}
	if m == nil || m.inputQueue == nil {
		return result, nil
	}
	seen := make(map[string]struct{})
	for current := result.turnID; current != ""; {
		if _, repeated := seen[current]; repeated {
			break
		}
		seen[current] = struct{}{}
		entry, found, err := next(ctx, current)
		if err != nil {
			return refusedInputTurn{}, fmt.Errorf("session: read quota replay of turn %q: %w", current, err)
		}
		if !found || (!continued && !isQuotaReplay(&entry)) {
			break
		}
		current = strings.TrimSpace(entry.TurnID)
		pending := entry.Status == store.SessionInputQueueStatusQueued ||
			entry.Status == store.SessionInputQueueStatusDispatching ||
			(entry.Status == store.SessionInputQueueStatusSent &&
				entry.SteerDelivery == store.SteerDeliveryPendingInjection)
		switch {
		case pending:
			// A queued row did not run, and a claimed row does not prove that its turn ran.
			result.waiting, err = m.refusedInputContinues(ctx, sessionID)
			if result.waiting {
				result.pendingTurnID = current
			}
			return result, err
		case entry.Status == store.SessionInputQueueStatusSent:
			if current != "" {
				result.turnID = current
			}
		case entry.Status != store.SessionInputQueueStatusCanceled:
			// A failed row does not prove that its turn ran. A failed dispatch cancels its row instead, and
			// puts a new row behind the turn ID that did not start.
			return result, nil
		}
	}
	return result, nil
}

func isQuotaReplay(entry *store.SessionInputQueueEntry) bool {
	return entry.QuotaWait != nil && entry.QuotaWait.Mode == store.SessionInputQuotaWaitModeReplay
}

// refusedInputContinues reports whether CompozyOS sends the refused input of a session again by itself.
// A queued follower has no wait row after the replay of its batch ran, and it continues.
func (m *Manager) refusedInputContinues(ctx context.Context, sessionID string) (bool, error) {
	pending, continues, err := m.inspectQuotaWaits(ctx, sessionID)
	return err == nil && (!pending || continues), err
}

// quotaWaitContinues reports whether the session has a quota wait that ends without a person.
func (m *Manager) quotaWaitContinues(ctx context.Context, sessionID string) (bool, error) {
	pending, continues, err := m.inspectQuotaWaits(ctx, sessionID)
	return pending && continues, err
}

// inspectQuotaWaits reports whether the session has a pending wait row, and whether each row continues without
// a person. After the attempt limit, or with automatic resume off, the row stays until a person continues it.
func (m *Manager) inspectQuotaWaits(ctx context.Context, sessionID string) (pending, continues bool, err error) {
	targetID := strings.TrimSpace(sessionID)
	if m == nil || m.inputQueue == nil || targetID == "" {
		return false, false, nil
	}
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, targetID)
	if err != nil {
		return false, false, fmt.Errorf("session: read quota waits: %w", err)
	}
	continues = true
	for i := range waits {
		if waits[i].QuotaWait == nil {
			continue
		}
		pending = true
		state, _ := m.quotaWaitStateFor(targetID, waits[i].QuotaWait)
		continues = continues && (state == QuotaWaitStateWaiting || state == QuotaWaitStateContinuing)
	}
	return pending, continues, nil
}

// refusedInput names an input that a refused turn recorded and a later turn carries.
type refusedInput struct {
	turnID string
	// messageID selects one follower of a refused batch. The wait row has none.
	messageID string
	continued bool
}

// refusedInputsOf returns the inputs of turnID that earlier refused turns recorded.
func (m *Manager) refusedInputsOf(ctx context.Context, sessionID, turnID string) ([]refusedInput, error) {
	if m.inputQueue == nil || strings.TrimSpace(turnID) == "" {
		return nil, nil
	}
	rows, err := m.inputQueue.InputsOfTurn(ctx, sessionID, turnID)
	if err != nil {
		return nil, fmt.Errorf("session: read refused inputs of turn %q: %w", turnID, err)
	}
	var refused []refusedInput
	for i := range rows {
		row := &rows[i]
		if row.QuotaWait != nil {
			refused = append(refused, refusedInput{
				turnID: row.QuotaWait.SourceTurnID, continued: !isQuotaReplay(row),
			})
		} else if row.RestoredTurnID != "" {
			refused = append(refused, refusedInput{turnID: row.RestoredTurnID, messageID: row.OriginalMessageID()})
		}
	}
	return refused, nil
}

// latestReplayTurn returns the latest turn that sent an input of inputTurnID. laterTurnID is the newest
// turn that the caller knows. The wait row of a refused batch carries only its first message, so the turn
// of a follower is found from that later turn.
func (m *Manager) latestReplayTurn(
	ctx context.Context, sessionID, inputTurnID, laterTurnID string,
) (string, error) {
	if laterTurnID != "" && laterTurnID != inputTurnID {
		replays, err := m.turnReplays(ctx, sessionID, laterTurnID, inputTurnID)
		if err != nil {
			return "", err
		}
		if replays {
			return laterTurnID, nil
		}
	}
	return m.replayedTurn(ctx, sessionID, inputTurnID)
}

// turnReplays reports whether turnID sent an input again that refusedTurnID recorded. later holds the turns
// already visited, so a damaged chain ends.
func (m *Manager) turnReplays(
	ctx context.Context, sessionID, turnID, refusedTurnID string, later ...string,
) (bool, error) {
	if slices.Contains(later, turnID) {
		return false, nil
	}
	refused, err := m.refusedInputsOf(ctx, sessionID, turnID)
	if err != nil {
		return false, err
	}
	for _, input := range refused {
		if input.continued {
			continue
		}
		if input.turnID == refusedTurnID {
			return true, nil
		}
		replays, err := m.turnReplays(ctx, sessionID, input.turnID, refusedTurnID, append(later, turnID)...)
		if err != nil || replays {
			return replays, err
		}
	}
	return false, nil
}

// TurnEvents reads the events of query.TurnID. The first forward page starts with the inputs that earlier
// refused turns recorded, because a quota replay, a restored follower and a continuation do not record
// them again. Those events keep the ID of the turn that recorded them, and they can exceed query.Limit.
func (m *Manager) TurnEvents(
	ctx context.Context, sessionID string, query store.EventQuery,
) ([]store.SessionEvent, error) {
	events, err := m.Events(ctx, sessionID, query)
	if err != nil || query.TurnID == "" || !query.Forward || query.AfterSequence != 0 {
		return events, err
	}
	inputs, err := m.refusedInputEvents(ctx, sessionID, query.TurnID)
	if err != nil {
		return nil, err
	}
	inputs = slices.DeleteFunc(inputs, func(event store.SessionEvent) bool {
		return len(query.Types) > 0 && !slices.Contains(query.Types, event.Type)
	})
	return append(inputs, events...), nil
}

// refusedInputEvents returns the input events of turnID that earlier refused turns recorded.
func (m *Manager) refusedInputEvents(
	ctx context.Context, sessionID, turnID string, later ...string,
) ([]store.SessionEvent, error) {
	if slices.Contains(later, turnID) {
		return nil, nil
	}
	refused, err := m.refusedInputsOf(ctx, sessionID, turnID)
	if err != nil {
		return nil, err
	}
	var inputs []store.SessionEvent
	for _, input := range refused {
		recorded, err := m.refusedInputEvents(ctx, sessionID, input.turnID, append(later, turnID)...)
		if err != nil {
			return nil, err
		}
		own, err := m.Events(ctx, sessionID, store.EventQuery{
			TurnID: input.turnID, TopLevelOnly: true, Forward: true, Limit: 200,
			Types: []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry},
		})
		if err != nil {
			return nil, fmt.Errorf("session: read input of refused turn %q: %w", input.turnID, err)
		}
		recorded = append(recorded, own...)
		switch {
		case input.messageID != "":
			recorded = slices.DeleteFunc(recorded, func(event store.SessionEvent) bool {
				decoded, err := transcript.UnmarshalAgentEvent(event.Content)
				return err != nil || decoded.MessageIDValue() != input.messageID
			})
		case !input.continued && len(recorded) > 1:
			// The replay sends the first message only. Each follower of the refused batch has its own row.
			recorded = recorded[:1]
		}
		inputs = append(inputs, recorded...)
	}
	return inputs, nil
}
