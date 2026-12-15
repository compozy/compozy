package session

import (
	"context"
	"encoding/json"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

func (m *Manager) publishOrphanClarifyCancellation(ctx context.Context, interaction store.PendingInteraction) error {
	meta, err := m.readMetaWithContext(ctx, interaction.SessionID)
	if err != nil {
		return err
	}
	request := toolspkg.ClarifyPending{
		RequestID: interaction.ProviderRequestID, SessionID: interaction.SessionID,
		WorkspaceID: meta.WorkspaceID, AgentName: meta.AgentName,
		Question: interaction.Title, Mode: interaction.Payload.Mode, Questions: storedClarifyQuestion(interaction).Questions,
		Choices: interaction.Payload.Choices, AskedAt: interaction.CreatedAt,
		Description: interaction.Payload.Description, Recommended: interaction.Payload.Recommended, ChoiceDescriptions: interaction.Payload.ChoiceDescriptions, ChoicesOnly: interaction.Payload.ChoicesOnly,
	}
	at := interaction.CreatedAt
	if interaction.ResolvedAt != nil {
		at = *interaction.ResolvedAt
	}
	event := toolspkg.ClarifyEvent{Status: toolspkg.ClarifyStatusCanceled, Request: request, ResolvedBy: interaction.ResolvedBy, At: at}
	raw, err := json.Marshal(clarifyEventWirePayload(event))
	if err != nil {
		return err
	}
	turnID := "clarify:" + request.RequestID
	content, err := transcript.MarshalAgentEvent(acp.AgentEvent{Type: EventTypeClarify, SessionID: interaction.SessionID, TurnID: turnID, Timestamp: at, Raw: raw}.WithRequestID(request.RequestID).WithResolvedBy(interaction.ResolvedBy))
	if err != nil {
		return err
	}
	persisted, inserted, err := m.appendDurableSessionEvent(ctx, interaction.SessionID, store.SessionEvent{ID: request.RequestID + "-canceled", SessionID: interaction.SessionID, TurnID: turnID, Type: EventTypeClarify, AgentName: meta.AgentName, Content: content, Timestamp: at})
	if err != nil {
		return err
	}
	if active, ok := m.Get(interaction.SessionID); ok && inserted {
		m.publishSessionEvent(ctx, active, persisted)
	}
	return nil
}
