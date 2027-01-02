package session

import (
	"context"

	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (m *Manager) cancelOrphanedClarification(
	ctx context.Context,
	interaction store.PendingInteraction,
) (toolspkg.ClarifyAnswerResult, error) {
	if interaction.Status == store.PendingInteractionStatusPending {
		return toolspkg.ClarifyAnswerResult{}, toolspkg.ErrClarifyNotFound
	}
	commit, cancelErr := m.transitionPendingInteraction(ctx, interaction.SessionID, store.PendingInteractionTransition{
		InteractionID: interaction.InteractionID, Status: store.PendingInteractionStatusCanceled,
		ResolvedBy: resolvedByFromContext(ctx, "operator:control"), Resolver: m.interactionResolver(ctx),
		At: m.now().UTC(),
	})
	if cancelErr != nil {
		return toolspkg.ClarifyAnswerResult{}, cancelErr
	}
	if commit.Interaction != nil && commit.Interaction.Status == store.PendingInteractionStatusCanceled {
		if err := m.publishOrphanClarification(ctx, *commit.Interaction); err != nil {
			return toolspkg.ClarifyAnswerResult{}, err
		}
	}
	winner := toolspkg.ClarifyAnswer{}
	if commit.Interaction != nil {
		winner = restoredClarifyAnswer(commit.Interaction.Payload.Answer)
		winner.Canceled = commit.Interaction.Status == store.PendingInteractionStatusCanceled
	}
	return toolspkg.ClarifyAnswerResult{
		ClarifyAnswer:  winner,
		ResolvedAnswer: winner.Resolution(storedClarifyQuestion(interaction)),
		Outcome:        commit.Outcome,
		InteractionID:  interaction.InteractionID,
		RequestID:      interaction.ProviderRequestID,
	}, nil
}

func (m *Manager) publishOrphanClarification(ctx context.Context, interaction store.PendingInteraction) error {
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
		Multiple:           question.Multiple,
	}
	if interaction.ExpiresAt != nil {
		request.Deadline = *interaction.ExpiresAt
	}
	at := interaction.CreatedAt
	if interaction.ResolvedAt != nil {
		at = *interaction.ResolvedAt
	}
	status := toolspkg.ClarifyStatus(interaction.Status)
	var answer *toolspkg.ClarifyAnswer
	switch status {
	case toolspkg.ClarifyStatusResolved:
		answer = new(restoredClarifyAnswer(interaction.Payload.Answer))
	case toolspkg.ClarifyStatusTimedOut:
		answer = &toolspkg.ClarifyAnswer{Fallback: true}
	}
	return m.appendClarifyTranscriptEvent(ctx, toolspkg.ClarifyEvent{
		Status: status, Answer: answer,
		Request:    request,
		ResolvedBy: interaction.ResolvedBy,
		Resolver:   interaction.Payload.Resolver,
		At:         at,
	})
}
