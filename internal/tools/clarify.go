package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// MaxClarifyChoices bounds model-authored choices before a question reaches a user.
	MaxClarifyChoices = 8
	// MaxClarifyChoicesRendered bounds how many choices one provider field offers to the
	// operator. A provider asking for more loses the excess with a recorded truncation;
	// the question stays answerable.
	MaxClarifyChoicesRendered = MaxClarifyChoices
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
	// Multiple marks a question the operator answers with a set of choices instead
	// of one. The answer carries the marked choices in ChoiceIndices.
	Multiple bool `json:"multiple,omitempty"`
	// TruncatedChoices counts provider choices dropped before rendering. It is
	// presentation metadata copied to the live projection, never operator input.
	TruncatedChoices int `json:"-"`
}

// ClarifyAnswer is the frozen answer returned to native and extension callers.
type ClarifyAnswer struct {
	Choice *int `json:"choice"`
	// ChoiceIndices carries the marked choices of a multiple question, in the order
	// the operator marked them. It is empty for a single-choice answer.
	ChoiceIndices    []int               `json:"choice_indices"`
	Text             string              `json:"text"`
	Fallback         bool                `json:"fallback"`
	Answers          []ClarifyItemAnswer `json:"answers,omitempty"`
	Canceled         bool                `json:"canceled,omitzero"`
	Pending          bool                `json:"pending,omitzero"`
	PendingRequestID string              `json:"pending_request_id,omitempty"`
}

// MarshalJSON keeps the advertised answer contract: choice_indices is always
// an array, never null. A pending, canceled or batch answer carries no marked
// set, and a nil slice would encode as null and break every consumer that
// reads the field as the marked set.
func (a ClarifyAnswer) MarshalJSON() ([]byte, error) {
	type alias ClarifyAnswer
	return json.Marshal(alias(a.withChoiceIndices()))
}

// withChoiceIndices returns the answer with an empty, non-nil marked set when
// the answer carries none.
func (a ClarifyAnswer) withChoiceIndices() ClarifyAnswer {
	if a.ChoiceIndices == nil {
		a.ChoiceIndices = []int{}
	}
	return a
}

// clarifyResolutionTextSeparator separates the rendered choice labels from the
// free-text companion in a multiple answer's stored resolution.
const clarifyResolutionTextSeparator = "\n"

// Resolution returns the operator-visible value represented by a normalized answer.
// A questionnaire renders every answer in question order. A multiple answer keeps
// its marked labels and, when present, the free-text companion, so a
// restart-durable resolution preserves both parts.
func (a ClarifyAnswer) Resolution(question ClarifyQuestion) string {
	if len(a.Answers) > 0 {
		return questionnaireResolution(question.Questions, a.Answers)
	}
	text := strings.TrimSpace(a.Text)
	if a.Choice != nil && *a.Choice >= 0 && *a.Choice < len(question.Choices) {
		return strings.TrimSpace(question.Choices[*a.Choice])
	}
	if len(a.ChoiceIndices) > 0 {
		labels := make([]string, 0, len(a.ChoiceIndices))
		// Preserve the question's rendered order, not the operator's marking order.
		for index, choice := range question.Choices {
			if slices.Contains(a.ChoiceIndices, index) {
				labels = append(labels, strings.TrimSpace(choice))
			}
		}
		if len(labels) > 0 {
			resolution := strings.Join(labels, ", ")
			if text != "" {
				resolution += clarifyResolutionTextSeparator + text
			}
			return resolution
		}
	}
	return text
}

