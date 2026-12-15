package session

import (
	"context"

	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (m *Manager) publishOrphanClarifyCancellation(ctx context.Context, interaction store.PendingInteraction) error {
	meta, err := m.readMetaWithContext(ctx, interaction.SessionID)
	if err != nil {
		return err
	}
	question := storedClarifyQuestion(interaction)
	request := toolspkg.ClarifyPending{
		RequestID:          interaction.ProviderRequestID,
		SessionID:          interaction.SessionID,
		WorkspaceID:        meta.WorkspaceID,
		AgentName:          meta.AgentName,
		AskedAt:            interaction.CreatedAt,
		Question:           question.Question,
		Mode:               question.Mode,
		Questions:          question.Questions,
		Choices:            question.Choices,
		Description:        question.Description,
		Recommended:        question.Recommended,
		ChoiceDescriptions: question.ChoiceDescriptions,
		ChoicesOnly:        question.ChoicesOnly,
	}
	if interaction.ExpiresAt != nil {
		request.Deadline = *interaction.ExpiresAt
	}
	at := interaction.CreatedAt
	if interaction.ResolvedAt != nil {
		at = *interaction.ResolvedAt
	}
	active, _ := m.Get(interaction.SessionID)
	return m.appendClarifyTranscriptEvent(ctx, active, toolspkg.ClarifyEvent{
		Status:     toolspkg.ClarifyStatusCanceled,
		Request:    request,
		ResolvedBy: interaction.ResolvedBy,
		At:         at,
	})
}
