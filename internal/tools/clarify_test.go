package tools

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestClarifyAnswerRequestNormalizeWithChoices(t *testing.T) {
	t.Parallel()

	t.Run("Should accept free text when choices are optional", func(t *testing.T) {
		t.Parallel()
		answer, err := (ClarifyAnswerRequest{Text: " custom "}).Normalize(ClarifyQuestion{
			Question: "Choose", Choices: []string{"One", "Two"},
		})
		if err != nil || answer.Text != "custom" {
			t.Fatalf("Normalize() = %#v, %v, want trimmed text", answer, err)
		}
	})
	t.Run("Should reject free text when choices are required", func(t *testing.T) {
		t.Parallel()
		_, err := (ClarifyAnswerRequest{Text: "custom"}).Normalize(ClarifyQuestion{
			Question: "Choose", Choices: []string{"One", "Two"}, ChoicesOnly: true,
		})
		if !errors.Is(err, ErrClarifyInvalid) {
			t.Fatalf("Normalize() error = %v, want %v", err, ErrClarifyInvalid)
		}
	})
}

func TestClarifyAnswerRequestNormalizeMultiple(t *testing.T) {
	t.Parallel()

	multiple := ClarifyQuestion{
		Question: "Choose several",
		Choices:  []string{"One", "Two", "Three"},
		Multiple: true,
	}
	choicesOnly := multiple
	choicesOnly.ChoicesOnly = true
	single := ClarifyQuestion{Question: "Choose one", Choices: []string{"One", "Two"}}

	tests := []struct {
		name     string
		request  ClarifyAnswerRequest
		question ClarifyQuestion
		want     ClarifyAnswer
		wantErr  bool
	}{
		{
			name:     "Should accept a choice set on a multiple question",
			request:  ClarifyAnswerRequest{ChoiceIndices: []int{2, 0}},
			question: multiple,
			want:     ClarifyAnswer{ChoiceIndices: []int{2, 0}},
		},
		{
			name:     "Should accept a choice set with text when free text is allowed",
			request:  ClarifyAnswerRequest{ChoiceIndices: []int{1}, Text: " extra "},
			question: multiple,
			want:     ClarifyAnswer{ChoiceIndices: []int{1}, Text: "extra"},
		},
		{
			name:     "Should accept text alone on a multiple question that allows free text",
			request:  ClarifyAnswerRequest{Text: "none of them"},
			question: multiple,
			want:     ClarifyAnswer{ChoiceIndices: []int{}, Text: "none of them"},
		},
		{
			name:     "Should reject text alongside a choice set when the question is choices only",
			request:  ClarifyAnswerRequest{ChoiceIndices: []int{1}, Text: "extra"},
			question: choicesOnly,
			wantErr:  true,
		},
		{
			name:     "Should reject text alone when the question is choices only",
			request:  ClarifyAnswerRequest{Text: "extra"},
			question: choicesOnly,
			wantErr:  true,
		},
		{
			name:     "Should reject a single choice index on a multiple question",
			request:  ClarifyAnswerRequest{ChoiceIndex: new(0)},
			question: multiple,
			wantErr:  true,
		},
		{
			name:     "Should reject a choice set on a single-choice question",
			request:  ClarifyAnswerRequest{ChoiceIndices: []int{0}},
			question: single,
			wantErr:  true,
		},
		{
			name:     "Should reject a choice index out of range",
			request:  ClarifyAnswerRequest{ChoiceIndices: []int{0, 9}},
			question: multiple,
			wantErr:  true,
		},
		{
			name:     "Should reject a duplicate choice index",
			request:  ClarifyAnswerRequest{ChoiceIndices: []int{1, 1}},
			question: multiple,
			wantErr:  true,
		},
		{
			name:     "Should reject an empty choice set with no text",
			request:  ClarifyAnswerRequest{ChoiceIndices: []int{}},
			question: multiple,
			wantErr:  true,
		},
		{
			name: "Should reject all three answer shapes together",
			request: ClarifyAnswerRequest{
				ChoiceIndex:   new(0),
				ChoiceIndices: []int{1},
				Text:          "extra",
			},
			question: multiple,
			wantErr:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := tt.request.Normalize(tt.question)
			if tt.wantErr {
				if !errors.Is(err, ErrClarifyInvalid) {
					t.Fatalf("Normalize() error = %v, want %v", err, ErrClarifyInvalid)
				}
				return
			}
			if err != nil {
				t.Fatalf("Normalize() error = %v", err)
			}
			if got.Choice != nil || got.ChoiceIndices == nil {
				t.Fatalf("Normalize() = %#v, want choice set", got)
			}
			if !slices.Equal(got.ChoiceIndices, tt.want.ChoiceIndices) || got.Text != tt.want.Text {
				t.Fatalf("Normalize() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestClarifyQuestionNormalizeMultiple(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the multiple mode and truncation count", func(t *testing.T) {
		t.Parallel()
		got, err := (ClarifyQuestion{
			Question:         " Pick ",
			Choices:          []string{"One", "Two"},
			Multiple:         true,
			TruncatedChoices: 3,
		}).Normalize()
		if err != nil {
			t.Fatalf("Normalize() error = %v", err)
		}
		if !got.Multiple || got.TruncatedChoices != 3 || got.Question != "Pick" {
			t.Fatalf("Normalize() = %#v", got)
		}
	})
	t.Run("Should reject a multiple question without choices", func(t *testing.T) {
		t.Parallel()
		_, err := (ClarifyQuestion{Question: "Pick", Multiple: true}).Normalize()
		if !errors.Is(err, ErrClarifyInvalid) {
			t.Fatalf("Normalize() error = %v, want %v", err, ErrClarifyInvalid)
		}
	})
	t.Run("Should reject a negative truncation count", func(t *testing.T) {
		t.Parallel()
		_, err := (ClarifyQuestion{
			Question: "Pick", Choices: []string{"One"}, TruncatedChoices: -1,
		}).Normalize()
		if !errors.Is(err, ErrClarifyInvalid) {
			t.Fatalf("Normalize() error = %v, want %v", err, ErrClarifyInvalid)
		}
	})
}

func TestClarifyAnswerResolutionMultiple(t *testing.T) {
	t.Parallel()

	question := ClarifyQuestion{
		Question: "Pick",
		Choices:  []string{"One", "Two", "Three"},
		Multiple: true,
	}
	answer := ClarifyAnswer{ChoiceIndices: []int{2, 0}}
	if got, want := answer.Resolution(question), "One, Three"; got != want {
		t.Fatalf("Resolution() = %q, want %q", got, want)
	}

	answer.Text = "after the backup finishes"
	resolution := answer.Resolution(question)
	if want := "One, Three\nafter the backup finishes"; resolution != want {
		t.Fatalf("Resolution() = %q, want %q", resolution, want)
	}
	restored, ok := ClarifyAnswerFromResolution(question, resolution)
	if !ok || !slices.Equal(restored.ChoiceIndices, []int{0, 2}) ||
		restored.Text != "after the backup finishes" {
		t.Fatalf("ClarifyAnswerFromResolution() = %#v, %t, want the rendered set and text", restored, ok)
	}
}

func TestClarifyAnswerFromResolution(t *testing.T) {
	t.Parallel()

	question := ClarifyQuestion{
		Question: "Pick",
		Choices:  []string{"One", "Two", "Three"},
		Multiple: true,
	}
	tests := []struct {
		name       string
		resolution string
		want       ClarifyAnswer
		wantOK     bool
	}{
		{
			name:       "Should restore an exact matching choice label as a set",
			resolution: "Two",
			want:       ClarifyAnswer{ChoiceIndices: []int{1}},
			wantOK:     true,
		},
		{
			name:       "Should restore a text-only answer as an empty set",
			resolution: "none of them",
			want:       ClarifyAnswer{ChoiceIndices: []int{}, Text: "none of them"},
			wantOK:     true,
		},
		{
			name:       "Should keep a text-only answer that starts like a choice label",
			resolution: "One, honestly",
			want:       ClarifyAnswer{ChoiceIndices: []int{}, Text: "One, honestly"},
			wantOK:     true,
		},
		{
			name:       "Should restore labels and text written on the following line",
			resolution: "One, Three\nship after the backup",
			want:       ClarifyAnswer{ChoiceIndices: []int{0, 2}, Text: "ship after the backup"},
			wantOK:     true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ClarifyAnswerFromResolution(question, tt.resolution)
			if ok != tt.wantOK || !slices.Equal(got.ChoiceIndices, tt.want.ChoiceIndices) ||
				got.Text != tt.want.Text || got.Choice != nil {
				t.Fatalf("ClarifyAnswerFromResolution() = %#v, %t, want %#v, %t", got, ok, tt.want, tt.wantOK)
			}
		})
	}
	if _, ok := ClarifyAnswerFromResolution(ClarifyQuestion{Choices: []string{"One"}}, "One"); ok {
		t.Fatal("ClarifyAnswerFromResolution() accepted a single-choice question")
	}
}

func TestClarifyEventValidateMultiple(t *testing.T) {
	t.Parallel()

	event := ClarifyEvent{
		Status: ClarifyStatusResolved,
		Request: ClarifyPending{
			RequestID:   "req",
			WorkspaceID: "ws",
			SessionID:   "sess",
			AgentName:   "agent",
			Question:    "Pick",
			Choices:     []string{"One", "Two"},
			Multiple:    true,
			AskedAt:     time.Unix(1, 0),
		},
		Answer: &ClarifyAnswer{ChoiceIndices: []int{1}},
		At:     time.Unix(2, 0),
	}
	if err := event.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	event.Answer = &ClarifyAnswer{}
	err := event.Validate()
	if err == nil {
		t.Fatal("Validate() error = nil, want an empty resolved answer declined")
	}
	if !strings.Contains(err.Error(), "resolved clarification event requires an answer") {
		t.Fatalf("Validate() error = %v, want the empty-answer cause", err)
	}
}

func TestClarifyEventValidateScope(t *testing.T) {
	t.Parallel()

	event := func(workspaceID, agentName string) ClarifyEvent {
		return ClarifyEvent{
			Status: ClarifyStatusPending,
			Request: ClarifyPending{
				RequestID:   "req",
				WorkspaceID: workspaceID,
				SessionID:   "sess",
				AgentName:   agentName,
				Question:    "Continue?",
				AskedAt:     time.Unix(1, 0),
			},
			At: time.Unix(2, 0),
		}
	}

	t.Run("Should accept the User scope as an empty workspace", func(t *testing.T) {
		t.Parallel()
		if err := event("", "agent").Validate(); err != nil {
			t.Fatalf("Validate() error = %v, want the User scope accepted", err)
		}
	})

	t.Run("Should still require the asking agent", func(t *testing.T) {
		t.Parallel()
		err := event("", " ").Validate()
		if err == nil || !strings.Contains(err.Error(), "clarification event agent is required") {
			t.Fatalf("Validate() error = %v, want the missing-agent cause", err)
		}
	})
}

func TestClarifyQuestionnaire(t *testing.T) {
	t.Parallel()
	t.Run("Should validate the entire questionnaire and freeze ordered choices", func(t *testing.T) {
		t.Parallel()
		source := ClarifyQuestion{Questions: []ClarifyItem{
			{
				Question:           " Format? ",
				Description:        " Export ",
				Choices:            []string{" Markdown ", "PDF"},
				ChoicesOnly:        true,
				Recommended:        new(0),
				ChoiceDescriptions: []string{" Editable ", "Fixed"},
			},
			{Question: "Audience?"},
		}}
		q, err := source.Normalize()
		if err != nil {
			t.Fatal(err)
		}
		source.Questions[0].Choices[0] = "changed"
		*source.Questions[0].Recommended = 1
		source.Questions[0].ChoiceDescriptions[0] = "changed"
		first := q.Questions[0]
		if q.Mode != ClarifyModeBlocking || first.Question != "Format?" || first.Description != "Export" ||
			first.Choices[0] != "Markdown" ||
			*first.Recommended != 0 ||
			first.ChoiceDescriptions[0] != "Editable" {
			t.Fatalf("normalized form = %#v", q)
		}
		for _, tc := range []struct {
			name    string
			request ClarifyAnswerRequest
		}{
			{"Should reject a single reply to a form", ClarifyAnswerRequest{Text: "partial"}},
			{"Should reject a partial batch", ClarifyAnswerRequest{Answers: []ClarifyItemAnswerRequest{{ChoiceIndex: new(1)}}}},
			{"Should reject text for a required choice", ClarifyAnswerRequest{Answers: []ClarifyItemAnswerRequest{{Text: "no"}, {Text: "team"}}}},
			{"Should reject whitespace in a required answer", ClarifyAnswerRequest{Answers: []ClarifyItemAnswerRequest{{ChoiceIndex: new(0)}, {Text: "  "}}}},
			{"Should reject cancellation with answers", ClarifyAnswerRequest{Cancel: true, Answers: []ClarifyItemAnswerRequest{{ChoiceIndex: new(0)}, {Text: "team"}}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				if _, err := tc.request.Normalize(q); !errors.Is(err, ErrClarifyInvalid) {
					t.Fatalf("request %#v: want invalid, got %v", tc.request, err)
				}
			})
		}
		r := ClarifyAnswerRequest{Answers: []ClarifyItemAnswerRequest{{ChoiceIndex: new(0)}, {Text: " team "}}}
		a, err := r.Normalize(q)
		if err != nil {
			t.Fatal(err)
		}
		*r.Answers[0].ChoiceIndex = 1
		if got := a.Resolution(q); got != "1. Format?\nAnswer: Markdown\n2. Audience?\nAnswer: team" {
			t.Fatalf("resolution = %q", got)
		}
	})
	for _, tc := range []struct {
		name string
		form ClarifyQuestion
	}{
		{"Should reject an unknown mode", ClarifyQuestion{Question: "x", Mode: "partial"}},
		{"Should reject an empty form", ClarifyQuestion{Questions: []ClarifyItem{}}},
		{"Should reject mixed question shapes", ClarifyQuestion{Question: "x", Questions: []ClarifyItem{{Question: "y"}}}},
		{"Should reject an absent recommendation target", ClarifyQuestion{Question: "x", Recommended: new(0)}},
		{"Should reject a choice requirement without choices", ClarifyQuestion{Question: "x", ChoicesOnly: true}},
		{"Should reject unmatched choice descriptions", ClarifyQuestion{Question: "x", Choices: []string{"One"}, ChoiceDescriptions: []string{"A", "B"}}},
		{"Should reject duplicate trimmed choices in a later item", ClarifyQuestion{Questions: []ClarifyItem{{Question: "x"}, {Question: "y", Choices: []string{"a", " a "}}}}},
		{"Should reject too many questions", ClarifyQuestion{Questions: make([]ClarifyItem, MaxClarifyQuestions+1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := tc.form.Normalize(); !errors.Is(err, ErrClarifyInvalid) {
				t.Fatalf("form %#v: want invalid, got %v", tc.form, err)
			}
		})
	}
}

// A questionnaire item keeps the multi-select shape: the operator marks a set
// of choices and the answer carries the marked indices in the item's order.
func TestClarifyQuestionnaireMultipleItem(t *testing.T) {
	t.Parallel()

	t.Run("Should answer a multiple item with a marked choice set", func(t *testing.T) {
		t.Parallel()
		form, err := (ClarifyQuestion{Questions: []ClarifyItem{
			{Question: "Which checks?", Choices: []string{"Lint", "Unit", "E2E"}, Multiple: true},
			{Question: "Who?"},
		}}).Normalize()
		if err != nil {
			t.Fatal(err)
		}
		if !form.Questions[0].Multiple {
			t.Fatalf("normalized form = %#v", form)
		}
		answer, err := (ClarifyAnswerRequest{Answers: []ClarifyItemAnswerRequest{
			{ChoiceIndices: []int{2, 0}},
			{Text: " team "},
		}}).Normalize(form)
		if err != nil {
			t.Fatal(err)
		}
		if got := answer.Resolution(form); got != "1. Which checks?\nAnswer: Lint, E2E\n2. Who?\nAnswer: team" {
			t.Fatalf("resolution = %q", got)
		}
	})
	t.Run("Should reject a single choice for a multiple item", func(t *testing.T) {
		t.Parallel()
		form, err := (ClarifyQuestion{Questions: []ClarifyItem{
			{Question: "Which checks?", Choices: []string{"Lint"}, Multiple: true},
		}}).Normalize()
		if err != nil {
			t.Fatal(err)
		}
		_, err = (ClarifyAnswerRequest{Answers: []ClarifyItemAnswerRequest{
			{ChoiceIndex: new(0)},
		}}).Normalize(form)
		if !errors.Is(err, ErrClarifyInvalid) {
			t.Fatalf("Normalize() error = %v, want %v", err, ErrClarifyInvalid)
		}
	})
	t.Run("Should reject a multiple item without choices", func(t *testing.T) {
		t.Parallel()
		_, err := (ClarifyQuestion{Questions: []ClarifyItem{
			{Question: "Which checks?", Multiple: true},
		}}).Normalize()
		if !errors.Is(err, ErrClarifyInvalid) {
			t.Fatalf("Normalize() error = %v, want %v", err, ErrClarifyInvalid)
		}
	})
}

// The advertised answer contract calls `choice_indices` an array, so an answer
// that carries no marked set still encodes an empty array and never a null.
func TestClarifyAnswerEncodesTheMarkedSetAsAnArray(t *testing.T) {
	t.Parallel()

	t.Run("Should encode an empty array for a batch without a marked set", func(t *testing.T) {
		t.Parallel()
		form, err := (ClarifyQuestion{Questions: []ClarifyItem{
			{Question: "Who?"},
		}}).Normalize()
		if err != nil {
			t.Fatal(err)
		}
		answer, err := (ClarifyAnswerRequest{Answers: []ClarifyItemAnswerRequest{
			{Text: "team"},
		}}).Normalize(form)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(encoded), `"choice_indices":[]`) {
			t.Fatalf("encoded answer = %s, want an empty choice_indices array", encoded)
		}
		if strings.Contains(string(encoded), `"choice_indices":null`) {
			t.Fatalf("encoded answer = %s, want an array and never a null", encoded)
		}
	})

	t.Run("Should encode an empty array for a pending answer", func(t *testing.T) {
		t.Parallel()
		encoded, err := json.Marshal(ClarifyAnswer{Pending: true, ChoiceIndices: []int{}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(encoded), `"choice_indices":[]`) {
			t.Fatalf("encoded answer = %s, want an empty choice_indices array", encoded)
		}
	})

	t.Run("Should keep the marked set in a multiple answer", func(t *testing.T) {
		t.Parallel()
		encoded, err := json.Marshal(ClarifyAnswer{ChoiceIndices: []int{0, 2}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(encoded), `"choice_indices":[0,2]`) {
			t.Fatalf("encoded answer = %s, want the marked set", encoded)
		}
	})
}
