package tools

import (
	"errors"
	"slices"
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
	if err := event.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want an empty resolved answer declined")
	}
}
