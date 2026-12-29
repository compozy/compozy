package store

import (
	"encoding/json/v2"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

// PendingInteractionPayload is the allowlisted interaction body, including the canonical answer for idempotent retries.
type PendingInteractionPayload struct {
	Reach              *PendingReach         `json:"reach,omitempty"`
	Answer             *PendingClarifyAnswer `json:"answer,omitempty"`
	Mode               string                `json:"mode,omitempty"`
	Description        string                `json:"description,omitempty"`
	Recommended        *int                  `json:"recommended,omitempty"`
	ChoiceDescriptions []string              `json:"choice_descriptions,omitempty"`
	Questions          []PendingClarifyItem  `json:"questions,omitempty"`

	Action    string   `json:"action,omitempty"`
	Resource  string   `json:"resource,omitempty"`
	Choices   []string `json:"choices,omitempty"`
	Decisions []string `json:"decisions,omitempty"`
	// ChoicesOnly marks a clarify question that refuses free-text answers.
	ChoicesOnly bool `json:"choices_only,omitempty"`
	// Multiple marks a clarify question answered with a set of choices.
	Multiple bool `json:"multiple,omitempty"`
	// AnswerIndices carries the indices the winning answer marked on a multiple
	// clarify question. The stored resolution is display text; these indices are
	// the structured winner, so a competing answer returns the same set instead of
	// rebuilding it from labels.
	AnswerIndices []int `json:"answer_indices,omitempty"`
	// AnswerText carries the winning answer's free-text companion. It travels with
	// the indices so the structured winner survives a truncated or ambiguous
	// display resolution. A companion the durable budget cut short carries the
	// truncation marker, so a shortened copy never reads as a complete one.
	AnswerText string `json:"answer_text,omitempty"`
	// AnswerTextTruncated records that the winning answer's free-text companion
	// did not fit the durable budget at all. The mirror then carries no note
	// body, and this flag says so: a reader never mistakes a companion the
	// budget dropped for a note the operator never gave.
	AnswerTextTruncated bool   `json:"answer_text_truncated,omitempty"`
	ToolID              string `json:"tool_id,omitempty"`
	// ToolKind is the ACP tool kind of a permission request (edit, execute, ...); Action holds
	// the ACP operation that raised it.
	ToolKind string `json:"tool_kind,omitempty"`
}

// PendingReach contains the public part of a combined permission question.
type PendingReach struct {
	Agent  string            `json:"agent"`
	Place  map[string]string `json:"place"`
	Action map[string]any    `json:"action"`
}

func sanitizePendingReach(reach *PendingReach) *PendingReach {
	if reach == nil {
		return nil
	}
	clean := &PendingReach{
		Agent:  diagnostics.RedactAndBound(reach.Agent, PendingInteractionTitleMaxBytes),
		Place:  make(map[string]string),
		Action: diagnostics.RedactEvidence(reach.Action),
	}
	for _, key := range []string{
		"label", "computer_id", "computer_name", "workspace_id", "workspace_name",
		"session_id", "session_title", "profile_id",
	} {
		if value := reach.Place[key]; value != "" {
			clean.Place[key] = diagnostics.RedactAndBound(value, PendingInteractionTitleMaxBytes)
		}
	}
	delete(clean.Action, "env")
	delete(clean.Action, "credentials")
	delete(clean.Action, "credential")
	// Preserve the risk and destination when the complete input exceeds the durable budget.
	if raw, err := json.Marshal(clean); err != nil || len(raw) > PendingInteractionPayloadMaxBytes/2 {
		action := map[string]any{"truncated": true}
		if risk, ok := clean.Action["risk"].(string); ok {
			action["risk"] = diagnostics.RedactAndBound(risk, 64)
		}
		clean.Action = action
	}
	if raw, err := json.Marshal(clean); err != nil || len(raw) > PendingInteractionPayloadMaxBytes/2 {
		return nil
	}
	return clean
}

func sanitizePendingChoices(choices []string, limit int) []string {
	result := make([]string, len(choices))
	for i, raw := range choices {
		result[i] = diagnostics.RedactAndBound(raw, limit)
	}
	return result
}

func normalizePendingInteractionPayload(payload PendingInteractionPayload) PendingInteractionPayload {
	result := PendingInteractionPayload{
		Reach:              sanitizePendingReach(payload.Reach),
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