// ClarifyAnswerFromResolution restores the structured answer behind a stored
// multiple-question resolution. The labels keep the question's rendered order;
// a trailing line is the answer's free-text companion.
func ClarifyAnswerFromResolution(question ClarifyQuestion, resolution string) (ClarifyAnswer, bool) {
	value := strings.TrimSpace(resolution)
	if !question.Multiple || value == "" {
		return ClarifyAnswer{}, false
	}
	labels, text := value, ""
	hasTextLine := false
	if rendered, companion, found := strings.Cut(value, clarifyResolutionTextSeparator); found {
		labels = strings.TrimSpace(rendered)
		text = strings.TrimSpace(companion)
		hasTextLine = true
	}
	indices := make([]int, 0, len(question.Choices))
	rest := labels
	for rest != "" {
		index, label := longestClarifyChoicePrefix(question.Choices, rest)
		if index < 0 {
			break
		}
		indices = append(indices, index)
		rest = strings.TrimSpace(strings.TrimPrefix(rest, label))
		rest = strings.TrimSpace(strings.TrimPrefix(rest, ","))
	}
	if !hasTextLine && len(indices) > 0 {
		// Without a trailing text line the whole value must be the canonical
		// rendered label list; otherwise it is only free text that happens to
		// start like a choice label.
		matched := make([]string, 0, len(indices))
		for _, index := range indices {
			matched = append(matched, strings.TrimSpace(question.Choices[index]))
		}
		if strings.Join(matched, ", ") != labels {
			return ClarifyAnswer{ChoiceIndices: []int{}, Text: value}, true
		}
	}
	if rest != "" {
		switch {
		case len(indices) == 0:
			// No rendered label matched, so the stored value is only free text.
			text = value
		case text == "":
			text = rest
		default:
			text = rest + clarifyResolutionTextSeparator + text
		}
	}
	if len(indices) == 0 && text == "" {
		return ClarifyAnswer{}, false
	}
	return ClarifyAnswer{ChoiceIndices: indices, Text: text}, true
}

// longestClarifyChoicePrefix finds the longest question choice that starts value
// and ends on a label boundary. Longest-first keeps a label containing a comma
// from being split by a shorter label that is its prefix.
func longestClarifyChoicePrefix(choices []string, value string) (int, string) {
	matchedIndex, matchedLabel := -1, ""
	for index, choice := range choices {
		label := strings.TrimSpace(choice)
		if label == "" || len(label) <= len(matchedLabel) || !strings.HasPrefix(value, label) {
			continue
		}
		remainder := value[len(label):]
		if remainder != "" && !strings.HasPrefix(remainder, ",") {
			continue
		}
		matchedIndex, matchedLabel = index, label
	}
	return matchedIndex, matchedLabel
}

// ClarifyAnswerResult reports the canonical outcome of one answer mutation.
type ClarifyAnswerResult struct {
	ClarifyAnswer
	Outcome        string `json:"outcome"`
	InteractionID  string `json:"interaction_id,omitempty"`
	RequestID      string `json:"request_id"`
	ResolvedAnswer string `json:"resolved_answer,omitempty"`
}

// MarshalJSON keeps the result's own fields next to the embedded answer. The
// embedded answer's marshaller is not promoted here, so the result spells out
// the flattened shape instead of dropping its outcome and request identity.
func (r ClarifyAnswerResult) MarshalJSON() ([]byte, error) {
	type answer ClarifyAnswer
	return json.Marshal(struct {
		answer
		Outcome        string `json:"outcome"`
		InteractionID  string `json:"interaction_id,omitempty"`
		RequestID      string `json:"request_id"`
		ResolvedAnswer string `json:"resolved_answer,omitempty"`
	}{
		answer:         answer(r.ClarifyAnswer.withChoiceIndices()),
		Outcome:        r.Outcome,
		InteractionID:  r.InteractionID,
		RequestID:      r.RequestID,
		ResolvedAnswer: r.ResolvedAnswer,
	})
}

// ClarifyAnswerRequest is the public answer mutation payload.
type ClarifyAnswerRequest struct {
	ChoiceIndex *int `json:"choice_index,omitzero"`
	// ChoiceIndices answers a multiple question with the marked choices. It is
	// mutually exclusive with ChoiceIndex and Text, except that it may carry a
	// free-text companion when the question allows free text.
	ChoiceIndices []int                      `json:"choice_indices,omitempty"`
	Text          string                     `json:"text,omitempty"`
	Cancel        bool                       `json:"cancel,omitzero"`
	Answers       []ClarifyItemAnswerRequest `json:"answers,omitempty"`
}

// Normalize validates an answer against the original question.
func (r ClarifyAnswerRequest) Normalize(question ClarifyQuestion) (ClarifyAnswer, error) {
	if r.Cancel {
		if r.ChoiceIndex != nil || r.Text != "" || r.Answers != nil || len(r.ChoiceIndices) > 0 {
			return ClarifyAnswer{}, fmt.Errorf("%w: cancel cannot include answers", ErrClarifyInvalid)
		}
		return ClarifyAnswer{Canceled: true}, nil
	}
	if len(question.Questions) > 0 || r.Answers != nil {
		return r.normalizeBatch(question.Questions)
	}
	if question.Multiple {
		return r.normalizeMultiple(question)
	}
	if len(r.ChoiceIndices) > 0 {
		return ClarifyAnswer{}, fmt.Errorf(
			"%w: this question accepts a single choice",
			ErrClarifyInvalid,
		)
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
		return ClarifyAnswer{Choice: new(index), ChoiceIndices: []int{}}, nil
	}
	if question.ChoicesOnly {
		return ClarifyAnswer{}, fmt.Errorf(
			"%w: question only accepts a listed choice",
			ErrClarifyInvalid,
		)
	}
	return ClarifyAnswer{ChoiceIndices: []int{}, Text: text}, nil
}

