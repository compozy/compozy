package contract

import (
	"time"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

// ClarificationAnswerRequest resolves one live clarification through a public transport.
type ClarificationAnswerRequest struct {
	Cancel      bool                                `json:"cancel,omitempty"`
	Answers     []toolspkg.ClarifyItemAnswerRequest `json:"answers,omitempty"`
	ChoiceIndex *int                                `json:"choice_index,omitzero"`
	Text        string                              `json:"text,omitempty"`
}

// ClarificationAnswerPayload retains the original answer fields on both transports.
// Older clients only know choice, text and fallback. Pending IDs belong to asks.
type ClarificationAnswerPayload struct {
	Choice         *int                         `json:"choice"`
	Text           string                       `json:"text"`
	Fallback       bool                         `json:"fallback"`
	Answers        []toolspkg.ClarifyItemAnswer `json:"answers,omitempty"`
	Canceled       bool                         `json:"canceled,omitzero"`
	Outcome        string                       `json:"outcome,omitempty"`
	InteractionID  string                       `json:"interaction_id,omitempty"`
	RequestID      string                       `json:"request_id,omitempty"`
	ResolvedAnswer string                       `json:"resolved_answer,omitempty"`
}

// ClarificationAnswerPayloadFromDomain projects the broker result onto the public answer endpoint.
func ClarificationAnswerPayloadFromDomain(result toolspkg.ClarifyAnswerResult) ClarificationAnswerPayload {
	return ClarificationAnswerPayload{
		Choice: result.Choice, Text: result.Text, Fallback: result.Fallback, Answers: result.Answers,
		Canceled: result.Canceled, Outcome: result.Outcome, InteractionID: result.InteractionID,
		RequestID: result.RequestID, ResolvedAnswer: result.ResolvedAnswer,
	}
}

// ClarificationPendingPayload is the public live pending projection (nil Deadline is unbounded).
type ClarificationPendingPayload struct {
	Mode               string                 `json:"mode,omitempty"`
	Description        string                 `json:"description,omitempty"`
	Recommended        *int                   `json:"recommended,omitzero"`
	ChoiceDescriptions []string               `json:"choice_descriptions,omitempty"`
	Questions          []toolspkg.ClarifyItem `json:"questions,omitempty"`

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
	pending = pending.Clone()
	payload := ClarificationPendingPayload{
		Mode:               pending.Mode,
		Description:        pending.Description,
		Recommended:        pending.Recommended,
		ChoiceDescriptions: pending.ChoiceDescriptions,
		Questions:          pending.Questions,
		RequestID:          pending.RequestID,
		SessionID:          pending.SessionID,
		AgentName:          pending.AgentName,
		Question:           pending.Question,
		Choices:            pending.Choices,
		ChoicesOnly:        pending.ChoicesOnly,
		AskedAt:            pending.AskedAt,
	}
	// A zero domain deadline is the unbounded marker and stays null on the wire.
	if !pending.Deadline.IsZero() {
		payload.Deadline = &pending.Deadline
	}
	return payload
}
