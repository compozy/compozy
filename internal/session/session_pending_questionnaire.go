package session

import (
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func clarifyStoredPayload(request toolspkg.ClarifyPending) store.PendingInteractionPayload {
	payload := store.PendingInteractionPayload{
		Mode: request.Mode, Description: request.Description, Recommended: request.Recommended,
		Choices: request.Choices, ChoiceDescriptions: request.ChoiceDescriptions, ChoicesOnly: request.ChoicesOnly,
		Multiple: request.Multiple,
	}
	for _, item := range request.Questions {
		payload.Questions = append(payload.Questions, store.PendingClarifyItem{
			Question: item.Question, Description: item.Description, Choices: item.Choices,
			ChoicesOnly: item.ChoicesOnly, Recommended: item.Recommended, ChoiceDescriptions: item.ChoiceDescriptions,
			Multiple: item.Multiple, TruncatedChoices: item.TruncatedChoices,
		})
	}
	return payload
}

func storedClarifyQuestion(interaction store.PendingInteraction) toolspkg.ClarifyQuestion {
	payload := interaction.Payload
	question := toolspkg.ClarifyQuestion{
		Question: interaction.Title, Mode: payload.Mode, Description: payload.Description,
		Choices: payload.Choices, ChoicesOnly: payload.ChoicesOnly, Recommended: payload.Recommended,
		ChoiceDescriptions: payload.ChoiceDescriptions, Multiple: payload.Multiple,
	}
	for _, item := range payload.Questions {
		question.Questions = append(question.Questions, toolspkg.ClarifyItem{
			Question: item.Question, Description: item.Description, Choices: item.Choices,
			ChoicesOnly: item.ChoicesOnly, Recommended: item.Recommended, ChoiceDescriptions: item.ChoiceDescriptions,
			Multiple: item.Multiple, TruncatedChoices: item.TruncatedChoices,
		})
	}
	return question
}

func storedClarifyAnswer(answer toolspkg.ClarifyAnswer) *store.PendingClarifyAnswer {
	result := &store.PendingClarifyAnswer{
		Choice: answer.Choice, ChoiceIndices: answer.ChoiceIndices, Text: answer.Text,
	}
	for _, item := range answer.Answers {
		result.Answers = append(result.Answers, store.PendingClarifyItemAnswer{
			Choice: item.Choice, ChoiceIndices: item.ChoiceIndices, Text: item.Text,
		})
	}
	return result
}

func restoredClarifyAnswer(answer *store.PendingClarifyAnswer) toolspkg.ClarifyAnswer {
	if answer == nil {
		return toolspkg.ClarifyAnswer{ChoiceIndices: []int{}}
	}
	result := toolspkg.ClarifyAnswer{
		Choice: answer.Choice, ChoiceIndices: answer.ChoiceIndices, Text: answer.Text,
	}
	if result.ChoiceIndices == nil {
		result.ChoiceIndices = []int{}
	}
	for _, item := range answer.Answers {
		result.Answers = append(result.Answers, toolspkg.ClarifyItemAnswer{
			Choice: item.Choice, ChoiceIndices: item.ChoiceIndices, Text: item.Text,
		})
	}
	return result
}
