package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// MaxClarifyChoices bounds model-authored choices before a question reaches a user.
	MaxClarifyChoices = 4
)

var (
	// ErrClarifyInvalid reports an invalid question or answer supplied at a public boundary.
	ErrClarifyInvalid = errors.New("tools: invalid clarification")
	// ErrClarifyPending reports that a session already owns an unresolved question.
	ErrClarifyPending = errors.New("tools: clarification already pending")
	// ErrClarifyNotFound reports that no live request matched the session and request ID.
	ErrClarifyNotFound = errors.New("tools: clarification not found")
	// ErrClarifyCanceled reports session-stop, caller-cancel, or daemon-shutdown cancellation.
	ErrClarifyCanceled = errors.New("tools: clarification canceled")
	// ErrClarifyClosed reports an ask attempted after broker shutdown began.
	ErrClarifyClosed = errors.New("tools: clarification broker closed")
)

// ClarifyStatus identifies one durable clarification lifecycle transition.
type ClarifyStatus string

const (
	ClarifyStatusPending  ClarifyStatus = "pending"
	ClarifyStatusResolved ClarifyStatus = "resolved"
	ClarifyStatusTimedOut ClarifyStatus = "timed_out"
	ClarifyStatusCanceled ClarifyStatus = "canceled"
)

// ClarifyQuestion accepts one question or a questionnaire in display order.
type ClarifyQuestion struct {
	Mode               string        `json:"mode,omitempty"`
	Question           string        `json:"question,omitempty"`
	Description        string        `json:"description,omitempty"`
	Choices            []string      `json:"choices,omitempty"`
	ChoicesOnly        bool          `json:"choices_only,omitzero"`
	Recommended        *int          `json:"recommended,omitzero"`
	ChoiceDescriptions []string      `json:"choice_descriptions,omitempty"`
	Questions          []ClarifyItem `json:"questions,omitempty"`
}

// ClarifyAnswer is the frozen answer returned to native and extension callers.
type ClarifyAnswer struct {
	Choice           *int                `json:"choice"`
	Text             string              `json:"text"`
	Fallback         bool                `json:"fallback"`
	Answers          []ClarifyItemAnswer `json:"answers,omitempty"`
	Canceled         bool                `json:"canceled,omitzero"`
	Pending          bool                `json:"pending,omitzero"`
	PendingRequestID string              `json:"pending_request_id,omitempty"`
}

// Resolution returns the operator-visible value represented by a normalized answer.
func (a ClarifyAnswer) Resolution(question ClarifyQuestion) string {
	if len(a.Answers) > 0 {
		return questionnaireResolution(question.Questions, a.Answers)
	}
	if a.Choice != nil && *a.Choice >= 0 && *a.Choice < len(question.Choices) {
		return strings.TrimSpace(question.Choices[*a.Choice])
	}
	return strings.TrimSpace(a.Text)
}

// ClarifyAnswerResult reports the canonical outcome of one answer mutation.
type ClarifyAnswerResult struct {
	ClarifyAnswer
	Outcome        string `json:"outcome"`
	InteractionID  string `json:"interaction_id,omitempty"`
	RequestID      string `json:"request_id"`
	ResolvedAnswer string `json:"resolved_answer,omitempty"`
}

// ClarifyAnswerRequest is the public answer mutation payload.
type ClarifyAnswerRequest struct {
	ChoiceIndex *int                       `json:"choice_index,omitzero"`
	Text        string                     `json:"text,omitempty"`
	Cancel      bool                       `json:"cancel,omitzero"`
	Answers     []ClarifyItemAnswerRequest `json:"answers,omitempty"`
}

// Normalize validates an answer against the original question.
func (r ClarifyAnswerRequest) Normalize(question ClarifyQuestion) (ClarifyAnswer, error) {
	if r.Cancel {
		if r.ChoiceIndex != nil || r.Text != "" || r.Answers != nil {
			return ClarifyAnswer{}, fmt.Errorf("%w: cancel cannot include answers", ErrClarifyInvalid)
		}
		return ClarifyAnswer{Canceled: true}, nil
	}
	if len(question.Questions) > 0 || r.Answers != nil {
		return r.normalizeBatch(question.Questions)
	}
	hasChoice := r.ChoiceIndex != nil
	text := strings.TrimSpace(r.Text)
	hasText := text != ""
	if hasChoice == hasText {
		return ClarifyAnswer{}, fmt.Errorf(
			"%w: answer requires exactly one of choice_index or text",
			ErrClarifyInvalid,
		)
	}
	if hasChoice {
		index := *r.ChoiceIndex
		if len(question.Choices) == 0 {
			return ClarifyAnswer{}, fmt.Errorf(
				"%w: free-text question does not accept choice_index",
				ErrClarifyInvalid,
			)
		}
		if index < 0 || index >= len(question.Choices) {
			return ClarifyAnswer{}, fmt.Errorf(
				"%w: choice_index must be between 0 and %d: %d",
				ErrClarifyInvalid,
				len(question.Choices)-1,
				index,
			)
		}
		return ClarifyAnswer{Choice: new(index)}, nil
	}
	if question.ChoicesOnly {
		return ClarifyAnswer{}, fmt.Errorf(
			"%w: question only accepts a listed choice",
			ErrClarifyInvalid,
		)
	}
	return ClarifyAnswer{Text: text}, nil
}

