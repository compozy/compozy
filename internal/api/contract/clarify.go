package contract

import (
	"time"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

// ClarificationAnswerRequest resolves one live clarification through a public transport.
type ClarificationAnswerRequest struct {
	ChoiceIndex *int   `json:"choice_index,omitzero"`
	Text        string `json:"text,omitempty"`
}

// ClarificationAnswerPayload is the exact public clarification result.
type ClarificationAnswerPayload = toolspkg.ClarifyAnswerResult

// ClarificationPendingPayload is the public live pending projection (nil Deadline is unbounded).
type ClarificationPendingPayload struct {
	RequestID   string     `json:"request_id"`
	SessionID   string     `json:"session_id"`
	AgentName   string     `json:"agent_name"`
	Question    string     `json:"question"`
	Choices     []string   `json:"choices,omitempty"`
	ChoicesOnly bool       `json:"choices_only"`
	AskedAt     time.Time  `json:"asked_at"`
	Deadline    *time.Time `json:"deadline"`
}

// ClarificationsResponse lists the complete live pending projection for one session.
type ClarificationsResponse struct {
	Clarifications []ClarificationPendingPayload `json:"clarifications"`
}

// ClarificationPendingPayloadFromDomain removes internal workspace ownership from the response body.
func ClarificationPendingPayloadFromDomain(pending toolspkg.ClarifyPending) ClarificationPendingPayload {
	payload := ClarificationPendingPayload{
		RequestID:   pending.RequestID,
		SessionID:   pending.SessionID,
		AgentName:   pending.AgentName,
		Question:    pending.Question,
		Choices:     append([]string(nil), pending.Choices...),
		ChoicesOnly: pending.ChoicesOnly,
		AskedAt:     pending.AskedAt,
	}
	// A zero domain deadline is the unbounded marker and stays null on the wire.
	if !pending.Deadline.IsZero() {
		payload.Deadline = &pending.Deadline
	}
	return payload
}
