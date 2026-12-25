package contract

import (
	"time"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

// ClarificationAnswerRequest resolves one live clarification through a public transport.
type ClarificationAnswerRequest struct {
	Cancel  bool                                `json:"cancel,omitempty"`
	Answers []toolspkg.ClarifyItemAnswerRequest `json:"answers,omitempty"`
	// ChoiceIndices answers a multiple question with the marked choices.
	ChoiceIndices []int  `json:"choice_indices,omitempty"`
	ChoiceIndex   *int   `json:"choice_index,omitzero"`
	Text          string `json:"text,omitempty"`
}

// ClarifyAnswer retains the original answer fields on both transports.
// Older clients only know choice, text and fallback. Pending IDs belong to asks.
type ClarifyAnswer struct {
	Choice *int `json:"choice"`
	// ChoiceIndices carries the marked choices of a multiple question.
	ChoiceIndices  []int                        `json:"choice_indices"`
	Text           string                       `json:"text"`
	Fallback       bool                         `json:"fallback"`
	Answers        []toolspkg.ClarifyItemAnswer `json:"answers,omitempty"`
	Canceled       bool                         `json:"canceled,omitzero"`
	Outcome        string                       `json:"outcome,omitempty"`
	InteractionID  string                       `json:"interaction_id,omitempty"`
	RequestID      string                       `json:"request_id,omitempty"`
	ResolvedAnswer string                       `json:"resolved_answer,omitempty"`
	// ResolvedBy names the actor whose answer won, such as device:<id> or operator.
	ResolvedBy string     `json:"resolved_by,omitempty"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

// ClarifyAnswerFromDomain projects the broker result onto the public answer endpoint.
func ClarifyAnswerFromDomain(result toolspkg.ClarifyAnswerResult) ClarifyAnswer {
	// The advertised contract calls `choice_indices` an array, so an answer
	// with no marked set keeps an empty array on the wire instead of a null.
	indices := result.ChoiceIndices
	if indices == nil {
		indices = []int{}
	}
	return ClarifyAnswer{
		Choice: result.Choice, ChoiceIndices: indices, Text: result.Text,
		Fallback: result.Fallback, Answers: result.Answers,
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
		Multiple:           pending.Multiple,
		ChoicesOnly:        pending.ChoicesOnly,
		TruncatedChoices:   pending.TruncatedChoices,
		AskedAt:            pending.AskedAt,
	}
	// A zero domain deadline is the unbounded marker and stays null on the wire.
	if !pending.Deadline.IsZero() {
		payload.Deadline = &pending.Deadline
	}
	return payload
}
