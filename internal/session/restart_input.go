package session

import (
	"context"
	"encoding/json"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const restartUncertainInput = restartContinueMessage + "\n\n" +
	"You may not have received the following message before the restart. " +
	"Do not repeat work that you already completed.\n\n"

// A local input settles the dispatch receipt before the provider can acknowledge it.
// Follow each continuation back to the recorded input, never to a copy of the notice.
func (m *Manager) restartInputContext(ctx context.Context, sessionID, turnID string) (string, error) {
	seen := make(map[string]bool)
	for turnID != "" && !seen[turnID] {
		seen[turnID] = true
		rows, err := m.Events(ctx, sessionID, store.EventQuery{
			TurnID: turnID, Forward: true, TopLevelOnly: true, Limit: 1, Archive: store.EventArchiveUnarchived,
			Types: []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry},
		})
		if err != nil || len(rows) == 0 {
			return "", err
		}
		input := rows[0]
		accepted, err := m.restartProviderAccepted(ctx, sessionID, input)
		if err != nil || accepted {
			return "", err
		}
		event, err := transcript.UnmarshalAgentEvent(input.Content)
		if err != nil {
			return "", err
		}
		if deliveryOperator(input.Type, event) {
			return restartOperatorInput(event)
		}
		if input.Type != acp.EventTypeSyntheticReentry || event.Synthetic.InputKind() != restartContinuationKind {
			return "", nil
		}
		sourceID, ok := restartMessageSource(event.MessageIDValue())
		repo := m.interruptions()
		if !ok || repo == nil {
			return "", nil
		}
		source, err := repo.SessionInterruption(ctx, sessionID, sourceID)
		if err != nil || source == nil ||
			event.Synthetic.WakeEventID != restartEventID(source.TurnID, restartInterruptedEvent) {
			return "", err
		}
		if source.QuestionID != "" && event.Text != restartContinueMessage {
			return event.Text, nil
		}
		turnID = source.TurnID
	}
	return "", nil
}

// The ACP client emits prompt_delivery after a successful RPC. The daemon can
// create done, error and tool_result during repair without a provider response.
func (m *Manager) restartProviderAccepted(ctx context.Context, id string, input store.SessionEvent) (bool, error) {
	rows, err := m.Events(ctx, id, store.EventQuery{
		TurnID: input.TurnID, AfterSequence: input.Sequence, TopLevelOnly: true, Limit: 1,
		Types: []string{acp.EventTypeAgentMessage, acp.EventTypeThought, acp.EventTypePlan,
			acp.EventTypeToolCall, acp.EventTypePromptDelivery},
	})
	return len(rows) != 0, err
}

func restartOperatorInput(event acp.AgentEvent) (string, error) {
	refs := event.Attachments()
	if len(refs) == 0 {
		return event.Text, nil
	}
	attachments, err := json.Marshal(refs)
	if err != nil {
		return "", err
	}
	return event.Text + "\n\nAttachments\n" + string(attachments), nil
}
