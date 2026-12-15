package acp

import (
	"testing"

	acpsdk "github.com/coder/acp-go-sdk"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// A Codex user_note companion is folded into its parent, so it never renders on
// its own. When the parent cannot be rendered, the companion must still reach
// the operator as a free-text question instead of vanishing with its parent.
func TestElicitationQuestionsReleasesTheCompanionOfADroppedParent(t *testing.T) {
	t.Parallel()

	t.Run("Should release the companion of a dropped parent", func(t *testing.T) {
		t.Parallel()
		// The parent offers duplicate option labels, which the domain's own question
		// validation rejects, so the parent cannot render.
		schema := acpsdk.UnstableElicitationSchema{
			Properties: map[string]any{
				"question_0": map[string]any{
					"type":        "string",
					"description": "Pick strategy",
					"oneOf": []any{
						map[string]any{"const": "Fast", "title": "Fast"},
						map[string]any{"const": "Slow", "title": "Fast"},
					},
				},
				"question_0_note": map[string]any{
					"type":  "string",
					"title": "Additional answer or note",
					"_meta": map[string]any{
						"codex": map[string]any{"questionId": "question_0", "role": "user_note"},
					},
				},
			},
		}
		questions, dropped, err := elicitationQuestions("Pick strategy", schema, nil, false)
		if err != nil {
			t.Fatalf("elicitationQuestions() error = %v, want the released companion", err)
		}
		if len(questions) != 1 {
			t.Fatalf("questions = %#v, want the companion rendered on its own", questions)
		}
		if questions[0].key != "question_0_note" {
			t.Fatalf("question key = %q, want the released companion", questions[0].key)
		}
		if len(questions[0].question.Choices) != 0 {
			t.Fatalf("question choices = %#v, want a free-text question", questions[0].question.Choices)
		}
		if questions[0].question.Question == "" {
			t.Fatal("question text is empty, want the companion's own wording")
		}
		if len(dropped) != 1 || dropped[0] != "question_0" {
			t.Fatalf("dropped = %#v, want only the unrenderable parent", dropped)
		}
	})
}

// A companion whose parent renders keeps the folded pairing: the form asks one
// question, not two.
func TestElicitationQuestionsKeepsTheFoldedCompanion(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the companion folded into its parent", func(t *testing.T) {
		t.Parallel()
		schema := acpsdk.UnstableElicitationSchema{
			Properties: map[string]any{
				"question_0": map[string]any{
					"type":        "string",
					"description": "Pick strategy",
					"oneOf": []any{
						map[string]any{"const": "Fast", "title": "Fast"},
						map[string]any{"const": "Slow", "title": "Fast"},
					},
				},
				"question_0_note": map[string]any{
					"type":  "string",
					"title": "Additional answer or note",
					"_meta": map[string]any{
						"codex": map[string]any{"questionId": "question_0", "role": "user_note"},
					},
				},
			},
		}
		questions, dropped, err := elicitationQuestions("Pick strategy", schema, nil, false)
		if err != nil {
			t.Fatalf("elicitationQuestions() error = %v", err)
		}
		if len(questions) != 1 {
			t.Fatalf("questions = %#v, want one folded question", questions)
		}
		if questions[0].key != "question_0" {
			t.Fatalf("question key = %q, want the parent", questions[0].key)
		}
		if questions[0].customKey != "question_0_note" {
			t.Fatalf("companion key = %q, want the folded companion", questions[0].customKey)
		}
		if len(dropped) != 0 {
			t.Fatalf("dropped = %#v, want no dropped field", dropped)
		}
	})
}

// A companion whose key sorts before its parent is still released when the
// parent drops: the release pass runs after the render pass.
func TestElicitationQuestionsReleasesACompanionKeySortedBeforeItsParent(t *testing.T) {
	t.Parallel()

	t.Run("Should release a companion whose key sorts before its parent", func(t *testing.T) {
		t.Parallel()
		schema := acpsdk.UnstableElicitationSchema{
			Properties: map[string]any{
				"a_note": map[string]any{
					"type":  "string",
					"title": "Additional answer or note",
					"_meta": map[string]any{
						"codex": map[string]any{"questionId": "z_question", "role": "user_note"},
					},
				},
				"z_question": map[string]any{
					"type":        "string",
					"description": "Pick strategy",
					"oneOf": []any{
						map[string]any{"const": "Fast", "title": "Fast"},
						map[string]any{"const": "Slow", "title": "Fast"},
					},
				},
			},
		}
		questions, _, err := elicitationQuestions("Pick strategy", schema, nil, false)
		if err != nil {
			t.Fatalf("elicitationQuestions() error = %v, want the released companion", err)
		}
		if len(questions) != 1 || questions[0].key != "a_note" {
			t.Fatalf("questions = %#v, want the released companion", questions)
		}
	})
}

// The dropped companion's own answer must reach the provider content, so the
// operator's note is not lost when the parent could not render.
func TestElicitationContentDeliversTheReleasedCompanion(t *testing.T) {
	t.Parallel()

	t.Run("Should deliver the released companion's answer", func(t *testing.T) {
		t.Parallel()
		schema := acpsdk.UnstableElicitationSchema{
			Properties: map[string]any{
				"question_0": map[string]any{
					"type":        "string",
					"description": "Pick strategy",
					"oneOf": []any{
						map[string]any{"const": "Fast", "title": "Fast"},
						map[string]any{"const": "Slow", "title": "Fast"},
					},
				},
				"question_0_note": map[string]any{
					"type":  "string",
					"title": "Additional answer or note",
					"_meta": map[string]any{
						"codex": map[string]any{"questionId": "question_0", "role": "user_note"},
					},
				},
			},
		}
		questions, _, err := elicitationQuestions("Pick strategy", schema, nil, false)
		if err != nil {
			t.Fatalf("elicitationQuestions() error = %v, want the released companion", err)
		}
		answers := []toolspkg.ClarifyAnswer{{ChoiceIndices: []int{}, Text: "my note"}}
		content, err := elicitationContent(questions, answers)
		if err != nil {
			t.Fatalf("elicitationContent() error = %v", err)
		}
		if content["question_0_note"] != "my note" {
			t.Fatalf("content = %#v, want the companion's answer delivered", content)
		}
	})
}