// normalizeMultiple validates an answer to a question the operator answers with
// a set of choices. The marked set is non-empty, and the free-text companion is
// accepted only when the question allows free text.
func (r ClarifyAnswerRequest) normalizeMultiple(question ClarifyQuestion) (ClarifyAnswer, error) {
	if r.ChoiceIndex != nil {
		return ClarifyAnswer{}, fmt.Errorf(
			"%w: this question accepts a set of choices",
			ErrClarifyInvalid,
		)
	}
	text := strings.TrimSpace(r.Text)
	hasText := text != ""
	if len(r.ChoiceIndices) > 0 {
		answer, err := normalizeChoiceSet(r.ChoiceIndices, question)
		if err != nil {
			return ClarifyAnswer{}, err
		}
		if hasText {
			if question.ChoicesOnly {
				return ClarifyAnswer{}, fmt.Errorf(
					"%w: question only accepts listed choices",
					ErrClarifyInvalid,
				)
			}
			answer.Text = text
		}
		return answer, nil
	}
	// Text alone answers a multiple question with an empty set ("none of the
	// options") when the question allows free text.
	if hasText && !question.ChoicesOnly {
		return ClarifyAnswer{ChoiceIndices: []int{}, Text: text}, nil
	}
	return ClarifyAnswer{}, fmt.Errorf(
		"%w: answer requires at least one of choice_indices or text",
		ErrClarifyInvalid,
	)
}

// normalizeChoiceSet validates a set of marked choice indices against the question.
func normalizeChoiceSet(indices []int, question ClarifyQuestion) (ClarifyAnswer, error) {
	marked := make([]int, 0, len(indices))
	seen := make(map[int]struct{}, len(indices))
	for position, index := range indices {
		if index < 0 || index >= len(question.Choices) {
			return ClarifyAnswer{}, fmt.Errorf(
				"%w: choice_indices must contain values between 0 and %d: %d",
				ErrClarifyInvalid,
				len(question.Choices)-1,
				index,
			)
		}
		if _, duplicate := seen[index]; duplicate {
			return ClarifyAnswer{}, fmt.Errorf(
				"%w: choice_indices[%d] duplicates %d",
				ErrClarifyInvalid,
				position,
				index,
			)
		}
		seen[index] = struct{}{}
		marked = append(marked, index)
	}
	return ClarifyAnswer{ChoiceIndices: marked}, nil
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
	// Multiple marks the question as answered with a set of choices.
	Multiple bool `json:"-"`
	// TruncatedChoices counts the choices dropped for exceeding the choice cap.
	TruncatedChoices int       `json:"-"`
	AskedAt          time.Time `json:"asked_at"`
	Deadline         time.Time `json:"deadline"`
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
	return a != nil && a.Fallback && a.Choice == nil && len(a.ChoiceIndices) == 0 && a.Text == "" &&
		len(a.Answers) == 0 && !a.Pending && !a.Canceled && a.PendingRequestID == ""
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
		if !e.Answer.hasAnswer() {
			return errors.New("tools: resolved clarification event requires an answer")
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

// hasAnswer reports whether the answer carries an operator's answer: a choice, a
// marked set, written text, or a questionnaire's answers.
func (a *ClarifyAnswer) hasAnswer() bool {
	if a == nil {
		return false
	}
	if a.Choice != nil || len(a.ChoiceIndices) > 0 || strings.TrimSpace(a.Text) != "" {
		return true
	}
	return len(a.Answers) > 0
}

// ClarifyBroker owns the boot-scoped live clarification projection.
type ClarifyBroker interface {
	Ask(context.Context, Scope, ClarifyQuestion) (ClarifyAnswer, error)
	Pending(context.Context, Scope) ([]ClarifyPending, error)
	Answer(context.Context, Scope, string, ClarifyAnswerRequest) (ClarifyAnswerResult, error)
}
