package tools

import (
	"errors"
	"testing"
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
		for _, r := range []ClarifyAnswerRequest{
			{Text: "partial"}, {Answers: []ClarifyItemAnswerRequest{{ChoiceIndex: new(1)}}},
			{Answers: []ClarifyItemAnswerRequest{{Text: "no"}, {Text: "team"}}},
			{Answers: []ClarifyItemAnswerRequest{{ChoiceIndex: new(0)}, {Text: "  "}}},
			{Cancel: true, Answers: []ClarifyItemAnswerRequest{{ChoiceIndex: new(0)}, {Text: "team"}}},
		} {
			if _, err := r.Normalize(q); !errors.Is(err, ErrClarifyInvalid) {
				t.Fatalf("request %#v: want invalid, got %v", r, err)
			}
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
	t.Run("Should reject ambiguous and malformed forms before publishing", func(t *testing.T) {
		t.Parallel()
		for _, q := range []ClarifyQuestion{
			{Question: "x", Mode: "partial"}, {Questions: []ClarifyItem{}}, {Question: "x", Questions: []ClarifyItem{{Question: "y"}}},
			{Question: "x", Recommended: new(0)}, {Question: "x", ChoicesOnly: true},
			{Question: "x", Choices: []string{"One"}, ChoiceDescriptions: []string{"A", "B"}},
			{Questions: []ClarifyItem{{Question: "x"}, {Question: "y", Choices: []string{"a", " a "}}}},
			{Questions: make([]ClarifyItem, MaxClarifyQuestions+1)},
		} {
			if _, err := q.Normalize(); !errors.Is(err, ErrClarifyInvalid) {
				t.Fatalf("form %#v: want invalid, got %v", q, err)
			}
		}
	})
}
