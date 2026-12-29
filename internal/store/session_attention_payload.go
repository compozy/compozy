package store

import (
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

func sanitizePendingChoices(choices []string, limit int) []string {
	result := make([]string, len(choices))
	for i, raw := range choices {
		result[i] = diagnostics.RedactAndBound(raw, limit)
	}
	return result
}

func normalizePendingInteractionPayload(payload PendingInteractionPayload) PendingInteractionPayload {
	result := PendingInteractionPayload{
		Answer:             sanitizePendingClarifyAnswer(payload.Answer),
		Mode:               payload.Mode,
		ChoicesOnly:        payload.ChoicesOnly,
		Multiple:           payload.Multiple,
		Description:        diagnostics.RedactAndBound(payload.Description, pendingDescriptionMaxBytes),
		Action:             diagnostics.RedactAndBound(payload.Action, PendingInteractionTitleMaxBytes),
		Resource:           diagnostics.RedactAndBound(payload.Resource, PendingInteractionTitleMaxBytes),
		Choices:            make([]string, 0, len(payload.Choices)),
		ChoiceDescriptions: sanitizePendingChoices(payload.ChoiceDescriptions, pendingDescriptionMaxBytes),
		Decisions:          make([]string, 0, len(payload.Decisions)),
		AnswerIndices:      make([]int, 0, len(payload.AnswerIndices)),
		// The companion is the structured winner's text, not display text: it
		// carries its own limit so a read never shortens the winning answer.
		AnswerText: BoundPendingInteractionAnswerText(
			payload.AnswerText,
			PendingInteractionAnswerTextMaxBytes,
		),
		AnswerTextTruncated: payload.AnswerTextTruncated,
		ToolID:              diagnostics.RedactAndBound(payload.ToolID, PendingInteractionTitleMaxBytes),
		ToolKind:            diagnostics.RedactAndBound(payload.ToolKind, PendingInteractionTitleMaxBytes),
	}
	if payload.Recommended != nil {
		result.Recommended = new(*payload.Recommended)
	}
	// The stored choice labels are bounded by their encoded size, so a label
	// whose characters expand when it is encoded is shortened to what the
	// payload can carry instead of pushing the whole payload past the limit.
	for _, choice := range payload.Choices {
		if normalized := boundPendingInteractionChoiceLabel(
			choice,
			PendingInteractionChoiceMaxBytes,
		); normalized != "" {
			result.Choices = append(result.Choices, normalized)
		}
	}
	for _, item := range payload.Questions {
		item.Question = strings.TrimSpace(diagnostics.Redact(item.Question))
		item.Description = diagnostics.RedactAndBound(item.Description, pendingDescriptionMaxBytes)
		// A retry resolves the winning index against these labels. Bound the whole form,
		// not individual choices that may differ only at the end.
		choices := make([]string, len(item.Choices))
		for i, choice := range item.Choices {
			choices[i] = strings.TrimSpace(diagnostics.Redact(choice))
		}
		item.Choices = choices
		item.ChoiceDescriptions = sanitizePendingChoices(item.ChoiceDescriptions, pendingDescriptionMaxBytes)
		if item.Recommended != nil {
			item.Recommended = new(*item.Recommended)
		}
		result.Questions = append(result.Questions, item)
	}
	for _, index := range payload.AnswerIndices {
		if index < 0 {
			continue
		}
		result.AnswerIndices = append(result.AnswerIndices, index)
	}
	seen := make(map[string]struct{}, len(payload.Decisions))
	for _, decision := range payload.Decisions {
		normalized := strings.TrimSpace(decision)
		if !validPendingInteractionDecision(normalized) {
			continue
		}
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		result.Decisions = append(result.Decisions, normalized)
	}
	return result
}

func validPendingInteractionDecision(value string) bool {
	switch value {
	case "allow-once", "allow-session", "allow-always", "reject-once", "reject-always":
		return true
	default:
		return false
	}
}

func sanitizePendingClarifyAnswer(answer *PendingClarifyAnswer) *PendingClarifyAnswer {
	if answer == nil {
		return nil
	}
	// The complete encoded payload has a transactional size limit. Truncating an
	// individual answer here would change the winner on an idempotent retry.
	result := &PendingClarifyAnswer{Text: strings.TrimSpace(diagnostics.Redact(answer.Text))}
	if answer.Choice != nil {
		result.Choice = new(*answer.Choice)
	}
	for _, index := range answer.ChoiceIndices {
		if index < 0 {
			continue
		}
		result.ChoiceIndices = append(result.ChoiceIndices, index)
	}
	for _, item := range answer.Answers {
		normalized := PendingClarifyItemAnswer{Text: strings.TrimSpace(diagnostics.Redact(item.Text))}
		if item.Choice != nil {
			normalized.Choice = new(*item.Choice)
		}
		for _, index := range item.ChoiceIndices {
			if index < 0 {
				continue
			}
			normalized.ChoiceIndices = append(normalized.ChoiceIndices, index)
		}
		result.Answers = append(result.Answers, normalized)
	}
	return result
}
