package tools

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const (
	MaxClarifyQuestions    = 20
	ClarifyModeBlocking    = "blocking"
	ClarifyModeNonblocking = "nonblocking"
)

// ClarifyItem describes a single field in a form. Choice indices are zero-based.
type ClarifyItem struct {
	Question           string   `json:"question"`
	Description        string   `json:"description,omitempty"`
	Choices            []string `json:"choices,omitempty"`
	ChoicesOnly        bool     `json:"choices_only,omitzero"`
	Recommended        *int     `json:"recommended,omitzero"`
	ChoiceDescriptions []string `json:"choice_descriptions,omitempty"`
	// Multiple marks the field the operator answers with a set of choices.
	Multiple bool `json:"multiple,omitempty"`
	// TruncatedChoices counts provider choices dropped before rendering.
	TruncatedChoices int `json:"truncated_choices,omitempty"`
}

type ClarifyItemAnswerRequest struct {
	ChoiceIndex *int `json:"choice_index,omitzero"`
	// ChoiceIndices answers a multiple field with the marked choices.
	ChoiceIndices []int  `json:"choice_indices,omitempty"`
	Text          string `json:"text,omitempty"`
}

type ClarifyItemAnswer struct {
	Choice *int `json:"choice"`
	// ChoiceIndices carries the marked choices of a multiple field.
	ChoiceIndices []int  `json:"choice_indices"`
	Text          string `json:"text"`
}

// MarshalJSON keeps the advertised answer contract: choice_indices is always
// an array, never null. A nil slice would encode as null and break every
// consumer that reads the field as the marked set.
func (a ClarifyItemAnswer) MarshalJSON() ([]byte, error) {
	type alias ClarifyItemAnswer
	return json.Marshal(alias(a.withChoiceIndices()))
}

// withChoiceIndices returns the answer with an empty, non-nil marked set when
// the answer carries none.
func (a ClarifyItemAnswer) withChoiceIndices() ClarifyItemAnswer {
	if a.ChoiceIndices == nil {
		a.ChoiceIndices = []int{}
	}
	return a
}

func cloneIndex(index *int) *int {
	if index == nil {
		return nil
	}
	return new(*index)
}

func (item ClarifyItem) clone() ClarifyItem {
	item.Choices = slices.Clone(item.Choices)
	item.Recommended = cloneIndex(item.Recommended)
	item.ChoiceDescriptions = slices.Clone(item.ChoiceDescriptions)
	return item
}

func (item ClarifyItem) normalize() (ClarifyItem, error) {
	item = item.clone()
	item.Question = strings.TrimSpace(item.Question)
	item.Description = strings.TrimSpace(item.Description)
	n := len(item.Choices)
	switch {
	case item.Question == "":
		return ClarifyItem{}, fmt.Errorf("%w: question is required", ErrClarifyInvalid)
	case n > MaxClarifyChoices:
		return ClarifyItem{}, fmt.Errorf(
			"%w: choices must contain at most %d items: %d",
			ErrClarifyInvalid,
			MaxClarifyChoices,
			n,
		)
	case item.ChoicesOnly && n == 0:
		return ClarifyItem{}, fmt.Errorf("%w: choices_only requires choices", ErrClarifyInvalid)
	case item.Multiple && n == 0:
		return ClarifyItem{}, fmt.Errorf("%w: a multiple question requires choices", ErrClarifyInvalid)
	case item.TruncatedChoices < 0:
		return ClarifyItem{}, fmt.Errorf("%w: truncated choices cannot be negative", ErrClarifyInvalid)
	case item.Recommended != nil && (*item.Recommended < 0 || *item.Recommended >= n):
		return ClarifyItem{}, fmt.Errorf("%w: recommended must index a listed choice", ErrClarifyInvalid)
	case len(item.ChoiceDescriptions) != 0 && len(item.ChoiceDescriptions) != n:
		return ClarifyItem{}, fmt.Errorf("%w: choice_descriptions must match choices", ErrClarifyInvalid)
	}
	for i, raw := range item.Choices {
		label := strings.TrimSpace(raw)
		if label == "" {
			return ClarifyItem{}, fmt.Errorf("%w: choices[%d] is required", ErrClarifyInvalid, i)
		}
		if slices.Contains(item.Choices[:i], label) {
			return ClarifyItem{}, fmt.Errorf("%w: choices[%d] duplicates %q", ErrClarifyInvalid, i, label)
		}
		item.Choices[i] = label
	}
	for i, detail := range item.ChoiceDescriptions {
		item.ChoiceDescriptions[i] = strings.TrimSpace(detail)
	}
	return item, nil
}

