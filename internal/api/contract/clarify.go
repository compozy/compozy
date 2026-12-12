package contract

import (
	"time"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

// ClarificationAnswerRequest resolves one live clarification through a public transport.
type ClarificationAnswerRequest struct {
	ChoiceIndex *int `json:"choice_index,omitzero"`
	// ChoiceIndices answers a multiple question with the marked choices.
	ChoiceIndices []int  `json:"choice_indices,omitempty"`
	Text          string `json:"text,omitempty"`
}

// ClarificationAnswerPayload is the exact public clarification result.
type ClarificationAnswerPayload = toolspkg.ClarifyAnswerResult

// ClarificationPendingPayload is the public live pending projection (nil Deadline is unbounded).
type ClarificationPendingPayload struct {
	RequestID string   `json:"request_id"`
	SessionID string   `json:"session_id"`
	AgentName string   `json:"agent_name"`
	Question  string   `json:"question"`
	Choices   []string `json:"choices,omitempty"`
	// Multiple marks the question as answered with a set of choices. It is always
	// present so a new operator can tell "false" from an old daemon's absence.
	Multiple bool `json:"multiple"`
	// ChoicesOnly prevents the operator from offering free text.
	ChoicesOnly bool `json:"choices_only"`
	// TruncatedChoices counts the choices dropped for exceeding the choice cap.
	TruncatedChoices int        `json:"truncated_choices"`
	AskedAt          time.Time  `json:"asked_at"`
	Deadline         *time.Time `json:"deadline"`
}

// ClarificationsResponse lists the complete live pending projection for one session.
type ClarificationsResponse struct {
	Clarifications []ClarificationPendingPayload `json:"clarifications"`
}

// ClarificationPendingPayloadFromDomain removes internal workspace ownership from the response body.
func ClarificationPendingPayloadFromDomain(pending toolspkg.ClarifyPending) ClarificationPendingPayload {
	payload := ClarificationPendingPayload{
		RequestID:        pending.RequestID,
		SessionID:        pending.SessionID,
		AgentName:        pending.AgentName,
		Question:         pending.Question,
		Choices:          append([]string(nil), pending.Choices...),
		Multiple:         pending.Multiple,
		ChoicesOnly:      pending.ChoicesOnly,
		TruncatedChoices: pending.TruncatedChoices,
		AskedAt:          pending.AskedAt,
	}
	// A zero domain deadline is the unbounded marker and stays null on the wire.
	if !pending.Deadline.IsZero() {
		payload.Deadline = &pending.Deadline
	}
	return payload
}