// ClarifyPending is the complete live projection for one unresolved question.
type ClarifyPending struct {
	RequestID   string   `json:"request_id"`
	WorkspaceID string   `json:"workspace_id"`
	SessionID   string   `json:"session_id"`
	AgentName   string   `json:"agent_name"`
	Question    string   `json:"question"`
	Choices     []string `json:"choices,omitempty"`
	// ChoicesOnly prevents the operator from offering free text.
	ChoicesOnly        bool          `json:"-"`
	Mode               string        `json:"mode,omitempty"`
	Description        string        `json:"description,omitempty"`
	Recommended        *int          `json:"recommended,omitzero"`
	ChoiceDescriptions []string      `json:"choice_descriptions,omitempty"`
	Questions          []ClarifyItem `json:"questions,omitempty"`
	AskedAt            time.Time     `json:"asked_at"`
	Deadline           time.Time     `json:"deadline"`
}

// Clone returns an isolated pending projection.
func (p ClarifyPending) Clone() ClarifyPending {
	cloned := p
	cloned.Choices = slices.Clone(p.Choices)
	cloned.Recommended = cloneIndex(p.Recommended)
	cloned.ChoiceDescriptions = slices.Clone(p.ChoiceDescriptions)
	cloned.Questions = slices.Clone(p.Questions)
	for i, item := range cloned.Questions {
		cloned.Questions[i] = item.clone()
	}
	return cloned
}

// ClarifyEvent is the durable session/SSE lifecycle payload.
type ClarifyEvent struct {
	Status     ClarifyStatus  `json:"status"`
	Request    ClarifyPending `json:"request"`
	Answer     *ClarifyAnswer `json:"answer,omitzero"`
	ResolvedBy string         `json:"resolved_by,omitempty"`
	At         time.Time      `json:"at"`
}

func (a *ClarifyAnswer) isTimeoutFallback() bool {
	return a != nil && a.Fallback && a.Choice == nil && a.Text == "" && len(a.Answers) == 0 &&
		!a.Pending && !a.Canceled && a.PendingRequestID == ""
}

// Validate ensures lifecycle evidence cannot represent an impossible transition.
func (e ClarifyEvent) Validate() error {
	if strings.TrimSpace(e.Request.RequestID) == "" || strings.TrimSpace(e.Request.SessionID) == "" {
		return errors.New("tools: clarification event request and session IDs are required")
	}
	if strings.TrimSpace(e.Request.WorkspaceID) == "" || strings.TrimSpace(e.Request.AgentName) == "" {
		return errors.New("tools: clarification event workspace and agent are required")
	}
	// A zero Deadline selects an unbounded wait.
	if e.At.IsZero() || e.Request.AskedAt.IsZero() {
		return errors.New("tools: clarification event timestamps are required")
	}
	switch e.Status {
	case ClarifyStatusPending:
		if e.Answer != nil {
			return errors.New("tools: pending clarification event cannot carry an answer")
		}
	case ClarifyStatusResolved:
		if e.Answer == nil || e.Answer.Fallback || e.Answer.Pending || e.Answer.Canceled {
			return errors.New("tools: resolved clarification event requires a non-fallback answer")
		}
	case ClarifyStatusTimedOut:
		if !e.Answer.isTimeoutFallback() {
			return errors.New("tools: timed-out clarification event requires the exact fallback sentinel")
		}
		if e.Request.Deadline.IsZero() {
			return errors.New("tools: timed-out clarification event requires a finite deadline")
		}
	case ClarifyStatusCanceled:
		if e.Answer != nil {
			return errors.New("tools: canceled clarification event cannot carry an answer")
		}
	default:
		return fmt.Errorf("tools: unsupported clarification status %q", e.Status)
	}
	return nil
}

// ClarifyBroker owns the boot-scoped live clarification projection.
type ClarifyBroker interface {
	Ask(context.Context, Scope, ClarifyQuestion) (ClarifyAnswer, error)
	Pending(context.Context, Scope) ([]ClarifyPending, error)
	Answer(context.Context, Scope, string, ClarifyAnswerRequest) (ClarifyAnswerResult, error)
}