// Normalize validates the whole form before any pending request is published.
func (q ClarifyQuestion) Normalize() (ClarifyQuestion, error) {
	switch q.Mode {
	case "":
		q.Mode = ClarifyModeBlocking
	case ClarifyModeBlocking, ClarifyModeNonblocking:
	default:
		return ClarifyQuestion{}, fmt.Errorf("%w: mode must be blocking or nonblocking", ErrClarifyInvalid)
	}
	if q.Questions == nil {
		item, err := (ClarifyItem{Question: q.Question, Description: q.Description, Choices: q.Choices,
			ChoicesOnly: q.ChoicesOnly, Recommended: q.Recommended, ChoiceDescriptions: q.ChoiceDescriptions,
			Multiple: q.Multiple, TruncatedChoices: q.TruncatedChoices}).normalize()
		if err != nil {
			return ClarifyQuestion{}, err
		}
		return ClarifyQuestion{
			Mode:               q.Mode,
			Question:           item.Question,
			Description:        item.Description,
			Choices:            item.Choices,
			ChoicesOnly:        item.ChoicesOnly,
			Recommended:        item.Recommended,
			ChoiceDescriptions: item.ChoiceDescriptions,
			Multiple:           item.Multiple,
			TruncatedChoices:   item.TruncatedChoices,
		}, nil
	}
	if q.Question != "" || q.Description != "" || q.Choices != nil || q.ChoicesOnly || q.Recommended != nil ||
		q.ChoiceDescriptions != nil {
		return ClarifyQuestion{}, fmt.Errorf("%w: use either a question or a questions array", ErrClarifyInvalid)
	}
	if len(q.Questions) == 0 || len(q.Questions) > MaxClarifyQuestions {
		return ClarifyQuestion{}, fmt.Errorf(
			"%w: questions must contain 1 to %d items",
			ErrClarifyInvalid,
			MaxClarifyQuestions,
		)
	}
	items := make([]ClarifyItem, len(q.Questions))
	for i, item := range q.Questions {
		field, err := item.normalize()
		if err != nil {
			return ClarifyQuestion{}, fmt.Errorf("questions[%d]: %w", i, err)
		}
		items[i] = field
	}
	return ClarifyQuestion{Mode: q.Mode, Questions: items}, nil
}

// AsQuestion strips the display title of a batch and isolates its editable metadata.
func (p ClarifyPending) AsQuestion() ClarifyQuestion {
	p = p.Clone()
	if len(p.Questions) > 0 {
		return ClarifyQuestion{Mode: p.Mode, Questions: p.Questions}
	}
	return ClarifyQuestion{Mode: p.Mode, Question: p.Question, Description: p.Description, Choices: p.Choices,
		ChoicesOnly: p.ChoicesOnly, Recommended: p.Recommended, ChoiceDescriptions: p.ChoiceDescriptions,
		Multiple: p.Multiple, TruncatedChoices: p.TruncatedChoices}
}

func (r ClarifyAnswerRequest) normalizeBatch(items []ClarifyItem) (ClarifyAnswer, error) {
	if len(items) == 0 || len(items) != len(r.Answers) || r.ChoiceIndex != nil || r.Text != "" ||
		len(r.ChoiceIndices) > 0 {
		return ClarifyAnswer{}, fmt.Errorf(
			"%w: submit exactly one answer for each question in order",
			ErrClarifyInvalid,
		)
	}
	answers := make([]ClarifyItemAnswer, len(items))
	for i, item := range items {
		answer, err := (ClarifyAnswerRequest{
			ChoiceIndex:   r.Answers[i].ChoiceIndex,
			ChoiceIndices: r.Answers[i].ChoiceIndices,
			Text:          r.Answers[i].Text,
		}).Normalize(ClarifyQuestion{
			Choices:     item.Choices,
			ChoicesOnly: item.ChoicesOnly,
			Multiple:    item.Multiple,
		})
		if err != nil {
			return ClarifyAnswer{}, fmt.Errorf("answers[%d]: %w", i, err)
		}
		answers[i] = ClarifyItemAnswer{
			Choice:        answer.Choice,
			ChoiceIndices: answer.ChoiceIndices,
			Text:          answer.Text,
		}
	}
	return ClarifyAnswer{Answers: answers}, nil
}

func questionnaireResolution(items []ClarifyItem, answers []ClarifyItemAnswer) string {
	if len(items) != len(answers) {
		return ""
	}
	lines := make([]string, len(items))
	for i, item := range items {
		answer := ClarifyAnswer{
			Choice:        answers[i].Choice,
			ChoiceIndices: answers[i].ChoiceIndices,
			Text:          answers[i].Text,
		}
		lines[i] = fmt.Sprintf(
			"%d. %s\nAnswer: %s",
			i+1,
			item.Question,
			answer.Resolution(ClarifyQuestion{Choices: item.Choices, Multiple: item.Multiple}),
		)
	}
	return strings.Join(lines, "\n")
}

// Clone keeps a published answer independent of the broker and its caller.
func (a ClarifyAnswer) Clone() ClarifyAnswer {
	a.Choice = cloneIndex(a.Choice)
	a.ChoiceIndices = slices.Clone(a.ChoiceIndices)
	a.Answers = slices.Clone(a.Answers)
	for i, item := range a.Answers {
		a.Answers[i].Choice = cloneIndex(item.Choice)
		a.Answers[i].ChoiceIndices = slices.Clone(item.ChoiceIndices)
	}
	return a
}
